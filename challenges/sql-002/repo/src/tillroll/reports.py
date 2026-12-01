"""The reports the shop managers read.

Every function takes an open connection and a range of local days
('YYYY-MM-DD', both ends included) and returns plain records from models.
"""

from __future__ import annotations

from collections import defaultdict
from datetime import timedelta
import sqlite3
from typing import Iterable

from tillroll import dates, db
from tillroll.models import DailyRow, ProductRank, RefundDay, StaffDay


class ReportError(ValueError):
    pass


def _range(start: str, end: str):
    try:
        return dates.parse_range(start, end)
    except dates.DateError as error:
        raise ReportError(str(error)) from None


def daily_sales(conn: sqlite3.Connection, start: str, end: str,
                shop_ids: Iterable[int] | None = None) -> list[DailyRow]:
    """Paid sales, items sold and revenue for each shop on each day.

    Every selected shop gets one row per day of the range, with zeros on
    days without sales. Rows come shop by shop (by name), then by day.
    """
    first, last = _range(start, end)
    shops = db.shops(conn, shop_ids)
    found = {}
    for row in db.fetch_all(conn, "daily_sales", {"start": first.isoformat(), "end": last.isoformat()}):
        found[(row["shop_id"], row["day"])] = row
    rows = []
    for shop in shops:
        for day in dates.each_day(first, last):
            row = found.get((shop.id, day.isoformat()))
            if row is None:
                rows.append(DailyRow(shop.name, day.isoformat(), 0, 0, 0))
            else:
                rows.append(DailyRow(shop.name, day.isoformat(), row["sales"], row["items"], row["revenue_cents"]))
    return rows


def shop_totals(rows: Iterable[DailyRow]) -> dict[str, DailyRow]:
    """Collapse daily rows into one row per shop, keyed by shop name."""
    totals: dict[str, list[int]] = {}
    span: dict[str, list[str]] = {}
    for row in rows:
        acc = totals.setdefault(row.shop, [0, 0, 0])
        acc[0] += row.sales
        acc[1] += row.items
        acc[2] += row.revenue_cents
        days = span.setdefault(row.shop, [row.day, row.day])
        days[0] = min(days[0], row.day)
        days[1] = max(days[1], row.day)
    return {
        shop: DailyRow(shop, span[shop][0] + ".." + span[shop][1], acc[0], acc[1], acc[2])
        for shop, acc in totals.items()
    }


def top_products(conn: sqlite3.Connection, start: str, end: str, limit: int = 5) -> list[ProductRank]:
    """Best sellers per shop by units; tied products share a place."""
    if limit < 1:
        raise ReportError("limit must be at least 1")
    first, last = _range(start, end)
    params = {"start": first.isoformat(), "end": last.isoformat(), "limit": limit}
    return [
        ProductRank(row["shop"], row["place"], row["sku"], row["product"], row["units"], row["line_cents"])
        for row in db.fetch_all(conn, "top_products", params)
    ]


def refunds_by_day(conn: sqlite3.Connection, start: str, end: str) -> list[RefundDay]:
    """Money refunded per shop, on the local day of the refund. Only days with refunds."""
    first, last = _range(start, end)
    names = {shop.id: shop.name for shop in db.shops(conn)}
    params = {"start": first.isoformat(), "end": last.isoformat()}
    return [
        RefundDay(names[row["shop_id"]], row["day"], row["refunds"], row["amount_cents"], row["largest_cents"])
        for row in db.fetch_all(conn, "refunds", params)
    ]


def staff_hours(conn: sqlite3.Connection, start: str, end: str) -> list[StaffDay]:
    """Minutes worked per person per local day; a shift counts on the day it started."""
    first, last = _range(start, end)
    # Offsets stay within a day, so a two-day margin catches every candidate shift.
    since = dates.format_stored(dates.parse_stored(first.isoformat() + " 00:00:00") - timedelta(days=2))
    until = dates.format_stored(dates.parse_stored(last.isoformat() + " 00:00:00") + timedelta(days=3))
    worked: dict[tuple[str, str, str], list[int]] = defaultdict(lambda: [0, 0])
    for row in db.fetch_all(conn, "shifts", {"since": since, "until": until}):
        day = dates.local_day(row["started_at"], row["utc_offset_minutes"])
        if not first.isoformat() <= day <= last.isoformat():
            continue
        acc = worked[(row["shop"], row["staff"], day)]
        acc[0] += 1
        acc[1] += dates.minutes_between(row["started_at"], row["ended_at"])
    return [StaffDay(shop, staff, day, acc[0], acc[1]) for (shop, staff, day), acc in sorted(worked.items())]
