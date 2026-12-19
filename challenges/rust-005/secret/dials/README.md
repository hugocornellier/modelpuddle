# Dials for the five expert parts

Each patch applies to `repo/` (the defective tree) with `patch -p1
--fuzz=0`. Every dial is one step easier and only adds a sentence to a doc
comment, so the hidden tests, the fixes and `verify.sh` stay valid as they
are.

The harder dials of the first version (E1-harder: `Rota::new` merges
touching blackouts; E3-harder: the `==` rule is derived from "every
operation depends only on its slots") and the E2 split are now applied in
the challenge itself (see `secret/TRACE.md`, "Revision 2").

| Part | One step easier |
| --- | --- |
| E1 `Rota::count` per-blackout subtraction | `E1-easier.patch`: the `count` doc says a slot that overlaps two blackouts is still one cancelled slot. |
| E2 agenda jump to the blackout start | `E2-easier.patch`: the `agenda` doc says a slot of another series that starts before the blackout still comes. |
| E3 phase equality | `E3-easier.patch`: the crate rules say a series with a very long period may have one slot only. |
| E4 `black_out` merges one neighbour only | `E4-easier.patch`: the `Rota` doc says the blackouts are kept sorted with no two overlapping or touching, and that `blocker` and `count` rely on it. |
| E5 derived `Hash` beside the slot equality | `E5-easier.patch`: the crate rules say `Hash` too depends only on the slots, so equal series hash the same. |

No harder dial is ready. Ideas: for E5, drop the `Hash` from `Span` so the
crate has no other hashed type to compare with; for E4, make `black_out`
return the merged span, so its result looks checked.
