-- Preserve the first use of each legacy name. Duplicate legacy names get a
-- temporary unique name; admin assign-generated-names replaces all of them.
UPDATE users SET name='Legacy' || substr(id,1,17)
WHERE id IN (
 SELECT id FROM (
  SELECT id, ROW_NUMBER() OVER (PARTITION BY name COLLATE NOCASE ORDER BY created_at,id) AS n
  FROM users
 ) WHERE n>1
);
CREATE UNIQUE INDEX users_name_nocase ON users(name COLLATE NOCASE);
