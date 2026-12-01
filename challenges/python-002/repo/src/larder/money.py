"""Euro amounts.

Every amount is a Decimal rounded to the cent with ROUND_HALF_UP, which is
what the accountant expects on printed invoices. Amounts are immutable and
compare by value.
"""

from decimal import ROUND_HALF_UP, Decimal, InvalidOperation

CENT = Decimal("0.01")
SYMBOL = "€"


class MoneyError(ValueError):
    """An amount could not be read or combined."""


def _to_decimal(value):
    if isinstance(value, Money):
        return value.amount
    if isinstance(value, Decimal):
        return value
    if isinstance(value, bool):
        raise MoneyError("a boolean is not an amount")
    if isinstance(value, int):
        return Decimal(value)
    if isinstance(value, str):
        text = value.strip().replace(SYMBOL, "").replace("EUR", "").strip()
        text = text.replace(" ", "")
        if text.count(",") == 1 and "." not in text:
            text = text.replace(",", ".")
        try:
            return Decimal(text)
        except InvalidOperation:
            raise MoneyError("not an amount: " + repr(value)) from None
    if isinstance(value, float):
        raise MoneyError("use a string or Decimal for amounts, not float")
    raise MoneyError("not an amount: " + repr(value))


class Money:
    """An amount in euros."""

    __slots__ = ("_amount",)

    def __init__(self, value=0):
        amount = _to_decimal(value)
        if not amount.is_finite():
            raise MoneyError("amounts must be finite")
        self._amount = amount.quantize(CENT, rounding=ROUND_HALF_UP)

    @classmethod
    def zero(cls):
        return cls(0)

    @property
    def amount(self):
        return self._amount

    @property
    def cents(self):
        return int(self._amount * 100)

    def __repr__(self):
        return "Money(" + repr(str(self._amount)) + ")"

    def __str__(self):
        sign = "-" if self._amount < 0 else ""
        whole, _, fraction = str(abs(self._amount)).partition(".")
        groups = []
        while len(whole) > 3:
            groups.insert(0, whole[-3:])
            whole = whole[:-3]
        groups.insert(0, whole)
        return sign + SYMBOL + ",".join(groups) + "." + (fraction or "00")

    def __hash__(self):
        return hash(self._amount)

    def __eq__(self, other):
        if isinstance(other, Money):
            return self._amount == other._amount
        return NotImplemented

    def __lt__(self, other):
        return self._amount < _to_decimal(other)

    def __le__(self, other):
        return self._amount <= _to_decimal(other)

    def __gt__(self, other):
        return self._amount > _to_decimal(other)

    def __ge__(self, other):
        return self._amount >= _to_decimal(other)

    def __bool__(self):
        return self._amount != 0

    def __add__(self, other):
        if isinstance(other, int) and other == 0:
            return self
        if not isinstance(other, Money):
            return NotImplemented
        return Money(self._amount + other._amount)

    __radd__ = __add__

    def __sub__(self, other):
        if not isinstance(other, Money):
            return NotImplemented
        return Money(self._amount - other._amount)

    def __neg__(self):
        return Money(-self._amount)

    def __mul__(self, factor):
        if isinstance(factor, Money) or isinstance(factor, float):
            raise MoneyError("multiply amounts by an int or Decimal")
        return Money(self._amount * _to_decimal(factor))

    __rmul__ = __mul__

    def percent(self, rate):
        """Return rate percent of this amount, rounded to the cent."""
        return Money(self._amount * _to_decimal(rate) / 100)

    def included_tax(self, rate):
        """Return the VAT contained in this gross amount at rate percent."""
        rate = _to_decimal(rate)
        return Money(self._amount * rate / (100 + rate))

    def allocate(self, weights):
        """Split this amount in proportion to weights without losing a cent.

        Leftover cents go to the largest shares first, then to the earliest.
        """
        weights = [_to_decimal(w) for w in weights]
        if not weights or any(w < 0 for w in weights) or sum(weights) == 0:
            raise MoneyError("allocation needs positive weights")
        total = sum(weights)
        cents = self.cents
        shares = [cents * w / total for w in weights]
        floors = [int(s) for s in shares]
        left = cents - sum(floors)
        order = sorted(range(len(shares)), key=lambda i: (-(shares[i] - floors[i]), i))
        for i in order[:left]:
            floors[i] += 1
        return [Money(Decimal(c) / 100) for c in floors]


def total(amounts):
    """Add up amounts; an empty list is zero."""
    result = Money.zero()
    for amount in amounts:
        result = result + amount
    return result
