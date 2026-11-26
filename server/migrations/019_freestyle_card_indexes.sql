CREATE INDEX runs_freestyle_board ON runs(challenge_id,mode,status,tokens_total,human_turns,submitted_at,id) WHERE track='freestyle';
CREATE INDEX runs_freestyle_fastest ON runs(challenge_id,mode,status,inference_source,inference_ms,tokens_total,submitted_at,id) WHERE track='freestyle';
