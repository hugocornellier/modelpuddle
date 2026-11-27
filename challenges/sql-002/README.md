# Maintainer notes

This is a draft medium challenge using the `python` kind, the second
SQLite one after sql-001. Only `repo/src/` is editable. The harness
version (0.1.3-dev), context window (65536) and request cap (60 per turn)
follow sql-001's conventions. `harness_version` is the play-mode harness;
bench runs use the bench harness (0.2.1-dev), so it stays 0.1.3-dev.

The app is `tillroll`, a small reporting CLI over a coffee-shop till
database (568 lines in `src/`, plus `schema.sql` and a 236-line demo
`seed.sql`, both locked). The bug is in the daily sales report
(`queries/daily_sales.sql`) and needs three things right at once: each
shop's local day (minute offsets, in both the listed day and the range
filter), revenue counted once per sale despite the line join, and items as
summed quantities, while voided sales stay out and the zero fill stays.
`secret/TRACE.md` maps every hidden test to its ticket sentence.

`scripts/run-tests.sh` is byte-identical to sql-001's wrapper, so the
fixed public bundle allowlist is unchanged. Use the CLI-managed CPython
3.12.12, build 20251014, not macOS's Python:

```sh
PYTHON_BIN=/absolute/path/to/runtime/bin challenges/sql-002/scripts/verify.sh
PATH=/absolute/path/to/runtime/bin:$PATH python3 -I -B challenges/sql-002/secret/mutation/mutate.py
```

Both create temporary trees through `tempfile`; set `TMPDIR` to a scratch
folder. The verifier applies each patch to a fresh repo copy with
`patch -p1 --fuzz=0 --batch` and checks exact counts: the stub scores
public 0/2 and grade 0/14; the solution and the three alternatives
(`python-buckets`, `epoch-arithmetic`, `first-line-total`) score 2/2 and
14/14. Each invalid fix passes public 2/2 and fails a named set of hidden
tests:

| Invalid fix | Grade | What it gets wrong |
|---|---|---|
| 01-distinct-total | 13/14 | `SUM(DISTINCT total)` drops equal totals |
| 02-line-cents | 12/14 | revenue from line amounts, ignoring the discount |
| 03-utc-range | 12/14 | local day in SELECT, UTC day in the range filter |
| 04-toronto-offset | 8/14 | hardcodes Toronto's -300 for every shop |
| 05-whole-hours | 13/14 | offset rounded to whole hours (breaks Kochi +330) |
| 06-count-lines | 9/14 | items counts lines, not quantities |
| 07-void-kept | 12/14 | status filter dropped |
| 08-offsets-by-shop-name | 13/14 | offsets hardcoded per shop name, not read from `shops` |
| 09-offsets-by-shop-id | 13/14 | offsets hardcoded per shop id, not read from `shops` |

The admin self-test picks the first sorted invalid fix, 01-distinct-total.

`secret/mutation/mutate.py` mutates the reference query and
`reports.daily_sales` (72 mutants, 7 declared equivalent with reasons,
each checked to really survive) and fails below a 90% kill rate. At
authoring it killed 65 of 65 non-equivalent mutants.

SQLite: the queries use only long-standing features (`date()` with a
minutes modifier, `strftime('%s')`, `printf`, CTEs), so the Debian SQLite
in the python:3.12.12-slim grader image is fine. The solution and all
alternatives also pass under macOS's Python 3.9.6 with SQLite 3.54.0.

`server/python_test.go` hardcodes python-001 and sql-001; sql-002 is not
added there.

Docker is unavailable on the implementation Mac. Before publication the
owner must build the challenge image on linux/amd64, verify GNU patch
application for every patch, run the solution and the selected invalid fix
through the real grading script and the droplet self-test, and run the
model pilots.
