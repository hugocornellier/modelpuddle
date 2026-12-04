-- The repair round (bench harness 0.3.0-dev). A run's attempt 1 is graded; when it ended
-- normally with its public tests passing but hidden tests failing, the server offers one
-- repair: a bug report the CLI sends the model in the same conversation. The repaired upload
-- (attempt 2) replaces the run's trace, patch, totals and grade, and the attempt 1 grade and
-- totals stay here, so the run page, the API and the profile's first-try solve rate keep them.
--
-- repair_state: NULL for harnesses without a repair round and for a 0.3.0-dev run not graded
-- yet; 'none' when attempt 1 was graded and got no offer; 'offered' while the report waits for
-- the repaired upload (the run stands as failed meanwhile); 'submitted' when the repaired
-- upload is queued; 'graded' when attempt 2 is graded.
ALTER TABLE runs ADD COLUMN repair_state TEXT;
ALTER TABLE runs ADD COLUMN repair_id TEXT;
ALTER TABLE runs ADD COLUMN repair_report TEXT;
ALTER TABLE runs ADD COLUMN repair_offered_at INTEGER;
ALTER TABLE runs ADD COLUMN repair_submitted_at INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_status TEXT;
ALTER TABLE runs ADD COLUMN attempt1_error_code TEXT;
ALTER TABLE runs ADD COLUMN attempt1_public_passed INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_public_total INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_hidden_passed INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_hidden_total INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_end_reason TEXT;
ALTER TABLE runs ADD COLUMN attempt1_tokens_total INTEGER;
ALTER TABLE runs ADD COLUMN attempt1_inference_ms INTEGER;
