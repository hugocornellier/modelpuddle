"""Day and time helpers.

Stored times are UTC text ('YYYY-MM-DD HH:MM:SS'). Report ranges are local
calendar days ('YYYY-MM-DD'), inclusive at both ends.
"""

from __future__ import annotations

from datetime import date, datetime, timedelta
import re
from typing import Iterator

STORED_FORMAT = "%Y-%m-%d %H:%M:%S"
_DAY = re.compile(r"\d{4}-\d{2}-\d{2}")
MAX_RANGE_DAYS = 366


class DateError(ValueError):
    pass


def parse_day(text: str) -> date:
    """Parse a 'YYYY-MM-DD' day, rejecting anything looser."""
    if not isinstance(text, str) or not _DAY.fullmatch(text):
        raise DateError("expected a day as YYYY-MM-DD, got " + repr(text))
    try:
        return date.fromisoformat(text)
    except ValueError as error:
        raise DateError(str(error)) from None


def parse_range(start: str, end: str) -> tuple[date, date]:
    first, last = parse_day(start), parse_day(end)
    if last < first:
        raise DateError("the range ends before it starts")
    if (last - first).days + 1 > MAX_RANGE_DAYS:
        raise DateError("a report covers at most %d days" % MAX_RANGE_DAYS)
    return first, last


def each_day(first: date, last: date) -> Iterator[date]:
    day = first
    while day <= last:
        yield day
        day += timedelta(days=1)


def parse_stored(text: str) -> datetime:
    return datetime.strptime(text, STORED_FORMAT)


def format_stored(moment: datetime) -> str:
    return moment.strftime(STORED_FORMAT)


def to_local(stored: str, offset_minutes: int) -> datetime:
    """Shift a stored UTC time into a shop's local wall-clock time."""
    return parse_stored(stored) + timedelta(minutes=offset_minutes)


def local_day(stored: str, offset_minutes: int) -> str:
    return to_local(stored, offset_minutes).date().isoformat()


def offset_label(offset_minutes: int) -> str:
    """-300 -> 'UTC-05:00', 330 -> 'UTC+05:30'."""
    sign = "-" if offset_minutes < 0 else "+"
    hours, minutes = divmod(abs(offset_minutes), 60)
    return "UTC%s%02d:%02d" % (sign, hours, minutes)


def minutes_between(start: str, end: str) -> int:
    delta = parse_stored(end) - parse_stored(start)
    return int(delta.total_seconds() // 60)
