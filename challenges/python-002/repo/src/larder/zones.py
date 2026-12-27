"""Delivery zones.

The shop ships from Germany. The carrier prices three zones: domestic
(Germany), eu (the rest of the EU) and world (everywhere else it delivers
to). A few German postcodes are islands and other remote areas that carry
a surcharge per parcel.
"""

HOME_COUNTRY = "DE"

EU_COUNTRIES = frozenset(
    "AT BE BG CY CZ DK EE ES FI FR GR HR HU IE IT LT LU LV MT NL PL PT RO SE SI SK".split()
)

# Countries the carrier does not deliver to from this account.
NOT_SERVED = frozenset("AQ KP".split())

# Postcode prefixes of the remote areas in the home country.
REMOTE_PREFIXES = ("18565", "25845", "25846", "25847", "25849", "25859", "25863", "25869", "25938", "25946", "25992", "25996", "25997", "25999", "26465", "26474", "26486", "26548", "26571", "26579", "26757", "27498")

# Old or informal names customers type for countries.
ALIASES = {"UK": "GB", "EL": "GR", "D": "DE", "A": "AT", "CH-LI": "LI"}


class ZoneError(ValueError):
    """The address cannot be delivered to."""


def normalise_country(country):
    code = (country or "").strip().upper()
    code = ALIASES.get(code, code)
    if len(code) != 2 or not code.isalpha():
        raise ZoneError("country must be a two-letter code, not " + repr(country))
    return code


def normalise_postcode(postcode):
    return " ".join((postcode or "").upper().split())


def zone_for(address):
    """Return 'domestic', 'eu' or 'world' for an Address."""
    if address.country in NOT_SERVED:
        raise ZoneError("no delivery to " + address.country)
    if address.country == HOME_COUNTRY:
        return "domestic"
    if address.country in EU_COUNTRIES:
        return "eu"
    return "world"


def is_remote(address):
    """True for home-country postcodes the carrier charges extra for."""
    if address.country != HOME_COUNTRY:
        return False
    postcode = address.postcode.replace(" ", "")
    return postcode.startswith(REMOTE_PREFIXES)
