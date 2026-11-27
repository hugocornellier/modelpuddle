"""Packing an order into parcels.

The warehouse packs by first fit, heaviest item first: each item goes into
the first open parcel it fits in, otherwise a new parcel is opened. A
parcel may weigh at most the rate card's maximum. Fragile items are packed
on their own with extra padding, so they never share a parcel.

Packaging material is not weighed; the carrier's bands already allow for it.
"""


class PackingError(ValueError):
    """The order cannot be packed."""


class Parcel:
    """Items packed together, and their weight in kilograms."""

    def __init__(self, number, fragile=False):
        self.number = number
        self.fragile = fragile
        self.items = []
        self.weight = 0.0

    def __repr__(self):
        return "Parcel({}, {} items, {!r} kg)".format(self.number, len(self.items), self.weight)

    def add(self, product):
        self.items.append(product)
        self.weight = self.weight + product.weight

    def fits(self, product, max_weight):
        return not self.fragile and self.weight + product.weight <= max_weight

    @property
    def longest_side(self):
        sides = [p.size.longest for p in self.items if p.size is not None]
        return max(sides) if sides else 0.0

    def contents(self):
        """(sku, name, quantity) for each product in the parcel, in packing order."""
        counts = {}
        names = {}
        for product in self.items:
            counts[product.sku] = counts.get(product.sku, 0) + 1
            names[product.sku] = product.name
        return [(sku, names[sku], count) for sku, count in counts.items()]


def packing_order(items):
    """Heaviest first; equal weights by SKU so the result never depends on input order."""
    return sorted(items, key=lambda product: (-product.weight, product.sku))


def pack(items, max_weight):
    """Split items (one Product per unit) into a list of Parcels."""
    if not items:
        raise PackingError("nothing to pack")
    parcels = []
    for product in packing_order(items):
        if product.weight > max_weight:
            raise PackingError("{} is too heavy to ship ({} kg)".format(product.sku, product.weight))
        if product.fragile:
            parcel = Parcel(len(parcels) + 1, fragile=True)
            parcel.add(product)
            parcels.append(parcel)
            continue
        for parcel in parcels:
            if parcel.fits(product, max_weight):
                parcel.add(product)
                break
        else:
            parcel = Parcel(len(parcels) + 1)
            parcel.add(product)
            parcels.append(parcel)
    return parcels
