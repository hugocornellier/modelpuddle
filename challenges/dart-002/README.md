# Maintainer notes

Draft hard challenge, kind `flutter`, harness `0.1.3-dev`, the second Dart
one after dart-001. Only `repo/lib/` is editable; the locked manifests stay
outside it. The allowed paths, harness version (play-mode harness; bench runs
use the bench harness), context window (65536) and request cap (60 per turn)
follow dart-001's conventions. The cap stays at the default 60: the model has
to read about ten of the 15 library files, run the public tests and edit two
files, which fits well inside 60 requests per turn.

The app is `tallysheet`, a small pure-Dart spreadsheet engine (2,156 lines in
`lib/`, 15 files): cell addresses and ranges, a formula lexer, parser and
evaluator with 21 functions, number formats, a dependency graph, undo/redo,
CSV save/open and fill/copy. Same runtime and same `pubspec.lock` as dart-001
(Flutter 3.47.9, Dart 3.13.7, only `flutter_test` from the SDK); only the
package name in `pubspec.yaml` differs.

The ticket describes symptoms only. There are two root causes, both away from
where the symptom shows:

1. `lib/src/references.dart`: `referencedCells` scans tokens and records only
   the two corner cells of a range, so `=SUM(B2:B13)` depends on B2 and B13
   only. Its doc comment explains why it uses tokens, which makes the code
   look deliberate.
2. `lib/src/graph.dart`: `recalcOrder` is breadth-first in the order readers
   were added, documented as "the cells that read changed directly come
   before the cells that read those". A cell that reads the changed cell both
   directly and through another formula is evaluated before that formula,
   from its old value. Whether it shows depends on the order the formulas
   were typed ("not on every sheet"). `Sheet.load` uses the correct
   `orderAll`, which is why reopening a CSV shows the right numbers.

A complete fix needs both, must cover undo and redo (they go through
`Sheet._restore`, not `setCell`), and must keep cycles (including a range
that contains its own formula) showing `#CYCLE!`. `secret/TRACE.md` maps
every hidden test to its ticket sentence.

`scripts/run-tests.sh` is byte-identical to dart-001's wrapper, so the fixed
public bundle allowlist is unchanged. Prepare the runtime with
`puddle challenge setup dart-002` (it writes the ready marker for this
pubspec), then, with every temporary path on a scratch disk:

```sh
TMPDIR=<scratch>/tmp FLUTTER_BIN=<runtime>/bin PUB_CACHE=<runtime>/pub-cache \
  challenges/dart-002/scripts/verify.sh
TMPDIR=<scratch>/tmp PATH=<runtime>/bin:$PATH PUB_CACHE=<runtime>/pub-cache \
  python3 -I -B challenges/dart-002/secret/mutation/mutate.py
```

The verifier applies each patch to a fresh repo copy with
`patch -p1 --fuzz=0 --batch` and checks exact counts: the stub scores public
3/4 and grade 3/16; the solution and the three alternatives score 4/4 and
16/16:

| Fix | How |
|---|---|
| solution | token range expansion; `recalcOrder` as a reverse post-order depth-first walk over readers |
| alt ast-walk-kahn | ranges read from the parsed tree (tokens as fallback for bad formulas); Kahn's algorithm over the affected cells, leftovers last |
| alt full-recalc | ranges expanded in a token state machine; every change re-evaluates the whole sheet with `orderAll` |
| alt lazy-stale | ranges expanded via `CellRange.parse`; readers marked stale, then each brought up to date after its stale inputs |

Each invalid fix passes public 4/4 and fails a named set of hidden tests:

| Invalid fix | Grade | What it gets wrong |
|---|---|---|
| 01-ranges-only | 10/16 | ranges expanded, order left breadth-first |
| 02-column-ranges | 12/16 | correct order, but a range expands down its first column only |
| 03-sorted-breadth-first | 13/16 | ranges expanded; breadth-first with readers sorted row by row (fixes the ticket's own B17 case) |
| 04-setcell-only | 14/16 | ranges expanded; `setCell` re-evaluates the whole sheet, undo/redo left on the old order |
| 05-preorder-depth-first | 10/16 | ranges expanded; depth-first but cells listed as reached, not after their readers |

The admin self-test picks the first sorted invalid fix, 01-ranges-only.

`secret/mutation/mutate.py` mutates the reference fix and the code it relies
on (`referencedCells`, `CellRange.cells`, `recalcOrder`, `isInCycle`, and the
sheet's recalculate, undo and redo paths): 45 mutants, 6 declared equivalent
with reasons, each checked to really survive. It fails below a 90% kill
rate. At authoring (2026-11-27) it killed 39 of 39 non-equivalent mutants.
A first run killed 38 of 40; the `||` mutant that over-approximates ranges
was then killed by adding a formula between the cells it uses, and the
`i + 3` mutant, which only differs for a bare range like `=B2:B13` (always
`#VALUE!`), was declared equivalent.

Determinism: the tests use no clock, randomness, IO ordering or hash order
(the graph keeps insertion order). On 2026-11-27 the reference fix ran 20
times in a row through `run-tests.sh` (public 4/4 and grade 16/16 every
time), and once more under each of TZ=America/Los_Angeles, Asia/Kolkata and
Pacific/Chatham (a copy of the wrapper with its `TZ=UTC` replaced): all
green.

Originality: every line of `lib/`, the tests and the fixes was written for
this challenge, from scratch, without consulting or fetching any outside
code. The library is an ordinary spreadsheet design (A1 addresses, a
precedence-climbing parser, a dependency graph); it copies no real project's
code, names or structure, and adds no pub dependency.

`server/flutter_test.go` and the other Go tests hardcode dart-001; dart-002
is not added there.

Docker is unavailable on the implementation Mac. Before publication the owner
must build the challenge image on linux/amd64 (base `modelpuddle-flutter-base:1`),
check every patch with GNU patch, run both suites with dead download URLs
under UID/GID 10001:10001 and the real resource limits, run the droplet
self-test, and run the model pilots.
