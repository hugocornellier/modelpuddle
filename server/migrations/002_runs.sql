CREATE TABLE challenges (
 id TEXT PRIMARY KEY, title TEXT NOT NULL, difficulty TEXT NOT NULL,
 description TEXT NOT NULL, content_hash TEXT NOT NULL, image TEXT NOT NULL,
 featured_model TEXT NOT NULL, harness_version TEXT NOT NULL, created_at INTEGER NOT NULL
);
CREATE TABLE runs (
 id TEXT PRIMARY KEY, challenge_id TEXT NOT NULL REFERENCES challenges(id),
 user_id TEXT NOT NULL REFERENCES users(id), status TEXT NOT NULL,
 error_code TEXT, public_passed INTEGER, public_total INTEGER,
 hidden_passed INTEGER, hidden_total INTEGER,
 tokens_in INTEGER NOT NULL, tokens_out INTEGER NOT NULL, tokens_total INTEGER NOT NULL,
 human_turns INTEGER NOT NULL, model_name TEXT NOT NULL, model_quant TEXT NOT NULL,
 model_digest TEXT NOT NULL, harness_version TEXT NOT NULL,
 score_self_reported INTEGER NOT NULL DEFAULT 1,
 submitted_at INTEGER NOT NULL, completed_at INTEGER
);
CREATE INDEX runs_challenge_status ON runs(challenge_id,status,tokens_total,human_turns,submitted_at);
CREATE INDEX runs_user_challenge ON runs(user_id,challenge_id);
