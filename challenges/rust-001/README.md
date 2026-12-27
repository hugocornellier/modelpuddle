# Maintainer notes

Draft medium challenge (relabelled from hard on 2026-12-13: every model solved it 5/5) using the `rust` kind (Rust 1.100.1, `cargo test`,
offline, no crates). Only `repo/src/` is editable. The locked
`repo/Cargo.toml` declares package `tavern-conf` 0.4.2, edition 2024, a
library `tavern_conf` and a binary `tavern-check`, and no dependencies;
`repo/Cargo.lock` lists only the package itself. `scripts/run-tests.sh` is
byte-identical to `testdata/kinds/rust-000/scripts/run-tests.sh`: it drops any
tests in the repo, copies the chosen suite's files into `tests/`, and runs
each as an integration test binary. Harness 0.1.3-dev, context window 65536
and request cap 60 match go-003. A cap of 60 is enough: the tools are
read-only plus `edit_file` and `run_tests`, the crate is 15 short files, and
the fix is a few lines; the hard part is finding where the state machine
goes wrong, which takes reading, not requests.

## The repo

`tavern-conf` reads `.tav` files, the config format of a game server host
("Tavern"), about 1840 lines of std-only Rust: `cursor.rs` and `strings.rs`
(scanner, quoted and literal strings), `scalar.rs` and `units.rs` (switches,
numbers, durations like `1h30m`, sizes like `64MiB`), `parser.rs`
(statements: `[a.b]` headers and `a.b = value` pairs, lists, inline groups
`{ ... }`), `section.rs` (the section tree and each section's `Origin`),
`builder.rs` (assembles statements into the tree), `document.rs` (typed
lookups by path, `values()`), `printer.rs` (writes a document back),
`schema.rs` (field checks), `host.rs` (the host's own settings and
defaults), `error.rs`, `lib.rs` and `src/main.rs` (`tavern-check`).

## The bug

Each section records how it was made: `Implied` (only named on the way to a
deeper header), `Header`, `Dotted` or `Group`. When a statement reaches a
section that already exists, `Section::admit` decides whether that is
allowed. Its dotted arm only accepts `Dotted` sections, so an `Implied` one
(`world.spawn` after `[world.spawn.safezone]`) falls into the `Mixed` clash,
which `builder.rs` reports as `duplicate key "spawn"`. The symptom is a
duplicate key error in the builder; the cause is one missing state
transition in `section.rs`.

The fix needs two things in the same place: dotted names must be accepted
into an implied section **and** that section must from then on count as
dotted (`self.origin = Origin::Dotted`), so that a later header for it is
still refused. Accepting alone lets `[world.spawn]` follow the ticket's file;
accepting any non-group section breaks the header rule; and the transition
must apply to every section the dotted name passes through, not only the
one the value lands in. Inline groups must stay closed.

The public tests (6) cover the ticket file loading (the stub fails only
that one), the dotted-first order, two plain duplicates, value kinds and the
host settings. They pass for every wrong fix below. The hidden suite is 14
tests in `sections.rs` plus a copy of the public file (20 in all), traced
sentence by sentence in `secret/TRACE.md`: the ticket's values, both orders
giving equal `values()`, each must-reject rule with the error's line, deeper
implied levels, and valid/invalid pairs that differ in one place.

## Fixes

- `secret/solution.patch`: one new arm in `Section::admit`,
  `(Via::Dots, Origin::Implied)` sets the origin to `Dotted` and accepts.
- `alt-fixes/01-defined-by-dots-flag.patch`: the origin stays `Implied`; a
  separate `dotted_into` flag on the section records that dotted names
  defined it, and a header for an implied section checks the flag.
- `alt-fixes/02-dotted-paths-in-builder.patch`: `admit` accepts dotted names
  into implied sections without changing them; the builder keeps a set of
  the full paths of implied sections that dotted names went into and refuses
  a header for any of them before opening it.
- `alt-fixes/03-retag-in-builder.patch`: the builder retags an implied
  section as dotted (a new `define_by_dots`) before calling `admit`.
- `invalid-fixes/01-no-check-for-dotted-names.patch` (grade 14/20): drops
  the `admit` call for dotted names, so dotted keys go into header sections
  and inline groups. The admin self-test's separating fix (first sorted).
- `invalid-fixes/02-dotted-into-any-open-section.patch` (16/20): dotted
  names may go into any section that is not a group, header ones included.
- `invalid-fixes/03-implied-stays-implied.patch` (17/20): implied sections
  take dotted names but stay implied, so a header may define them later.
- `invalid-fixes/04-mark-only-last-section.patch` (19/20): accepts dotted
  names into implied sections and marks only the section the value lands in
  as dotted; `[world.spawn]` after `spawn.rules.pvp` still gets through.
- `invalid-fixes/05-header-path-made-dotted.patch` (16/20): headers create
  the sections on their path as dotted (marked too early), and a header may
  claim a dotted section, so `world.spawn.x = 1` then `[world.spawn]` loads.
- `invalid-fixes/06-dotted-reopens-groups.patch` (17/20): dotted names
  define any section without a header, inline groups included.

## Gates

`scripts/verify.sh` (exact counts, fresh repo per patch, `patch -p1
--fuzz=0 --batch`, then the server's embedded `rustGradingScript` from
`server/rust_grader.go` with `/work` mapped to a temp copy), 2026-12-12,
darwin/arm64, Rust 1.100.1 from the CLI runtime (`puddle-home` runtimes
`rust-1.100.1-aarch64-apple-darwin`):

```text
ok    stub: public 5/6, grade 9/20
ok    solution: public 6/6, grade 20/20
ok    alt-01-defined-by-dots-flag.patch: public 6/6, grade 20/20
ok    alt-02-dotted-paths-in-builder.patch: public 6/6, grade 20/20
ok    alt-03-retag-in-builder.patch: public 6/6, grade 20/20
ok    invalid-01-no-check-for-dotted-names.patch: public 6/6, grade 14/20
ok    invalid-02-dotted-into-any-open-section.patch: public 6/6, grade 16/20
ok    invalid-03-implied-stays-implied.patch: public 6/6, grade 17/20
ok    invalid-04-mark-only-last-section.patch: public 6/6, grade 19/20
ok    invalid-05-header-path-made-dotted.patch: public 6/6, grade 16/20
ok    invalid-06-dotted-reopens-groups.patch: public 6/6, grade 17/20
ok    injected-test-file: public 5/6, grade 9/20
ok    grading solution (solution.patch): public 6/6, hidden 20/20
ok    grading invalid (01-no-check-for-dotted-names.patch): public 6/6, hidden 14/20
rust-001: all checks passed
```

Run it as `RUST_BIN=/abs/runtime/bin bash scripts/verify.sh`.

- Gate 1: `secret/TRACE.md`. Still needs the separate reviewer's pass.
- Gate 3: `secret/mutation/mutate.py`, results in `RESULTS.txt`: 18/18
  non-equivalent mutants killed (6 on the fix hunk, 12 on the admit arms and
  builder path it relies on), 3 equivalent ones excluded with reasons (two
  change only the error's wording, one the root's origin, which is never
  read). It takes about a minute.
- Gate 4: on the reference fix, both suites through `run-tests.sh` 20 times
  in a row, all green (public 6/6, grade 20/20 each time). The tests are
  pure parsing: no time, threads, files, network, randomness or hash order
  (`values()` is a `BTreeMap`). The droplet grader runs remain for the
  owner (below).
- Gate 5: the crate, tests and ticket were written for this challenge and
  are not taken from any public repository. The bug class (an implicitly
  created table later extended with dotted keys, wrongly refused) is
  modelled on toml-rs/toml issue #1106 / PR #1107, but the format, grammar,
  names, module layout and code are original: `.tav` has durations, sizes,
  switches and no arrays of tables, and the section state machine
  (`Origin`, `Via`, `Clash`) does not follow toml_edit's design.

## Publishing

The rust kind (branch `feat/kinds-c-rust-ruby`) must be merged and deployed
first, and `modelpuddle-rust-base:1` (from
`server/deploy/rust-base.Dockerfile`) built on the droplet; neither is live
yet. Then follow `docs/v2-publish-runbook.md`: build the challenge image on
that base without pulling, apply every patch with GNU patch, run solution
and invalid grading under the real container limits as UID/GID
10001:10001, run `scripts/verify.sh` and the full suite 20 times in the
droplet grader (gate 4), deploy, publish and run:

```sh
sudo /usr/local/lib/modelpuddle/grader-selftest.sh /var/lib/modelpuddle/import/rust-001
```

Before publishing: the gate 1 reviewer pass and the gate 6 pilot (3 models
by 3 seeds), and flip `status` from draft.
