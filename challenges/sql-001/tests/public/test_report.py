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
