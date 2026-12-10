# PL-006: Taxonomy (`flow_types`, `buckets`, `merchant_groups`) & Categorization Rules via Controller

- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None

## Problem & Goal

`SaveCategorizationRule`, `SaveMerchantGroup`, and `ApplyRules` already exist in `internal/ledger` and `internal/ledger/adaptors/sqlite`, but `flow_types` and `buckets` CRUD, safe-delete guards, `CreateRuleFromTransaction`, and `ApplyRules` are not yet wired through `internal/controller`.

Expose full audited taxonomy and categorization-rule management through `Controller` with referential/preset protection.

## Scope & Files

- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/taxonomy.go` (new)
- `internal/controller/controller.go`

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, raw SQL only, zero `//nolint` or `t.Skip*`.
- Override protection invariant: `ApplyRules` must never overwrite any field listed in `transactions.overridden_fields_json`.

## Out of Scope

- CLI subcommands (`PL-014`).
- Spending analytics aggregation (`PL-016`).

## Acceptance Criteria: Taxonomy & Categorization Rules via Controller

### Drafted Criteria

GIVEN a custom `domain.FlowType` with non-empty `Name` and valid `Behavior` (`spending`, `invested`, `neutral`, `income`)
WHEN `Controller.SaveFlowType(ctx, ft, reason)` is called
THEN the row is persisted in `flow_types` with `is_preset = 0` and an `audit_events` row is persisted and sent to `AuditObserver`s

GIVEN an unused custom `FlowType`, `Bucket`, or `MerchantGroup`
WHEN the corresponding `Delete*` method is called on `Controller`
THEN the row is deleted and an `audit_events` row (`source = 'manual'`) is persisted

GIVEN an existing transaction with assigned `FlowTypeID`, `BucketID`, and/or `MerchantGroupID`
WHEN `Controller.CreateRuleFromTransaction(ctx, txID, pattern, matchMode, priority, reason)` is called
THEN a new `categorization_rules` row is persisted copying those taxonomy IDs and an `audit_events` row is emitted

GIVEN enabled rules in `categorization_rules` and matching transactions with unpinned taxonomy fields
WHEN `Controller.ApplyRules(ctx)` is called
THEN unpinned matching fields are updated according to rule priority (`priority ASC, id ASC`), `source = 'rule'` audit events are persisted, and `AuditObserver`s receive every emitted event

### Suggested Edge Cases Not Yet Covered

GIVEN a preset flow type (`is_preset = 1`) or preset bucket (`is_preset = 1`)
WHEN `DeleteFlowType` or `DeleteBucket` is called
THEN the call fails with a typed conflict error and the preset row remains intact
- Why: prevents deleting core presets (`Expense`, `Investment`, `Transfer`, `Income`, etc.) seeded by `0001_initial.sql`.

GIVEN a custom flow type, bucket, or merchant group currently referenced by at least one `transactions`, `categorization_rules`, or `merchant_groups` row
WHEN its `Delete*` method is called
THEN the call fails with a typed conflict error and leaves the row and all referencing rows intact
- Why: prevents foreign-key errors and silent uncategorization of historical transactions.

GIVEN a transaction whose `bucket_id` is pinned in `overridden_fields_json` and a matching rule specifying a different `bucket_id` and `merchant_group_id`
WHEN `Controller.ApplyRules(ctx)` is called
THEN `bucket_id` remains unchanged while the unpinned `merchant_group_id` is updated
- Why: verifies field-level override protection during rule evaluation.

GIVEN a `SaveCategorizationRule` call where `FlowTypeID`, `MerchantGroupID`, and `BucketID` are all empty
WHEN `Controller.SaveCategorizationRule` is called
THEN the call fails with a validation error and inserts no rule
- Why: a rule with no target fields is a no-op that hides configuration mistakes.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:61-89,181-197`, `internal/ledger/rules.go`, `internal/ledger/ports.go`.
- **External proof:** SQLite + controller integration tests exercising preset guards, FK-in-use guards, rule priority ordering, and pinned-field preservation, plus `make check && make test-fuzz && make test-mutation`.
