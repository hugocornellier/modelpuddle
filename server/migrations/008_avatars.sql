ALTER TABLE users ADD COLUMN avatar_color INTEGER NOT NULL DEFAULT 0 CHECK (avatar_color BETWEEN 0 AND 11);
UPDATE users SET avatar_color = abs(random()) % 12;
CREATE TABLE avatars (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    png BLOB NOT NULL,
    sha256 TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX avatars_sha256 ON avatars(sha256);
