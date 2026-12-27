ALTER TABLE runs ADD COLUMN machine_quiet INTEGER CHECK (machine_quiet IN (0,1));
ALTER TABLE runs ADD COLUMN machine TEXT;
