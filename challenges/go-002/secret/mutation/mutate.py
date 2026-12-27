#!/usr/bin/env python3
"""Mutation check for go-002 (gate 3).

Applies secret/solution.patch to a fresh copy of repo/, then for each mutant
below makes one textual change to that fixed tree and runs the hidden suite
with scripts/run-tests.sh grade. A mutant is killed when any hidden test
fails, the build breaks, or the run errors or times out.

    GO_BIN=/abs/go/bin TMPDIR=/abs/scratch python3 -I secret/mutation/mutate.py

Mutants marked equivalent are run too but left out of the score; the reason
says why no correct observer can tell them apart from the fix.
"""
import json, os, shutil, subprocess, sys, tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# (id, group, file under src/, old text, new text, equivalent reason or None)
MUTANTS = [
    # The four fix hunks.
    ("F1", "fix", "lease/lease.go", "\tdelete(t.byToken, token)\n\tif t.byJob[l.Job] == token {\n\t\tdelete(t.byJob, l.Job)\n\t}\n\treturn *l, true\n}\n\n// All returns",
     "\tif t.byJob[l.Job] == token {\n\t\tdelete(t.byJob, l.Job)\n\t}\n\treturn *l, true\n}\n\n// All returns", None),
    ("F2", "fix", "broker.go", "\tj.LastError = reason\n", "\tj.LastError = \"\"\n", None),
    ("F3", "fix", "broker.go", "if j.AttemptsLeft() == 0 {", "if j.AttemptsLeft() < 0 {", None),
    ("F4", "fix", "broker.go", "j.ReadyAt = at.Add(b.policy.Delay(j.Attempts))", "j.ReadyAt = at", None),
    ("F5", "fix", "broker.go", "b.policy.Delay(j.Attempts)", "b.policy.Delay(j.Attempts+1)", None),
    ("F6", "fix", "broker.go", "b.policy.Delay(j.Attempts)", "b.policy.Delay(1)", None),
    ("F7", "fix", "broker.go", "b.retry(j, e.At, \"lease expired\")", "b.retry(j, e.At, \"timed out\")", None),
    ("F8", "fix", "broker.go", "b.retry(j, e.At, \"lease expired\")", "b.retry(j, j.Created, \"lease expired\")", None),
    ("F9", "fix", "broker.go", "err == nil && n > b.lastTok", "err == nil && n < b.lastTok", None),
    ("F10", "fix", "broker.go", "\t\tb.lastTok = n\n", "\t\tb.lastTok = n - 1\n", None),
    ("F11", "fix", "broker.go", "strconv.Atoi(strings.TrimPrefix(e.Token, \"lease-\"))", "strconv.Atoi(e.Token)", None),
    ("F12", "fix", "broker.go", "if !ok || l.Job != id {", "if !ok {", None),
    ("F13", "fix", "broker.go", "if !ok || l.Job != id {", "if !ok || l.Job == id {", None),
    ("F14", "fix", "broker.go", "\t\tj.State = job.Dead\n\t\tj.Finished = at\n", "\t\tj.State = job.Pending\n\t\tj.Finished = at\n", None),
    ("F15", "fix", "broker.go", "\t\tj.Finished = at\n\t\tb.queue.Remove(j.ID)\n", "\t\tj.Finished = at\n",
     "retry only runs for a running job, which claim already took out of the queue, so Remove is a no-op"),
    # The path the fix relies on: leases, the queue, backoff, attempts, replay.
    ("P1", "path", "lease/lease.go", "l != nil && l.Expired(now)", "l != nil && !l.Expired(now)", None),
    ("P2", "path", "lease/lease.go", "return now.After(l.Expires)", "return !now.Before(l.Expires)",
     "differs only at the exact expiry instant, which the ticket does not specify and no test hits"),
    ("P3", "path", "lease/lease.go", "if until.After(l.Expires) {", "if false {", None),
    ("P4", "path", "queue/queue.go", "!q.delayed[0].ReadyAt.After(now)", "q.delayed[0].ReadyAt.Before(now)", None),
    ("P5", "path", "backoff/backoff.go", "for i := 1; i < attempt; i++ {", "for i := 1; i <= attempt; i++ {", None),
    ("P6", "path", "backoff/backoff.go", "d *= time.Duration(p.Factor)", "d += p.Base", None),
    ("P7", "path", "job/job.go", "left := j.Spec.MaxAttempts - j.Attempts; left > 0", "left := j.Spec.MaxAttempts - j.Attempts; left > 1", None),
    ("P8", "path", "broker.go", "\tj.Attempts++\n", "", None),
    ("P9", "path", "broker.go", "b.log = journal.NewWriter(opts.Journal, tail)", "b.log = journal.NewWriter(opts.Journal, journal.Tail{Header: tail.Header})", None),
    ("P10", "path", "broker.go", "\t\tb.lastTok++\n", "", None),
    ("P11", "path", "broker.go", "until := now.Add(b.jobs[l.Job].Spec.Timeout)", "until := l.Expires", None),
    ("P12", "path", "broker.go", "due := b.leases.Due(now)", "due := b.leases.Due(now.Add(-time.Minute))", None),
    ("P13", "path", "http.go", "\tcase errors.Is(err, ErrLeaseLost), errors.Is(err, ErrFinished):\n\t\tproblem(w, http.StatusConflict", "\tcase errors.Is(err, ErrFinished):\n\t\tproblem(w, http.StatusConflict", None),
    ("P14", "path", "broker.go", "\tif err := b.record(journal.Event{Kind: journal.Expire, At: now, Job: l.Job, Token: l.Token}); err != nil {", "\tif err := b.record(journal.Event{Kind: journal.Expire, At: now.Add(-time.Minute), Job: l.Job, Token: l.Token}); err != nil {", None),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    base = tempfile.mkdtemp(prefix="go002-mut-", dir=os.environ.get("TMPDIR"))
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
        print(f"all non-equivalent: {total[0]}/{total[1]} killed ({100 * total[0] / total[1]:.1f}%)")
        print("equivalent (excluded):", ", ".join(m[0] for m in MUTANTS if m[5]))
        if survivors:
            print("survivors:", ", ".join(survivors))
        sys.exit(0 if total[0] * 10 >= total[1] * 9 else 1)
    finally:
        shutil.rmtree(base, ignore_errors=True)


if __name__ == "__main__":
    main()
