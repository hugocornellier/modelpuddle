`stats_max` in `src/stats.c` returns the wrong value: it never looks at the
first element. Make it return the largest of the `count` values (count is at
least 1).
