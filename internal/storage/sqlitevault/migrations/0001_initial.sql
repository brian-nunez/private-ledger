CREATE TABLE raw_artifacts (
    sha256            TEXT PRIMARY KEY,
    source_format     TEXT NOT NULL,
    schema_version    INTEGER NOT NULL CHECK (schema_version >= 1),
    original_filename TEXT NOT NULL,
    raw_bytes         BLOB NOT NULL,
    created_at        TEXT NOT NULL
);

CREATE TABLE import_batches (
    id              TEXT PRIMARY KEY,
    state           TEXT NOT NULL CHECK (state IN ('staged', 'verified', 'committed', 'rejected', 'rolled_back')),
    source_format   TEXT NOT NULL,
    schema_version  INTEGER NOT NULL CHECK (schema_version >= 1),
    artifact_sha256 TEXT NOT NULL REFERENCES raw_artifacts(sha256),
    summary_json    TEXT NOT NULL DEFAULT '{}',
    created_at      TEXT NOT NULL,
    committed_at    TEXT,
    rolled_back_at  TEXT
);

CREATE TABLE accounts (
    id                    TEXT PRIMARY KEY,
    institution           TEXT NOT NULL,
    name                  TEXT NOT NULL,
    mask_last4            TEXT NOT NULL DEFAULT '',
    account_group         TEXT NOT NULL CHECK (account_group IN ('cash', 'brokerage', 'retirement')),
    tax_bucket            TEXT NOT NULL CHECK (tax_bucket IN ('taxable', 'tax_deferred', 'tax_free')),
    rate_type             TEXT NOT NULL CHECK (rate_type IN ('apy', 'return')),
    annual_rate_micro_pct INTEGER NOT NULL DEFAULT 0,
    fee_micro_pct         INTEGER NOT NULL DEFAULT 0,
    monthly_contrib_cents INTEGER NOT NULL DEFAULT 0,
    current_balance_cents INTEGER NOT NULL DEFAULT 0,
    archived              INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    UNIQUE (institution, name, mask_last4)
);

CREATE TABLE account_rate_schedules (
    account_id            TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    year                  INTEGER NOT NULL,
    month                 INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
    rate_micro_pct        INTEGER NOT NULL,
    monthly_contrib_cents INTEGER NOT NULL,
    PRIMARY KEY (account_id, year, month)
);

CREATE TABLE statements (
    id                    TEXT PRIMARY KEY,
    account_id            TEXT NOT NULL REFERENCES accounts(id),
    batch_id              TEXT NOT NULL REFERENCES import_batches(id),
    period_start          TEXT NOT NULL,
    period_end            TEXT NOT NULL,
    opening_balance_cents INTEGER,
    closing_balance_cents INTEGER,
    reconciled            INTEGER NOT NULL DEFAULT 0 CHECK (reconciled IN (0, 1)),
    created_at            TEXT NOT NULL
);

CREATE TABLE flow_types (
    id        TEXT PRIMARY KEY,
    name      TEXT NOT NULL UNIQUE,
    behavior  TEXT NOT NULL CHECK (behavior IN ('spending', 'invested', 'neutral', 'income')),
    is_preset INTEGER NOT NULL DEFAULT 0 CHECK (is_preset IN (0, 1))
);

CREATE TABLE buckets (
    id        TEXT PRIMARY KEY,
    name      TEXT NOT NULL UNIQUE,
    is_preset INTEGER NOT NULL DEFAULT 0 CHECK (is_preset IN (0, 1))
);

CREATE TABLE merchant_groups (
    id        TEXT PRIMARY KEY,
    bucket_id TEXT NOT NULL REFERENCES buckets(id),
    name      TEXT NOT NULL UNIQUE
);

CREATE TABLE categorization_rules (
    id                TEXT PRIMARY KEY,
    priority          INTEGER NOT NULL DEFAULT 100,
    pattern           TEXT NOT NULL,
    match_mode        TEXT NOT NULL CHECK (match_mode IN ('contains', 'prefix', 'exact')),
    flow_type_id      TEXT REFERENCES flow_types(id),
    merchant_group_id TEXT REFERENCES merchant_groups(id),
    bucket_id         TEXT REFERENCES buckets(id),
    enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1))
);

CREATE TABLE transactions (
    id                     TEXT PRIMARY KEY,
    account_id             TEXT NOT NULL REFERENCES accounts(id),
    statement_id           TEXT REFERENCES statements(id),
    batch_id               TEXT NOT NULL REFERENCES import_batches(id),
    posted_date            TEXT NOT NULL,
    raw_description        TEXT NOT NULL,
    display_description    TEXT NOT NULL,
    amount_cents           INTEGER NOT NULL,
    running_balance_cents  INTEGER,
    flow_type_id           TEXT REFERENCES flow_types(id),
    merchant_group_id      TEXT REFERENCES merchant_groups(id),
    bucket_id              TEXT REFERENCES buckets(id),
    dedupe_fingerprint     TEXT NOT NULL UNIQUE,
    overridden_fields_json TEXT NOT NULL DEFAULT '[]',
    created_at             TEXT NOT NULL,
    updated_at             TEXT NOT NULL
);

