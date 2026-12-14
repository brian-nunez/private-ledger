CREATE TABLE contribution_caps (
    year             INTEGER NOT NULL CHECK (year BETWEEN 1 AND 9999),
    label            TEXT NOT NULL CHECK (length(trim(label)) > 0),
    account_id       TEXT NOT NULL REFERENCES accounts(id),
    annual_cap_cents INTEGER NOT NULL CHECK (annual_cap_cents >= 0),
    PRIMARY KEY (year, label, account_id)
);

CREATE INDEX idx_contribution_caps_account_id ON contribution_caps(account_id);
