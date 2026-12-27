ALTER TABLE runs ADD COLUMN total_params INTEGER;
ALTER TABLE runs ADD COLUMN active_params INTEGER;
ALTER TABLE runs ADD COLUMN compute_flops INTEGER GENERATED ALWAYS AS (2*active_params*tokens_total) VIRTUAL;
