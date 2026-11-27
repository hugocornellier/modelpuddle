"""The carrier rate card.

The rate card is a small text file (see data/rates.txt). It has general
settings, then one section per zone listing the weight bands:

    max parcel: 20 kg
    remote surcharge: 2.50
    fragile handling: 1.50
    oversize surcharge: 6.00
    oversize from: 100 cm

    [domestic]
    up to 2 kg: 4.90
    up to 5 kg: 6.90

Every zone must have a band that reaches the maximum parcel weight.
Prices include VAT.
"""

import re
from pathlib import Path

from .money import Money, MoneyError
from .tiers import BandError, BandTable
from .units import UnitError, format_weight, parse_weight

DEFAULT_RATES = Path(__file__).with_name("data") / "rates.txt"
ZONES = ("domestic", "eu", "world")
ZONE_TITLES = {"domestic": "Germany", "eu": "European Union", "world": "Rest of the world"}
_SECTION = re.compile(r"\[(?P<zone>[a-z]+)\]")
_BAND = re.compile(r"up\s+to\s+(?P<weight>[^:]+):\s*(?P<price>\S+)", re.IGNORECASE)
_SETTING = re.compile(r"(?P<key>[a-z][a-z ]*[a-z])\s*:\s*(?P<value>.+)")
_SETTINGS = {
    "max parcel": "weight",
    "remote surcharge": "money",
    "fragile handling": "money",
    "oversize surcharge": "money",
    "oversize from": "length",
}


class RateCardError(ValueError):
    """The rate card file is not valid."""


class RateCard:
    """Weight bands per zone plus the carrier's surcharges."""

    def __init__(self, tables, max_parcel, remote_surcharge, fragile_handling, oversize_surcharge, oversize_from):
        self.tables = tables
        self.max_parcel = max_parcel
        self.remote_surcharge = remote_surcharge
        self.fragile_handling = fragile_handling
        self.oversize_surcharge = oversize_surcharge
        self.oversize_from = oversize_from
        for zone in ZONES:
            if zone not in tables:
                raise RateCardError("no prices for zone " + zone)
            if tables[zone].highest_limit < max_parcel:
                raise RateCardError("zone {} has no band for a full {} parcel".format(zone, format_weight(max_parcel)))

    def table(self, zone):
        try:
            return self.tables[zone]
        except KeyError:
            raise RateCardError("unknown zone " + repr(zone)) from None

    def band(self, zone, weight):
        """The weight band for a parcel of weight kilograms in zone."""
        return self.table(zone).band_for(weight)

    def describe(self):
        """The rate card as printed for customers."""
        lines = []
        for zone in ZONES:
            lines.append(ZONE_TITLES[zone])
            for band in self.tables[zone]:
                lines.append("  {:<12} {:>8}".format(band.label, str(band.value)))
        lines.append("Remote areas: +{} per parcel".format(self.remote_surcharge))
        lines.append("Fragile items: +{} per parcel".format(self.fragile_handling))
        lines.append("Oversize (from {:g} cm): +{} per parcel".format(self.oversize_from, self.oversize_surcharge))
        return "\n".join(lines)

    @classmethod
    def from_text(cls, text):
        settings = {}
        rows = {}
        zone = None
        for number, raw in enumerate(text.splitlines(), 1):
            line = raw.split("#", 1)[0].strip()
            if not line:
                continue
            try:
                zone = cls._read_line(line, zone, settings, rows)
            except (MoneyError, UnitError, ValueError) as error:
                raise RateCardError("line {}: {}".format(number, error)) from None
        missing = [key for key in _SETTINGS if key not in settings]
        if missing:
            raise RateCardError("missing settings: " + ", ".join(missing))
        tables = {}
        for name, zone_rows in rows.items():
            try:
                tables[name] = BandTable(zone_rows, name=name)
            except BandError as error:
                raise RateCardError(str(error)) from None
        return cls(
            tables,
            max_parcel=settings["max parcel"],
            remote_surcharge=settings["remote surcharge"],
            fragile_handling=settings["fragile handling"],
            oversize_surcharge=settings["oversize surcharge"],
            oversize_from=settings["oversize from"],
        )

    @staticmethod
    def _read_line(line, zone, settings, rows):
        match = _SECTION.fullmatch(line)
        if match:
            zone = match.group("zone")
            if zone not in ZONES:
                raise ValueError("unknown zone " + repr(zone))
            if zone in rows:
                raise ValueError("zone {} is listed twice".format(zone))
            rows[zone] = []
            return zone
        match = _BAND.fullmatch(line)
        if match:
            if zone is None:
                raise ValueError("a band must be inside a [zone] section")
            label = "up to " + " ".join(match.group("weight").split())
            limit = parse_weight(match.group("weight"))
            price = Money(match.group("price"))
            if price <= 0:
                raise ValueError("prices must be positive")
            rows[zone].append((limit, price, label))
            return zone
        match = _SETTING.fullmatch(line)
        if match and zone is None:
            key = " ".join(match.group("key").lower().split())
            if key not in _SETTINGS:
                raise ValueError("unknown setting " + repr(key))
            if key in settings:
                raise ValueError(key + " is given twice")
            settings[key] = _setting(_SETTINGS[key], match.group("value").strip())
            return zone
        raise ValueError("cannot read " + repr(line))

    @classmethod
    def load(cls, path=DEFAULT_RATES):
        return cls.from_text(Path(path).read_text(encoding="utf-8"))


def _setting(kind, value):
    if kind == "weight":
        return parse_weight(value)
    if kind == "money":
        return Money(value)
    value = value.lower()
    if value.endswith("cm"):
        value = value[:-2]
    length = float(value)
    if length <= 0:
        raise ValueError("lengths must be positive")
    return length
