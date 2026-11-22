import os
from pathlib import Path
import sqlite3
import unittest


REPO = Path(os.environ["PUDDLE_TEST_REPO"])


class MonthlyReport(unittest.TestCase):
    def rows(self, seed=None):
        with sqlite3.connect(":memory:") as db:
            db.executescript((REPO / "schema.sql").read_text(encoding="utf-8"))
            db.executescript((REPO / "seed.sql").read_text(encoding="utf-8") if seed is None else seed)
            return db.execute((REPO / "src/report.sql").read_text(encoding="utf-8")).fetchall()

    def test_zero_orders(self):
        rows = self.rows()
        ana = [row for row in rows if row[0] == "Ana"]
        self.assertEqual(len(ana), 1, "Ana must remain in the report")
        self.assertEqual(ana[0][1], 0)

    def test_counts_and_totals(self):
        rows = {row[0]: row[1:] for row in self.rows()}
        self.assertEqual(rows["Ben"], (2, 50))
        self.assertEqual(rows["Cara"], (1, 15))

    def test_zero_total(self):
        self.assertEqual([row for row in self.rows() if row[0] == "Ana"], [("Ana", 0, 0)])

    def test_order_by_name(self):
        self.assertEqual([row[0] for row in self.rows()], ["Ana", "Ben", "Cara"])

    def test_second_seed(self):
        seed = """
        INSERT INTO customers VALUES (8, 'Zoe'), (3, 'Dee'), (6, 'Amy'), (1, 'Bea');
        INSERT INTO orders VALUES (12, 3, 7), (13, 3, 7), (14, 3, 9);
        """
        self.assertEqual(self.rows(seed), [("Amy", 0, 0), ("Bea", 0, 0), ("Dee", 3, 23), ("Zoe", 0, 0)])
