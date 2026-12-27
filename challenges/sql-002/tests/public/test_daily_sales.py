import os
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


class DailySalesPublic(unittest.TestCase):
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
