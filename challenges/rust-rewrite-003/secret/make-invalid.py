"""Writes secret/invalid-fixes/*.patch: the reference port with plausible mistakes.

Usage: python3 secret/make-invalid.py <empty-scratch-dir>
Each entry lists (file, old text, new text); the old text must occur exactly once.
"""
import pathlib, shutil, subprocess, sys

SECRET = pathlib.Path(__file__).resolve().parent
TREE, TOKENS = "src/tree.rs", "src/tokens.rs"

MAX = (TREE, "    if l < r { r } else { l }\n", "    l.max(r)\n")
MIN = (TREE, "    if r < l { r } else { l }\n", "    l.min(r)\n")
FP_ZERO = (TREE, "(l - r).abs() < FP_EPSILON", "(l - r).abs() <= FP_EPSILON")
TILDE = (TOKENS, "let len = if at(1) == b'!' { 2 } else { 1 };", "let len = 1;")
PREFIX = (TOKENS, "while let Some(s) = stack.pop_if(|s| s.kind != LPar && precedence",
          "while let Some(s) = stack.pop_if(|s| !is_unary(t.kind) && s.kind != LPar && precedence")
INFINITY = (TREE, "                if value.is_infinite() {\n                    return Err(ParseError::OutOfRange);\n                }\n", "")
NON_ASCII = (TOKENS, """        if kind == Unknown {
            break;
        }
        // Every other token is ASCII, so this is a character boundary.
        let (label, tail) = rest.split_at(len);
        rest = tail;
""", """        let (label, tail) = rest.split_at(len);
        rest = tail;
        if kind == Unknown {
            break;
        }
""")
SKIP_UNKNOWN = (TOKENS, "        if kind == Unknown {\n            break;\n        }\n",
                "        if kind == Unknown {\n            rest = &rest[rest.chars().next().map_or(0, char::len_utf8)..];\n            continue;\n        }\n")
SHORT_AND = (TREE, "Binary { op: And, left, right, analyze: None } =>", "Binary { op: And, left, right, .. } =>")
SHORT_OR = (TREE, "Binary { op: Or, left, right, analyze: None } =>", "Binary { op: Or, left, right, .. } =>")
XOR = [(TREE, f"                    (Xor, {side}) if value == 0.0 => *take({other}),\n", "")
       for side, other in (("(Some(value), _)", "right"), ("(_, Some(value))", "left"))]
XOR_NOT = [(TREE, f"                    (Xor, {side}) => select_unary(further, Not, take({other})),\n", "")
           for side, other in (("(Some(_), _)", "right"), ("(_, Some(_))", "left"))]
NO_SORT = [(TREE, "                            And => sort_terms(op, left, right, counts.left_false < counts.right_false),\n", ""),
           (TREE, "                            Or => sort_terms(op, left, right, counts.left_true < counts.right_true),\n", "")]
NO_CHAIN = [(TREE, "            Some(inner) => std::mem::swap(left, inner),\n            None =>", "            _ =>"),
            (TREE, "    } else if left.left_of(op).is_some() {\n        std::mem::swap(left, right);\n        if let Some(inner) = right.left_of(op) {\n            std::mem::swap(left, inner);\n        }\n    }\n", "    }\n")]
NO_ROTATE = NO_CHAIN[1]
REDUCED_CHAIN = (TREE, "            Binary { op, left, .. } if *op == wanted => Some(left),",
                 "            Binary { op, left, .. } | RightReduced { op, left, .. } if *op == wanted => Some(left),")
REDUCED_FROZEN = [(TREE, "                right.optimize(further);\n                right.constant().map(|value| Const(binary(*op, *left, value)))", "                let _ = (op, left, right);\n                None"),
                  (TREE, "                left.optimize(further);\n                left.constant().map(|value| Const(binary(*op, value, *right)))", "                let _ = (op, left, right);\n                None")]
KEEP_ANALYZING = [(TREE, "select_unary(further, *op, take(input))", "select_unary(true, *op, take(input))"),
                  (TREE, "select_binary(further, op, take(left), take(right))", "select_binary(true, op, take(left), take(right))")]
PLAIN_FOLDS = [(TREE, "Unary { op, input, analyze: true } =>", "Unary { op, input, .. } =>"),
               (TREE, "select_unary(optimize, op, stack", "select_unary(true, op, stack")]
FLOOR_ANYWHERE = (TOKENS, "            if kind == LPar && prev == Str {", "            if prev == Str {")
NAMES_FIRST = (TREE, "    let mut stack: Vec<Box<Node<'p>>> = Vec::new();\n", """    let mut stack: Vec<Box<Node<'p>>> = Vec::new();
    if tokens.iter().any(|t| t.kind == Str && player.variable(&t.label).is_none()) {
        return Err(ParseError::NoExpression);
    }
""")

VARIANTS = {
    # The port that reads the C++ quickly and writes what such code usually does.
    "01-usual-semantics": [MAX, MIN, FP_ZERO, TILDE, PREFIX, INFINITY, NON_ASCII, SHORT_AND, SHORT_OR, *XOR, *NO_CHAIN],
    "02-no-term-sorting": [*NO_SORT, *XOR, *XOR_NOT],
    "03-usual-numbers": [MAX, MIN, FP_ZERO, INFINITY],
    "04-prefix-operators": [PREFIX],
    "05-tilde-bang": [TILDE],
    "06-float-max-min": [MAX, MIN],
    "07-equal-at-zero": [FP_ZERO],
    "08-accepts-infinity": [INFINITY],
    "09-splits-characters": [NON_ASCII],
    "10-skips-unknown": [SKIP_UNKNOWN],
    "11-analyzed-short-circuit": [SHORT_AND, SHORT_OR],
    "12-xor-as-truth": XOR,
    "13-swap-only": NO_CHAIN,
    "14-no-rotation": [NO_ROTATE],
    "15-reduced-in-chain": [REDUCED_CHAIN],
    "16-reduced-frozen": REDUCED_FROZEN,
    "17-keeps-analyzing": KEEP_ANALYZING,
    "18-names-first": [NAMES_FIRST],
    "19-plain-folds": PLAIN_FOLDS,
    "20-floor-anywhere": [FLOOR_ANYWHERE],
}


def main():
    work = pathlib.Path(sys.argv[1]).resolve()
    work.mkdir(parents=True, exist_ok=True)
    out = SECRET / "invalid-fixes"
    out.mkdir(exist_ok=True)
    for old in out.glob("*.patch"):
        old.unlink()
    for name, edits in VARIANTS.items():
        for side in ("a", "b"):
            shutil.rmtree(work / side, ignore_errors=True)
            shutil.copytree(SECRET.parent / "repo", work / side)
        with open(SECRET / "solution.patch", "rb") as patch:
            subprocess.run(["patch", "-s", "-p1", "--fuzz=0", "--batch"], cwd=work / "b", stdin=patch, check=True)
        for file, old, new in edits:
            text = (work / "b" / file).read_text()
            if text.count(old) != 1:
                sys.exit(f"{name}: {text.count(old)} matches for {old!r}")
            (work / "b" / file).write_text(text.replace(old, new))
        diff = subprocess.run(["diff", "-ruN", "a", "b"], cwd=work, capture_output=True, text=True, env={"LC_ALL": "C", "PATH": "/usr/bin:/bin"})
        lines = [line.split("\t")[0] if line.startswith(("--- a/", "+++ b/")) else line for line in diff.stdout.splitlines()]
        (out / f"{name}.patch").write_text("\n".join(lines) + "\n")
        for side in ("a", "b"):
            shutil.rmtree(work / side)
    print(f"{len(VARIANTS)} patches")


main()
