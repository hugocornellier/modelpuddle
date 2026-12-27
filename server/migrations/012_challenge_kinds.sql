ALTER TABLE challenges ADD COLUMN kind TEXT NOT NULL DEFAULT 'webdev';
CREATE TABLE challenge_aliases (old_id TEXT PRIMARY KEY, new_id TEXT NOT NULL, renamed_at INTEGER NOT NULL);
