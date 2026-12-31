# Maintainer notes

Local draft of a graded challenge of the `rust` kind, built as hard: part of the planned category "Rust Rewrite"
(slug `rust-rewrite`). The model gets the expression engine of SimulationCraft in C++, with its analyzing
optimizer, and ports it to Rust; the hidden tests compare the port with what the original C++ printed. Only
`repo/src/` is editable. The crate `expressions` is edition 2024, std only, with no dependencies, no build script
and a minimal `Cargo.lock`.

This folder is GPL-3.0, unlike the rest of the repository: see [NOTICE.md](NOTICE.md) and [LICENSE](LICENSE).

## The source

`engine/sim/expressions.cpp` (49,544 bytes) and `engine/sim/expressions.hpp` (6,268 bytes) at SimulationCraft
commit `b456fe1573fba7f6bed6eeaf079013d539c21462`. `repo/cpp/` holds an excerpt of about 21,000 bytes: the
tokenizer, the infix to postfix step, the tree with its evaluation, and the optimizer. It was chosen because it is
a complete engine with one text entry point, holds no game data, needs almost nothing from the simulator, and
keeps state that a careless port gets wrong. [NOTICE.md](NOTICE.md) lists every change: what was removed
(debug output, names and ids, the action overloads, the unit tests), what was rewritten with the same behaviour
(templates into switches, three logical classes into one) and what was added.

The excerpt still behaves as the original: `secret/oracle/` builds the same driver on the excerpt and on the
unedited files, and `fuzz.py` compares them (see "Expected values").

### What the stand-ins decide

`player_t`, `variable_t` and `variable_expr_t` replace the simulator's player and its many kinds of expression.
They decide only this:

- a name is looked up exactly, and an unknown one gives "No expression found."
- every evaluation of a variable is counted, so a test can see which sides were evaluated
- a variable can become constant, or stop being constant, at any time. In the simulator, action variables are
  marked constant between iterations, so folding on a later pass is a live path there too.

The original asserts when it evaluates `TOK_IN` or `TOK_NOTIN`. That is not tested; their tokens and place in the
postfix order are.

## The task

`repo/src/lib.rs` has the whole public API with `todo!()` bodies, so the hidden tests always compile and a partial
port gets partial credit. What needs care:

- Tokens: `~!` without `=` stays in the token that follows, a minus before a number folds into it only when it is
  a sign, `floor` and `ceil` are functions only before `(`, and any other character ends the text without an error.
- Postfix order: a prefix operator pops operators of its own level, so `!-a` comes out in an unusual order.
- Values: `std::max` and `std::min` keep the first argument for NaN and equal zeros, approximate equality is false
  for two zeros, NaN is true, and a literal over the range of a double is an error.
- Analyzed `&` and `|` read both sides and count. After an optimize pass their terms are reordered by those counts,
  also inside a chain on the right, and a chain on the left is rotated. A reduced node is not part of a chain.
- `optimize(false)` returns plain nodes, which are never optimized again, but the reduced ones still fold.

## Tests

Public: 6 (14 cases). Hidden: 97 (972 cases) in four files:

| File | Tests | Cases |
| --- | --- | --- |
| `tokens.rs`: tokens and postfix order | 28 | 194 |
| `evaluate.rs`: values, reads, errors | 32 | 161 |
| `optimize.rs`: folding, counting, reordering, several passes | 33 | 147 |
| `random.rs`: generated text and expressions, fixed seeds | 4 | 470 |

Wrong ports that pass all the public tests, in `secret/invalid-fixes/` (written by `secret/make-invalid.py`):

| Port | Hidden |
| --- | --- |
| untouched repo (public 0/6) | 0/97 |
| 01 what such code usually does: 03, 04, 05, 09, 11, 12 and 13 together | 59/97 |
| 02 no term sorting, no special `^` cases | 75/97 |
| 03 usual number rules: 06, 07 and 08 together | 88/97 |
| 04 prefix operators never pop | 92/97 |
| 05 `~!` handled as `~` | 94/97 |
| 06 `f64::max` and `f64::min` | 94/97 |
| 07 two zeros are approximately equal | 93/97 |
| 08 accepts a literal that is infinite | 95/97 |
| 09 cuts inside a non-ASCII character (panics) | 94/97 |
| 10 skips unknown characters | 90/97 |
| 11 analyzed `&` and `\|` stop early | 77/97 |
| 12 `^` with a constant false side becomes a reduced node | 92/97 |
| 13 swaps two terms, ignores chains | 88/97 |
| 14 does not rotate a chain on the left | 90/97 |
| 15 takes a reduced node for a chain | 96/97 |
| 16 reduced nodes never fold | 91/97 |
| 17 `optimize(false)` keeps analyzing | 75/97 |
| 18 looks up every name before building the tree | 96/97 |
| 19 plain unary operators fold too | 94/97 |
| 20 `floor` is a function without `(` | 92/97 |
| `solution.patch` and both `alt-fixes/` (trait objects, arena) | 97/97 |

