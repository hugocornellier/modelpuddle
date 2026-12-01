"""The product catalog.

The catalog is a CSV file with a header row. Required columns are sku,
name, price and weight. Optional columns are tax (standard or reduced,
default reduced since most of the range is food), size, fragile (yes/no)
and stock (a whole number; empty means not tracked).

    sku,name,price,weight,tax,size,fragile,stock
    TEA-SEN-250,Sencha 250 g,8.90,300 g,reduced,18x10x6,no,40

Prices include VAT.
"""

import csv
import io
from pathlib import Path

from .money import Money, MoneyError
from .units import UnitError, parse_size, parse_weight

DEFAULT_CATALOG = Path(__file__).with_name("data") / "catalog.csv"
TAX_CLASSES = ("standard", "reduced")
_REQUIRED = ("sku", "name", "price", "weight")
_YES = {"yes", "y", "true", "1"}
_NO = {"no", "n", "false", "0", ""}


class CatalogError(ValueError):
    """The catalog file is not valid."""

    def __init__(self, message, line=None):
        if line is not None:
            message = "line {}: {}".format(line, message)
        super().__init__(message)
        self.line = line


class Product:
    """One product the shop sells."""

    __slots__ = ("sku", "name", "price", "weight", "tax_class", "size", "fragile", "stock")

    def __init__(self, sku, name, price, weight, tax_class="reduced", size=None, fragile=False, stock=None):
        self.sku = sku
        self.name = name
        self.price = price
        self.weight = weight
        self.tax_class = tax_class
        self.size = size
        self.fragile = fragile
        self.stock = stock

    def __repr__(self):
        return "Product({!r}, {!r})".format(self.sku, self.name)


def _flag(value, line):
    value = (value or "").strip().lower()
    if value in _YES:
        return True
    if value in _NO:
        return False
    raise CatalogError("fragile must be yes or no, not " + repr(value), line)


def _stock(value, line):
    value = (value or "").strip()
    if not value:
        return None
    if not value.isdigit():
        raise CatalogError("stock must be a whole number, not " + repr(value), line)
    return int(value)


def _product(row, line):
    for column in _REQUIRED:
        if not (row.get(column) or "").strip():
            raise CatalogError("missing " + column, line)
    sku = row["sku"].strip().upper()
    try:
        price = Money(row["price"])
    except MoneyError as error:
        raise CatalogError(str(error), line) from None
    if price <= 0:
        raise CatalogError("price must be positive", line)
    try:
        weight = parse_weight(row["weight"])
        size = parse_size(row.get("size"))
    except UnitError as error:
        raise CatalogError(str(error), line) from None
    if weight <= 0:
        raise CatalogError("weight must be positive", line)
    tax_class = (row.get("tax") or "reduced").strip().lower()
    if tax_class not in TAX_CLASSES:
        raise CatalogError("tax must be standard or reduced, not " + repr(tax_class), line)
    return Product(
        sku=sku,
        name=row["name"].strip(),
        price=price,
        weight=weight,
        tax_class=tax_class,
        size=size,
        fragile=_flag(row.get("fragile"), line),
        stock=_stock(row.get("stock"), line),
    )


class Catalog:
    """Products by SKU, in file order."""

    def __init__(self, products=()):
        self._products = {}
        for product in products:
            self.add(product)

    @classmethod
    def from_text(cls, text):
        reader = csv.DictReader(io.StringIO(text.strip() + "\n"), skipinitialspace=True)
        if reader.fieldnames is None:
            raise CatalogError("the catalog is empty")
        reader.fieldnames = [name.strip().lower() for name in reader.fieldnames]
        missing = [column for column in _REQUIRED if column not in reader.fieldnames]
        if missing:
            raise CatalogError("missing columns: " + ", ".join(missing), 1)
        catalog = cls()
        for row in reader:
            line = reader.line_num
            if not any((value or "").strip() for value in row.values() if isinstance(value, str)):
                continue
            if None in row:
                raise CatalogError("too many fields", line)
            product = _product(row, line)
            if product.sku in catalog:
                raise CatalogError("duplicate sku " + product.sku, line)
            catalog.add(product)
        return catalog

    @classmethod
    def load(cls, path=DEFAULT_CATALOG):
        return cls.from_text(Path(path).read_text(encoding="utf-8"))

    def add(self, product):
        self._products[product.sku] = product

    def __contains__(self, sku):
        return sku.strip().upper() in self._products

    def __iter__(self):
        return iter(self._products.values())

    def __len__(self):
        return len(self._products)

    def get(self, sku):
        """Return the product for sku; KeyError names unknown codes."""
        try:
            return self._products[sku.strip().upper()]
        except KeyError:
            raise KeyError("unknown product " + sku.strip().upper()) from None

    def search(self, words):
        """Products whose name contains every word, ignoring case."""
        words = [word.lower() for word in words.split()]
        return [p for p in self if all(word in p.name.lower() for word in words)]
