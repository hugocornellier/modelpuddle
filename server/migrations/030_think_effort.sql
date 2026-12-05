-- Reasoning effort levels (puddle bench --think-effort, bench harness 0.3.0-dev). think_effort
-- is run.start think_effort: the level the run sent the engine (off, low, medium, high, xhigh
-- or max). NULL is a run at the model's own default, as every run before the flag. think_default
-- is run.start think_default, the default level the engine named for the model when the run
-- set a level (NULL when it named none or the run set none); the boards use it to label the
-- default level.
--
-- A seed is unique per level too, so the same seed can be run at each level: the seed index
-- gains the level, with NULL and '' the same (the model's default).
ALTER TABLE runs ADD COLUMN think_effort TEXT;
ALTER TABLE runs ADD COLUMN think_default TEXT;
DROP INDEX runs_bench_seed;
CREATE UNIQUE INDEX runs_bench_seed ON runs(user_id,challenge_id,model_name,model_digest,model_quant,think,preset_sha256,seed,harness_version,COALESCE(think_effort,'')) WHERE track='benchmark' AND status!='rejected';
