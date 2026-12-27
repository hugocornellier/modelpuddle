CREATE UNIQUE INDEX runs_bench_seed ON runs(user_id,challenge_id,model_name,model_digest,model_quant,think,preset_sha256,seed) WHERE track='benchmark' AND status!='rejected';
CREATE INDEX runs_queued ON runs(track,submitted_at,id) WHERE status='queued';
CREATE INDEX runs_user_claims ON runs(user_id,track,claimed_at);
