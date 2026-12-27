ALTER TABLE users ADD COLUMN demo INTEGER NOT NULL DEFAULT 0 CHECK (demo IN (0,1));
CREATE INDEX users_demo_name ON users(demo,name);
