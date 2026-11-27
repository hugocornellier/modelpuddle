"""Maintainer only: mutation check of the reference fix against the hidden suite.

Run with the pinned runtime, from anywhere:
    PATH=<runtime bin>:$PATH python3 -I -B secret/mutation/mutate.py

Builds the reference tree (repo + secret/solution.patch), then makes one mutant
per rule and occurrence in the fixed query and in reports.daily_sales, runs
scripts/run-tests.sh grade on each, and reports killed, survived and the
declared equivalent mutants. Fails unless at least 90% of the non-equivalent
mutants are killed and every declared equivalent really survives.
"""

from pathlib import Path
import json
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
QUERY = "src/tillroll/queries/daily_sales.sql"
REPORTS = "src/tillroll/reports.py"

SQL_RULES = [
    ("SUM(", "COUNT("), ("SUM(", "MAX("), ("SUM(", "MIN("), ("SUM(", "AVG("), ("SUM(", "SUM(DISTINCT "),
    ("COUNT(*)", "COUNT(DISTINCT s.total_cents)"), ("COUNT(*)", "COUNT(*) - 1"), ("COUNT(*)", "COUNT(DISTINCT sh.id)"),
    ("sh.utc_offset_minutes ||", "-sh.utc_offset_minutes ||"), ("sh.utc_offset_minutes ||", "0 ||"),
    ("sh.utc_offset_minutes ||", "(sh.utc_offset_minutes / 60) ||"), ("sh.utc_offset_minutes ||", "(sh.utc_offset_minutes + 1) ||"),
    ("' minutes'", "' hours'"), ("' minutes'", "' seconds'"),
    ("date(s.sold_at, ", "datetime(s.sold_at, "),
    ("'paid'", "'void'"), ("s.status = ", "s.status <> "), ("WHERE s.status = 'paid'\n  AND ", "WHERE "),
    (":start", "date(:start, '+1 day')"), (":start", "date(:start, '-1 day')"),
    (":end", "date(:end, '-1 day')"), (":end", "date(:end, '+1 day')"),
    ("JOIN shops", "LEFT JOIN shops"), ("JOIN (", "LEFT JOIN ("),
    ("ON sh.id = s.shop_id", "ON sh.id = s.id"), ("ON l.sale_id = s.id", "ON l.sale_id = s.shop_id"),
    ("    GROUP BY sale_id\n", ""), ("GROUP BY s.shop_id, ", "GROUP BY "),
    ("SUM(qty)", "SUM(qty) + 1"), ("SUM(qty)", "SUM(qty - 1)"),
    ("SUM(s.total_cents)", "SUM(s.discount_cents)"), ("SUM(s.total_cents)", "SUM(s.total_cents + s.discount_cents)"),
    ("s.shop_id AS shop_id", "sh.id AS shop_id"),
    ("COUNT(*) AS sales,\n    SUM(l.items) AS items", "SUM(l.items) AS sales,\n    COUNT(*) AS items"),
]

PY_RULES = [
    ("if row is None:", "if row is not None:"),
    ("DailyRow(shop.name, day.isoformat(), 0, 0, 0)", "DailyRow(shop.name, day.isoformat(), 1, 0, 0)"),
    ("DailyRow(shop.name, day.isoformat(), 0, 0, 0)", "DailyRow(shop.name, day.isoformat(), 0, 1, 0)"),
    ("DailyRow(shop.name, day.isoformat(), 0, 0, 0)", "DailyRow(shop.name, day.isoformat(), 0, 0, 1)"),
    ('row["sales"], row["items"], row["revenue_cents"]', 'row["items"], row["sales"], row["revenue_cents"]'),
    ('row["sales"], row["items"], row["revenue_cents"]', 'row["sales"], row["revenue_cents"], row["items"]'),
    ('{"start": first.isoformat(), "end": last.isoformat()}', '{"start": first.isoformat(), "end": first.isoformat()}'),
    ('{"start": first.isoformat(), "end": last.isoformat()}', '{"start": last.isoformat(), "end": last.isoformat()}'),
    ("for day in dates.each_day(first, last):", "for day in dates.each_day(first, last - timedelta(days=1)):"),
    ("for day in dates.each_day(first, last):", "for day in dates.each_day(first + timedelta(days=1), last):"),
    ("for shop in shops:", "for shop in shops[:1]:"),
    ('found[(row["shop_id"], row["day"])] = row', 'found.setdefault((row["shop_id"], row["day"]), row)'),
    ("shops = db.shops(conn, shop_ids)", "shops = db.shops(conn, None)"),
    ("            row = found.get((shop.id, day.isoformat()))\n", "            row = found.get((shop.id, first.isoformat()))\n"),
]

