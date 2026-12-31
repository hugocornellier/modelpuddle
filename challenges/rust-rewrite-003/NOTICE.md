# Notice

This challenge contains a modified excerpt of SimulationCraft, and work made
from it. **Everything in this folder that comes from that excerpt is licensed
under the GNU General Public License, version 3** (see `LICENSE` in this
folder): the C++ source in `repo/cpp/`, the Rust starting files in `repo/src/`,
the Rust reference port, the alternative and wrong ports in `secret/`, the
tests in `tests/` and `secret/tests/` (their expected values are output of the
C++), the oracle in `secret/oracle/`, and any port made from them. The MIT
license of the rest of this repository does not apply to them.

## Source

- Project: SimulationCraft, <https://github.com/simulationcraft/simc>
- Commit: `b456fe1573fba7f6bed6eeaf079013d539c21462` (branch `midnight`)
- License there: GPL-3.0 (`LICENSE` here is a copy of `COPYING` at that commit)
- Taken on: 2026-12-31

| File taken | sha256 | Used in |
| --- | --- | --- |
| `engine/sim/expressions.cpp` | `adafa46393600621ea54c014dda5b48a36363eb28a008bdb911257881df6037d` | `repo/cpp/expressions.cpp`, `repo/cpp/tokens.cpp` |
| `engine/sim/expressions.hpp` | `6a6a1d1185b9e309fbf0d37767b7208385e9399d2bec32d2eae435be79a93306` | `repo/cpp/expressions.hpp` |

The body of `util::starts_with( std::string_view, char )` from
`engine/util/string_view.hpp` is also copied, into
`secret/oracle/original-stubs/util/string_view.hpp`. `COPYING` is the source of
`LICENSE`. No game data, spell, item or class tables were taken.

The original header comments (project name and contact) are kept at the top of
each C++ file. The original files carry no other copyright lines.

## Changes made to the C++ (2026-12-31)

Removed:

- debug printing (`EXPRESSION_DEBUG`, `print_tokens`, the "Unexpected token"
  message; the token loop still stops there), expression names and ids, and the
  "consider marking constant" messages with their counters' reporting
- the tree builder and `parse` overload for actions, and everything around
  them: target wrappers, `ref_expr_t`, `fn_expr_t`, `mem_fn_expr_t` and their
  `make_*` helpers
- the `optimize_expression` overload that takes a `sim_t` (it only decides in
  which iterations to optimize)
- the unit test block at the end of `expressions.cpp`
- the unused `TOK_SPELL_LIST` token type, and spacing arguments used for printing
- a null check in `optimize_expression` (no caller passes null here)

Rewritten with the same behaviour:

- the file is split in two: tokens and postfix order in `tokens.cpp`, the tree
  in `expressions.cpp`
- the functor templates and the tables of operators are now the switches in
  `unary` and `binary`
- `is_unary` and `is_binary` compare `precedence` instead of listing the types;
  `precedence` returns 0 for other types without an assert
- the lexer returns `expr_token_t` directly, and `match` compares the character
  itself instead of calling `util::starts_with`
- the three classes for analyzed `&`, `|` and `^` are one class,
  `analyze_logical_t`, and the reordering of terms is its `sort_terms`
- error messages are shorter and no longer nested in other messages
- the code is laid out more compactly

Added:

- `repo/cpp/README.md`, which names the source and the license
- `variable_t`, `variable_expr_t` and `player_t` in `expressions.hpp`, in place
  of the simulator's player and its expressions
