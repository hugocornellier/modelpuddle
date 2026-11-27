-- Refunds per shop, grouped by the local day the money went back,
-- which is not necessarily the day of the original sale.
SELECT
    sh.id AS shop_id,
    date(r.refunded_at, sh.utc_offset_minutes || ' minutes') AS day,
    COUNT(*) AS refunds,
    SUM(r.amount_cents) AS amount_cents,
    MAX(r.amount_cents) AS largest_cents
FROM refunds AS r
JOIN sales AS s ON s.id = r.sale_id
JOIN shops AS sh ON sh.id = s.shop_id
WHERE date(r.refunded_at, sh.utc_offset_minutes || ' minutes') BETWEEN :start AND :end
GROUP BY sh.id, day
ORDER BY sh.name, day
