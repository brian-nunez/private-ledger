CREATE TABLE account_snapshot_changes (
    id                         TEXT PRIMARY KEY,
    batch_id                   TEXT NOT NULL REFERENCES import_batches(id),
    account_id                 TEXT NOT NULL REFERENCES accounts(id),
    action                     TEXT NOT NULL CHECK (action IN ('created', 'updated')),
    prev_balance_cents         INTEGER,
    prev_annual_rate_micro_pct INTEGER,
    prev_fee_micro_pct         INTEGER,
    prev_monthly_contrib_cents INTEGER,
    prev_rate_type             TEXT,
    prev_account_group         TEXT,
    prev_tax_bucket            TEXT,
    new_balance_cents          INTEGER NOT NULL,
    created_at                 TEXT NOT NULL
);

CREATE INDEX idx_account_snapshot_changes_batch ON account_snapshot_changes(batch_id);
