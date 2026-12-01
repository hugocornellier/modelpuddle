"""Weights and parcel sizes as they are written in the catalog and rate card.

Weights are written with a unit, for example "750 g", "1.2 kg" or "2kg".
A comma may be used as the decimal mark ("0,75 kg"). Internally every
weight is a number of kilograms.

Sizes are written as length x width x height in centimetres, for example
"30x20x12" or "30 x 20 x 12 cm".
"""

import re

_WEIGHT = re.compile(r"(?P<number>\d+(?:[.,]\d+)?)\s*(?P<unit>kg|g)")
_SIZE = re.compile(r"(\d+(?:\.\d+)?)\s*x\s*(\d+(?:\.\d+)?)\s*x\s*(\d+(?:\.\d+)?)(?:\s*cm)?")

# Kilograms per unit.
_KILOGRAMS = {"g": 0.001, "kg": 1.0}


class UnitError(ValueError):
    """A weight or size could not be read."""


def parse_weight(text):
    """Return the weight written in text, in kilograms."""
    if not isinstance(text, str):
        raise UnitError("weights are written as text, for example '750 g'")
    match = _WEIGHT.fullmatch(text.strip().lower())
    if match is None:
        raise UnitError("not a weight: " + repr(text))
    number = float(match.group("number").replace(",", "."))
    return number * _KILOGRAMS[match.group("unit")]


def format_weight(kilograms):
    """Format a weight for people: grams below 1 kg, else kilograms."""
    if kilograms < 1:
        return "{:.0f} g".format(kilograms * 1000)
    text = "{:.3f}".format(kilograms).rstrip("0").rstrip(".")
    return text + " kg"


class Size:
    """Outer size of a product in centimetres, longest side first."""

    __slots__ = ("sides",)

    def __init__(self, length, width, height):
        sides = sorted((float(length), float(width), float(height)), reverse=True)
        if any(side <= 0 for side in sides):
            raise UnitError("sizes must be positive")
        self.sides = tuple(sides)

    def __repr__(self):
        return "Size({:g}, {:g}, {:g})".format(*self.sides)

    def __eq__(self, other):
        return isinstance(other, Size) and self.sides == other.sides

    def __hash__(self):
        return hash(self.sides)

    @property
    def longest(self):
        return self.sides[0]

    @property
    def girth(self):
        """Longest side plus twice the other two, as carriers measure it."""
        return self.sides[0] + 2 * (self.sides[1] + self.sides[2])


def parse_size(text):
    """Return the Size written in text, or None for an empty field."""
    text = (text or "").strip().lower()
    if not text:
        return None
    match = _SIZE.fullmatch(text)
    if match is None:
        raise UnitError("not a size: " + repr(text))
    return Size(*match.groups())
