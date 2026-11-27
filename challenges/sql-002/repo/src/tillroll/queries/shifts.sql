-- Raw shifts that touch a UTC window; reports.staff_hours does the local-day work.
SELECT
    f.id AS shift_id,
    st.name AS staff,
    sh.name AS shop,
    sh.utc_offset_minutes AS utc_offset_minutes,
    f.started_at AS started_at,
    f.ended_at AS ended_at
FROM shifts AS f
JOIN staff AS st ON st.id = f.staff_id
JOIN shops AS sh ON sh.id = st.shop_id
WHERE f.started_at < :until AND f.ended_at > :since
ORDER BY sh.name, st.name, f.started_at, f.id
