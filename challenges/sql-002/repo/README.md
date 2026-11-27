# Tillroll

Sales reports for a small chain of shops. The tills write to one SQLite
database whose layout is in `schema.sql`; `seed.sql` holds a demo week.
Times are stored in UTC, and each shop keeps its UTC offset in minutes.

```sh
sqlite3 demo.sqlite < schema.sql && sqlite3 demo.sqlite < seed.sql
cd src && python3 -m tillroll daily --db ../demo.sqlite --from 2026-03-01 --to 2026-03-07
```

Reports: `daily`, `top`, `refunds`, `hours` and `shops`. Add `--csv` for CSV.
