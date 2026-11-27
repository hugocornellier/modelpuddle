"""Plain records returned by the reports."""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class Shop:
    id: int
    name: str
    utc_offset_minutes: int


@dataclass(frozen=True)
class DailyRow:
    """One shop on one local day of the daily sales summary."""

    shop: str
    day: str
    sales: int
    items: int
    revenue_cents: int


@dataclass(frozen=True)
class ProductRank:
    shop: str
    place: int
    sku: str
    product: str
    units: int
    line_cents: int


@dataclass(frozen=True)
class RefundDay:
    shop: str
    day: str
    refunds: int
    amount_cents: int
    largest_cents: int


@dataclass(frozen=True)
class StaffDay:
    shop: str
    staff: str
    day: str
    shifts: int
    minutes: int
