"""Maintainer only: mutation check of the reference fix against the hidden suite.

Run with the pinned runtime, from anywhere:
    PATH=<runtime bin>:$PATH PUB_CACHE=<runtime>/pub-cache python3 -I -B secret/mutation/mutate.py

Builds the reference tree (repo + secret/solution.patch), then makes one mutant
per rule and occurrence in the code the fix touches or relies on: line
splitting and unfolding, TEXT unescaping, TEXT list splitting, value decoding,
the description cleanup, TEXT escaping and line folding on export. Runs
scripts/run-tests.sh grade on each mutant, one at a time, and reports killed,
survived and the declared equivalent mutants. Fails unless at least 90% of the
non-equivalent mutants are killed and every declared equivalent really survives.
"""

from pathlib import Path
import json
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
SOURCE_LINES = "lib/src/ics/source_lines.dart"
CODEC = "lib/src/ics/text_codec.dart"
VALUES = "lib/src/ics/property_values.dart"
CLEANUP = "lib/src/model/text_cleanup.dart"
WRITER = "lib/src/ics/writer.dart"
# A grade run that takes longer than this is a hung mutant, and counts as killed.
TIMEOUT = 300

# (file, region start, region end, rules). Each rule replaces one occurrence
# of the old text inside the region.
TARGETS = [
    (SOURCE_LINES, "final _lineBreak", "/// Splits [source]", [
        (r"r'\r\n|\n|\r'", r"r'\r\n'"),
        (r"r'\r\n|\n|\r'", r"r'\n'"),
        (r"r'\r\n|\n|\r'", r"r'\n|\r'"),
    ]),
    (SOURCE_LINES, "List<SourceLine> unfoldLines(", "return lines;", [
        ("(text.startsWith(' ') || text.startsWith('\\t'))", "text.startsWith(' ')"),
        ("(text.startsWith(' ') || text.startsWith('\\t'))", "text.startsWith('\\t')"),
        ("text.startsWith(' ') || text.startsWith('\\t')", "text.startsWith(' ') && text.startsWith('\\t')"),
        ("text.substring(1)", "text.trimLeft()"),
        ("text.substring(1)", "text"),
        ("text.substring(1)", "text.substring(2)"),
        ("lines.last = lines.last.extend(text.substring(1));", "lines.add(SourceLine(i + 1, text));"),
        ("lines.last.extend(text.substring(1))", "lines.last.extend(' ${text.substring(1)}')"),
        ("    if (text.isEmpty) continue;\n", ""),
    ]),
    (CODEC, "String unescapeText(", "/// Splits a list", [
        ("  if (!raw.contains(r'\\')) return raw;\n", ""),
        ("case 'n' || 'N':", "case 'n':"),
        ("case 'n' || 'N':", "case 'N':"),
        ("out.write('\\n');", "out.write(r'\\n');"),
        ("case r'\\' || ';' || ',':", "case ';' || ',':"),
        ("case r'\\' || ';' || ',':", "case r'\\' || ',':"),
        ("case r'\\' || ';' || ',':", "case r'\\' || ';':"),
        ("out.write(next);", "out.write(char);"),
        ("    i++;\n", ""),
    ]),
    (CODEC, "List<String> splitTextList(", "/// Encodes", [
        ("    if (raw[i] == r'\\') {\n      i++;\n    } else if", "    if"),
        ("      i++;\n", ""),
        ("start = i + 1;", "start = i;"),
        ("raw.substring(start, i)", "raw.substring(start, i + 1)"),
        ("  items.add(raw.substring(start));\n", ""),
    ]),
    (VALUES, "PropertyValue decodeValue(", "case ValueKind.integer", [
        ("TextValue(unescapeText(raw))", "TextValue(raw)"),
        ("splitTextList(raw).map(unescapeText).toList()", "splitTextList(raw)"),
        ("splitTextList(raw).map(unescapeText).toList()", "unescapeText(raw).split(',')"),
        ("splitTextList(raw).map(unescapeText).toList()", "splitTextList(unescapeText(raw))"),
        ("splitTextList(raw).map(unescapeText).toList()", "raw.split(',').map(unescapeText).toList()"),
    ]),
    (CLEANUP, "String cleanMultiline(", "final lines", [
        ("text.replaceAll(_lineBreaks, '\\n')", "text.replaceAll(r'\\n', '\\n').replaceAll(_lineBreaks, '\\n')"),
        ("text.replaceAll(_lineBreaks, '\\n')", "text.replaceAll(r'\\\\', '\\\\').replaceAll(_lineBreaks, '\\n')"),
    ]),
    (CODEC, "String escapeText(", "/// Removes the `^`", [
        ("out.write(r'\\\\');", "out.write(r'\\');"),
        ("out.write(r'\;');", "out.write(';');"),
        ("out.write(r'\\,');", "out.write(',');"),
        ("out.write(r'\\n');", "out.write('\\n');"),
    ]),
    (WRITER, "String foldLine(", "bool _isHighSurrogate", [
        ("if (start > 0) out.write(' ');", "if (start > 0) out.write('\\t');"),
        ("if (start > 0) out.write(' ');", "if (start > 0) out.write('  ');"),
        ("    if (start > 0) out.write(' ');\n", ""),
        ("start = end;", "start = end - 1;"),
    ]),
]

