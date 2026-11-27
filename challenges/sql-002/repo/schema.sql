-- Tillroll point-of-sale database.
-- Every timestamp is stored in UTC as 'YYYY-MM-DD HH:MM:SS'.
-- Each shop keeps its own offset from UTC, in minutes (Toronto is -300).

CREATE TABLE shops (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    utc_offset_minutes INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE products (
    id INTEGER PRIMARY KEY,
    sku TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    category TEXT NOT NULL,
    price_cents INTEGER NOT NULL CHECK (price_cents >= 0)
);

CREATE TABLE staff (
    id INTEGER PRIMARY KEY,
    shop_id INTEGER NOT NULL REFERENCES shops(id),
    name TEXT NOT NULL
);

-- total_cents is what the customer paid: the sum of the lines minus discount_cents.
CREATE TABLE sales (
    id INTEGER PRIMARY KEY,
    shop_id INTEGER NOT NULL REFERENCES shops(id),
    staff_id INTEGER REFERENCES staff(id),
    sold_at TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('paid', 'void')),
    discount_cents INTEGER NOT NULL DEFAULT 0 CHECK (discount_cents >= 0),
    total_cents INTEGER NOT NULL
);

CREATE TABLE sale_lines (
    id INTEGER PRIMARY KEY,
    sale_id INTEGER NOT NULL REFERENCES sales(id),
    product_id INTEGER NOT NULL REFERENCES products(id),
    qty INTEGER NOT NULL CHECK (qty > 0),
    line_cents INTEGER NOT NULL
);

CREATE TABLE refunds (
    id INTEGER PRIMARY KEY,
    sale_id INTEGER NOT NULL REFERENCES sales(id),
    refunded_at TEXT NOT NULL,
    amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
    reason TEXT NOT NULL DEFAULT ''
);

CREATE TABLE shifts (
    id INTEGER PRIMARY KEY,
    staff_id INTEGER NOT NULL REFERENCES staff(id),
    started_at TEXT NOT NULL,
    ended_at TEXT NOT NULL
);

CREATE INDEX sales_by_shop_time ON sales(shop_id, sold_at);
CREATE INDEX lines_by_sale ON sale_lines(sale_id);
CREATE INDEX refunds_by_sale ON refunds(sale_id);
CREATE INDEX shifts_by_staff ON shifts(staff_id, started_at);
