"""VAT.

All prices include VAT. The shop charges the VAT of the destination country
inside the EU (one-stop shop scheme) and no VAT on exports outside it.
Shipping is taxed at the same rate as the goods it carries; when an order
mixes rates, the shipping VAT is split in proportion to the goods' values.
"""

from .money import Money, total
from .zones import EU_COUNTRIES, HOME_COUNTRY

# Standard and reduced (food) rates in percent.
RATES = {
    "AT": ("20", "10"), "BE": ("21", "6"), "BG": ("20", "9"), "CY": ("19", "5"),
    "CZ": ("21", "12"), "DE": ("19", "7"), "DK": ("25", "25"), "EE": ("22", "9"),
    "ES": ("21", "10"), "FI": ("25.5", "14"), "FR": ("20", "5.5"), "GR": ("24", "13"),
    "HR": ("25", "5"), "HU": ("27", "5"), "IE": ("23", "0"), "IT": ("22", "10"),
    "LT": ("21", "9"), "LU": ("17", "3"), "LV": ("21", "12"), "MT": ("18", "5"),
    "NL": ("21", "9"), "PL": ("23", "5"), "PT": ("23", "6"), "RO": ("19", "9"),
    "SE": ("25", "12"), "SI": ("22", "9.5"), "SK": ("23", "10"),
}


def rate(country, tax_class):
    """VAT percent as a string for a tax class in country; '0' outside the EU."""
    if country != HOME_COUNTRY and country not in EU_COUNTRIES:
        return "0"
    standard, reduced = RATES[country]
    return standard if tax_class == "standard" else reduced


class VatLine:
    __slots__ = ("rate", "gross", "vat")

    def __init__(self, rate, gross, vat):
        self.rate = rate
        self.gross = gross
        self.vat = vat

    def __repr__(self):
        return "VatLine({}%, {}, {})".format(self.rate, self.gross, self.vat)


def breakdown(country, goods, shipping):
    """VAT lines for goods and shipping.

    goods is a list of (tax_class, gross Money) pairs, after discounts.
    shipping is the gross shipping total. Returns VatLines by rate, highest
    rate first; an export gets a single 0% line.
    """
    by_rate = {}
    for tax_class, gross in goods:
        key = rate(country, tax_class)
        by_rate[key] = by_rate.get(key, Money.zero()) + gross
    if shipping and by_rate:
        rates = sorted(by_rate, key=lambda r: (-float(r), r))
        weights = [by_rate[r].amount for r in rates]
        if sum(weights) > 0:
            for key, share in zip(rates, shipping.allocate(weights)):
                by_rate[key] = by_rate[key] + share
        else:
            by_rate[rates[0]] = by_rate[rates[0]] + shipping
    lines = []
    for key in sorted(by_rate, key=lambda r: (-float(r), r)):
        gross = by_rate[key]
        lines.append(VatLine(key, gross, gross.included_tax(key)))
    return lines


def total_vat(lines):
    return total(line.vat for line in lines)
