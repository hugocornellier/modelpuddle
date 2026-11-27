"""Promotion codes.

A code either takes a percentage off the goods, takes a fixed amount off
the goods when they reach a minimum value, or makes domestic shipping free
when the goods (after other discounts) reach a minimum value. Only one code
of each kind can be used on an order. Codes never reduce shipping in any
other way and never make the goods cost less than zero.
"""

from .money import Money, MoneyError


class DiscountError(ValueError):
    """A code is unknown or cannot be combined."""


class Promotion:
    __slots__ = ("code", "kind", "amount", "minimum", "description")

    def __init__(self, code, kind, amount, minimum, description):
        self.code = code
        self.kind = kind
        self.amount = amount
        self.minimum = minimum
        self.description = description

    def __repr__(self):
        return "Promotion({!r})".format(self.code)


PROMOTIONS = {
    p.code: p
    for p in (
        Promotion("WELCOME10", "percent", "10", Money(0), "10% off your first order"),
        Promotion("SPRING15", "percent", "15", Money("60.00"), "15% off orders from €60"),
        Promotion("SAVE5", "fixed", Money("5.00"), Money("40.00"), "€5 off orders from €40"),
        Promotion("FREESHIP", "shipping", None, Money("50.00"), "free domestic shipping from €50"),
    )
}


class Applied:
    """The result of applying codes to an order."""

    def __init__(self):
        self.goods_discounts = []
        self.free_shipping = False
        self.used = []

    @property
    def goods_discount(self):
        result = Money.zero()
        for _, amount in self.goods_discounts:
            result = result + amount
        return result


def lookup(code):
    try:
        return PROMOTIONS[code.strip().upper()]
    except KeyError:
        raise DiscountError("unknown code " + code.strip().upper()) from None


def apply_codes(codes, goods_total, zone):
    """Work out the discounts for codes on goods worth goods_total in zone."""
    applied = Applied()
    promotions = [lookup(code) for code in codes]
    kinds = [p.kind for p in promotions]
    for kind in set(kinds):
        if kinds.count(kind) > 1:
            raise DiscountError("only one {} code per order".format(kind))
    remaining = goods_total
    # Percentages first, then fixed amounts, then shipping, whatever order the codes came in.
    for kind in ("percent", "fixed", "shipping"):
        for promotion in promotions:
            if promotion.kind != kind:
                continue
            if goods_total < promotion.minimum:
                raise DiscountError("{} needs goods worth at least {}".format(promotion.code, promotion.minimum))
            if kind == "percent":
                amount = remaining.percent(promotion.amount)
            elif kind == "fixed":
                amount = promotion.amount if promotion.amount <= remaining else remaining
            else:
                if zone != "domestic":
                    raise DiscountError(promotion.code + " is for domestic orders only")
                if remaining < promotion.minimum:
                    raise DiscountError("{} needs goods worth at least {} after discounts".format(promotion.code, promotion.minimum))
                applied.free_shipping = True
                applied.used.append(promotion)
                continue
            remaining = remaining - amount
            applied.goods_discounts.append((promotion.description, amount))
            applied.used.append(promotion)
    return applied


def spread(discount, gross_by_class):
    """Split a goods discount over tax classes in proportion to their value.

    gross_by_class maps tax class to gross Money. Returns the same mapping
    with the discount taken off.
    """
    if not discount:
        return dict(gross_by_class)
    classes = list(gross_by_class)
    try:
        shares = discount.allocate([gross_by_class[c].amount for c in classes])
    except MoneyError:
        return dict(gross_by_class)
    return {c: gross_by_class[c] - share for c, share in zip(classes, shares)}
