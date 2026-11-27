"""Database access: connections, the schema, and the SQL files in queries/."""

from __future__ import annotations

from functools import lru_cache
from pathlib import Path
import sqlite3
from typing import Iterable, Mapping

from tillroll.models import Shop

QUERY_DIR = Path(__file__).with_name("queries")


def connect(path: str | Path) -> sqlite3.Connection:
    """Open a database with named rows and foreign keys switched on."""
    conn = sqlite3.connect(str(path))
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys = ON")
    return conn


def init_schema(conn: sqlite3.Connection, schema_path: str | Path) -> None:
    conn.executescript(Path(schema_path).read_text(encoding="utf-8"))


@lru_cache(maxsize=None)
def load_query(name: str) -> str:
    """Return the text of queries/<name>.sql."""
    path = QUERY_DIR / (name + ".sql")
    if not path.is_file():
        raise KeyError("unknown query: " + name)
    return path.read_text(encoding="utf-8")


def fetch_all(conn: sqlite3.Connection, name: str, params: Mapping[str, object] | None = None) -> list[sqlite3.Row]:
    """Run a named query and return every row, addressable by column name."""
    cursor = conn.cursor()
    cursor.row_factory = sqlite3.Row
    try:
        cursor.execute(load_query(name), dict(params or {}))
        return cursor.fetchall()
    finally:
        cursor.close()


def shops(conn: sqlite3.Connection, ids: Iterable[int] | None = None) -> list[Shop]:
    """All shops by name, or only the given ids. Unknown ids are an error."""
    rows = [Shop(row["id"], row["name"], row["utc_offset_minutes"]) for row in fetch_all(conn, "shops")]
    if ids is None:
        return rows
    wanted = set(ids)
    known = {shop.id for shop in rows}
    missing = sorted(wanted - known)
    if missing:
        raise LookupError("unknown shop id(s): " + ", ".join(str(i) for i in missing))
    return [shop for shop in rows if shop.id in wanted]


def shop_by_name(conn: sqlite3.Connection, name: str) -> Shop:
    for shop in shops(conn):
        if shop.name.casefold() == name.casefold():
            return shop
    raise LookupError("unknown shop: " + name)
