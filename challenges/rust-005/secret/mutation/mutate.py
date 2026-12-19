#!/usr/bin/env python3
"""Mutation check for rust-005 (gate c).

Applies secret/solution.patch to a fresh copy of repo/, then for each mutant
below makes one textual change to that fixed tree and runs the hidden suite
with scripts/run-tests.sh grade. A mutant is killed when any hidden test
fails, the build breaks, or the run errors or times out.

    RUST_BIN=/abs/rust/bin TMPDIR=/abs/scratch python3 -I secret/mutation/mutate.py [ID ...]

With IDs it runs only those mutants (to split a long run); the summary then
covers just them. Mutants marked equivalent are run too but left out of the
score; the reason says why no correct observer can tell them apart from the
fix. Groups are the defect each site belongs to (R1..E5) and the two decoys.
"""
import json, os, shutil, subprocess, sys, tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# (id, group, file under src/, old text, new text, equivalent reason or None)
MUTANTS = [
    # R1: Series::count counts the slots that overlap the window.
    ("C1", "R1", "series.rs", "within.start as i128 - self.width as i128 + 1", "within.start as i128 - self.width as i128", None),
    ("C2", "R1", "series.rs", "within.start as i128 - self.width as i128 + 1", "within.start as i128 - self.width as i128 + 2", None),
    ("C3", "R1", "series.rs", "self.width as i128 + 1, within.end as i128)", "self.width as i128 + 1, within.end as i128 + 1)", None),
    # R2: the last part may leave out its unit, which then is s.
    ("U1", "R2", "parse.rs", "chars.next().unwrap_or('s')", "chars.next().unwrap_or('m')", None),
    ("U2", "R2", "parse.rs", "chars.next().unwrap_or('s')", "chars.next().unwrap_or('d')", None),
    # M1: 1 <= width <= period.
    ("W1", "M1", "series.rs", "width < 1 || width > period", "width < 1 || width >= period", None),
    ("W2", "M1", "series.rs", "width < 1 || width > period", "width < 0 || width > period", None),
    ("W3", "M1", "series.rs", "width < 1 || width > period", "width <= 1 || width > period", None),
    # M2: each unit at most once, in order.
    ("O1", "M2", "parse.rs", "next = i + 1;", "next = i;", None),
    ("O2", "M2", "parse.rs", "if n == 0 || i < next {", "if n == 0 || i <= next {", None),
    ("O3", "M2", "parse.rs", "if n == 0 || i < next {", "if n == 0 {", None),
    # M3: blackouts in any order (sort, merge, and the blocker search on them).
    ("S1", "M3", "rota.rs", "        blackouts.sort_by_key(|b| b.start);\n", "", None),
    ("S2", "M3", "rota.rs", "blackouts.sort_by_key(|b| b.start);", "blackouts.sort_by_key(|b| b.end);", None),
    ("S3", "M3", "rota.rs", "m.end = m.end.max(b.end)", "m.end = b.end", None),
    ("S4", "M3", "rota.rs", "partition_point(|b| b.start < slot.end)", "partition_point(|b| b.start <= slot.end)", None),
    ("S5", "M3", "rota.rs", "self.blackouts[..n].last()", "self.blackouts[..n].first()", None),
    ("S6", "M3", "rota.rs", "filter(|b| b.end > slot.start)", "filter(|b| b.end >= slot.start)", None),
    ("S7", "M3", "rota.rs", "Some(m) if b.start <= m.end =>", "Some(m) if b.start < m.end =>",
     "touching blackouts left apart are still sorted and disjoint, and blocker, count, agenda and black_out are exact on such lists"),
    # H1: busy uses floor division below the anchor.
    ("B1", "H1", "series.rs", "x.div_euclid(p) * w", "(x / p) * w", None),
    ("B2", "H1", "series.rs", "x.rem_euclid(p).min(w)", "(x % p).min(w)", None),
    ("B3", "H1", "series.rs", "x.rem_euclid(p).min(w)", "x.rem_euclid(p).min(w - 1)", None),
    # H2: a series stops near the ends of the tick line.
    ("E1", "H2", "series.rs", "        let lo = lo.max(MIN);\n", "", None),
    ("E2", "H2", "series.rs", "        let hi = hi.min(MAX - self.width as i128 + 1);\n", "", None),
    ("E3", "H2", "series.rs", "hi.min(MAX - self.width as i128 + 1)", "hi.min(MAX - self.width as i128)", None),
    ("E4", "H2", "series.rs", "        if lo >= hi {\n", "        if lo > hi {\n",
     "with lo == hi both ceilings below are equal, so the count is 0 either way"),
    # H3: a part is ASCII digits only.
    ("G1", "H3", "parse.rs", "rest.find(|c: char| !c.is_ascii_digit())", "rest.find(|c: char| !c.is_numeric())", None),
    ("G2", "H3", "parse.rs", "rest.find(|c: char| !c.is_ascii_digit())", "rest.find(char::is_alphabetic)", None),
    ("G3", "H3", "parse.rs", "if n == 0 || i < next {", "if i < next {", None),
    # E1: Rota::count counts the starts in the gaps between blackouts.
    ("R1", "E1", "rota.rs", "(b.start as i128 - w + 1).min(hi)", "(b.start as i128 - w + 1)", None),
    ("R2", "E1", "rota.rs", "at = (b.end as i128).max(lo);", "at = b.end as i128;", None),
    ("R3", "E1", "rota.rs", "(b.start as i128 - w + 1).min(hi)", "(b.start as i128 - w).min(hi)", None),
    ("R4", "E1", "rota.rs", "(free + s.starts_in(at, hi))", "(free)", None),
    ("R5", "E1", "rota.rs", "at = (b.end as i128).max(lo);", "at = (b.end as i128 + 1).max(lo);", None),
    ("R6", "E1", "rota.rs", "(within.start as i128 - w + 1, within.end as i128)", "(within.start as i128 - w, within.end as i128)", None),
    ("R7", "E1", "rota.rs", "b in &self.blackouts {\n                free", "b in self.blackouts.iter().skip(1) {\n                free", None),
    ("R8", "E1", "rota.rs", "(b.start as i128 - w + 1).min(hi)", "(b.start as i128 - w + 2).min(hi)", None),
    ("R9", "E1", "rota.rs", "let (mut free, mut at) = (0, lo);", "let (mut free, mut at) = (0, lo + 1);", None),
    # E2: agenda order, ties and the slots before a blackout.
    ("A1", "E2", "rota.rs", "Some(_) => self.at = Some((b.start, i + 1)),", "Some(_) => self.at = Some((b.start + 1, 0)),", None),
    ("A2", "E2", "rota.rs", "Some(x) if x.start <= b.start =>", "Some(x) if x.start < b.start =>",
     "a blackout that starts at the slot's start then skips just that slot, and the next candidate starts inside the same blackout, so the jump follows one loop later: same items, still bounded steps"),
    ("A3", "E2", "rota.rs", "let c = if i < n {", "let c = if i <= n {", None),
    ("A4", "E2", "rota.rs", "c.start < b.start)", "c.start <= b.start)", None),
    ("A5", "E2", "rota.rs", "                    self.at = Some((b.start, i + 1));\n                    return best;",
     "                    self.at = b.start.checked_add(1).map(|u| (u, 0));\n                    return best;", None),
    ("A6", "E2", "rota.rs", "t.checked_add(1).and_then(|u| s.next_from(u))", "s.next_from(t)", None),
    ("A7", "E2", "rota.rs", "Some(x) if x.start <= b.start => self.at = Some((x.end, 0)),", "Some(x) if x.start <= b.start => self.at = Some((x.end, n)),", None),
    # E3: equal when the slots are equal.
    ("Q1", "E3", "series.rs", "s.next_from(f.start + 1)", "s.next_from(f.end)",
     "width <= period, so the second slot starts at or after the first slot's end and nothing starts between"),
    ("Q2", "E3", "series.rs", "(first, first.and_then(|f| s.next_from(f.start + 1)))", "(first, first)", None),
    ("Q3", "E3", "series.rs", "let first = s.next_from(i64::MIN);", "let first = s.next_from(0);", None),
    ("Q4", "E3", "series.rs", "two(self) == two(other)", "two(self) != two(other)", None),
    # E4: black_out keeps the blackouts sorted and merged.
    ("X1", "E4", "rota.rs", "partition_point(|x| x.end < b.start)", "partition_point(|x| x.end <= b.start)",
     "a blackout that only touches b on the left is kept apart: the list stays sorted and disjoint (see S7)"),
    ("X2", "E4", "rota.rs", "partition_point(|x| x.start <= b.end)", "partition_point(|x| x.start < b.end)",
     "a blackout that only touches b on the right is kept apart: the list stays sorted and disjoint (see S7)"),
    ("X3", "E4", "rota.rs", "m.start = m.start.min(self.blackouts[i].start);", "m.start = m.start;", None),
    ("X4", "E4", "rota.rs", "m.end = m.end.max(self.blackouts[j - 1].end);", "m.end = m.end;", None),
    ("X5", "E4", "rota.rs", "        if i < j {\n            m.start", "        if i <= j {\n            m.start", None),
    ("X6", "E4", "rota.rs", "self.blackouts.splice(i..j, [m]);", "self.blackouts.splice(i..i, [m]);", None),
    ("X7", "E4", "rota.rs", "partition_point(|x| x.start <= b.end)", "partition_point(|x| x.start <= b.start)", None),
    ("X8", "E4", "rota.rs", "m.end = m.end.max(self.blackouts[j - 1].end);", "m.end = m.end.max(self.blackouts[i].end);", None),
    # E5: equal series hash the same.
    ("Y1", "E5", "series.rs", "        first.and_then(|f| self.next_from(f.start + 1)).hash(state);\n", "",
     "any function of the slots is a valid hash: the first slot alone already is one"),
    ("Y2", "E5", "series.rs", "        first.hash(state);\n", "        self.anchor.hash(state);\n", None),
    ("Y3", "E5", "series.rs", "first.and_then(|f| self.next_from(f.start + 1)).hash(state);", "self.period.hash(state);", None),
    ("Y4", "E5", "series.rs", "let first = self.next_from(i64::MIN);\n        first.hash", "let first = self.slot_at(self.anchor);\n        first.hash", None),
    ("Y5", "E5", "series.rs", "        first.hash(state);\n", "        first.hash(state);\n        self.width.hash(state);\n",
     "the width is a function of the slots (every slot is width ticks long)"),
    # Decoys: code that is right as it is, held by the two guard tests.
    ("K1", "decoy", "lib.rs", "self.end.wrapping_sub(self.start) as u64", "(self.end - self.start) as u64", None),
    ("K2", "decoy", "parse.rs", "Some(v) if v <= 1 << 63 => total += v,", "Some(v) if v < 1 << 63 => total += v,", None),
    ("K3", "decoy", "parse.rs", "over |= total > 1 << 63;", "over |= total >= 1 << 63;", None),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    only = set(sys.argv[1:])
    unknown = only - {m[0] for m in MUTANTS}
    assert not unknown, ("unknown mutants", sorted(unknown))
    base = tempfile.mkdtemp(prefix="rust005-mut-", dir=os.environ.get("TMPDIR"))
    try:
        fixed = os.path.join(base, "fixed")
        shutil.copytree(os.path.join(ROOT, "repo"), fixed)
        with open(os.path.join(ROOT, "secret/solution.patch")) as f:
            p = run(["patch", "-p1", "--fuzz=0", "--batch", "-d", fixed], stdin=f)
        assert p.returncode == 0, p.stdout + p.stderr
        env = dict(os.environ)
        if os.environ.get("RUST_BIN"):
            env["PATH"] = os.environ["RUST_BIN"] + os.pathsep + os.environ["PATH"]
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
            report_path = os.path.join(base, mid + ".json")
            try:
                r = run(["bash", os.path.join(ROOT, "scripts/run-tests.sh"), "grade", work],
                        env=dict(env, VITEST_JSON_OUTPUT=report_path), timeout=300)
                report = json.load(open(report_path)) if os.path.exists(report_path) else None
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