# Mutant id -> why it cannot change any behaviour the ticket states.
EQUIVALENT = {
    r"source_lines.dart(_lineBreak):r'\n|\r'#1":
        "a CRLF then also gives an empty physical line, which is skipped, so the folds join as before;"
        " only the line numbers in warnings change",
    r"text_codec.dart(unescapeText):delete if (!raw.contains(r'\')) return raw;#1":
        "a fast path: without a backslash the scanner copies the text unchanged",
    "text_codec.dart(escapeText):out.write(';');#1":
        "the reader takes everything after the first unquoted colon as the value and keeps a bare semicolon"
        " in TEXT, so an unescaped semicolon still reads back the same",
    r"writer.dart(foldLine):if (start > 0) out.write('\t');#1":
        "the ticket says a tab marks a wrap exactly like a space, so a tab-folded export reads back the same",
}


def mutants(text, rules, tag, region):
    start = text.index(region[0])
    end = text.index(region[1], start)
    for old, new in rules:
        index, count = start, 0
        while True:
            index = text.find(old, index, end)
            if index < 0:
                break
            count += 1
            label = new.strip().splitlines()[0] if new.strip() else "delete " + old.strip().splitlines()[0]
            yield "%s:%s#%d" % (tag, label, count), text[:index] + new + text[index + len(old):]
            index += len(old)
        assert count, (tag, "rule matches nothing", old)


def grade(workspace, temp):
    out = Path(temp) / "report.json"
    if out.exists():
        out.unlink()
    env = dict(os.environ, VITEST_JSON_OUTPUT=str(out))
    try:
        subprocess.run([str(ROOT / "scripts/run-tests.sh"), "grade", str(workspace)], env=env,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=TIMEOUT)
    except subprocess.TimeoutExpired:
        return 0, -1
    report = json.loads(out.read_text(encoding="utf-8"))
    return report["numPassedTests"], report["numTotalTests"]


def main():
    with tempfile.TemporaryDirectory(prefix="dart-002-mutants-") as temp:
        ref = Path(temp) / "ref"
        shutil.copytree(ROOT / "repo", ref)
        with (ROOT / "secret/solution.patch").open("rb") as patch:
            subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"], cwd=ref, stdin=patch, check=True,
                           stdout=subprocess.DEVNULL)
        passed, total = grade(ref, temp)
        assert passed == total == 16, ("reference does not pass", passed, total)
        plan = []
        for path, first, last, rules in TARGETS:
            text = (ref / path).read_text(encoding="utf-8")
            tag = "%s(%s)" % (Path(path).name, first.split("(")[0].split()[-1])
            plan += [(mid, path, mutated) for mid, mutated in mutants(text, rules, tag, (first, last))]
        ids = [mid for mid, _, _ in plan]
        assert len(ids) == len(set(ids)), "duplicate mutant ids"
        assert set(EQUIVALENT) <= set(ids), sorted(set(EQUIVALENT) - set(ids))
        work = Path(temp) / "work"
        killed, survived, equivalent = [], [], []
        for mid, path, text in plan:
            if work.exists():
                shutil.rmtree(work)
            shutil.copytree(ref, work)
            (work / path).write_text(text, encoding="utf-8")
            passed, total = grade(work, temp)
            alive = passed == total
            if mid in EQUIVALENT:
                assert alive, (mid, "declared equivalent but killed: fix the declaration")
                equivalent.append(mid)
            elif alive:
                survived.append(mid)
            else:
                killed.append(mid)
            print("%-9s %s" % ("equiv" if mid in EQUIVALENT else ("SURVIVED" if alive else "killed"), mid),
                  flush=True)
        real = len(killed) + len(survived)
        rate = 100.0 * len(killed) / real
        print("mutants %d, equivalent %d, non-equivalent %d, killed %d, survived %d, kill rate %.1f%%"
              % (len(plan), len(equivalent), real, len(killed), len(survived), rate))
        for mid in equivalent:
            print("  equivalent: %s (%s)" % (mid, EQUIVALENT[mid]))
        return 0 if rate >= 90.0 else 1


if __name__ == "__main__":
    sys.exit(main())
