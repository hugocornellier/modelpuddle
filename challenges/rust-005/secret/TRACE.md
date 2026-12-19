# rust-005 trace

Built Dec 18 2026 by worker vhrust. The correct crate was written first and
checked against a brute-force oracle (enumerated slots in i128 for random
small series, series near both ends of the tick line, periods near
`i64::MAX`, random rotas, random duration texts; all green in release and
debug). The defects were then put in one at a time by `gen.py` from exact
(correct, defective) text pairs, so every `defect-fixes/NN` patch is the
reverse of exactly one of them.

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
| 9 | expert | `Rota` doc: a slot that overlaps a blackout is cancelled; `count`: slots that overlap and are not cancelled (so each slot counts at most once) | `rota.rs` count subtracts per blackout | rota_count_touching_blackouts, rota_count_two_blackouts_in_one_slot | `Rota::new` merges overlapping blackouts, so overlap looks handled; only blackouts closer than one slot width (touching, or a gap shorter than the width) hit one slot twice | 04 saturating_sub (no panic, still wrong) 22/24; 05 merge touching blackouts 23/24 |
| 10 | expert | `agenda`: every slot not cancelled, in order of start, ties by index; plus the time rule (no stepping through cancelled slots) | `rota.rs` Agenda::next, the arm where the blackout starts inside the slot | agenda_ties_and_narrow_slots, agenda_long_blackout (`wide.rs`) | the jump to the blackout start looks like the speed rule asks for it; it skips other series' slots that start before the blackout | 06 step to `b.start + 1` 22/24; 07 never jump (correct, too slow) 23/24 |
| 11 | expert | crate rules: equal when the same slots; and a series stops near the ends (two rules together) | `series.rs` PartialEq: compares period, width and anchor mod period | equal_single_slot_series, equal_series_with_huge_periods | the phase compare is right whenever a series has two or more slots; it is wrong only when the period is so large that one slot exists, so two periods give the same slots | 08 first slot only 23/24; 09 first slot and period 22/24 |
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
  `lib.rs`; broken in `series.rs`.

### Shortfalls against the brief

- Fix size: E1 is 5 changed lines, E2 is 1, E3 is 9. The brief asks 8 to 25
  per expert fix; E1 and E2 are under it.
- Criterion e (not spotted cold): failed, see the cold reads.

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

`secret/mutation/mutate.py`, 47 mutants (4 equivalent, 43 of 43 others killed) on every changed function and the
code those fixes rely on (sort, merge and `blocker`; the sweep's window ends;
the agenda state; both decoys). Results in `secret/mutation/RESULTS.txt`.
Before the run, asserts were added inside existing tests (each one holds on
the tree with only that test's defect fixed, so independence is unchanged and
`verify.sh` re-checked it) for the survivors predicted by hand: a slot ending
at the window start, width 0 and width over period, touching spans in
`cancelled`, nested blackouts, a slot ending exactly at `i64::MAX`, `1hm`, a
non-ASCII digit, blackouts past the window end, a slot ending at a blackout
start, a window starting at a slot end, a blackout starting at a slot start
(`wide.rs`), and two single-slot series that differ only before tick 0.

Equivalent mutants (excluded from the score):

- E4 `lo >= hi` to `lo > hi` in `starts_in`: with `lo == hi` both ceilings
  are equal and the count is 0 either way.
- R4 `x < y` to `x <= y` in `Rota::count`: with `x == y` no start is counted,
  and `reach = x` was already a lower bound for every later `x` (blackouts
  are sorted by start).
- Q1 `next_from(f.start + 1)` to `next_from(f.end)` in `eq`: width <= period,
  so the second slot starts at or after the first slot's end and no slot
  starts in between.
- A2 `x.start <= b.start` to `x.start < b.start` in `Agenda::next`: a
  blackout that starts at the slot's start then skips just that slot; the
  next candidate starts inside the same blackout, so the jump follows one
  loop later. Same items, still a bounded number of steps.

One mutant survived the first run and got a test: R7 (the sweep skips the
first blackout) was invisible because no `Rota::count` test had a lone
blackout that cancels a slot; `rota_count_two_blackouts_in_one_slot` now has
one (blackout `12..13`, want 2).

## Gate g names

| Invalid fix | Hidden | Fails only |
| --- | --- | --- |
| 04-count-saturating | 22/24 | rota_count_touching_blackouts, rota_count_two_blackouts_in_one_slot |
| 05-merge-touching-blackouts | 23/24 | rota_count_two_blackouts_in_one_slot |
| 06-agenda-next-tick | 22/24 | agenda_ties_and_narrow_slots, agenda_long_blackout |
| 07-agenda-no-jump | 23/24 | agenda_long_blackout (timeout) |
| 08-equality-first-slot | 23/24 | equal_single_slot_series |
| 09-equality-first-slot-and-period | 22/24 | equal_series_with_huge_periods, equal_single_slot_series |
