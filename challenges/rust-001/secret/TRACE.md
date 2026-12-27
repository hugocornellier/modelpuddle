# rust-001 hidden test trace

Every hidden test in `secret/tests/grade/`, each check in it, and the ticket
sentence (`description.md`) it enforces. Nothing is checked that the ticket
does not state. The grade suite is `sections.rs` (14 tests) plus `config.rs`,
a byte-identical copy of the public file (6 tests), so a fix is graded on the
public behaviour too. What the untouched code already gets right (scalars,
durations, sizes, lists, the host defaults) is used as given, never
re-specified.

Ticket sentences, numbered:

- T0 "This server.tav is refused by tavern-check and by the host at start-up" and "Nothing is set twice here. It should load with world.seed 90210, world.spawn.x 100, world.spawn.y 70, world.spawn.rules.pvp off and world.spawn.safezone.radius 12."
- T1 "Writing the dotted keys first and the [world.spawn.safezone] header after them already works; both orders should give the same config."
- T2 "each error must name the line that breaks the rule"
- T3 "Each section is defined once: by its own header, by dotted keys, or as an inline group "{ ... }". Dotted keys like spawn.rules.pvp define every section they go through (spawn and spawn.rules)."
- T4 "A section that only exists because a deeper header named it (like world.spawn above, before line 9) is not defined yet, so dotted keys may define it, as in the example, or its own header may."
- T5 "A section with its own header can't get keys from dotted keys elsewhere: [world.spawn] with "x = 1", then [world] with "spawn.y = 2", is an error."
- T6 "A section defined by dotted keys can't get its own header later: "world.spawn.x = 1" then [world.spawn] is an error, and so is a [world.spawn] header added after the example above."
- T7 "A header may still open a new section under a section defined by dotted keys, like [world.spawn.safezone] in the other order."
- T8 "An inline group is complete as written: "spawn = { x = 1 }" followed by "spawn.y = 2" is an error, at the top level and inside a section."
- T9 "A header can't add to a group either: [world] with "spawn = { x = 1 }", then [world.spawn.gates], is an error."
- T10 "Setting the same key twice is an error, with dotted keys or without."

Every rejection goes through `rejected_at(text, line)`: the file must be
refused and `ConfigError::line()` must be the line of the statement that
breaks the rule (T2). The error's wording is never checked. `ticket_plus(x)`
is the ticket's file (11 lines) followed by `x`, so its line 12 is the first
added line.

## sections.rs

