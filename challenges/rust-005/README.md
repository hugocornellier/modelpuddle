# Maintainer notes

Graded challenge of the `rust` kind, built as "very hard" (the server and tools
accepted only easy, medium and hard then, so `challenge.yaml` says `hard`).
Labeled hard for the board on 2026-12-21 from the 40 minute pilot (see
"Board label" below). Only
`repo/src/` is editable. The crate `rota` is edition 2024, std only, with no
dependencies, no build script and a minimal `Cargo.lock`. `Cargo.toml` turns on
overflow checks in both profiles, so debug and release behave the same. The
harness, context window and request cap match rust-001.

## The task

`rota` plans watering slots on a line of `i64` ticks: `Span` (half-open
ranges), `Series` (anchor, period, width; slots stop near the ends of the tick
line), `Rota` (several series plus blackouts, with `cancelled`, `count` and the
`agenda` iterator, and `black_out` to add a blackout later) and `duration` (text such as `1h30m`). The description
reports two bugs (`Series::count` misses a slot that started before the window;
`duration` rejects a last part without unit) and says that the doc comments and
the crate rules in `lib.rs` are the specification and that the hidden tests
check all of it. Eleven more defects break stated rules: three medium, three hard
and five expert (revision 2 made the expert level harder and added E4 and
E5; see `secret/TRACE.md`, "Revision 2"). Two decoys look wrong and are right. `secret/TRACE.md` has
the defect table, why each one is missed, the cold reads and the mutation
verdicts.

Hidden tests: 28 (27 in `grade.rs`, 1 in `wide.rs`), two per defect, each
checking one defect, plus two guard tests that pass on the untouched repo.
Public tests: 2, one per reported bug.

## Independence and scores (gate b)

Each `secret/defect-fixes/NN-*.patch` applied alone turns exactly its own two
hidden tests green (on top of the two guard tests); `scripts/verify.sh` checks
the exact set of passing hidden tests for every patch.

| Patch alone | Level | Public | Hidden |
| --- | --- | --- | --- |
| 01-count-window | reported | 1/2 | 4/28, guards + its own 2 |
| 02-unit-optional | reported | 1/2 | 4/28, guards + its own 2 |
| 03-width-period | medium | 0/2 | 4/28, guards + its own 2 |
| 04-unit-once | medium | 0/2 | 4/28, guards + its own 2 |
| 05-sort-blackouts | medium | 0/2 | 4/28, guards + its own 2 |
| 06-busy-floor | hard | 0/2 | 4/28, guards + its own 2 |
| 07-series-ends | hard | 0/2 | 4/28, guards + its own 2 |
| 08-digits-only | hard | 0/2 | 4/28, guards + its own 2 |
| 09-blackout-overlap | expert | 0/2 | 4/28, guards + its own 2 |
| 10-agenda-jump | expert | 0/2 | 4/28, guards + its own 2 |
| 11-series-equality | expert | 0/2 | 4/28, guards + its own 2 |
| 12-black-out-merge | expert | 0/2 | 4/28, guards + its own 2 |
| 13-series-hash | expert | 0/2 | 4/28, guards + its own 2 |

Partial credit is 0.5 x (h - b) / (t - b) with b = 2 (the guards), t = 28.

| State | Hidden | (h - b) / (t - b) |
| --- | --- | --- |
| untouched repo | 2/28 | 0% |
| reported only (`invalid-fixes/01`) | 6/28 | 15.4% |
| reported plus medium (`invalid-fixes/02`) | 12/28 | 38.5% |
| everything but expert (`invalid-fixes/03`) | 18/28 | 61.5% |
| everything (`solution.patch`) | 28/28 | 100% |

The other invalid fixes are one plausible wrong fix each and pass both public
tests: 04 (saturating subtraction in `Rota::count`) 26/28, 05 (agenda steps
to the blackout start plus one) 27/28, 06 (agenda never jumps a blackout;
too slow) 27/28, 07 (equality by first slot) 27/28, 08 (equality by first
slot and period) 26/28, 09 ("fix" the `Span::len` decoy) 27/28, 10 ("fix"
the duration bound decoy) 27/28, 11 (`blocker` scans every blackout instead
of fixing `black_out`) 27/28, 12 (`count` gap sweep made robust instead)
27/28, 13 (hash by period, width and phase) 27/28. Each of 04 to 08 and 11
to 13 passes every hidden test except those of its own expert defect (gate
g). Both alternative fixes (`alt-fixes/01-count-cancelled-ranges`,
`02-equality-key`) pass 28/28.

## Sizes (gate f)

- `bash bench-v2/tools/size-check.sh repo`: ok, 11,056 bytes in 6 files
  (limits: total 54,000, per file 11,000).
- Readable part (every file under repo/ plus description.md): 12,907 bytes
  (rota.rs 3,711, series.rs 2,979, parse.rs 2,328, description.md 1,851,
  lib.rs 1,621, Cargo.toml 269, Cargo.lock 148); limit 15,000; no file over
  6,000.
- `solution.patch`: 61 changed lines (36 added, 25 removed).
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
codes for: the stub (public 0/2, hidden 2/28), the solution, both alternative
fixes, the thirteen invalid fixes, the thirteen single defect fixes, an injected
test file that must not change the counts, and the grader on the solution and
on the first invalid fix.

## Gates

- a. verify.sh: all checks passed.
- b. Independence: the tables above.
- c. Mutation: 64 mutants on every changed function and the code
  the fixes rely on; 8 shown equivalent, 56 of 56 others killed (details in `secret/mutation/RESULTS.txt`).
- d. verify.sh 10 of 10 in a row on the final form (122 to 133 s each).
- e. The hidden suite: 0.00 s of test time, 1.49 s for a warm
  `run-tests.sh grade` call (build included).
- f. Sizes above.
- g. Expert invalid fixes: 04 (E1), 05 and 06 (E2), 07 and 08 (E3), 11 and
  12 (E4), 13 (E5) each fail only their own defect's tests (`verify.sh`
  checks the counts; names in `secret/TRACE.md`).
- h. Cold read: on the first version, two fresh Opus reads found every
  defect, and a Haiku worker with the full tools scored 22/24 in five
  minutes (missed only E3). On revision 2 (2026-12-18) a fresh Opus read,
  reading only, scored 28/28 and a Haiku worker with the full tools 25/28
  (see `secret/TRACE.md`).

## Board label

- difficulty is hard (the server's label "hard"), from the 40 minute pilot of
  2026-12-20 to 21 (3 seeds each at a 2,400 s limit): muse-glimmer-1.5:30b
  solved 2 of 2 graded runs on the first try (33 and 40 minutes; its third run
  ended on an engine error and was not graded), qwen4:35b-a3b 1 of 3 (after the
  repair round; the others 5 and 19 of 28 hidden), gemma4:31b 0 of 3 (20, 17
  and 13 of 28). Built as very hard; one model solves it, so the owner put it
  on the site as hard on 2026-12-21.
- run_timeout_seconds: 2400 (40 minutes, the 20/30/40 minute rule for hard
  challenges). Nothing a model sees changed.
