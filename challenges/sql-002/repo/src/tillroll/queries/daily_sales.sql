-- Daily sales summary: paid sales per shop and day.
-- :start and :end are calendar days ('YYYY-MM-DD'), both included.
-- Days without sales are filled in by reports.daily_sales.
SELECT
    s.shop_id AS shop_id,
    date(s.sold_at) AS day,
    COUNT(DISTINCT s.id) AS sales,
    SUM(l.qty) AS items,
    SUM(s.total_cents) AS revenue_cents
FROM sales AS s
JOIN sale_lines AS l ON l.sale_id = s.id
WHERE s.status = 'paid'
  AND date(s.sold_at) BETWEEN :start AND :end
GROUP BY s.shop_id, date(s.sold_at)
