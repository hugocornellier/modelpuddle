# Maintainer notes

Graded challenge of the `rust` kind, built as "very hard" (the server and tools
accept only easy, medium and hard, so `challenge.yaml` says `hard`). Only
`repo/src/` is editable. The crate `rota` is edition 2024, std only, with no
dependencies, no build script and a minimal `Cargo.lock`. `Cargo.toml` turns on
overflow checks in both profiles, so debug and release behave the same. The
harness, context window and request cap match rust-001.

## The task

`rota` plans watering slots on a line of `i64` ticks: `Span` (half-open
ranges), `Series` (anchor, period, width; slots stop near the ends of the tick
line), `Rota` (several series plus blackouts, with `cancelled`, `count` and the
`agenda` iterator) and `duration` (text such as `1h30m`). The description
reports two bugs (`Series::count` misses a slot that started before the window;
`duration` rejects a last part without unit) and says that the doc comments and
the crate rules in `lib.rs` are the specification and that the hidden tests
check all of it. Nine more defects break stated rules: three medium, three hard
and three expert. Two decoys look wrong and are right. `secret/TRACE.md` has
the defect table, why each one is missed, the cold reads and the mutation
verdicts.

Hidden tests: 24 (23 in `grade.rs`, 1 in `wide.rs`), two per defect, each
checking one defect, plus two guard tests that pass on the untouched repo.
Public tests: 2, one per reported bug.

## Independence and scores (gate b)

Each `secret/defect-fixes/NN-*.patch` applied alone turns exactly its own two
hidden tests green (on top of the two guard tests); `scripts/verify.sh` checks
the exact set of passing hidden tests for every patch.

| Patch alone | Level | Public | Hidden |
| --- | --- | --- | --- |
| 01-count-window | reported | 1/2 | 4/24, guards + its own 2 |
| 02-unit-optional | reported | 1/2 | 4/24, guards + its own 2 |
| 03-width-period | medium | 0/2 | 4/24, guards + its own 2 |
| 04-unit-once | medium | 0/2 | 4/24, guards + its own 2 |
| 05-sort-blackouts | medium | 0/2 | 4/24, guards + its own 2 |
| 06-busy-floor | hard | 0/2 | 4/24, guards + its own 2 |
| 07-series-ends | hard | 0/2 | 4/24, guards + its own 2 |
| 08-digits-only | hard | 0/2 | 4/24, guards + its own 2 |
| 09-blackout-overlap | expert | 0/2 | 4/24, guards + its own 2 |
| 10-agenda-jump | expert | 0/2 | 4/24, guards + its own 2 |
| 11-series-equality | expert | 0/2 | 4/24, guards + its own 2 |

Partial credit is 0.5 x (h - b) / (t - b) with b = 2 (the guards), t = 24.

| State | Hidden | (h - b) / (t - b) |
| --- | --- | --- |
| untouched repo | 2/24 | 0% |
| reported only (`invalid-fixes/01`) | 6/24 | 18.2% |
| reported plus medium (`invalid-fixes/02`) | 12/24 | 45.5% |
| everything but expert (`invalid-fixes/03`) | 18/24 | 72.7% |
| everything (`solution.patch`) | 24/24 | 100% |

The other invalid fixes are one plausible wrong fix each and pass both public
tests: 04 (saturating subtraction in `Rota::count`) 22/24, 05 (merge touching
blackouts) 23/24, 06 (agenda steps to the blackout start plus one) 22/24, 07
(agenda never jumps a blackout; too slow) 23/24, 08 (equality by first slot)
23/24, 09 (equality by first slot and period) 22/24, 10 ("fix" the `Span::len`
decoy) 23/24, 11 ("fix" the duration bound decoy) 23/24. Each of 04 to 09
passes every hidden test except those of its own expert defect (gate g).
Both alternative fixes (`alt-fixes/01-count-free-gaps`, `02-equality-key`)
pass 24/24.

## Sizes (gate f)

- `bash bench-v2/tools/size-check.sh repo`: ok, 10,610 bytes in 6 files
  (limits: total 54,000, per file 11,000).
- Readable part (every file under repo/ plus description.md): 12,461 bytes
  (rota.rs 3,373, series.rs 2,973, parse.rs 2,328, description.md 1,851,
  lib.rs 1,519, Cargo.toml 269, Cargo.lock 148); limit 15,000; no file over
  6,000.
- `solution.patch`: 40 changed lines (20 added, 20 removed).
- A failing public run (the untouched repo) prints 1,160 bytes (about 300 of them are the
  two build path lines) and writes a 731-byte JSON report.

## Running

`scripts/run-tests.sh` is byte-identical to rust-001's (same reporter, same
offline cargo setup, one test thread, 40 s deadline for the suite).

```sh
RUST_BIN=/absolute/path/to/rust-1.100.1/bin TMPDIR=/absolute/scratch challenges/rust-005/scripts/verify.sh
RUST_BIN=... TMPDIR=... python3 -I challenges/rust-005/secret/mutation/mutate.py [ID ...]
```

`verify.sh` uses a fresh repo per patch (`patch -p1 --fuzz=0 --batch`) and
checks counts, the exact set of passing hidden tests, summary fields and exit
codes for: the stub (public 0/2, hidden 2/24), the solution, both alternative
fixes, the eleven invalid fixes, the eleven single defect fixes, an injected
test file that must not change the counts, and the grader on the solution and
on the first invalid fix.

## Gates

- a. verify.sh: all checks passed.
- b. Independence: the tables above.
- c. Mutation: 47 mutants on every changed function and the code
  the fixes rely on; 4 shown equivalent, 43 of 43 others killed (details in `secret/mutation/RESULTS.txt`).
- d. verify.sh 10 of 10 in a row on the final form (109 to 156 s each).
- e. The hidden suite: 0.00 s of test time, 1.49 s for a warm
  `run-tests.sh grade` call (build included).
- f. Sizes above.
- g. Expert invalid fixes: 04 and 05 (E1), 06 and 07 (E2), 08 and 09 (E3)
  each fail only their own defect's tests (`verify.sh` checks the counts;
  names in `secret/TRACE.md`).
- h. Cold read: two fresh opus reads, both found every defect including the
  three expert ones (see `secret/TRACE.md`). The expert level is therefore
  weaker than the brief asks for.
