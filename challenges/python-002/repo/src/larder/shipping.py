"""Shipping prices.

Each parcel is priced on its own: the zone's weight band, plus the remote
area surcharge, fragile handling and the oversize surcharge where they
apply. The shipping total is the sum over all parcels.
"""

from .money import total
from .packing import pack
from .zones import is_remote, zone_for


class ParcelPrice:
    """The price of one parcel and what it is made of."""

    def __init__(self, parcel, band, charges):
        self.parcel = parcel
        self.band = band
        self.charges = charges

    def __repr__(self):
        return "ParcelPrice({}, {}, {})".format(self.parcel.number, self.band.label, self.price)

    @property
    def price(self):
        return total(amount for _, amount in self.charges)


class ShippingQuote:
    """Prices for every parcel of an order."""

    def __init__(self, zone, parcels):
        self.zone = zone
        self.parcels = parcels

    def __len__(self):
        return len(self.parcels)

    @property
    def total(self):
        return total(parcel.price for parcel in self.parcels)

    def lines(self):
        """One printable line per parcel."""
        out = []
        for priced in self.parcels:
            extras = [name for name, _ in priced.charges[1:]]
            text = "Parcel {} ({}, {})".format(priced.parcel.number, self.zone, priced.band.label)
            if extras:
                text += " + " + ", ".join(extras)
            out.append((text, priced.price))
        return out


def price_parcel(parcel, zone, remote, rates):
    band = rates.band(zone, parcel.weight)
    charges = [("postage", band.value)]
    if remote:
        charges.append(("remote area", rates.remote_surcharge))
    if parcel.fragile:
        charges.append(("fragile", rates.fragile_handling))
    if parcel.longest_side >= rates.oversize_from:
        charges.append(("oversize", rates.oversize_surcharge))
    return ParcelPrice(parcel, band, charges)


def quote(items, address, rates):
    """Pack items for address and price every parcel."""
    zone = zone_for(address)
    remote = is_remote(address)
    parcels = pack(items, rates.max_parcel)
    return ShippingQuote(zone, [price_parcel(parcel, zone, remote, rates) for parcel in parcels])
