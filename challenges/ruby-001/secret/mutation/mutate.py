#!/usr/bin/env python3
"""Mutation check for ruby-001 (gate 3).

Applies secret/solution.patch to a fresh copy of repo/, then for each mutant
below makes one textual change to that fixed tree and runs the hidden suite
with scripts/run-tests.sh grade. A mutant is killed when any hidden test
fails or the run errors or times out.

    RUBY_BIN=/abs/ruby/bin TMPDIR=/abs/scratch python3 -I secret/mutation/mutate.py [ID ...]

With IDs it runs only those mutants; the summary then covers just them.
Mutants marked equivalent are run too but left out of the score; the reason
says why no correct observer can tell them apart from the fix.
"""
import json, os, shutil, subprocess, sys, tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
CB = "moorline/chunked_body.rb"
LR = "moorline/line_reader.rb"

# (id, group, file under src/, old text, new text, equivalent reason or None)
MUTANTS = [
    # The fix hunks: check the CR in the CR-only branch, check the ending bytes
    # of a carried chunk at the right offset, and the helper itself.
    ("F1", "fix", CB, "        check_ending(buf, pos + size, 1, 2)\n", "", None),
    ("F2", "fix", CB, "check_ending(buf, pos + size, 1, 2)", "check_ending(buf, pos + size, 1, 1)", None),
    ("F3", "fix", CB, "check_ending(buf, pos + size, 1, 2)", "check_ending(buf, pos + size - 1, 1, 2)", None),
    ("F4", "fix", CB, "      check_ending(buf, pos + data_here, take - data_here, [@owed, 2].min) if take > data_here\n", "", None),
    ("F5", "fix", CB, "take - data_here, [@owed, 2].min)", "take - data_here, 2)", None),
    ("F6", "fix", CB, "take - data_here, [@owed, 2].min)", "take - data_here, [@owed, 1].min)", None),
    ("F7", "fix", CB, "take - data_here, [@owed, 2].min)", "take - data_here - 1, [@owed, 2].min)", None),
    ("F8", "fix", CB, "check_ending(buf, pos + data_here, take", "check_ending(buf, pos, take", None),
    ("F9", "fix", CB, "[@owed, 2].min) if take > data_here", "[@owed, 2].min) if take > data_here + 1", None),
    ("F10", "fix", CB, "[@owed, 2].min) if take > data_here", "[@owed, 2].min) if take == @owed", None),
    ("F11", "fix", CB, "data_here = data_left.positive? ? [data_left, take].min : 0", "data_here = [data_left, take].min", None),
    ("F12", "fix", CB, "data_here = data_left.positive? ? [data_left, take].min : 0", "data_here = data_left.positive? ? [data_left, take].min : 1", None),
    ("F13", "fix", CB, "      @request.body << buf.byteslice(pos, data_here) if data_here.positive?\n", "", None),
    ("F14", "fix", CB, "expected = CRLF.byteslice(2 - ending_owed, count)", "expected = CRLF.byteslice(0, count)", None),
    ("F15", "fix", CB, "expected = CRLF.byteslice(2 - ending_owed, count)", "expected = CRLF.byteslice(2 - ending_owed, 2)", None),
    ("F16", "fix", CB, "return if buf.byteslice(at, count) == expected", "return if buf.byteslice(at, count).bytesize == count", None),
    ("F17", "fix", CB, "      raise BadRequest, \"chunk data is not followed by CRLF\"\n    end\n\n    def new_trailer_reader",
     "      raise PayloadTooLarge, \"chunk data is not followed by CRLF\"\n    end\n\n    def new_trailer_reader", None),
    ("F18", "fix", CB, "return if buf.byteslice(at, count) == expected", "return if buf.byteslice(at, count) == expected || count == 1", None),
    # The decoder paths the fix relies on.
    ("P1", "path", CB, "if available >= size + 2", "if available > size + 2", None),
    ("P2", "path", CB, "if available == size + 1", "if available == size", None),
    ("P3", "path", CB, "@owed = size + 2 - available", "@owed = size + 1 - available", None),
    ("P4", "path", CB, "@state = :size if @owed.zero?", "@state = :size if @owed <= 1", None),
    ("P5", "path", CB, "        @owed = 1\n", "        @owed = 2\n", None),
    ("P6", "path", CB, "unless buf.byteslice(pos + size, 2) == CRLF", "unless buf.byteslice(pos + size, 1) == \"\\r\"", None),
    ("P7", "path", CB, "if @received + size > @limits.body", "if @received + size >= @limits.body", None),
    ("P8", "path", CB, "      @received += size\n", "", None),
    ("P9", "path", CB, "take = [@owed, buf.bytesize - pos].min", "take = buf.bytesize - pos", None),
    ("P10", "path", CB, "@request.body << buf.byteslice(pos, available)", "@request.body << buf.byteslice(pos, available - 1)", None),
    ("P11", "path", CB, "        return pos + size + 2\n", "        return pos + size + 1\n", None),
    ("P12", "path", LR, "check_size(@pending.end_with?(\"\\r\") ? @pending.bytesize - 1 : @pending.bytesize)",
     "check_size(@pending.bytesize)", None),
    ("P13", "path", CB, "        return buf.bytesize\n      end\n\n      @request.body",
     "        return pos + size\n      end\n\n      @request.body",
     None),
]


