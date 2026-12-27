"""Command line: python -m tillroll <report> --db shops.sqlite --from DAY --to DAY"""

from __future__ import annotations

import argparse
import sqlite3
import sys

from tillroll import db, render, reports
from tillroll.dates import offset_label


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="tillroll", description="Sales reports for the shops.")
    sub = parser.add_subparsers(dest="report", required=True)

    def ranged(name: str, text: str) -> argparse.ArgumentParser:
        p = sub.add_parser(name, help=text)
        p.add_argument("--db", required=True, help="path to the SQLite database")
        p.add_argument("--from", dest="start", required=True, metavar="DAY", help="first local day, YYYY-MM-DD")
        p.add_argument("--to", dest="end", required=True, metavar="DAY", help="last local day, YYYY-MM-DD")
        p.add_argument("--csv", action="store_true", help="write CSV instead of a table")
        return p

    daily = ranged("daily", "daily sales summary per shop")
    daily.add_argument("--shop", action="append", default=[], help="only this shop (repeatable)")
    daily.add_argument("--totals", action="store_true", help="one line per shop instead of per day")
    top = ranged("top", "best-selling products per shop")
    top.add_argument("--limit", type=int, default=5)
    ranged("refunds", "refunds per shop and day")
    ranged("hours", "staff hours per local day")

    shops = sub.add_parser("shops", help="list shops and their UTC offsets")
    shops.add_argument("--db", required=True)
    return parser


def _run(args: argparse.Namespace, conn: sqlite3.Connection) -> str:
    if args.report == "shops":
        rows = [(s.id, s.name, offset_label(s.utc_offset_minutes)) for s in db.shops(conn)]
        return render.table(("Id", "Shop", "Offset"), rows, right=(0,))
    if args.report == "daily":
        ids = [db.shop_by_name(conn, name).id for name in args.shop] or None
        rows = reports.daily_sales(conn, args.start, args.end, ids)
        if args.totals:
            rows = list(reports.shop_totals(rows).values())
        return render.daily(rows, args.csv)
    if args.report == "top":
        return render.products(reports.top_products(conn, args.start, args.end, args.limit), args.csv)
    if args.report == "refunds":
        return render.refunds(reports.refunds_by_day(conn, args.start, args.end), args.csv)
    return render.hours(reports.staff_hours(conn, args.start, args.end), args.csv)


def main(argv: list[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        conn = db.connect(args.db)
    except sqlite3.Error as error:
        print("tillroll: cannot open database: %s" % error, file=sys.stderr)
        return 2
    try:
        sys.stdout.write(_run(args, conn))
    except (reports.ReportError, LookupError) as error:
        print("tillroll: %s" % error, file=sys.stderr)
        return 1
    finally:
        conn.close()
    return 0
