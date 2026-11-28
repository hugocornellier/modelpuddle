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
    # The two fix hunks.
    ("F1", "fix", "formula/refs.go", "out = append(out, a)\n\t\t\t\treturn true", "out = append(out, a)\n\t\t\t\treturn false", None),
    ("F2", "fix", "formula/refs.go", "cell.NewRange(n.From, n.To).Each", "cell.Range{From: n.From, To: n.To}.Each", None),
    ("F3", "fix", "formula/refs.go", "out = append(out, a)", "out = append(out, n.To)", None),
    ("F4", "fix", "formula/refs.go", "cell.NewRange(n.From, n.To)", "cell.NewRange(n.From, n.From)", None),
    ("F5", "fix", "formula/refs.go", "cell.NewRange(n.From, n.To)", "cell.NewRange(n.To, n.To)", None),
    ("F6", "fix", "formula/refs.go", "\t\t\tout = append(out, n.Addr)\n", "", None),
    ("F7", "fix", "sheet/sheet.go", "out = append(out, r.Key())", "out = append(out, r.String())", None),
    ("F8", "fix", "sheet/sheet.go", "out = append(out, r.Key())", "out = append(out, cell.Addr{Col: r.Col, Row: r.Row, AbsCol: r.AbsCol}.String())", None),
    ("F9", "fix", "sheet/sheet.go", "out = append(out, r.Key())", "out = append(out, cell.Addr{Col: r.Col, Row: r.Row, AbsRow: r.AbsRow}.String())", None),
    ("F10", "fix", "sheet/sheet.go", "out := make([]string, 0, len(refs))", "out := make([]string, len(refs))",
     "adds empty keys to the graph; no cell has the key \"\", so nothing reads or invalidates through them"),
    ("F11", "fix", "formula/refs.go", "\t\t\t\treturn true\n\t\t\t})", "\t\t\t\treturn len(out) < 4\n\t\t\t})", None),
    # The dependency path the fix relies on.
    ("P1", "path", "cell/range.go", "row <= r.To.Row; row++", "row < r.To.Row; row++", None),
    ("P2", "path", "cell/range.go", "col <= r.To.Col; col++", "col < r.To.Col; col++", None),
    ("P3", "path", "cell/range.go", "col := r.From.Col;", "col := r.From.Col + 1;", None),
    ("P4", "path", "cell/range.go", "if r.From.Col > r.To.Col {", "if false {", None),
    ("P5", "path", "cell/range.go", "if r.From.Row > r.To.Row {", "if false {", None),
    ("P6", "path", "cell/addr.go", "return ColName(a.Col) + strconv.Itoa(a.Row)", "return ColName(a.Col) + strconv.Itoa(a.Row%10)", None),
    ("P7", "path", "graph/graph.go", "\t\tdelete(g.readers[c], formula)\n", "", None),
    ("P8", "path", "graph/graph.go", "g.readers[c][formula] = true", "g.readers[c][c] = true", None),
    ("P9", "path", "graph/graph.go", "\t\t\t\tqueue = append(queue, f)\n", "", None),
    ("P10", "path", "graph/graph.go", "queue := []string{c}", "queue := []string{}", None),
    ("P11", "path", "graph/graph.go", "\t\t\t\tseen[f] = true\n", "", None),
    ("P12", "path", "graph/graph.go", "\tif len(cells) == 0 {\n\t\treturn\n\t}\n", "",
     "stores an empty read set; Graph.Formulas, the only reader of that, is not used by the sheet"),
    ("P13", "path", "graph/graph.go", "if !seen[f] {", "if !seen[f] && f != c {",
     "the changed cell itself is always replaced by a fresh, uncached entry, so not invalidating it changes nothing"),
    ("P14", "path", "sheet/sheet.go", "\t\t\te.cached = false\n", "", None),
    ("P15", "path", "sheet/sheet.go", "\ts.changed(key)\n\treturn nil", "\treturn nil", None),
    ("P16", "path", "sheet/sheet.go", "s.deps.SetReads(key, s.reads(e.formula))", "s.deps.SetReads(key, nil)", None),
    ("P17", "path", "sheet/sheet.go", "range s.deps.Affected(key)", "range s.deps.Readers(key)", None),
    ("P18", "path", "sheet/sheet.go", "\tif e.cached {", "\tif false && e.cached {", None),
    ("P19", "path", "sheet/sheet.go", "e.result, e.cached = v, true", "e.result, e.cached = v, false", None),
    ("P20", "path", "sheet/sheet.go", "\ts.evals++\n", "\ts.evals += 2\n", None),
    ("P21", "path", "sheet/sheet.go", "\tdelete(s.visiting, key)\n", "", None),
    ("P22", "path", "formula/ast.go", "\t\tWalk(n.R, fn)\n", "", None),
    ("P23", "path", "formula/ast.go", "\tcase *Unary:\n\t\tWalk(n.X, fn)\n", "\tcase *Unary:\n", None),
    ("P24", "path", "formula/ast.go", "\tcase *Percent:\n\t\tWalk(n.X, fn)\n", "\tcase *Percent:\n", None),
    ("P25", "path", "formula/ast.go", "\t\tfor _, a := range n.Args {\n\t\t\tWalk(a, fn)\n\t\t}\n", "\t\tif len(n.Args) > 0 {\n\t\t\tWalk(n.Args[0], fn)\n\t\t}\n", None),
    ("P26", "path", "sheet/sheet.go", "\tif s.visiting[key] {", "\tif false && s.visiting[key] {",
     None),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    base = tempfile.mkdtemp(prefix="go002-mut-")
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
