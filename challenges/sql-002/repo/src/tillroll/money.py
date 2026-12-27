"""Money is kept in integer cents everywhere; these helpers only format it."""

from __future__ import annotations


def format_cents(cents: int, symbol: str = "") -> str:
    """1234567 -> '12,345.67'; negative amounts get a leading minus."""
    sign = "-" if cents < 0 else ""
    whole, part = divmod(abs(int(cents)), 100)
    digits = str(whole)
    groups = []
    while len(digits) > 3:
        groups.insert(0, digits[-3:])
        digits = digits[:-3]
    groups.insert(0, digits)
    return "%s%s%s.%02d" % (sign, symbol, ",".join(groups), part)


def parse_amount(text: str) -> int:
    """'12.5' -> 1250. Accepts an optional minus and thousands commas."""
    cleaned = text.strip().replace(",", "")
    negative = cleaned.startswith("-")
    if negative:
        cleaned = cleaned[1:]
    whole, _, part = cleaned.partition(".")
    if not whole.isdigit() or (part and not part.isdigit()) or len(part) > 2:
        raise ValueError("not an amount: " + repr(text))
    cents = int(whole) * 100 + int(part.ljust(2, "0") or "0")
    return -cents if negative else cents


def share(part: int, whole: int) -> str:
    """Percentage of whole, one decimal, for report footers."""
    if whole == 0:
        return "-"
    return "%.1f%%" % (100.0 * part / whole)
