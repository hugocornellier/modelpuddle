ALTER TABLE runs ADD COLUMN inference_ms INTEGER;
ALTER TABLE runs ADD COLUMN inference_source TEXT CHECK (inference_source IN ('measured','wall'));
ALTER TABLE runs ADD COLUMN hardware TEXT;
CREATE INDEX runs_fastest ON runs(challenge_id,mode,status,model_name,inference_source,inference_ms,tokens_total,submitted_at,id);
