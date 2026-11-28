-- A bench run's seed is unique per harness version too, so a sweep rerun on a new bench harness
-- (0.2.2-dev fixed the tool path descriptions) can upload the seeds it already uploaded before.
DROP INDEX runs_bench_seed;
CREATE UNIQUE INDEX runs_bench_seed ON runs(user_id,challenge_id,model_name,model_digest,model_quant,think,preset_sha256,seed,harness_version) WHERE track='benchmark' AND status!='rejected';
