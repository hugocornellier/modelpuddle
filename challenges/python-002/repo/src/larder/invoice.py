"""Invoices.

An invoice lists the goods, any discounts, one shipping line per parcel,
the total to pay and the VAT included in it. render() prints it the way it
goes into the parcel and the customer's e-mail.
"""

from .money import Money, total
from .tax import total_vat
from .units import format_weight

WIDTH = 56


class InvoiceLine:
    __slots__ = ("text", "quantity", "unit_price", "amount")

    def __init__(self, text, quantity, unit_price, amount):
        self.text = text
        self.quantity = quantity
        self.unit_price = unit_price
        self.amount = amount

    def __repr__(self):
        return "InvoiceLine({!r}, {})".format(self.text, self.amount)


class Invoice:
    """Everything that is printed on an invoice, already worked out."""

    def __init__(self, order, goods, discounts, quote, free_shipping, vat_lines, weight):
        self.order = order
        self.goods = goods
        self.discounts = discounts
        self.quote = quote
        self.free_shipping = free_shipping
        self.vat_lines = vat_lines
        self.weight = weight

    @property
    def parcels(self):
        """The packed parcels, in packing order."""
        return [priced.parcel for priced in self.quote.parcels]

    @property
    def goods_total(self):
        return total(line.amount for line in self.goods)

    @property
    def discount_total(self):
        return total(amount for _, amount in self.discounts)

    @property
    def postage(self):
        """What the carrier charges for all parcels."""
        return self.quote.total

    @property
    def shipping(self):
        """What the customer pays for shipping."""
        return Money.zero() if self.free_shipping else self.quote.total

    @property
    def total(self):
        return self.goods_total - self.discount_total + self.shipping

    @property
    def vat(self):
        return total_vat(self.vat_lines)

    def render(self):
        rows = []
        rule = "-" * WIDTH

        def row(left, right=""):
            right = str(right)
            space = max(1, WIDTH - len(left) - len(right))
            rows.append(left + " " * space + right)

        address = self.order.ship_to
        rows.append("LARDER  order invoice")
        rows.append("Ship to: {} {}".format(address.country, address.postcode).rstrip())
        rows.append(rule)
        for line in self.goods:
            row("{} x {}".format(line.quantity, line.text)[: WIDTH - 12], line.amount)
        for text, amount in self.discounts:
            row(text[: WIDTH - 12], -amount)
        rows.append(rule)
        for text, price in self.quote.lines():
            row(text[: WIDTH - 12], price)
        if self.free_shipping:
            row("Free shipping", -self.postage)
        rows.append(rule)
        row("Total", self.total)
        for line in self.vat_lines:
            row("  incl. VAT {}% on {}".format(line.rate, line.gross), line.vat)
        rows.append("Parcels: {}, total weight {}".format(len(self.quote), format_weight(self.weight)))
        return "\n".join(rows) + "\n"
