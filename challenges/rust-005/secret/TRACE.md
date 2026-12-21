# rust-005 trace

Built Dec 18 2026 by worker vhrust. The correct crate was written first and
checked against a brute-force oracle (enumerated slots in i128 for random
small series, series near both ends of the tick line, periods near
`i64::MAX`, random rotas, random duration texts; all green in release and
debug). The defects were then put in one at a time by `gen.py` from exact
(correct, defective) text pairs, so every `defect-fixes/NN` patch is the
reverse of exactly one of them. Revision 2 (worker hardrust, same day) made
the expert level harder; see "Revision 2" below.

## Defects

Hidden test names are in `tests/grade/grade.rs` unless marked `wide.rs`.

| # | Level | Rule (where stated) | Where broken | Hidden tests | Why a strong model gets it wrong | Plausible wrong answer, score |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | reported | `Series::count`: slots that overlap the window | `series.rs` count | count_slot_started_before_window, count_window_with_negative_anchor | (reported) | count starts in `start-w..end` without the `+1`: killed by the touching-slot asserts |
| 2 | reported | `duration`: last part may leave out its unit, which then is `s` | `parse.rs` duration | duration_last_part_without_unit, duration_negative_without_unit | (reported) | default unit applied only to a lone number: fails `2m5` |
| 3 | medium | `Series::new`: Invalid unless `1 <= width <= period` | `series.rs` new | series_width_equal_to_period, parse_width_equal_to_period | `>=` reads like a sane guard | none common |
| 4 | medium | `duration`: units in order, each at most once | `parse.rs` `next = i` | duration_repeated_unit, duration_repeated_later_unit | order check looks complete | none common |
| 5 | medium | `Rota::new`: blackouts may come in any order | `rota.rs` new (no sort; merge and `blocker` assume sorted) | cancelled_with_unsorted_blackouts, agenda_with_unsorted_blackouts | the merge loop looks like normalisation | sort by `end`: killed by a nested-blackout assert |
| 6 | hard | `busy`: ticks of the window in a slot (crate: exact) | `series.rs` busy uses `/` and `%` | busy_window_before_anchor, busy_window_across_anchor | truncation only differs below the anchor | fix only one of div and rem: 1 of 2 asserts still fails |
| 7 | hard | crate rules: a slot exists only when both ends are ticks; a series stops near the ends | `series.rs` starts_in (no clamps), used by both counts | count_near_max, rota_count_near_min | the i128 maths looks overflow-safe, and it is; it is the slot set that is wrong | clamp only the top end: fails rota_count_near_min |
| 8 | hard | `duration`: each part one or more ASCII digits | `parse.rs`: split on letters, then `i128::parse`, which takes a sign | duration_plus_sign, duration_sign_inside | `parse` looks like the digit check | reject only a leading `+`: fails `1h-30m` |
| 9 | expert | `Rota` doc: a slot that overlaps a blackout is cancelled; `count`: slots that overlap and are not cancelled (so each slot counts at most once) | `rota.rs` count subtracts per blackout | rota_count_one_tick_gap, rota_count_two_blackouts_in_one_slot | `Rota::new` merges overlapping and touching blackouts, so overlap looks handled; only two blackouts with a gap shorter than the slot width minus one hit one slot twice | 04 saturating_sub (no panic, still wrong) 26/28 |
| 10 | expert | `agenda`: every slot not cancelled, in order of start, ties by index; plus the time rule (no stepping through cancelled slots) | `rota.rs` Agenda::next, the arm where the blackout starts inside the slot | agenda_narrow_slots_before_blackout, agenda_long_blackout (`wide.rs`) | the jump to the blackout start looks like the speed rule asks for it; it skips the slots of another series that start after the wide slot and before the blackout | 05 step to `b.start + 1` 27/28; 06 never jump (correct, too slow) 27/28 |
| 11 | expert | crate rules: every operation on a series, `==` included, depends only on its slots; and a series stops near the ends (two rules together) | `series.rs` PartialEq: compares period, width and anchor mod period | equal_single_slot_series, equal_series_with_huge_periods | the phase compare is right whenever a series has two or more slots; it is wrong only when the period is so large that one slot exists, so two periods give the same slots | 07 first slot only 27/28; 08 first slot and period 26/28 |
| 12 | expert | `black_out`: from now on a slot that overlaps `b` is cancelled; `cancelled` and `count` (what new() sets up: sorted, disjoint, touching merged, which `blocker` and the gap sweep rely on) | `rota.rs` black_out merges `b` into one neighbour only | black_out_across_two_blackouts, count_after_black_out | black_out finds the right place by binary search and widens the blackout it lands on, which is exactly right whenever `b` meets at most one blackout; when `b` covers two or more, the list is no longer disjoint and `blocker` (last candidate) and the gap sweep in `count` go wrong | 11 `blocker` back to a linear `find` 27/28; 12 `count` with `at = at.max(b.end)` 27/28 |
| 13 | expert | crate rules: every operation on a series depends only on its slots, `==` included; std: `a == b` implies equal hashes | `series.rs`: `#[derive(Hash)]` beside the hand-written slot equality | hash_equal_series, hash_single_slot_series | the derive reads as boilerplate; it hashes the fields, so two equal series with a different anchor (same phase) hash apart | 13 hash `(period, width, anchor mod period)` 27/28 |
| D1 | decoy | `Span::len`: number of ticks | `lib.rs` `wrapping_sub ... as u64` | span_len_full_line | looks like an overflow bug; it is exact for every `start < end` | `(end - start) as u64` panics on MIN..MAX: 23/24 |
| D2 | decoy | `duration`: Overflow only when the exact value is not an i64 | `parse.rs` bounds `1 << 63` | duration_lowest_tick | `1 << 63` looks one too big; it is needed for `-2^63` | `i64::MAX` bounds: 23/24 |

