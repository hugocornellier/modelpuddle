-- The boards count each seed of a cell (model, challenge, prompt) once, on its newest harness
-- (harness_floor.go, newerSeedRun): this index finds a run's other runs of the same seed.
CREATE INDEX runs_bench_seed_cell ON runs(challenge_id,model_name,seed,preset_id) WHERE track='benchmark';
