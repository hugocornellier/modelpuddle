"""Turn report records into text tables or CSV."""

from __future__ import annotations

import csv
import io
from typing import Iterable, Sequence

from tillroll.models import DailyRow, ProductRank, RefundDay, StaffDay
from tillroll.money import format_cents


def table(headers: Sequence[str], rows: Iterable[Sequence[object]], right: Iterable[int] = ()) -> str:
    """A plain fixed-width table. Columns listed in `right` are right-aligned."""
    body = [[str(cell) for cell in row] for row in rows]
    widths = [len(h) for h in headers]
    for row in body:
        if len(row) != len(headers):
            raise ValueError("row has %d cells, expected %d" % (len(row), len(headers)))
        widths = [max(w, len(cell)) for w, cell in zip(widths, row)]
    right = set(right)

    def line(cells):
        out = []
        for index, (cell, width) in enumerate(zip(cells, widths)):
            out.append(cell.rjust(width) if index in right else cell.ljust(width))
        return "  ".join(out).rstrip()

    rule = "  ".join("-" * w for w in widths)
    return "\n".join([line(headers), rule] + [line(row) for row in body]) + "\n"


def to_csv(headers: Sequence[str], rows: Iterable[Sequence[object]]) -> str:
    buffer = io.StringIO()
    writer = csv.writer(buffer, lineterminator="\n")
    writer.writerow(headers)
    for row in rows:
        writer.writerow(row)
    return buffer.getvalue()


DAILY_HEADERS = ("Shop", "Day", "Sales", "Items", "Revenue")


def daily(rows: Iterable[DailyRow], as_csv: bool = False) -> str:
    rows = list(rows)
    if as_csv:
        return to_csv(DAILY_HEADERS, [(r.shop, r.day, r.sales, r.items, r.revenue_cents) for r in rows])
    cells = [(r.shop, r.day, r.sales, r.items, format_cents(r.revenue_cents)) for r in rows]
    return table(DAILY_HEADERS, cells, right=(2, 3, 4))


def products(rows: Iterable[ProductRank], as_csv: bool = False) -> str:
    headers = ("Shop", "#", "SKU", "Product", "Units", "Sales")
    rows = list(rows)
    if as_csv:
        return to_csv(headers, [(r.shop, r.place, r.sku, r.product, r.units, r.line_cents) for r in rows])
    cells = [(r.shop, r.place, r.sku, r.product, r.units, format_cents(r.line_cents)) for r in rows]
    return table(headers, cells, right=(1, 4, 5))


def refunds(rows: Iterable[RefundDay], as_csv: bool = False) -> str:
    headers = ("Shop", "Day", "Refunds", "Amount", "Largest")
    rows = list(rows)
    if as_csv:
        return to_csv(headers, [(r.shop, r.day, r.refunds, r.amount_cents, r.largest_cents) for r in rows])
    cells = [(r.shop, r.day, r.refunds, format_cents(r.amount_cents), format_cents(r.largest_cents)) for r in rows]
    return table(headers, cells, right=(2, 3, 4))


def hours(rows: Iterable[StaffDay], as_csv: bool = False) -> str:
    headers = ("Shop", "Staff", "Day", "Shifts", "Hours")
    rows = list(rows)
    if as_csv:
        return to_csv(headers, [(r.shop, r.staff, r.day, r.shifts, r.minutes) for r in rows])
    cells = [(r.shop, r.staff, r.day, r.shifts, "%d:%02d" % divmod(r.minutes, 60)) for r in rows]
    return table(headers, cells, right=(3, 4))
