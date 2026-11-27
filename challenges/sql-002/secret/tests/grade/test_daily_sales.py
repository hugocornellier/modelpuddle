import os
from datetime import datetime, timedelta
from pathlib import Path
import unittest

from tillroll import db, reports


REPO = Path(os.environ["PUDDLE_TEST_REPO"])
SHOPS = [(1, "Lisbon", 0), (2, "Toronto", -300), (3, "Osaka", 540), (4, "Kochi", 330)]
MUG, BEANS, FILTERS = 1, 2, 3
PRODUCTS = [(MUG, "CUP-01", "Mug", "cups", 1400), (BEANS, "BEA-01", "Beans", "beans", 1300),
            (FILTERS, "BRW-02", "Filters", "brewing", 650)]
SHOP_IDS = {name: shop_id for shop_id, name, _ in SHOPS}


class Till:
    """An in-memory database with four shops; sale() rings up one sale."""

    def __init__(self):
        self.conn = db.connect(":memory:")
        self.conn.executescript((REPO / "schema.sql").read_text(encoding="utf-8"))
        self.conn.executemany("INSERT INTO shops VALUES (?, ?, ?)", SHOPS)
        self.conn.executemany("INSERT INTO products VALUES (?, ?, ?, ?, ?)", PRODUCTS)
        self.sales = 0
        self.lines = 0

    def sale(self, shop, sold_at, lines, discount=0, status="paid"):
        """lines is a list of (product id, quantity, line total in cents); sold_at is UTC."""
        self.sales += 1
        total = sum(cents for _, _, cents in lines) - discount
        self.conn.execute("INSERT INTO sales VALUES (?, ?, NULL, ?, ?, ?, ?)",
                          (self.sales, SHOP_IDS[shop], sold_at, status, discount, total))
        for product, qty, cents in lines:
            self.lines += 1
            self.conn.execute("INSERT INTO sale_lines VALUES (?, ?, ?, ?, ?)",
                              (self.lines, self.sales, product, qty, cents))

    def report(self, start="2026-03-01", end="2026-03-07"):
        """{(shop, day): (sales, items, revenue_cents)}"""
        return {(row.shop, row.day): (row.sales, row.items, row.revenue_cents)
                for row in reports.daily_sales(self.conn, start, end)}


