#!/usr/bin/env python3
"""Maintainer only. Writes the public and hidden Rust tests from cases.txt.
Usage: generate.py <oracle-program> [--check]
Every expected value is what the oracle printed. With --check nothing is written and the
exit code is 1 if a file would change."""
import decimal, pathlib, random, re, subprocess, sys

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import fuzz

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parent.parent
HEAD = '''// Expected results come from the C++. This file is generated.

use expressions::{%s};

const NAMES: [&str; 8] = ["Ceil", "a", "b", "buff.x_2.up", "c", "d", "e", "floor"];
'''
TOKENS = '''
/// Tokens as `Type'label'`, separated by spaces.
fn show(tokens: &[Token]) -> String {
    let text: Vec<String> = tokens.iter().map(|t| format!("{:?}'{}'", t.kind, t.label)).collect();
    text.join(" ")
}

#[track_caller]
fn lex(text: &str, want: &str) {
    assert_eq!(show(&parse_tokens(text)), want, "tokens of {text:?}");
}

#[track_caller]
fn rpn(text: &str, want: &str) {
    let got = convert_to_rpn(parse_tokens(text)).map_or("None".to_string(), |t| show(&t));
    assert_eq!(got, want, "postfix order of {text:?}");
}
'''
CHECK = '''
/// Parses `text`, runs the steps of `script` and compares what they print:
///   x=3  set a variable    x!  make it constant    x?  make it variable again
///   e    eval              E   eval, then the variables read, one entry per read
///   k    is_constant       O   optimize(true)      o   optimize(false)
#[track_caller]
fn check(optimize: bool, text: &str, script: &str, want: &str) {
    let player = Player::new(&NAMES);
    let var = |name: &str| player.variable(name).unwrap();
    let mut out = Vec::new();
    match Expr::parse(&player, text, optimize) {
        Err(error) => out.push(format!("{error:?}")),
        Ok(None) => out.push("None".to_string()),
        Ok(Some(mut expr)) => {
            for step in script.split_whitespace() {
                match step {
                    "O" | "o" => expr.optimize(step == "O"),
                    "k" => out.push(if expr.is_constant() { "const" } else { "varies" }.to_string()),
                    "e" | "E" => {
                        NAMES.iter().for_each(|n| _ = var(n).take_reads());
                        let mut result = expr.eval().to_string();
                        if step == "E" {
                            let reads = NAMES.iter().flat_map(|n| vec![*n; var(n).take_reads() as usize]);
                            result += &format!("[{}]", reads.collect::<Vec<_>>().join(","));
                        }
                        out.push(result);
                    }
                    _ => match step.split_once('=') {
                        Some((name, value)) => var(name).set(value.parse().unwrap()),
                        None => var(&step[..step.len() - 1]).set_constant(step.ends_with('!')),
                    },
                }
            }
        }
    }
    assert_eq!(out.join(" "), want, "{text:?} (optimize: {optimize}) with {script:?}");
}

#[track_caller]
fn plain(text: &str, script: &str, want: &str) {
    check(false, text, script, want);
}

#[track_caller]
fn analyzed(text: &str, script: &str, want: &str) {
    check(true, text, script, want);
}
'''


def number(m):
    """A double the way Rust prints it: shortest digits that read back, no exponent."""
    text = format(decimal.Decimal(repr(float(m[0]))), "f")
    return text[:-2] if text.endswith(".0") else text


def parse_cases():
    files, tests, rows = {}, None, None
    for line in (HERE / "cases.txt").read_text().split("\n"):
        line = line.replace("{BIG}", "1" + "0" * 309).replace("{MAX}", "1" + "0" * 308)
        if not line or line.startswith("# ") or line.startswith("#  "):
            continue
        if line.startswith("== "):
            tests = files[line[3:]] = {}
        elif line.startswith("-- "):
            assert line[3:] not in tests, line
            rows = tests[line[3:]] = []
        elif line.startswith("random "):
            _, kind, count, seed = line.split()
            r = random.Random(int(seed))
            while len(rows) < int(count):
                row = fuzz.pick(r, kind)
                if row not in rows:
                    rows.append(row)
        else:
            mode, rest = line[0], line[2:]
            text, _, script = rest.partition(" :: ")
            assert mode in "TRPA" and line[1] == " ", line
            rows.append((mode, text, script))
    return files


def main():
    files = parse_cases()
    rows = [row for tests in files.values() for test in tests.values() for row in test]
    data = "".join(f"{'P' if m in 'TR' else m}\t{t}\t{s}\n" for m, t, s in rows).encode()
    out = subprocess.run([sys.argv[1]], input=data, stdout=subprocess.PIPE, check=True).stdout.decode().split("\n")
    out = [line for line in out if not line.startswith("Unexpected token")]
    assert len(out) == len(rows) + 1, (len(out), len(rows))
    results = iter(out)
    changed = False
    for name, tests in files.items():
        body, kinds = "", set()
        for test, cases in tests.items():
            body += f"\n#[test]\nfn {test}() {{\n"
            for mode, text, script in cases:
                tokens, rpn, status, values = next(results).split("\t")
                quoted = '"' + text.replace("\\", "\\\\") + '"'
                kinds.add("T" if mode in "TR" else "P")
                if mode == "T":
                    body += f'    lex({quoted}, "{tokens}");\n'
                elif mode == "R":
                    body += f'    rpn({quoted}, "{"None" if rpn == "none" else rpn}");\n'
                else:
                    assert status != "in", text
                    values = re.sub(r"(?<![\w.])-?\d[\d.]*(?:e[+-]?\d+)?(?![\w.])", number, values)
                    want = values if status == "ok" else "None" if status == "empty" else status
                    call = "analyzed" if mode == "A" else "plain"
                    body += f'    {call}({quoted}, "{script}", "{want}");\n'
            body += "}\n"
        uses = (["Expr", "player::Player"] if "P" in kinds else []) + (["Token", "parse_tokens"] + ["convert_to_rpn"] * ("    rpn(" in body) if "T" in kinds else [])
        head = HEAD % ", ".join(sorted(uses, key=lambda u: (u != "Expr", u != "Token", u)))
        if "P" not in kinds:
            head = head[: head.index("\nconst NAMES")]
        text = head + (TOKENS if "T" in kinds else "") + (CHECK if "P" in kinds else "") + body
        for helper in ("lex", "rpn", "plain", "analyzed"):  # leave out the helpers this file does not use
            if f"\n    {helper}(" not in body:
                text = re.sub(r"\n#\[track_caller\]\nfn " + helper + r"\(.*?\n}\n", "", text, flags=re.S)
        path = ROOT / name
        if not path.exists() or path.read_text() != text:
            changed = True
            if "--check" not in sys.argv:
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(text)
        print(f"{name}: {len(tests)} tests, {sum(map(len, tests.values()))} cases")
    if "--check" in sys.argv:
        print("changed" if changed else "unchanged")
        sys.exit(changed)


main()
