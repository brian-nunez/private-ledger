ALTER TABLE accounts ADD COLUMN management TEXT NOT NULL DEFAULT ''
    CHECK (management IN ('', 'managed', 'self_directed'));