Port 15 fails only `reduced_terms_on_a_later_pass`, port 18 only `first_error_wins`. When measuring a port by
hand, give each copy its own cargo target folder, as `scripts/run-tests.sh` does: with a shared one cargo once ran
the binary of the previous copy, and port 15 seemed to pass everything.

## Expected values

`secret/oracle/generate.py` writes all test files from `secret/oracle/cases.txt` and fixed seeds. No expected value
is written by hand: each is what the oracle printed. `<originals>` is a folder with the two unedited files, checked
against the sha256 values in NOTICE.md.

```sh
bash secret/oracle/build.sh /absolute/scratch/oracle <originals>
python3 secret/oracle/generate.py /absolute/scratch/oracle/original --check
python3 secret/oracle/fuzz.py /absolute/scratch/oracle/slice /absolute/scratch/oracle/original 60000 777
```

`secret/oracle/port-driver.rs` gives a Rust port the same line protocol, so `fuzz.py` can compare a port with the
original too. Results of 2026-12-31, all with 0 differences: excerpt against original 60,000 cases; reference port
100,000; each alternative port 60,000.

### Same values on every platform

- The tested code uses `+ - * /`, `fmod`, `floor`, `ceil`, `fabs` and comparisons on `double`, and reads decimal
  numbers. IEEE 754 fixes the result of each (`fmod` is exact, decimal reading is correctly rounded). No other math
  library function is behind an expected value.
- The oracle is built with `-ffp-contract=off` (no fused multiply-add) and without fast-math.
- The tests write numbers as the shortest decimal that reads back as the same double, and any NaN counts as NaN.
- `std::stod` may also throw for a literal so small that it is not a normal double (Apple's does). That depends on
  the C library, so the description excludes it and the tests have no such literal.
- Checked: arm64 and x86-64 builds (the second under Rosetta) of the excerpt and of the original all give exactly
  these test files. It was not run on a Linux machine.

## Sizes

`bash tools/size-check.sh challenges/rust-rewrite-003/repo`:

```text
   10489  cpp/expressions.cpp
    7556  cpp/tokens.cpp
    2964  cpp/expressions.hpp
    1869  src/lib.rs
    1437  src/player.rs
     388  cpp/README.md
     219  Cargo.toml
     155  Cargo.lock
   25077  total in 8 files
limits: total 54000, per file 11000
ok: within limits
```

That is over the aim of about 12,000 bytes for a hard challenge. The C++ is the specification, so all of it has to
be there: the parts depend on each other (a value test needs the tokens, the order and the tree), and cutting the
tokenizer or the optimizer would leave a much easier task. It fits the context window of 65,536 tokens several
times over.

## Checking

`scripts/run-tests.sh` is byte-identical to rust-005's.

```sh
RUST_BIN=/absolute/path/to/rust-1.100.1/bin TMPDIR=/absolute/scratch challenges/rust-rewrite-003/scripts/verify.sh
```

It checks exact counts and exit codes on a fresh copy of `repo/` for the untouched repo, the reference, both
alternative ports, the twenty wrong ports and an added test file that must not count, then runs the server's
grading script on the reference and on the first wrong port. Everything it writes is in one new folder under
`TMPDIR`, which it removes when it ends, also when it is stopped.

2026-12-31, on macOS arm64: 10 of 10 runs in a row passed (83 to 143 s each), and the folder loads with the CLI
(`challenge.Load`, `CreateRun`) and with the server (`readChallenge`, `buildChallengeBundle`). Not run on Linux.

## Open before publishing

- The bundle that players download holds only `challenge.yaml`, `description.md`, `scripts/run-tests.sh`,
  `repo/` and `tests/public/` (`server/bundles.go`), so `LICENSE` and `NOTICE.md` are not in it. The GPL text is
  35,147 bytes, over the 11,000 byte limit for a file in `repo/`. `repo/cpp/README.md` names the source, the
  commit and the license with a link; the GPL asks for a copy of the license to go with the program, so the
  bundle should carry both files.
- The category does not exist in the server on this branch.
- No model has run this challenge, so the label hard is a judgment.
- The original source is public, so a model may have seen it.
- Tables do not render on the site (`ticketMarkdown`), so the description uses a list.
