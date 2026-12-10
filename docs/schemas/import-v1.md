# Canonical Import Format — Schema v1 (`import-v1`)

This document defines the versioned JSON import envelope for `schema_version: 1`. External converter skills, scripts, or manual exports produce files matching this contract. Future schema revisions (`v2`, `v3`, …) must supply deterministic upcasters from `v1` so files produced under this spec remain importable indefinitely.

---

## 1. Formatting & Representation Rules

To prevent precision loss and timezone drift across languages and tools:

- **Schema Version (`schema_version`):** Required positive integer (`1`).
- **Money (`*_amount` / `*_balance`):** Exact decimal string with optional leading `-` and up to 2 fractional digits (e.g., `"12480.42"`, `"-5.67"`, `"0.00"`). **JSON numbers/floats are rejected** by the v1 decoder to avoid IEEE-754 rounding errors. Parsed into `int64` minor units (cents).
- **Dates:** Calendar date string in ISO-8601 `YYYY-MM-DD` format (e.g., `"2026-11-28"`). No timestamps or timezones on transaction/pay dates.
- **Timestamps (`exported_at`):** RFC 3339 UTC timestamp (e.g., `"2026-12-01T14:30:00Z"`).
- **Rates / Fees (`*_pct`):** Exact decimal string representing a percentage (e.g., `"4.25"` for 4.25%, `"0.35"` for 0.35%). Parsed into integer `MicroPct` (`1/10000` of a percent).
- **Unknown Fields:** Rejected in strict verification mode (default) so typos in converter output never cause silent data loss. Custom pass-through fields belong in the optional `"metadata"` object.

---

## 2. Top-Level Envelope

Every v1 import file is wrapped in a single JSON envelope:

```json
{
  "schema_version": 1,
  "payload_type": "statement | pay_stubs | account_snapshot",
  "source": "chase-pdf-converter",
  "exported_at": "2026-12-01T14:30:00Z",
  "metadata": {},
  "payload": {}
}
```

| Field | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `schema_version` | `int` | Yes | Must be `1` for this contract. |
| `payload_type` | `string` | Yes | One of `"statement"`, `"pay_stubs"`, `"account_snapshot"`. |
| `source` | `string` | Yes | Free-form provenance tag (e.g., converter skill name, institution CSV export). |
| `exported_at` | `string` | No | RFC 3339 timestamp when the file was generated. |
| `metadata` | `object` | No | Optional key-value provenance notes preserved in `raw_artifacts`. |
| `payload` | `object` | Yes | Typed body corresponding to `payload_type`. |

---

## 3. Payload Type: `statement`

Represents a monthly (or custom-period) bank, credit, or brokerage statement for one account.

```json
{
  "schema_version": 1,
  "payload_type": "statement",
  "source": "amex-statement-converter",
  "exported_at": "2026-12-01T15:00:00Z",
  "payload": {
    "account": {
      "institution": "Amex",
      "name": "High Yield Checking",
      "mask_last4": "7710",
      "account_group": "cash",
      "tax_bucket": "taxable"
    },
    "period": {
      "start_date": "2026-11-01",
      "end_date": "2026-11-30"
    },
    "opening_balance": "16600.00",
    "closing_balance": "15594.33",
    "apy_pct": "1.00",
    "transactions": [
      {
        "posted_date": "2026-11-26",
        "description": "WHOLE FOODS MKT #10421",
        "amount": "-184.60",
        "running_balance": "15600.00",
        "external_id": "amex-20261126-001",
        "suggested_flow_type": "Expense",
        "suggested_group": "Whole Foods",
        "suggested_bucket": "Food"
      },
      {
        "posted_date": "2026-11-27",
        "description": "DUNKIN #342191 Q35",
        "amount": "-5.67",
        "running_balance": "15594.33"
      }
    ]
  }
}
```

### Verification Rules (`statement`)
1. `period.start_date <= period.end_date`.
2. Every transaction's `posted_date` is checked against `[start_date, end_date]` (outside-period dates raise a **Warning**, not a hard error, to accommodate posting delays).
3. If both `opening_balance` and `closing_balance` are provided, `opening_balance + sum(transactions.amount) == closing_balance` is verified. A mismatch raises a **Hard Error** (or explicit reconciliation discrepancy if brokerage market-value change is declared via `market_change_amount`).
4. If a prior statement exists for the account, `opening_balance` is checked against the prior statement's `closing_balance` (mismatch raises a **Warning**).
5. `suggested_flow_type`, `suggested_group`, and `suggested_bucket` are optional hints; auto-assign rules and pinned manual overrides take precedence according to commit policy.

---

## 4. Payload Type: `pay_stubs`

Represents one or more imported pay stubs, bonus statements, or passive income records.

```json
{
  "schema_version": 1,
  "payload_type": "pay_stubs",
  "source": "adp-paystub-converter",
  "exported_at": "2026-12-01T15:05:00Z",
  "payload": {
    "records": [
      {
        "pay_date": "2026-11-28",
        "source": "Acme Corp · Bi-Weekly Paycheck",
        "stub_type": "paycheck",
        "status": "actual",
        "gross": "6346.15",
        "pre_tax": "1069.23",
        "federal_tax": "918.40",
        "state_tax": "304.60",
        "social_security": "0.00",
        "medicare": "92.02",
        "net": "3961.90",
        "external_id": "adp-2026-11-28"
      }
    ]
  }
}
```

### Verification Rules (`pay_stubs`)
1. `stub_type` must be `"paycheck"`, `"bonus"`, or `"passive"`.
2. `status` must be `"actual"` or `"estimated"`.
3. **Math invariant (Hard Error on mismatch):**
   `gross - pre_tax - federal_tax - state_tax - social_security - medicare == net`.
4. All withholding fields (`pre_tax`, `federal_tax`, `state_tax`, `social_security`, `medicare`) must be `>= 0.00` (unless an explicit refund/adjustment flag is set).
5. Deduplication fingerprint: `(pay_date, normalized_source, stub_type, gross, net)` or `external_id` when present.

---

## 5. Payload Type: `account_snapshot`

Represents point-in-time balances, rates, fees, and monthly contribution settings across one or more accounts (useful for initial vault bootstrap or brokerage/retirement balance updates without line-item transactions).

```json
{
  "schema_version": 1,
  "payload_type": "account_snapshot",
  "source": "manual-bootstrap",
  "exported_at": "2026-12-01T15:10:00Z",
  "payload": {
    "as_of_date": "2026-11-30",
    "accounts": [
      {
        "institution": "Amex",
        "name": "HYSA",
        "mask_last4": "2270",
        "account_group": "cash",
        "tax_bucket": "taxable",
        "rate_type": "apy",
        "annual_rate_pct": "3.40",
        "fee_pct": "0.00",
        "monthly_contrib": "800.00",
        "balance": "58400.00"
      }
    ]
  }
}
```

### Verification Rules (`account_snapshot`)
1. `account_group` must be `"cash"`, `"brokerage"`, or `"retirement"`.
2. `tax_bucket` must be `"taxable"`, `"tax_deferred"`, or `"tax_free"`.
3. `rate_type` must be `"apy"` or `"return"`.
4. `mask_last4` must be 4 digits (or empty string if institution has no account suffix).
