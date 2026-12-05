-- Run records of bench harness 0.3.1-dev. runner is run.start runner: the engine's runner for
-- the model as its process list named it (llamacpp, ollama, ...), '' when the engine never
-- said. engine_managed is run.start engine_managed: 1 when puddle started the engine itself
-- for the run, 0 when the run used an engine already running. Both are NULL on runs of older
-- harnesses, which do not record them. Nothing reads them for scoring or the boards.
ALTER TABLE runs ADD COLUMN runner TEXT;
ALTER TABLE runs ADD COLUMN engine_managed INTEGER;
