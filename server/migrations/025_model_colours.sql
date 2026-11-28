-- Each model's ring colour within its maker's family (model_families.json): colour_index is the
-- next free index in the family when the server first sees the model, and never changes after,
-- so adding a model never recolours another. model_name is the board name without ":latest".
CREATE TABLE IF NOT EXISTS model_colours (model_name TEXT PRIMARY KEY, family TEXT NOT NULL, colour_index INTEGER NOT NULL CHECK (colour_index >= 0), assigned_at INTEGER NOT NULL, UNIQUE (family, colour_index));