def run(cmd, **kw):
    return subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, **kw)


def main():
    only = set(sys.argv[1:])
    unknown = only - {m[0] for m in MUTANTS}
    assert not unknown, ("unknown mutants", sorted(unknown))
    base = tempfile.mkdtemp(prefix="ruby001-mut-", dir=os.environ.get("TMPDIR"))
    try:
        fixed = os.path.join(base, "fixed")
        shutil.copytree(os.path.join(ROOT, "repo"), fixed)
        with open(os.path.join(ROOT, "secret/solution.patch")) as f:
            p = run(["patch", "-p1", "--fuzz=0", "--batch", "-d", fixed], stdin=f)
        assert p.returncode == 0, p.stdout + p.stderr
        env = dict(os.environ)
        if env.get("RUBY_BIN"):
            env["PATH"] = env["RUBY_BIN"] + os.pathsep + env["PATH"]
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
            report = os.path.join(base, mid + ".json")
            try:
                r = run(["bash", os.path.join(ROOT, "scripts/run-tests.sh"), "grade", work],
                        env=dict(env, VITEST_JSON_OUTPUT=report), timeout=120)
                if r.returncode > 1:
                    raise RuntimeError("wrapper exit %d: %s" % (r.returncode, r.stderr[-400:]))
                data = json.load(open(report))
                passed, total = data["numPassedTests"], data["numTotalTests"]
                killed = passed < total
                detail = "grade %d/%d" % (passed, total)
            except subprocess.TimeoutExpired:
                killed, detail = True, "timeout"
            kind = "equivalent" if equiv else group
            print("%-4s %-10s %-8s %s" % (mid, kind, "killed" if killed else "SURVIVED", detail), flush=True)
            if not equiv:
                k, n = tally.get(group, (0, 0))
                tally[group] = (k + killed, n + 1)
                if not killed:
                    survivors.append(mid)
            shutil.rmtree(work)
        for group, (k, n) in sorted(tally.items()):
            print("%s: %d/%d killed" % (group, k, n))
        k = sum(v[0] for v in tally.values())
        n = sum(v[1] for v in tally.values())
        print("all non-equivalent: %d/%d killed (%.1f%%)" % (k, n, 100.0 * k / n if n else 0))
        equivs = [m[0] for m in MUTANTS if m[5] and (not only or m[0] in only)]
        if equivs:
            print("equivalent (excluded): " + ", ".join(equivs))
        if survivors:
            print("survivors: " + ", ".join(survivors))
    finally:
        shutil.rmtree(base, ignore_errors=True)


if __name__ == "__main__":
    main()
