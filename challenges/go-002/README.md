# Maintainer notes

Draft hard challenge using the `go` kind. Only `repo/src/` is editable.
The locked `repo/go.mod` declares `module example.com/sheetd`, `go 1.27`,
and no requirements. Harness 0.1.3-dev, context window 65536 and request
cap 60 match go-001 (see "Request cap" below). Standard library only; no
downloads at test time.

## The project

`sheetd` is an in-memory spreadsheet served over HTTP: 2376 lines of Go in
16 files under `repo/src/`, in seven packages.

| Package | Role |
| --- | --- |
| `cell` | A1 addresses with `$` markers, `Key` (canonical, no `$`) versus `String` (as written), rectangles (`Range`, `NewRange`, `Each`, `Contains`) |
| `value` | typed results (number, text, bool, error codes), number formatting and parsing, comparison |
| `formula` | lexer, precedence parser, AST with `Format`, `Walk` and `Shift` (copy-paste of references), evaluator, 26 functions, and `Refs` (the cells a formula names) |
| `graph` | which cells each formula reads, and `Affected`: the formulas a change reaches, transitively, cycle-safe |
| `sheet` | cell store, per-formula result cache, invalidation through the graph, `#CYCLE!` detection, `Stats().Evaluations` |
| `csvio` | CSV import and export |
| `sheetd` (root, `src/`) | the locked-API `Workbook` (mutex-guarded), HTTP handler; `cmd/sheetd` is the server binary |

The suites use only the root package's `New`, `Set`, `Value`, `Cells` and
`Stats`. `run-tests.sh` runs `go test ./src`, so the subpackages are built
as dependencies of the root package and the suite files go into `src/`.

## The bug

Results are cached and a change is meant to invalidate exactly the formulas
that depend on the changed cell. The dependency edges are wrong in two
independent places, away from where the symptom shows:

1. `formula/refs.go` `Refs` returns only the two corners of a range, so a
   change to any interior cell of `A1:A3` or `A1:C3` invalidates nothing.
2. `sheet/sheet.go` `reads` names cells with `Addr.String()`, which keeps
   `$` markers, while the graph is queried with `Addr.Key()`. A formula that
   names `$B$1`, `$B1` or `B$1` is never invalidated by a change to B1.

The evaluator, the cache, the transitive walk and cycle detection are all
correct, which is why every formula is right when first typed and editing a
range corner works. A solver must find both causes: fixing either alone
leaves hidden tests failing, and the obvious escape (dropping the cache on
every change) is ruled out by the ticket's exact recompute counts.

The reference fix (`secret/solution.patch`, 2 hunks of real change) expands
each range with `cell.NewRange(...).Each` in `Refs` and uses `r.Key()` in
`reads`.

## Alternatives and wrong fixes

Correct alternatives (pass everything):

- `alt-fixes/01-track-reads-while-evaluating.patch`: dynamic dependency
  tracking. The resolver records every cell key read while a formula is
  evaluated and the graph edges are set from that after evaluation; `Refs`
  is no longer used for invalidation.
- `alt-fixes/02-match-ranges-by-position.patch`: single references go to
  the graph by `Key`; ranges are kept as rectangles per formula and the
  sheet's own transitive walk matches changed cells with `Range.Contains`.

Plausible wrong fixes (pass public, fail hidden):

| Patch | Idea | Grade |
| --- | --- | --- |
| `01-drop-every-cached-result` | invalidate every formula on any change | 8/9, fails the recompute counts |
| `02-ranges-without-dollar-keys` | expand ranges only, keep `String()` | 6/9, fails `$` references |
| `03-column-ranges-only` | `Key()` plus expanding single-column ranges | 7/9, fails 2-D and row ranges |
| `04-range-edges-only` | `Key()` plus the four edges of each range | 8/9, fails the interior of A1:C3 |

The first sorted invalid fix is the admin self-test's separating fix. The
injection case adds `src/zz_test.go` with a passing dummy and a `TestMain`
that exits 0, without fixing the stub.

Known wrong fix the suites do not catch, by design: stripping `$` markers in
the lexer makes invalidation right but breaks `Copy` and `Fill` of absolute
references. The ticket says nothing about copying, so no hidden test checks
it (gate 1).

## Checks

```sh
GO_BIN=/absolute/path/to/go-1.27.3/bin challenges/go-002/scripts/verify.sh
GO_BIN=/absolute/path/to/go-1.27.3/bin python3 -I challenges/go-002/secret/mutation/mutate.py
```

`verify.sh` (adapted from go-001; `run-tests.sh` is byte-identical to
go-001's) applies each patch to a fresh repo with
`patch -p1 --fuzz=0 --batch` and checks exact counts:

```text
ok    stub: public 1/2, grade 3/9
ok    solution: public 2/2, grade 9/9
ok    alt-01-track-reads-while-evaluating.patch: public 2/2, grade 9/9
ok    alt-02-match-ranges-by-position.patch: public 2/2, grade 9/9
ok    invalid-01-drop-every-cached-result.patch: public 2/2, grade 8/9
ok    invalid-02-ranges-without-dollar-keys.patch: public 2/2, grade 6/9
ok    invalid-03-column-ranges-only.patch: public 2/2, grade 7/9
ok    invalid-04-range-edges-only.patch: public 2/2, grade 8/9
ok    injected-TestMain: public 1/2, grade 3/9
go-002: all checks passed
```

`secret/TRACE.md` maps every hidden check to the ticket sentence it
enforces.

`secret/mutation/mutate.py` applies 37 hand-written mutants to the fixed
tree: 11 in the two fix hunks and 26 on the path they rely on (`NewRange`,
`Range.Each`, `Addr.Key`, `graph.SetReads` and `Affected`, `Sheet.Set`,
`changed`, `value` and its cache, cycle detection, `formula.Walk`). Three
are equivalent and excluded, with reasons in the script. The hidden suite
kills 34 of 34 non-equivalent mutants (fix 10/10, path 24/24); the run is in
`secret/mutation/RESULTS.txt`. The first runs found three survivors
(reversed-row ranges, rows of 10 and up, references after a function's
first argument); the suite gained a check for each.

Repeat runs on the reference fix (2026-11-27, darwin/arm64): both suites
through `run-tests.sh` 20 times in a row, 20/20 green; the hidden suite with
`go test -race -count=20` outside the runner (the runner pins
`CGO_ENABLED=0`), green.

Determinism: the suites are single-goroutine and use no clock, randomness,
network or map order (counts come from `Stats().Evaluations`, values from
single cells). Concurrency is not part of the bug.

## Request cap

60, the default. The fix is small once found; the work is reading roughly
2.4k lines across seven packages and running the code to see that `$` and
range interiors are the two broken paths. 60 requests leaves room for that
without rewarding blind patching.

## Originality

Written from scratch for this challenge. The spreadsheet behaviour (A1
addresses, `$` anchoring, `#CYCLE!`-style error codes, common function
names) follows general spreadsheet conventions, but no code, tests or text
were copied or adapted from any existing project.

## Publishing

Same steps as go-001: build the challenge image on the linux/amd64 base
`modelpuddle-go-base:1`, apply every patch with GNU patch, run the
solution and invalid grading under the real container limits as UID/GID
10001:10001, run the service sandbox self-test

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/go-002
```

then set tags, deploy and publish, and confirm catalog filtering and the
bundle digest.
