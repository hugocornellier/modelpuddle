"""Banded tables.

A banded table maps a measured value, such as a parcel weight, to one of a
few bands. Each band is written with its upper limit, the way carriers
print their price lists:

    up to 2 kg   4.90
    up to 5 kg   6.90
    up to 10 kg  9.90

Limits must be strictly increasing. The first band starts at zero.
"""

import bisect


class BandError(ValueError):
    """A table is malformed or a value is outside every band."""


class Band:
    """One row of a banded table."""

    __slots__ = ("limit", "value", "label", "index")

    def __init__(self, limit, value, label, index):
        self.limit = limit
        self.value = value
        self.label = label
        self.index = index

    def __repr__(self):
        return "Band({!r}, {!r})".format(self.label, self.value)


class BandTable:
    """Bands ordered by their upper limit."""

    def __init__(self, rows, name="table"):
        """rows is a list of (limit, value, label) tuples in increasing order."""
        self.name = name
        self._bands = []
        self._limits = []
        previous = None
        for index, (limit, value, label) in enumerate(rows):
            if limit <= 0:
                raise BandError("{}: limits must be positive".format(name))
            if previous is not None and limit <= previous:
                raise BandError("{}: limits must increase ({} after {})".format(name, label, previous))
            self._bands.append(Band(limit, value, label, index))
            self._limits.append(limit)
            previous = limit
        if not self._bands:
            raise BandError("{}: no bands".format(name))

    def __len__(self):
        return len(self._bands)

    def __iter__(self):
        return iter(self._bands)

    @property
    def highest_limit(self):
        return self._limits[-1]

    def band_for(self, value):
        """Return the Band that value falls into."""
        if value < 0:
            raise BandError("{}: negative value {}".format(self.name, value))
        position = bisect.bisect_right(self._limits, value)
        if position == len(self._bands):
            raise BandError("{}: {} is above the last band ({})".format(self.name, value, self._bands[-1].label))
        return self._bands[position]

    def value_for(self, value):
        return self.band_for(value).value

    def next_band(self, band):
        """The band after band, or None for the last one."""
        if band.index + 1 < len(self._bands):
            return self._bands[band.index + 1]
        return None
