# Port an expression engine from C++ to Rust

SimulationCraft, a combat simulator, lets its users write conditions such as
`buff.up&(energy>=60|time_left<?3)` as text. Its expression engine splits the
text into tokens, puts them in postfix order, builds a tree, evaluates it many
times, and can rewrite the tree into a cheaper one from what it has seen.

The engine is in `cpp/`, in C++. Port it to Rust, in `src/`.

## What to write

`src/lib.rs` has the public API with `todo!()` bodies. Fill them in; you may
add private items and new files under `src/`.

- `parse_tokens(text)` is `expression::parse_tokens`.
- `convert_to_rpn(tokens)` is `expression::convert_to_rpn`; `None` where it
  returns false.
- `Expr::parse(player, text, optimize)` is `expr_t::parse`; `Ok(None)` for the
  null pointer, `Err` for what it throws.
- `Expr::eval` is `expr_t::eval`.
- `Expr::is_constant` is `expr_t::is_constant`.
- `Expr::optimize(analyze_further)` is `expr_t::optimize_expression` on that
  expression.

The variables that an expression reads come from `src/player.rs`. That file is
complete; leave it as it is. It counts every read of a variable, and a variable
can become constant (or stop being constant) at any time.

## The specification

The C++ is the specification, also where it looks odd: do not correct it. For
every input, the port must give the same tokens (type and label), the same
postfix order, the same error and exactly the same `f64` (any NaN counts as
NaN). Each `eval` must also read the same variables the same number of times as
the C++ does, before and after any calls of `optimize`.

The text can be any `&str`, and no function may panic on it.

Not tested: which variables `optimize` itself reads, the order of reads within
one `eval`, parsing (`Expr::parse`) or evaluating an expression with a `TOK_IN`
or `TOK_NOTIN` operator (their tokens and their place in the postfix order are
tested), nesting or chains of operators thousands of levels deep, and number
literals other than zero that are too small for a normal `f64` (`std::stod`
differs by platform).

The public tests are a small sample and cover only the basics; the hidden tests
check every part of the engine, with values printed by the C++. They run with
`cargo test` in the debug profile, one test at a time, with a time limit for
the whole suite. Only std is available; do not add dependencies, build scripts,
`unsafe` code or threads, and do not change the public API.
