"""Command line.

    python -m larder quote ORDER_FILE [--catalog FILE] [--rates FILE]
    python -m larder rates [--rates FILE]
    python -m larder find WORDS... [--catalog FILE]
"""

import argparse
import sys
from pathlib import Path

from .catalog import DEFAULT_CATALOG, Catalog, CatalogError
from .checkout import Checkout, StockError
from .discounts import DiscountError
from .orders import Order, OrderError
from .packing import PackingError
from .rates import DEFAULT_RATES, RateCard, RateCardError
from .tiers import BandError
from .zones import ZoneError

_ERRORS = (CatalogError, OrderError, DiscountError, PackingError, RateCardError, BandError, ZoneError, StockError, KeyError, OSError)


def _parser():
    parser = argparse.ArgumentParser(prog="larder", description="Larder order tool")
    commands = parser.add_subparsers(dest="command", required=True)
    quote = commands.add_parser("quote", help="price an order file and print the invoice")
    quote.add_argument("order", type=Path)
    quote.add_argument("--catalog", type=Path, default=DEFAULT_CATALOG)
    quote.add_argument("--rates", type=Path, default=DEFAULT_RATES)
    rates = commands.add_parser("rates", help="print the rate card")
    rates.add_argument("--rates", type=Path, default=DEFAULT_RATES)
    find = commands.add_parser("find", help="search the catalog")
    find.add_argument("words", nargs="+")
    find.add_argument("--catalog", type=Path, default=DEFAULT_CATALOG)
    return parser


def main(argv=None, out=None, err=None):
    out = out or sys.stdout
    err = err or sys.stderr
    args = _parser().parse_args(argv)
    try:
        if args.command == "rates":
            out.write(RateCard.load(args.rates).describe() + "\n")
        elif args.command == "find":
            for product in Catalog.load(args.catalog).search(" ".join(args.words)):
                out.write("{:<20} {:>8}  {}\n".format(product.sku, str(product.price), product.name))
        else:
            checkout = Checkout(Catalog.load(args.catalog), RateCard.load(args.rates))
            order = Order.from_text(args.order.read_text(encoding="utf-8"))
            out.write(checkout.invoice(order).render())
    except _ERRORS as error:
        message = error.args[0] if isinstance(error, KeyError) and error.args else error
        err.write("larder: {}\n".format(message))
        return 1
    return 0
