-- The players whose quiet bench runs may set a model's shown peak memory (admin peak-memory-uploader).
CREATE TABLE IF NOT EXISTS peak_memory_uploaders (user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, added_at INTEGER NOT NULL);