CREATE TABLE pay_stubs (
    id                     TEXT PRIMARY KEY,
    batch_id               TEXT NOT NULL REFERENCES import_batches(id),
    pay_date               TEXT NOT NULL,
    source                 TEXT NOT NULL,
    stub_type              TEXT NOT NULL CHECK (stub_type IN ('paycheck', 'bonus', 'passive')),
    status                 TEXT NOT NULL CHECK (status IN ('actual', 'estimated')),
    gross_cents            INTEGER NOT NULL,
    pre_tax_cents          INTEGER NOT NULL,
    fed_cents              INTEGER NOT NULL,
    state_cents            INTEGER NOT NULL,
    ss_cents               INTEGER NOT NULL,
    med_cents              INTEGER NOT NULL,
    net_cents              INTEGER NOT NULL,
    dedupe_fingerprint     TEXT NOT NULL UNIQUE,
    overridden_fields_json TEXT NOT NULL DEFAULT '[]',
    created_at             TEXT NOT NULL,
    updated_at             TEXT NOT NULL
);

CREATE TABLE monthly_income_periods (
    year                   INTEGER NOT NULL,
    month                  INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
    status                 TEXT NOT NULL CHECK (status IN ('actual', 'projected')),
    paychecks_count        INTEGER NOT NULL DEFAULT 0,
    pay_cents              INTEGER NOT NULL DEFAULT 0,
    bonus_cents            INTEGER NOT NULL DEFAULT 0,
    passive_cents          INTEGER NOT NULL DEFAULT 0,
    pre_tax_cents          INTEGER NOT NULL DEFAULT 0,
    fed_cents              INTEGER NOT NULL DEFAULT 0,
    state_cents            INTEGER NOT NULL DEFAULT 0,
    ss_cents               INTEGER NOT NULL DEFAULT 0,
    med_cents              INTEGER NOT NULL DEFAULT 0,
    overridden_fields_json TEXT NOT NULL DEFAULT '[]',
    PRIMARY KEY (year, month)
);

CREATE TABLE income_baselines (
    year                 INTEGER PRIMARY KEY,
    base_salary_cents    INTEGER NOT NULL,
    annual_bonus_cents   INTEGER NOT NULL DEFAULT 0,
    bonus_month          INTEGER NOT NULL CHECK (bonus_month BETWEEN 1 AND 12),
    paychecks_per_year   INTEGER NOT NULL CHECK (paychecks_per_year > 0),
    fed_rate_micro_pct   INTEGER NOT NULL DEFAULT 0,
    state_rate_micro_pct INTEGER NOT NULL DEFAULT 0,
    ss_rate_micro_pct    INTEGER NOT NULL DEFAULT 0,
    ss_wage_cap_cents    INTEGER NOT NULL DEFAULT 0,
    med_rate_micro_pct   INTEGER NOT NULL DEFAULT 0,
    pre_tax_annual_cents INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE audit_events (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    field_name  TEXT NOT NULL,
    old_value   TEXT NOT NULL DEFAULT '',
    new_value   TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL CHECK (source IN ('import', 'rule', 'manual', 'rollback')),
    batch_id    TEXT REFERENCES import_batches(id),
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_statements_account_period ON statements(account_id, period_end);
CREATE INDEX idx_transactions_account_date ON transactions(account_id, posted_date);
CREATE INDEX idx_transactions_batch ON transactions(batch_id);
CREATE INDEX idx_pay_stubs_date ON pay_stubs(pay_date);
CREATE INDEX idx_pay_stubs_batch ON pay_stubs(batch_id);
CREATE INDEX idx_audit_events_entity ON audit_events(entity_type, entity_id);

INSERT INTO flow_types (id, name, behavior, is_preset) VALUES
    ('ft_expense', 'Expense', 'spending', 1),
    ('ft_investment', 'Investment', 'invested', 1),
    ('ft_transfer', 'Transfer', 'neutral', 1),
    ('ft_income', 'Income', 'income', 1);

INSERT INTO buckets (id, name, is_preset) VALUES
    ('bkt_housing', 'Housing', 1),
    ('bkt_food', 'Food', 1),
    ('bkt_transport', 'Transportation', 1),
    ('bkt_utilities', 'Utilities', 1),
    ('bkt_healthcare', 'Healthcare', 1),
    ('bkt_entertainment', 'Entertainment', 1),
    ('bkt_shopping', 'Shopping', 1),
    ('bkt_travel', 'Travel', 1),
    ('bkt_savings', 'Savings & Investments', 1),
    ('bkt_other', 'Other', 1);
