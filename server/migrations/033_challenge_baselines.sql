-- The hidden tests each challenge's untouched repo passes (admin measure-baselines, or admin
-- set-baseline by hand), for partial credit in the Score (PUDDLE_BENCH_PARTIAL_CREDIT). A row
-- counts only while content_hash is the challenge's current one and hidden_total is the run's
-- own hidden total; a new version of the challenge needs a new measurement. source is
-- 'measured' or 'manual'. Removing or renaming the challenge drops its row.
CREATE TABLE challenge_baselines (
  challenge_id TEXT PRIMARY KEY REFERENCES challenges(id) ON DELETE CASCADE,
  hidden_passed INTEGER NOT NULL CHECK (hidden_passed >= 0),
  hidden_total INTEGER NOT NULL CHECK (hidden_total > 0 AND hidden_passed <= hidden_total),
  content_hash TEXT NOT NULL,
  source TEXT NOT NULL CHECK (source IN ('measured','manual')),
  measured_at INTEGER NOT NULL
);
