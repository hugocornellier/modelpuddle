# Dials for the three expert parts

Each patch applies to `repo/` (the defective tree) with `patch -p1`. The
easier dials only add a sentence to a doc comment, so the hidden tests, the
fixes and `verify.sh` stay valid as they are. The harder dials note what else
must change.

| Part | One step easier | One step harder |
| --- | --- | --- |
| E1 `Rota::count` per-blackout subtraction | `E1-easier.patch`: the `count` doc says a slot over two blackouts is one cancelled slot. | `E1-harder.patch`: `Rota::new` also merges touching blackouts, so only a gap shorter than the slot width triggers it. Then `rota_count_touching_blackouts` passes on the defective tree: replace it by another gap case (blackouts `10..11` and `12..14`, width 5, window `0..30`, want 2), update the reference merge the same way, drop `invalid-fixes/05` (it becomes the defect) and fix the counts in `verify.sh`. |
| E2 agenda jump to the blackout start | `E2-easier.patch`: the `agenda` doc says a slot of another series that starts before the blackout still comes. | No ready patch. Make the narrow series the one with the lower index and put its slots only at ticks after the wide slot's start, so the skipped slots never tie with the wide one; the tie test would then be split into a tie test and a skip test. |
| E3 phase equality | `E3-easier.patch`: the crate rules say a series with a very long period may have one slot only. | `E3-harder.patch`: the explicit `==` sentence is replaced by "every operation, `==` included, depends only on its slots", so the rule must be derived. Tests and fixes stay valid. |
