#!/usr/bin/env python3
"""Mutation check for rust-001 (gate 3).

Applies secret/solution.patch to a fresh copy of repo/, then for each mutant
below makes one textual change to that fixed tree and runs the hidden suite
with scripts/run-tests.sh grade. A mutant is killed when any hidden test
fails, the build breaks, or the run errors or times out.

    RUST_BIN=/abs/rust/bin TMPDIR=/abs/scratch python3 -I secret/mutation/mutate.py [ID ...]

With IDs it runs only those mutants (to split a long run); the summary then
covers just them. Mutants marked equivalent are run too but left out of the
score; the reason says why no correct observer can tell them apart from the
fix.
"""
import json, os, shutil, subprocess, sys, tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

MESSAGE_ONLY = "changes only the error's wording; the ticket asks for an error on the right line, not for its text"

# (id, group, file under src/, old text, new text, equivalent reason or None)
MUTANTS = [
    # The fix hunk: an implied section takes dotted names and becomes dotted.
    ("F1", "fix", "section.rs", "self.origin = Origin::Dotted;", "self.origin = Origin::Header;", None),
    ("F2", "fix", "section.rs", "                self.origin = Origin::Dotted;\n", "", None),
    ("F3", "fix", "section.rs", "(Via::Dots, Origin::Implied) => {", "(Via::Passing, Origin::Implied) => {", None),
    ("F4", "fix", "section.rs", "(Via::Dots, Origin::Implied) => {", "(Via::Dots, Origin::Implied | Origin::Header) => {", None),
    ("F5", "fix", "section.rs", "self.origin = Origin::Dotted;", "self.origin = Origin::Group;", None),
    ("F6", "fix", "section.rs", "(Via::Dots, Origin::Dotted) => Ok(()),", "(Via::Dots, Origin::Dotted) => Err(Clash::Mixed),", None),
    ("F7", "fix", "section.rs", "(Via::Dots, _) => Err(Clash::Mixed),", "(Via::Dots, _) => Err(Clash::Defined),", MESSAGE_ONLY),
    # The path the fix relies on: the other admit arms and how the builder
    # creates and reaches sections.
    ("P1", "path", "section.rs", "self.origin = Origin::Header;", "self.origin = Origin::Implied;", None),
    ("P2", "path", "section.rs", "(Via::Header, _) => Err(Clash::Defined),", "(Via::Header, _) => Ok(()),", None),
    ("P3", "path", "section.rs", "            (_, Origin::Group) => Err(Clash::Closed),\n", "", None),
    ("P4", "path", "section.rs", "(Via::Passing, _) => Ok(()),", "(Via::Passing, _) => Err(Clash::Defined),", None),
    ("P5", "path", "builder.rs", "let origin = if last { Origin::Header } else { Origin::Implied };", "let origin = Origin::Header;", None),
    ("P6", "path", "builder.rs", "let via = if last { Via::Header } else { Via::Passing };", "let via = Via::Passing;", None),
    ("P7", "path", "builder.rs", "Item::Section(Section::new(Origin::Dotted)), pos.line), false)", "Item::Section(Section::new(Origin::Implied)), pos.line), false)", None),
    ("P8", "path", "builder.rs", "section.admit(Via::Dots)", "section.admit(Via::Passing)", None),
    ("P9", "path", "builder.rs", "let mut group = Section::new(Origin::Group);", "let mut group = Section::new(Origin::Dotted);", None),
    ("P10", "path", "builder.rs", "if section.find(&leaf.name).is_some() {", "if false {", None),
    ("P11", "path", "builder.rs", "current = path.into_iter().map(|key| key.name).collect();", "current = path.into_iter().take(1).map(|key| key.name).collect();", None),
    ("P12", "path", "builder.rs", "            section.admit(via).map_err(|clash| clash_error(clash, path, at, pos))?;\n", "", None),
    ("P13", "path", "builder.rs", "let mut root = Section::new(Origin::Header);", "let mut root = Section::new(Origin::Implied);",
     "the root is never reached through admit (every path starts below it), so its origin is never read"),
    ("P14", "path", "builder.rs", "Clash::Mixed => ErrorKind::DuplicateKey(path[at].name.clone()),", "Clash::Mixed => ErrorKind::SectionDefined(shown(path, at)),", MESSAGE_ONLY),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    only = set(sys.argv[1:])
    unknown = only - {m[0] for m in MUTANTS}
    assert not unknown, ("unknown mutants", sorted(unknown))
    base = tempfile.mkdtemp(prefix="rust001-mut-", dir=os.environ.get("TMPDIR"))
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
