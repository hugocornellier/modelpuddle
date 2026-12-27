ALTER TABLE runs ADD COLUMN mode TEXT NOT NULL DEFAULT 'informed' CHECK (mode IN ('blind','informed'));
CREATE INDEX runs_board ON runs(challenge_id,mode,status,model_name,tokens_total,human_turns,submitted_at,id);
