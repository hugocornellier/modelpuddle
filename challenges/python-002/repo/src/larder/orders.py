"""Orders and the order file format.

An order file names the delivery address, optional promotion codes and one
line per product:

    # comments and blank lines are ignored
    ship to: DE 10115
    code: WELCOME10
    2 x TEA-SEN-250
    HONEY-ACACIA-500          (quantity 1)
    3x RICE-ARBORIO-1000

The same product may appear on several lines; the quantities are added.
"""

import re

from .zones import normalise_country, normalise_postcode

MAX_QUANTITY = 99
_LINE = re.compile(r"(?:(?P<quantity>\d+)\s*[x×]\s*)?(?P<sku>[A-Za-z0-9][A-Za-z0-9-]*)")
_SHIP_TO = re.compile(r"ship\s+to\s*:\s*(?P<country>[A-Za-z]{2})(?:\s+(?P<postcode>[A-Za-z0-9 -]+))?", re.IGNORECASE)
_CODE = re.compile(r"codes?\s*:\s*(?P<codes>.+)", re.IGNORECASE)


class OrderError(ValueError):
    """The order cannot be read or is incomplete."""


class Address:
    """Where an order goes. Only the country and postcode matter for pricing."""

    __slots__ = ("country", "postcode")

    def __init__(self, country, postcode=""):
        self.country = normalise_country(country)
        self.postcode = normalise_postcode(postcode)

    def __repr__(self):
        return "Address({!r}, {!r})".format(self.country, self.postcode)

    def __eq__(self, other):
        return isinstance(other, Address) and (self.country, self.postcode) == (other.country, other.postcode)

    def __hash__(self):
        return hash((self.country, self.postcode))


class OrderLine:
    """A product code and how many of it."""

    __slots__ = ("sku", "quantity")

    def __init__(self, sku, quantity=1):
        if not isinstance(quantity, int) or isinstance(quantity, bool):
            raise OrderError("quantity must be a whole number")
        if not 1 <= quantity <= MAX_QUANTITY:
            raise OrderError("quantity must be between 1 and {}".format(MAX_QUANTITY))
        self.sku = sku.strip().upper()
        self.quantity = quantity

    def __repr__(self):
        return "OrderLine({!r}, {})".format(self.sku, self.quantity)


class Order:
    """Order lines, a delivery address and promotion codes."""

    def __init__(self, lines, ship_to, codes=()):
        if not isinstance(ship_to, Address):
            raise OrderError("ship_to must be an Address")
        merged = {}
        for line in lines:
            if isinstance(line, tuple):
                line = OrderLine(*line)
            merged[line.sku] = merged.get(line.sku, 0) + line.quantity
        if not merged:
            raise OrderError("the order has no products")
        for sku, quantity in merged.items():
            if quantity > MAX_QUANTITY:
                raise OrderError("at most {} of {}".format(MAX_QUANTITY, sku))
        self.lines = [OrderLine(sku, quantity) for sku, quantity in merged.items()]
        self.ship_to = ship_to
        self.codes = [code.strip().upper() for code in codes if code.strip()]

    def __repr__(self):
        return "Order({!r}, {!r}, codes={!r})".format(self.lines, self.ship_to, self.codes)

    def items(self, catalog):
        """Every single item to send, one Product per unit, in line order."""
        units = []
        for line in self.lines:
            product = catalog.get(line.sku)
            units.extend([product] * line.quantity)
        return units

    def total_weight(self, catalog):
        """Weight of all goods in the order, in kilograms."""
        return sum((product.weight for product in self.items(catalog)), 0.0)

    @classmethod
    def from_text(cls, text):
        lines = []
        codes = []
        ship_to = None
        for number, raw in enumerate(text.splitlines(), 1):
            line = raw.split("#", 1)[0].strip()
            if not line:
                continue
            match = _SHIP_TO.fullmatch(line)
            if match:
                if ship_to is not None:
                    raise OrderError("line {}: the address is given twice".format(number))
                ship_to = Address(match.group("country"), match.group("postcode") or "")
                continue
            match = _CODE.fullmatch(line)
            if match:
                codes.extend(re.split(r"[\s,]+", match.group("codes")))
                continue
            match = _LINE.fullmatch(line)
            if match is None:
                raise OrderError("line {}: cannot read {!r}".format(number, raw.strip()))
            quantity = int(match.group("quantity") or 1)
            try:
                lines.append(OrderLine(match.group("sku"), quantity))
            except OrderError as error:
                raise OrderError("line {}: {}".format(number, error)) from None
        if ship_to is None:
            raise OrderError("the order has no 'ship to:' line")
        return cls(lines, ship_to, codes)
