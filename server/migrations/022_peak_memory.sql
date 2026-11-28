ALTER TABLE runs ADD COLUMN peak_mem_bytes INTEGER NULL;
ALTER TABLE runs ADD COLUMN peak_mem_vram_bytes INTEGER NULL;
ALTER TABLE runs ADD COLUMN peak_mem_context INTEGER NULL;
ALTER TABLE runs ADD COLUMN peak_mem_num_ctx INTEGER NULL;
CREATE TABLE model_peak_memory (
  model_name TEXT NOT NULL,
  num_ctx INTEGER NOT NULL CHECK (num_ctx > 0),
  size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
  size_vram_bytes INTEGER NOT NULL CHECK (size_vram_bytes >= 0),
  context_length INTEGER NOT NULL CHECK (context_length > 0),
  quant TEXT NOT NULL DEFAULT '',
  measured_at TEXT NOT NULL,
  imported_at INTEGER NOT NULL,
  PRIMARY KEY (model_name, num_ctx)
);