| Test | Check | Sentence |
| --- | --- | --- |
| `ticket_example_values` | the ticket file parses; `server.name`, `world.seed`, `world.spawn.x`, `world.spawn.y`, `world.spawn.rules.pvp`, `world.spawn.safezone.radius` have the stated values; exactly those 6 values | T0 ("Nothing is set twice", "It should load with") |
| | `host::load` of the ticket file gives seed 90210, spawn (100, 70), pvp off, safe zone 12 | T0 ("and by the host at start-up") |
| `both_orders_give_the_same_config` | the dotted-first order, a `[world]`-first order and a reordered header-first file give the same `values()` as the ticket file | T1 |
| `deeper_implied_sections_take_dotted_keys` | `[world.spawn.rules.night]` then `[world]` with `spawn.rules.pvp`, `spawn.x`, `spawn.rules.keep_inventory` loads with all values: two implied levels defined by dotted keys | T4, T3 ("define every section they go through") |
| | `[a.b.c]`, `[a.b.d]`, `[a]` with `b.z`, `b.e.f` loads with all four values | T4, T3 |
| `implied_section_takes_its_own_header` | `[world.spawn.safezone]`, then `[world.spawn]`, then `[world]` loads | T4 ("or its own header may") |
| `header_section_refuses_dotted_keys` | the ticket's own example, refused on line 4 | T5, T2 |
| | after `[world.spawn.safezone]`, `[world]` with `spawn.safezone.radius = 3` refused on line 7 | T5, T2 |
| | `[world.spawn.safezone]`, `[world.spawn]` (implied, then given its header), then `[world]` with `spawn.y` refused on line 8 | T5, T4, T2 |
| `dotted_section_refuses_a_later_header` | `world.spawn.x = 1` then `[world.spawn]` refused on line 2 (the ticket's example) | T6, T2 |
| | `[world]` with `spawn.x`, then `[world.spawn]` refused on line 5 | T6, T2 |
| | `[world]` with `spawn.rules.pvp`, then `[world.spawn.rules]` refused on line 3 | T6, T3, T2 |
| `ticket_example_then_spawn_header_is_rejected` | the ticket file plus `[world.spawn]` refused on line 13 | T6 ("and so is a [world.spawn] header added after the example above"), T2 |
| | the ticket file plus `[world.spawn.rules]` refused on line 12 | T6, T3 ("define every section they go through"), T2 |
| `dotted_keys_define_every_section_on_their_way` | `[world.spawn.rules.night]`, `[world]` with `spawn.rules.pvp`, then `[world.spawn]` refused on line 6 | T3, T6, T2 |
| | the same, then `[world.spawn.rules]` refused on line 6 | T3, T6, T2 |
| | `[a.b.c.d]`, `[a]` with `b.c.x`, then `[a.b]` refused on line 4 | T3, T6, T2 |
| `header_opens_new_section_under_dotted_one` | the ticket file plus `[world.spawn.gates]` and `[world.spawn.rules.night]` loads with every value | T7 |
| `inline_group_refuses_dotted_keys_at_top_level` | `spawn = { x = 1 }` then `spawn.y = 2` refused on line 2 (the ticket's example); the same through `world.spawn`; a nested group refusing `spawn.rules.fog` | T8 ("at the top level"), T2 |
| `inline_group_refuses_dotted_keys_inside_a_section` | in `[world]`, `spawn = { x = 1 }` then `spawn.y = 2` refused on line 3; an empty group refused on line 4; after the ticket's `[world.spawn.safezone]`, a group `spawn.rules` refusing `spawn.rules.fog` on line 5 | T8 ("inside a section"), T2 |
| `inline_group_refuses_headers` | `[world]` with `spawn = { x = 1 }`, then `[world.spawn.gates]` refused on line 4 (the ticket's example); `[world.spawn]` after the group refused on line 3; a header into a nested group refused on line 2 | T9, T2 |
| `same_key_twice_after_dotted_keys` | the ticket file plus `spawn.x = 5`, `spawn.rules.pvp = on`, `seed = 1`, `spawn.safezone = 5` or `spawn = 5`, each refused on line 12 | T10, T2 |
| `valid_and_invalid_pairs` | `[a.b.c]`, `[a]`, `b.x = 1` loads; with `[a.b]` instead of `[a.b.c]` refused on line 3 | T4 / T5, T2 |
| | `[a]`, `b.x = 1`, `[a.b.c]` loads; with `[a.b]` refused on line 3 | T7 / T6, T2 |
| | `[a.b.c]`, `[a]`, `b.x = 1`, `[a.b.d]` loads; with `[a.b]` refused on line 4 | T7 / T6 (implied, then dotted), T2 |
| | `[a.b.c]`, `[a]`, `b.x = 1`, `b.y = 2` loads; with `b.x = 2` refused on line 4 | T4 / T10, T2 |
| | `[a.b.c]`, `[a]`, `b.d = { e = 1 }` loads; plus `b.d.f = 2` refused on line 4 | T4 / T8, T2 |

## config.rs (copy of the public file)

| Test | Check | Sentence |
| --- | --- | --- |
| `ticket_example_loads` | the ticket file loads with `world.seed`, `world.spawn.x`, `world.spawn.safezone.radius` | T0 |
| `dotted_keys_then_sub_section_header` | the dotted-first order loads | T1 ("already works"), T7 |
| `same_key_twice_is_rejected` | `name` twice in `[server]` refused on line 4 | T10, T2 |
| `header_twice_is_rejected` | `[world]` twice refused on line 4 | T3 ("defined once"), T2 |
| `values_of_every_kind` | text, duration, size, list and float values | existing behaviour, untouched |
| `host_settings_with_defaults` | host load with inline groups and defaults | T0 ("by the host"), existing behaviour |

The stub fails `ticket_example_loads` (public) and 11 of the 20 grade tests.
