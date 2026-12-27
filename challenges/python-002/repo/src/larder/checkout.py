"""Checkout: from an order to an invoice.

    checkout = Checkout(Catalog.load())
    invoice = checkout.invoice(Order.from_text(text))
    print(invoice.render())

Stock is checked but not reserved here; the shop front reserves it when
the customer pays.
"""

from . import discounts, shipping, tax
from .catalog import Catalog
from .invoice import Invoice, InvoiceLine
from .money import Money
from .rates import RateCard
from .zones import zone_for


class StockError(ValueError):
    """The order asks for more than is in stock."""


class Checkout:
    def __init__(self, catalog=None, rates=None):
        self.catalog = catalog if catalog is not None else Catalog.load()
        self.rates = rates if rates is not None else RateCard.load()

    def check_stock(self, order):
        short = []
        for line in order.lines:
            product = self.catalog.get(line.sku)
            if product.stock is not None and line.quantity > product.stock:
                short.append("{} (only {} left)".format(product.sku, product.stock))
        if short:
            raise StockError("not enough stock: " + ", ".join(short))

    def goods_lines(self, order):
        lines = []
        for line in order.lines:
            product = self.catalog.get(line.sku)
            lines.append(InvoiceLine(product.name, line.quantity, product.price, product.price * line.quantity))
        return lines

    def shipping_quote(self, order):
        return shipping.quote(order.items(self.catalog), order.ship_to, self.rates)

    def invoice(self, order):
        self.check_stock(order)
        zone = zone_for(order.ship_to)
        goods = self.goods_lines(order)
        goods_total = Money.zero()
        for line in goods:
            goods_total = goods_total + line.amount
        applied = discounts.apply_codes(order.codes, goods_total, zone)
        quote = self.shipping_quote(order)
        by_class = {}
        for line in order.lines:
            product = self.catalog.get(line.sku)
            by_class[product.tax_class] = by_class.get(product.tax_class, Money.zero()) + product.price * line.quantity
        after_discount = discounts.spread(applied.goods_discount, by_class)
        shipping_paid = Money.zero() if applied.free_shipping else quote.total
        vat_lines = tax.breakdown(order.ship_to.country, list(after_discount.items()), shipping_paid)
        return Invoice(
            order=order,
            goods=goods,
            discounts=applied.goods_discounts,
            quote=quote,
            free_shipping=applied.free_shipping,
            vat_lines=vat_lines,
            weight=order.total_weight(self.catalog),
        )
