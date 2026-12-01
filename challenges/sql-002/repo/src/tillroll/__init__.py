"""Tillroll: sales reports for a small chain of shops.

The tills in every shop write to one SQLite database (see schema.sql at the
repository root). Times are stored in UTC and each shop records its own UTC
offset, so reports that talk about "a day" mean the shop's local day.
"""

__version__ = "1.4.2"