class DailySales(unittest.TestCase):
    def test_toronto_evening_sale_stays_on_its_day(self):
        till = Till()
        till.sale("Toronto", "2026-03-04 02:30:00", [(MUG, 1, 1400)])  # 9:30 pm on March 3 in Toronto
        report = till.report()
        self.assertEqual(report[("Toronto", "2026-03-03")], (1, 1, 1400))
        self.assertEqual(report[("Toronto", "2026-03-04")][0], 0)

    def test_sale_with_several_items_counts_once(self):
        till = Till()
        till.sale("Lisbon", "2026-03-02 11:00:00", [(MUG, 1, 1400), (BEANS, 2, 2600), (FILTERS, 1, 650)])
        sales, _, revenue = till.report()[("Lisbon", "2026-03-02")]
        self.assertEqual((sales, revenue), (1, 4650))

    def test_late_evening_on_the_last_day_is_included(self):
        till = Till()
        till.sale("Toronto", "2026-03-08 04:15:00", [(MUG, 1, 1400)])    # 11:15 pm on March 7 in Toronto
        till.sale("Toronto", "2026-03-08 04:59:59", [(BEANS, 1, 1300)])  # 11:59:59 pm on March 7 in Toronto
        till.sale("Toronto", "2026-03-01 03:00:00", [(BEANS, 1, 1300)])  # 10 pm on February 28 in Toronto
        report = till.report()
        self.assertEqual(report[("Toronto", "2026-03-07")], (2, 2, 2700))
        self.assertEqual(sum(report[("Toronto", "2026-03-%02d" % day)][0] for day in range(1, 8)), 2)

    def test_range_edges_east_of_utc(self):
        till = Till()
        till.sale("Osaka", "2026-02-28 22:00:00", [(MUG, 1, 1400)])    # 7 am on March 1 in Osaka
        till.sale("Osaka", "2026-03-07 15:30:00", [(BEANS, 1, 1300)])  # 0:30 am on March 8 in Osaka
        report = till.report()
        self.assertEqual(report[("Osaka", "2026-03-01")], (1, 1, 1400))
        self.assertEqual(sum(report[("Osaka", "2026-03-%02d" % day)][0] for day in range(1, 8)), 1)

    def test_days_east_of_utc(self):
        till = Till()
        till.sale("Osaka", "2026-03-04 14:30:00", [(MUG, 1, 1400)])     # 11:30 pm on March 4 in Osaka
        till.sale("Osaka", "2026-03-04 16:00:00", [(BEANS, 2, 2600)])   # 1 am on March 5 in Osaka
        report = till.report()
        self.assertEqual(report[("Osaka", "2026-03-04")], (1, 1, 1400))
        self.assertEqual(report[("Osaka", "2026-03-05")], (1, 2, 2600))

    def test_half_hour_offset(self):
        till = Till()
        till.sale("Kochi", "2026-03-04 18:15:00", [(MUG, 1, 1400)])     # 11:45 pm on March 4 in Kochi
        till.sale("Kochi", "2026-03-04 18:45:00", [(BEANS, 1, 1300)])   # 0:15 am on March 5 in Kochi
        report = till.report()
        self.assertEqual(report[("Kochi", "2026-03-04")], (1, 1, 1400))
        self.assertEqual(report[("Kochi", "2026-03-05")], (1, 1, 1300))

    def test_offset_comes_from_the_shop_settings(self):
        till = Till()
        till.conn.execute("UPDATE shops SET utc_offset_minutes = -240 WHERE name = 'Toronto'")
        till.conn.execute("UPDATE shops SET utc_offset_minutes = 60 WHERE name = 'Lisbon'")
        till.sale("Toronto", "2026-03-04 04:30:00", [(MUG, 1, 1400)])   # 0:30 am on March 4 at -240
        till.sale("Lisbon", "2026-03-04 23:30:00", [(BEANS, 1, 1300)])  # 0:30 am on March 5 at +60
        report = till.report()
        self.assertEqual(report[("Toronto", "2026-03-04")], (1, 1, 1400))
        self.assertEqual(report[("Toronto", "2026-03-03")][0], 0)
        self.assertEqual(report[("Lisbon", "2026-03-05")], (1, 1, 1300))
        self.assertEqual(report[("Lisbon", "2026-03-04")][0], 0)

    def test_local_midnight_starts_the_new_day(self):
        till = Till()
        till.sale("Toronto", "2026-03-03 04:59:59", [(MUG, 1, 1400)])   # 11:59:59 pm on March 2 in Toronto
        till.sale("Toronto", "2026-03-03 05:00:00", [(BEANS, 1, 1300)]) # midnight starting March 3 in Toronto
        till.sale("Lisbon", "2026-03-04 23:59:59", [(MUG, 1, 1400)])
        till.sale("Lisbon", "2026-03-05 00:00:00", [(BEANS, 1, 1300)])
        report = till.report()
        self.assertEqual(report[("Toronto", "2026-03-02")], (1, 1, 1400))
        self.assertEqual(report[("Toronto", "2026-03-03")], (1, 1, 1300))
        self.assertEqual(report[("Lisbon", "2026-03-04")], (1, 1, 1400))
        self.assertEqual(report[("Lisbon", "2026-03-05")], (1, 1, 1300))

    def test_revenue_is_what_the_customer_paid(self):
        till = Till()
        till.sale("Lisbon", "2026-03-03 10:00:00", [(MUG, 2, 2800), (BEANS, 1, 1300)], discount=500)
        till.sale("Lisbon", "2026-03-03 12:00:00", [(FILTERS, 1, 650)])
        self.assertEqual(till.report()[("Lisbon", "2026-03-03")], (2, 4, 4250))

    def test_sales_with_the_same_total_both_count(self):
        till = Till()
        till.sale("Toronto", "2026-03-05 15:00:00", [(MUG, 1, 1400), (BEANS, 1, 1300)])
        till.sale("Toronto", "2026-03-05 18:00:00", [(BEANS, 1, 1300), (MUG, 1, 1400)])
        self.assertEqual(till.report()[("Toronto", "2026-03-05")], (2, 4, 5400))

    def test_items_add_up_quantities(self):
        till = Till()
        till.sale("Kochi", "2026-03-02 06:00:00", [(BEANS, 3, 3900), (FILTERS, 2, 1300)])
        till.sale("Kochi", "2026-03-02 07:00:00", [(MUG, 1, 1400)])
        self.assertEqual(till.report()[("Kochi", "2026-03-02")], (2, 6, 6600))

    def test_voided_sales_stay_out(self):
        till = Till()
        till.sale("Lisbon", "2026-03-06 10:00:00", [(MUG, 1, 1400), (BEANS, 1, 1300)])
        till.sale("Lisbon", "2026-03-06 11:00:00", [(MUG, 3, 4200)], status="void")
        till.sale("Lisbon", "2026-03-07 09:00:00", [(FILTERS, 1, 650)], status="void")
        report = till.report()
        self.assertEqual(report[("Lisbon", "2026-03-06")], (1, 2, 2700))
        self.assertEqual(report[("Lisbon", "2026-03-07")], (0, 0, 0))

    def test_every_shop_gets_every_day(self):
        till = Till()
        till.sale("Lisbon", "2026-03-03 10:00:00", [(MUG, 1, 1400), (BEANS, 2, 2600)])
        rows = reports.daily_sales(till.conn, "2026-03-02", "2026-03-04")
        keys = [(row.shop, row.day) for row in rows]
        expected = {(name, "2026-03-%02d" % day) for _, name, _ in SHOPS for day in (2, 3, 4)}
        self.assertEqual(len(keys), 12)
        self.assertEqual(set(keys), expected)
        for row in rows:
            want = (1, 3, 4000) if (row.shop, row.day) == ("Lisbon", "2026-03-03") else (0, 0, 0)
            self.assertEqual((row.sales, row.items, row.revenue_cents), want, (row.shop, row.day))

    def test_demo_week_follows_the_rules(self):
        conn = db.connect(":memory:")
        conn.executescript((REPO / "schema.sql").read_text(encoding="utf-8"))
        conn.executescript((REPO / "seed.sql").read_text(encoding="utf-8"))
        offsets = {row[0]: (row[1], row[2]) for row in conn.execute("SELECT id, name, utc_offset_minutes FROM shops")}
        expected = {(name, "2026-03-%02d" % day): [0, 0, 0] for name, _ in offsets.values() for day in range(1, 8)}
        sales = conn.execute("SELECT id, shop_id, sold_at, total_cents FROM sales WHERE status = 'paid'").fetchall()
        for sale_id, shop_id, sold_at, total in sales:
            name, offset = offsets[shop_id]
            day = (datetime.strptime(sold_at, "%Y-%m-%d %H:%M:%S") + timedelta(minutes=offset)).date().isoformat()
            if (name, day) in expected:
                qty = conn.execute("SELECT SUM(qty) FROM sale_lines WHERE sale_id = ?", (sale_id,)).fetchone()[0]
                cell = expected[(name, day)]
                cell[0] += 1
                cell[1] += qty
                cell[2] += total
        rows = reports.daily_sales(conn, "2026-03-01", "2026-03-07")
        got = {(row.shop, row.day): [row.sales, row.items, row.revenue_cents] for row in rows}
        self.assertEqual(len(rows), len(expected))
        self.assertEqual(got, expected)