# Mutant id -> why it cannot change any behaviour the ticket states.
EQUIVALENT = {
    "sql:date(:start, '-1 day')#1":
        "widens the SQL range; reports.daily_sales only reads days inside the asked range",
    "sql:date(:end, '+1 day')#1":
        "widens the SQL range; reports.daily_sales only reads days inside the asked range",
    "sql:LEFT JOIN shops#1":
        "every sale has a shop (NOT NULL foreign key), so no row gains or loses a shop",
    "sql:LEFT JOIN (#1":
        "only differs for a sale with no lines, which the schema allows but the ticket never describes",
    "sql:sh.id AS shop_id#1":
        "sh.id equals s.shop_id through the join",
    "py:found.setdefault((row[\"shop_id\"], row[\"day\"]), row)#1":
        "the query groups by shop and day, so each key arrives once",
    "py:shops = db.shops(conn, None)#1":
        "the shop filter is not part of the ticket; with no filter both select every shop",
}


def mutants(text, rules, tag, region=None):
    start, end = region if region else (0, len(text))
    for old, new in rules:
        index, count = start, 0
        while True:
            index = text.find(old, index, end)
            if index < 0:
                break
            count += 1
            yield "%s:%s#%d" % (tag, new.strip().splitlines()[0] if new.strip() else "delete " + old.strip(), count), \
                text[:index] + new + text[index + len(old):]
            index += len(old)


def grade(workspace, temp):
    out = Path(temp) / "report.json"
    if out.exists():
        out.unlink()
    env = dict(os.environ, VITEST_JSON_OUTPUT=str(out))
    subprocess.run([str(ROOT / "scripts/run-tests.sh"), "grade", str(workspace)], env=env,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    report = json.loads(out.read_text(encoding="utf-8"))
    return report["numPassedTests"], report["numTotalTests"]


def main():
    with tempfile.TemporaryDirectory(prefix="sql-002-mutants-") as temp:
        ref = Path(temp) / "ref"
        shutil.copytree(ROOT / "repo", ref)
        with (ROOT / "secret/solution.patch").open("rb") as patch:
            subprocess.run(["patch", "-p1", "--fuzz=0", "--batch"], cwd=ref, stdin=patch, check=True,
                           stdout=subprocess.DEVNULL)
        passed, total = grade(ref, temp)
        assert passed == total == 13, ("reference does not pass", passed, total)
        sql = (ref / QUERY).read_text(encoding="utf-8")
        py = (ref / REPORTS).read_text(encoding="utf-8")
        body = sql.index("SELECT")
        fn_start = py.index("def daily_sales(")
        fn_end = py.index("\ndef ", fn_start + 1)
        work = Path(temp) / "work"
        plan = [(mid, QUERY, text) for mid, text in mutants(sql, SQL_RULES, "sql", (body, len(sql)))]
        plan += [(mid, REPORTS, text) for mid, text in mutants(py, PY_RULES, "py", (fn_start, fn_end))]
        ids = [mid for mid, _, _ in plan]
        assert len(ids) == len(set(ids)), "duplicate mutant ids"
        assert set(EQUIVALENT) <= set(ids), sorted(set(EQUIVALENT) - set(ids))
        killed, survived, equivalent = [], [], []
        for mid, path, text in plan:
            if work.exists():
                shutil.rmtree(work)
            shutil.copytree(ref, work)
            (work / path).write_text(text, encoding="utf-8")
            passed, total = grade(work, temp)
            alive = passed == total
            if mid in EQUIVALENT:
                assert alive, (mid, "declared equivalent but killed: fix the declaration")
                equivalent.append(mid)
            elif alive:
                survived.append(mid)
            else:
                killed.append(mid)
            print("%-9s %s" % ("equiv" if mid in EQUIVALENT else ("SURVIVED" if alive else "killed"), mid))
        real = len(killed) + len(survived)
        rate = 100.0 * len(killed) / real
        print("mutants %d, equivalent %d, non-equivalent %d, killed %d, survived %d, kill rate %.1f%%"
              % (len(plan), len(equivalent), real, len(killed), len(survived), rate))
        for mid in equivalent:
            print("  equivalent: %s (%s)" % (mid, EQUIVALENT[mid]))
        return 0 if rate >= 90.0 else 1


if __name__ == "__main__":
    sys.exit(main())
