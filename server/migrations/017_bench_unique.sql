CREATE UNIQUE INDEX runs_bench_seed ON runs(user_id,challenge_id,model_name,model_digest,model_quant,think,preset_sha256,seed) WHERE track='benchmark' AND status!='rejected';
