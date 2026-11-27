# Maintainer notes

This is a draft hard challenge using the `python` kind. Only `repo/src/`
is editable. The harness version (0.1.3-dev), context window (65536) and
request cap (60 per turn) match python-001 and decompile-001.

## The bug (spoiler)

`larder` is a 1406-line shop order tool in 14 modules (money, units,
catalog, orders, discounts, tax, zones, tiers, rates, packing, shipping,
invoice, checkout, cli) plus a CSV catalog and a text rate card. The
ticket reports a shipping symptom; the causes are in two other modules,
and both must be fixed:

1. `tiers.BandTable.band_for` uses `bisect_right`, so a weight equal to a
   band limit lands in the next band. A single 2 kg item is charged as
   "up to 5 kg", and a single 20 kg item even raises "above the last band".
2. `units.parse_weight` returns float kilograms (`grams * 0.001`). Sums of
   several items drift just above the limit (3.2 + 1.1 + 0.7 =
   5.000000000000001; 9.9 + 9.8 + 0.3 = 20.000000000000004), which moves
   the parcel up a band and makes `packing.Parcel.fits` refuse an item
   that fits exactly in a 20 kg parcel.

Fixing only (1) passes every public test and still fails the ticket's two
multi-item examples. Fixing (2) also needs every float weight accumulator
changed (the two `0.0` starts in `packing.Parcel` and
`orders.Order.total_weight`), or the public tests fail with
`TypeError: unsupported operand type(s) for +: 'float' and 'decimal.Decimal'`.
A fix that rounds or uses too wide a tolerance breaks the ticket's "even by
one gram" rule. The public tests cover only the single 2 kg item, so the
model has to read units, tiers, packing and the rate card, and work out the
float drift from the ticket's numbers.

- `secret/solution.patch`: exact `Decimal` weights in units.py,
  `bisect_left` in tiers.py, integer `0` starts in packing.py and orders.py.
- `secret/alt-fixes/integer-grams.patch`: weights as whole grams
  everywhere, `bisect_left`.
- `secret/alt-fixes/tolerance.patch`: keep floats, a 1e-9 tolerance in
  both the band lookup and the packer's limit.
- `secret/alt-fixes/rounded-sums.patch`: keep floats, round parcel sums to
  6 decimals in the packer, `bisect_left`.
- `secret/alt-fixes/round-to-grams.patch`: keep floats, round to 3
  decimals (whole grams) in both the band lookup and the packer's limit,
  `bisect_left`. Rounding to the gram is correct, not a lucky tolerance:
  every catalog weight is a whole number of grams, and the ticket's
  smallest unit is one gram ("one gram over a limit"), so a sum of whole
  grams rounded to the gram is exact.
- `secret/invalid-fixes/`: `01-bisect-left-only` (the selected separating
  fix for the admin self-test), `02-round-in-quote`,
  `03-tolerance-in-bands-only`, `04-round-to-ten-grams`,
  `05-tolerance-one-gram`. Each passes public
  5/5 and fails the grade suite; `secret/TRACE.md` lists which tests catch
  each one.

## Request cap

60, the same as the other challenges. The workspace has 19 readable files
(the largest is 6074 bytes, under read_file's 20000-byte cap, so every file
is one read). A careful run reads about 10 to 14 files, runs the public
tests 3 to 5 times and edits 2 to 4 files: about 20 to 35 requests. 60
leaves room for searching and a wrong first attempt without letting a
model brute-force edits.

## Verification

Use the CLI-managed CPython 3.12.12, build 20251014, as for python-001:

```sh
PYTHON_BIN=/absolute/path/to/runtime/bin challenges/python-002/scripts/verify.sh
PATH=/absolute/path/to/runtime/bin:$PATH python3 -I -B challenges/python-002/secret/mutate.py challenges/python-002
```

`scripts/run-tests.sh` is byte-identical to python-001's and sql-001's.
`scripts/verify.sh` is python-001's verifier with python-002's counts. It
copies `repo/` fresh for each patch, applies it with
`patch -p1 --fuzz=0 --batch`, and checks exact counts, the JSON summary,
statuses and exit codes, and for each invalid fix the exact set of grade
tests it fails:

| Patch | Public | Grade |
|---|---|---|
| stub | 4/5 | 7/14 |
| solution and the 4 alt fixes | 5/5 | 14/14 |
| 01-bisect-left-only | 5/5 | 11/14 |
| 02-round-in-quote | 5/5 | 12/14 |
| 03-tolerance-in-bands-only | 5/5 | 13/14 |
| 04-round-to-ten-grams | 5/5 | 12/14 |
| 05-tolerance-one-gram | 5/5 | 12/14 |

`secret/mutate.py` applies the solution and mutates the weight parsing,
the band lookup and the parcel limit (operators, constants,
`bisect_left`/`bisect_right`, `Decimal`/`float`), running the grade suite
on each mutant. Result on 2026-11-27: 35 mutants, 4 equivalent (each with
its reason in the script), 31 of 31 non-equivalent mutants killed (100%).

Stability on 2026-11-27, macOS arm64, the pinned runtime: the full public
and grade suites on the solution through the reporter, 20 of 20 green; each
of the 14 grade tests run alone, 20 of 20 green. The tests use only the
standard library, with no clock, random input, network, locale-sensitive
comparison or iteration-order dependence.

`server/python_test.go` includes python-002 in the bundle, build and
wrapper tests, with its public file list.

## Originality

The domain, module layout, rate card, catalog, promotion codes and every
line of code and test were written for this challenge, with no source
copied or adapted from another project. The two bugs are textbook classes
(an off-by-one band lookup, float accumulation), placed in an invented
shop tool. The prices, zones and products are invented. The VAT rates and
remote-island postcode prefixes are public facts used only as data.

## Before publication

Docker is unavailable on the implementation Mac. As for python-001, the
owner must build the pinned base and challenge images on linux/amd64,
verify GNU patch applies every patch, and run the solution and the selected
invalid fix through the real grading script and the droplet service
self-test. Then run the model pilots (gate 6) and set `status` from draft.
