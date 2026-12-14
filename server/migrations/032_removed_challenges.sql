-- Challenges removed with every run (admin remove-challenges). A row keeps the id from being
-- published again, lets the server drop the id from the PUDDLE_V2_* lists at start, and holds
-- the grading image so a rerun of the command can still clean it up. Nothing else reads it.
CREATE TABLE removed_challenges (id TEXT PRIMARY KEY, title TEXT NOT NULL, image TEXT NOT NULL, runs INTEGER NOT NULL, removed_at INTEGER NOT NULL);
