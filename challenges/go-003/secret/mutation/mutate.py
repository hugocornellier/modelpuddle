#!/usr/bin/env python3
"""Mutation check for go-003 (gate 3).

Applies secret/solution.patch to a fresh copy of repo/, then for each mutant
below makes one textual change to that fixed tree and runs the hidden suite
with scripts/run-tests.sh grade. A mutant is killed when any hidden test
fails, the build breaks, or the run errors or times out.

    GO_BIN=/abs/go/bin TMPDIR=/abs/scratch python3 -I secret/mutation/mutate.py [ID ...]

With IDs it runs only those mutants (to split a long run); the summary then
covers just them. Mutants marked equivalent are run too but left out of the
score; the reason says why no correct observer can tell them apart from the
fix.
"""
import json, os, shutil, subprocess, sys, tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# (id, group, file under src/, old text, new text, equivalent reason or None)
MUTANTS = [
    # The fix hunks: keep the partial interval, reset a full bucket, round up.
    ("F1", "fix", "limit/bucket.go", "if b.tokens >= b.burst {", "if b.tokens > b.burst {", None),
    ("F2", "fix", "limit/bucket.go", "\t\tb.last = now\n\t\treturn\n", "\t\treturn\n", None),
    ("F3", "fix", "limit/bucket.go", "\t\treturn\n\t}\n\t// Keep", "\t}\n\t// Keep", None),
    ("F4", "fix", "limit/bucket.go", "\t\tb.tokens = b.burst\n\t\tb.last = now\n", "\t\tb.last = now\n", None),
    ("F5", "fix", "limit/bucket.go", "b.last.Add(time.Duration(earned) * b.interval)", "b.last.Add(time.Duration(earned+1) * b.interval)", None),
    ("F6", "fix", "limit/bucket.go", "b.last = b.last.Add(time.Duration(earned) * b.interval)", "b.last = now", None),
    ("F7", "fix", "gateway.go", "int((wait + time.Second - 1) / time.Second)", "int((wait + time.Second) / time.Second)", None),
    ("F8", "fix", "gateway.go", "int((wait + time.Second - 1) / time.Second)", "int((wait - 1) / time.Second)", None),
    ("F9", "fix", "gateway.go", "int((wait + time.Second - 1) / time.Second)", "int(wait / time.Second)", None),
    # The path the fix relies on: the wait, Take, the rate, the sweep, the store.
    ("P1", "path", "limit/bucket.go", "return time.Duration(missing)*b.interval - now.Sub(b.last)", "return time.Duration(missing) * b.interval", None),
    ("P2", "path", "limit/bucket.go", "if b.tokens >= cost {", "if b.tokens > cost {", None),
    ("P3", "path", "limit/bucket.go", "if now.Before(b.last) {", "if !now.After(b.last) {",
     "at now == last nothing is earned and a full bucket's last is already now, so the early return changes nothing"),
    ("P4", "path", "limit/rate.go", "return r.Per / time.Duration(r.Count)", "return r.Per / time.Duration(r.Count+1)", None),
    ("P5", "path", "limit/store.go", "if b.Full(now) {", "if b.Tokens(now) > 0 {", None),
    ("P6", "path", "limit/bucket.go", "return b.Tokens(now) == b.burst", "return b.Tokens(now) >= b.burst-1", None),
    ("P7", "path", "limit/bucket.go", "tokens: l.Burst, last: now", "tokens: l.Burst - 1, last: now", None),
    ("P8", "path", "limit/store.go", "b = NewBucket(l, now)", "b = NewBucket(l, now.Add(-time.Second))",
     "a new bucket is full, and refilling a full bucket sets last to now, so its creation time is never read"),
    ("P9", "path", "gateway.go", "now := g.clock.Now()", "now := g.clock.Now().Truncate(time.Second)", None),
    ("P10", "path", "limit/bucket.go", "missing := cost - b.tokens", "missing := cost - b.tokens - 1", None),
    ("P11", "path", "limit/bucket.go", "if missing <= 0 {", "if missing < 0 {",
     "wait is only called for a refused request, which always has missing > 0"),
    ("P12", "path", "gateway.go", "h.Set(\"Retry-After\", strconv.Itoa(secs))", "h.Set(\"Retry-After\", strconv.Itoa(secs+1))", None),
    ("P13", "path", "limit/store.go", "\t\ts.buckets[k] = b\n", "", None),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    only = set(sys.argv[1:])
    unknown = only - {m[0] for m in MUTANTS}
    assert not unknown, ("unknown mutants", sorted(unknown))
    base = tempfile.mkdtemp(prefix="go003-mut-", dir=os.environ.get("TMPDIR"))
    try:
        fixed = os.path.join(base, "fixed")
        shutil.copytree(os.path.join(ROOT, "repo"), fixed)
        with open(os.path.join(ROOT, "secret/solution.patch")) as f:
            p = run(["patch", "-p1", "--fuzz=0", "--batch", "-d", fixed], stdin=f)
        assert p.returncode == 0, p.stdout + p.stderr
        env = dict(os.environ, PATH=os.environ["GO_BIN"] + os.pathsep + os.environ["PATH"])
        tally = {}
        survivors = []
        for mid, group, rel, old, new, equiv in MUTANTS:
            if only and mid not in only:
                continue
            work = os.path.join(base, mid)
            shutil.copytree(fixed, work)
            path = os.path.join(work, "src", rel)
            src = open(path).read()
            assert src.count(old) == 1, (mid, "site must occur once")
            open(path, "w").write(src.replace(old, new))
            try:
                r = run([os.path.join(ROOT, "scripts/run-tests.sh"), "grade", work], env=env, timeout=120)
                report = json.loads(r.stdout) if r.stdout.strip().startswith("{") else None
                passed = (r.returncode == 0 and report is not None
                          and report["numPassedTests"] == report["numTotalTests"] > 0)
                detail = f"{report['numPassedTests']}/{report['numTotalTests']}" if report else f"exit {r.returncode}"
            except subprocess.TimeoutExpired:
                passed, detail = False, "timeout"
            shutil.rmtree(work)
            killed = not passed
            status = "killed" if killed else "SURVIVED"
            kind = "equivalent" if equiv else group
            print(f"{mid:4} {kind:10} {status:8} grade {detail}", flush=True)
            if equiv:
                continue
            t = tally.setdefault(group, [0, 0])
            t[1] += 1
            t[0] += killed
            if not killed:
                survivors.append(mid)
        total = [sum(t[0] for t in tally.values()), sum(t[1] for t in tally.values())]
        for group, (k, n) in sorted(tally.items()):
            print(f"{group}: {k}/{n} killed")
        if total[1]:
            print(f"all non-equivalent: {total[0]}/{total[1]} killed ({100 * total[0] / total[1]:.1f}%)")
        print("equivalent (excluded):", ", ".join(m[0] for m in MUTANTS if m[5] and (not only or m[0] in only)))
        if survivors:
            print("survivors:", ", ".join(survivors))
        sys.exit(0 if total[0] * 10 >= total[1] * 9 else 1)
    finally:
        shutil.rmtree(base, ignore_errors=True)


if __name__ == "__main__":
    main()
