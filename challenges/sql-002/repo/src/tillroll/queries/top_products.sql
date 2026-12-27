-- Best sellers per shop over a range of local days, by units sold.
-- Products that sold the same number of units share a place.
WITH sold AS (
    SELECT
        s.shop_id,
        l.product_id,
        SUM(l.qty) AS units,
        SUM(l.line_cents) AS line_cents
    FROM sales AS s
    JOIN shops AS sh ON sh.id = s.shop_id
    JOIN sale_lines AS l ON l.sale_id = s.id
    WHERE s.status = 'paid'
      AND date(s.sold_at, sh.utc_offset_minutes || ' minutes') BETWEEN :start AND :end
    GROUP BY s.shop_id, l.product_id
),
ranked AS (
    SELECT
        sold.*,
        RANK() OVER (PARTITION BY shop_id ORDER BY units DESC) AS place
    FROM sold
)
SELECT
    sh.name AS shop,
    r.place AS place,
    p.sku AS sku,
    p.name AS product,
    r.units AS units,
    r.line_cents AS line_cents
FROM ranked AS r
JOIN shops AS sh ON sh.id = r.shop_id
JOIN products AS p ON p.id = r.product_id
WHERE r.place <= :limit
ORDER BY sh.name, r.place, p.name, p.sku