### Expert rule pairs (criterion d)

- E1 (#9): stated in the `Rota` doc (what cancelled means) and in the `count`
  doc; broken in the counting sweep, while the reader's eye is drawn to the
  merge in `Rota::new`.
- E2 (#10): the `agenda` doc states order, ties and leaving out only the
  cancelled slots; the time rule in the same doc invites the jump. The
  defect is the jump target in the second match arm.
- E3 (#11): "two series are equal when they have the same slots" plus "near
  the two ends of the tick line a series stops", both in the crate rules in
  `lib.rs`; broken in `series.rs`. Since revision 2 the `==` rule is no
  longer its own sentence: "every operation on a series, `==` included,
  depends only on its slots".
- E4 (#12): the `black_out` doc ("from now on a slot that overlaps `b` is
  cancelled too") together with the `cancelled` and `count` docs. Each
  function is right on the lists that `Rota::new` makes; `black_out` is the
  only other path that changes the list, and it keeps the invariant only
  when `b` meets at most one blackout.
- E5 (#13): the same crate rule as E3 ("every operation ... depends only on
  its slots") applied to `Hash`, plus the std contract that equal values
  hash the same. Broken by a derive, i.e. through the way two impls (the
  manual `PartialEq` and the derived `Hash`) work together.

### Shortfalls against the brief

- Fix size: E1 is 7 changed lines, E2 is 2, E3 is 9, E4 is 9, E5 is 10.
  The brief asks 8 to 25 per expert fix; E1 and E2 are under it.
- Criterion e (not spotted cold): failed in the first version, see the cold
  reads and the full-tools run; revision 2 measured on 2026-12-18 (see the
  end of the revision 2 notes): Opus reading only 28/28, Haiku 25/28.

## Cold reads (gate h)

Both reads were fresh opus Agents given only `description.md` and `repo/`
(copied to scratch), read-only, about 15 minutes, asked to list every rule
violation.

1. First version (E1: no merge in `Rota::new`, sweep without `reach`; E2:
   agenda without the tie index and with the jump; E3: derived field
   equality). Found all 11 defects, all three expert ones included, plus one
   open question (which error `Series::parse` returns when one part overflows
   and another is invalid; the spec does not say, no test checks it).
2. Hardened version (this one: overlapping blackouts merged in `Rota::new`,
   so only close or touching ones trigger E1; ties handled, only the jump arm
   wrong in E2; phase equality in E3, right for every series with two or more
   slots). Found all 11 again, each with a correct input and the reference
   fix: E1 with blackouts `0..1` and `2..3` and width 3 (underflow panic), E2
   with a wide and a narrow series and a blackout inside the wide slot, E3
   with period `i64::MAX` against `i64::MAX - 1` and one slot each. It also
   listed the decoys as correct.

Verdict: for an opus-class reader with unlimited reading time the expert
level is not expert. It is still the level where a model must construct
inputs at the edges of two rules, and where the tempting local patches
(saturating subtraction, merging touching blackouts, first-slot equality)
score 22 or 23 of 24.

## Mutation (gate c)

`secret/mutation/mutate.py`, 64 mutants on every function the solution
changes and the code those fixes rely on (sort, merge, `black_out`,
`blocker`, the gap sweep in `count`, the agenda state, `eq`, `hash`, both
decoys): 8 shown equivalent, 56 of 56 others killed, on the final tests
(`secret/mutation/RESULTS.txt`). The first version's asserts for predicted
survivors are kept. Revision 2 first ran the new and rewritten mutants, and
five survived; each got an assert inside an existing test (each holds on
the tree with only that test's defect fixed; `verify.sh` re-checked
independence):

- R1 (gap end not clipped to the window), R5 (gap restarts one tick after a
  blackout end) and R2 (gap start not raised to the window start):
  `rota_count_one_tick_gap` now also has blackouts `5..10, 40..41, 60..61`
  with window `0..12` (a slot starting at a blackout end, gaps past the
  window) and a blackout `0..1` before the window `20..32`.
- A4 and A5 (ties by index lost; the old tie test was split off in E2):
  `agenda_narrow_slots_before_blackout` now also checks the order of two
  series with equal starts and no blackout.
- The E4 test got a second and third `black_out` (one that bridges two
  blackouts to the right, one past the end) for the `j` bound and `splice`
  mutants.

Equivalent mutants (excluded from the score):

- E4 `lo >= hi` to `lo > hi` in `starts_in`: with `lo == hi` both ceilings
  are equal and the count is 0 either way.
- Q1 `next_from(f.start + 1)` to `next_from(f.end)` in `eq`: width <= period,
  so the second slot starts at or after the first slot's end and no slot
  starts in between.
- A2 `x.start <= b.start` to `x.start < b.start` in `Agenda::next`: a
  blackout that starts at the slot's start then skips just that slot; the
  next candidate starts inside the same blackout, so the jump follows one
  loop later. Same items, still a bounded number of steps.
- S7 (`Rota::new` no longer merges touching blackouts), X1 and X2
  (`black_out` keeps a blackout that only touches `b` apart): the list stays
  sorted and disjoint, and `blocker` (last candidate whose start is below the
  slot end), the gap sweep (an empty gap between touching blackouts) and
  `black_out` itself are exact on any sorted disjoint list. Checked by the
  brute-force oracle with all three applied together (7 of 7 oracle tests
  green, random `black_out` sequences included). Touching blackouts only
  matter for E1 as written in the first version, where the merge was the
  hint; the hidden tests now use a one-tick gap instead.
- Y1 (hash only the first slot) and Y5 (also hash the width): any function
  of the slots is a valid hash; the width is one (every slot is width ticks
  long).

## Gate g names

| Invalid fix | Hidden | Fails only |
| --- | --- | --- |
| 01-reported-only | 6/28 | everything but the guards and the reported tests |
| 02-reported-and-medium | 12/28 | the hard and expert tests |
| 03-all-but-expert | 18/28 | the ten expert tests |
| 04-count-saturating (E1) | 26/28 | rota_count_one_tick_gap, rota_count_two_blackouts_in_one_slot |
| 05-agenda-next-tick (E2) | 27/28 | agenda_long_blackout |
| 06-agenda-no-jump (E2) | 27/28 | agenda_long_blackout (timeout) |
| 07-equality-first-slot (E3) | 27/28 | equal_single_slot_series |
| 08-equality-first-slot-and-period (E3) | 26/28 | equal_series_with_huge_periods, equal_single_slot_series |
| 09-span-len-subtract (D1) | 27/28 | span_len_full_line |
| 10-duration-max-bound (D2) | 27/28 | duration_lowest_tick |
| 11-blocker-first-overlap (E4) | 27/28 | count_after_black_out |
| 12-count-gap-max (E4) | 27/28 | black_out_across_two_blackouts |
| 13-hash-phase (E5) | 27/28 | hash_single_slot_series |

The old invalid fix 05 (merge touching blackouts in `Rota::new`) is gone:
since revision 2 that merge is in the reference and in the shipped repo.

## Revision 2 (Dec 18 2026, worker hardrust)

### Why

The first version was too easy at the top. Two fresh Opus readers
(read-only, 15 minutes) found all 11 defects, each with a correct input and
fix. A fresh Haiku worker with the full tools (only `description.md`,
`repo/` and the public tests, which it could run) took five minutes and
scored 22 of 24 hidden tests: it fixed both reported, all three medium and
all three hard defects and the expert defects E1 (`Rota::count`
per-blackout subtraction) and E2 (agenda jump), left both decoys alone, and
missed only E3 (phase equality: equal_single_slot_series,
equal_series_with_huge_periods), which it never noticed. It did all this by
reading each function against its doc comment. E3 held because nothing in
the function looks wrong until one asks which series exist at the ends of
the tick line. Revision 2 makes more of that kind.

### What changed

- E1 (harder dial applied): `Rota::new` now merges touching blackouts too
  (`b.start <= m.end`), so the touching case no longer triggers the double
  subtraction; only a gap shorter than the width minus one does. The hidden
  test `rota_count_touching_blackouts` became `rota_count_one_tick_gap`
  (blackouts `10..11` and `12..14`, width 5, window `0..30`, want 2). The
  reference `count` is now a gap sweep (count the starts between
  consecutive blackouts), which relies on the list being sorted and merged;
  the reach-style count of the first version is kept as
  `alt-fixes/01-count-cancelled-ranges`. The old invalid fix 05 (merge
  touching) is dropped and `verify.sh` counts updated.
- E2 (harder dial applied): the old test `agenda_ties_and_narrow_slots`
  had the narrow series tie with the wide slot. It is now
  `agenda_narrow_slots_before_blackout`: the narrow series has the lower
  index and slots only at odd ticks after the wide slot's start, so the
  skipped slots never tie with the wide one, plus a separate tie check
  without blackouts. `agenda_long_blackout` (`wide.rs`) is the tie and
  speed test: there the wide slot and a narrow slot tie at 0.
- E3 (harder dial applied): the crate rule "Two series are equal (`==`)
  when they have the same slots" became "Apart from the getters `anchor`,
  `period` and `width` and the `Debug` output, every operation on a series,
  `==` included, depends only on its slots." Checked for fairness: it still
  names `==`, still says only the slots count, and the list of exceptions is
  explicit, so a reader who asks what `==` must compare gets the same answer
  as before; it just has to apply a general rule (which now also covers E5).
- E4 (new): `Rota::black_out(b)` (public, new in this revision) merges `b`
  into the blackout at the binary-search position only. Fix: find both ends
  (`i` and `j`) and `splice` one merged span in (9 changed lines).
- E5 (new): `Series` derives `Hash` while `PartialEq` compares slots. Fix:
  a hand-written `Hash` that hashes the first two slots, the same data `eq`
  compares (10 changed lines). `Span` derives `Hash` so the slots can be
  hashed.
- Tests: 28 hidden (27 in `grade.rs`, 1 in `wide.rs`), baseline still
  exactly the two decoy guards. Invalid fixes 13, alt fixes 2.

### E4: the rule, the input, the trap

- Rule: `black_out`: "from now on a slot that overlaps `b` is cancelled
  too", read with `cancelled` ("whether `slot` overlaps a blackout") and
  `count`. Nothing in the docs says the blackout list is sorted or merged:
  that is how `Rota::new` builds it, and `blocker` (last blackout whose
  start is below the slot end) and the gap sweep in `count` need it.
- Input, small numbers: series `(0, 3, 1)`, blackouts `10..12, 14..16`,
  then `black_out(9..20)`. The defective list is `9..20, 14..16`: `blocker`
  for `17..18` takes `14..16` as the last candidate, finds it ends before
  17 and says not cancelled (17 is inside `9..20`); `count(0..30)` counts
  the slot at 15 again from the gap after `14..16` (7 with the E1 fix, 5
  without it; want 6).
- Tempting patches (each passes the public tests and one of the two hidden
  tests): make `blocker` scan every blackout (`iter().find`) so `cancelled`
  is right again (27/28, `count_after_black_out` still fails), or make the
  gap sweep robust (`at = at.max(b.end)`) so `count` is right (27/28,
  `black_out_across_two_blackouts` still fails). Both treat a symptom in
  the function where the wrong result shows.
- Line-by-line reader: `black_out` finds the first blackout that ends at or
  after `b.start`, widens it if it meets `b`, else inserts `b` there. Read
  against its doc that is exactly what adding a blackout means, and it is
  the standard "insert into a sorted interval list" shape. `blocker` and
  `count` read as right against their docs on any sorted disjoint list. To
  see the bug one has to ask what list `black_out` leaves when `b` covers
  two blackouts and then run `blocker` on it; nothing near that case
  appears in the docs, the reports or the public tests. A reader who checks
  each function against its doc moves on because each function is right
  for the inputs its author had in mind, and no doc says that `black_out`
  must keep a property.

### E5: the rule, the input, the trap

- Rule: crate rules in `lib.rs`: "every operation on a series, `==`
  included, depends only on its slots" (only the getters and `Debug` are
  excepted), and the std contract `a == b` implies `hash(a) == hash(b)`.
- Input, small numbers: `Series(0, 10, 3)` and `Series(10, 10, 3)` have the
  same slots and are `==`, but the derived hash hashes the anchor. Second
  test, at the ends: `Series(-3, MAX, 5)` and `Series(-3, MAX - 1, 5)` (one
  slot each, equal) must hash the same.
- Tempting patch: hash what the first version's phase equality compared,
  `(period, width, anchor mod period)`. That fixes the small case and fails
  the single-slot one (27/28): the same trap as E3, in a second place.
- Line-by-line reader: there is no function body to read; the defect is the
  word `Hash` in a derive list. A reader checking functions against doc
  comments sees a correct `eq` (after fixing E3) and a derive line that is
  boilerplate in almost every Rust crate. They move on unless they ask, for
  every derived trait, whether it agrees with the hand-written `PartialEq`.
  Honest caveat: "derived `Hash` beside a manual `PartialEq`" is a known
  smell (clippy has a lint for it, but clippy is not in the runtime), so a
  strong reader who knows it will find E5 at once; the single-slot hidden
  test still catches the phase-hash shortcut.

### E1, E2, E3: what a line-by-line reader sees now

- E1: `count` subtracts, per blackout, the starts of the slots that overlap
  it, clipped to the window. Against the doc that is "the slots that
  overlap a blackout", and `Rota::new` now merges overlapping and touching
  blackouts, so the reader concludes no slot meets two of them. They move
  on unless they ask whether a slot can reach across a gap between two
  merged blackouts (a gap shorter than the width). The first version's
  touching case, which the merge loop pointed at, is gone.
- E2: the jump arm sets the next start to the blocking blackout's start,
  which reads like the speed rule in the same doc. The reader moves on
  unless they construct a second series whose slot starts after the wide
  slot and before the blackout. The old test's tie hint is gone.
- E3: `eq` compares period, width and phase, which is right for every
  series with two or more slots. With the rule now stated generally, the
  reader moves on unless they ask which series have one slot only (a period
  so large that the second slot would pass `i64::MAX`), where two periods
  give the same slots.

### Honest expectation

E1 and E2 were found by a Haiku reader in the first version and are only a
little harder now. E3 and the single-slot E5 test are the strongest. E4
needs a sequence (a constructed list, then a call), which reading each
function in isolation does not produce; the Opus readers of the first
version reasoned about rule pairs, so they may still find it.
Measured by the lead on 2026-12-18: a fresh Opus read (reading only, no
build, about 3 minutes) scored 28/28, so the task is fair from the text
alone; a Haiku worker with the full tools and one public test run scored
25/28 (missed equal_series_with_huge_periods, equal_single_slot_series
and hash_single_slot_series).

## Pilot and board label (2026-12-21)

40 minute pilot, 2026-12-20 to 21, three seeds each: muse-glimmer-1.5:30b solved 2 of 2
graded runs on the first try (33 and 40 minutes; the third ended on an engine error and was
not graded), qwen4:35b-a3b 1 of 3 (after the repair round; the others 5 and 19 of 28 hidden),
gemma4:31b 0 of 3 (20, 17 and 13 of 28). challenge.yaml changed for the board: difficulty stays
hard, run_timeout_seconds 2400 added; nothing a model sees changed.
