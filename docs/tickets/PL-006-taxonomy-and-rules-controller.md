# PL-006: Taxonomy (`flow_types`, `buckets`, `merchant_groups`) & Categorization Rules via Controller

- **Status:** Ready
- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None (ready on `main`)

## Problem & Goal

`SaveCategorizationRule`, `SaveMerchantGroup`, and `ApplyRules` already exist in `internal/ledger` and `internal/ledger/adaptors/sqlite`, but `flow_types` and `buckets` management, safe-delete guards, rule creation from transactions, and `ApplyRules` are not yet wired through `internal/controller`.

Complete full audited taxonomy and categorization-rule management through `Controller` so both agents (CLI) and future UIs can manage categories and auto-assign rules safely.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, raw SQL only, zero `//nolint` or `t.Skip*`.
- **Override protection invariant:** `ApplyRules` must NEVER overwrite any field pinned in `transactions.overridden_fields_json`.

## Scope & Files

- `internal/ledger/ports.go` (add taxonomy/rule list, save, delete, and `CreateRuleFromTransaction` methods)
- `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/taxonomy.go` (new)
- `internal/ledger/adaptors/sqlite/taxonomy_test.go` (new)
- `internal/controller/controller.go`
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **Flow Types (`flow_types`)**
   - `ListFlowTypes(ctx) ([]domain.FlowType, error)`
   - `SaveFlowType(ctx, ft domain.FlowType, reason string) (domain.FlowType, domain.AuditEvent, error)` (validate non-empty `Name`, valid `Behavior`: `spending|invested|neutral|income`).
   - `DeleteFlowType(ctx, id, reason string) (domain.AuditEvent, error)` — refuse if `is_preset == 1` or referenced by any `transactions` or `categorization_rules` row (return typed conflict error).

2. **Buckets (`buckets`)**
   - `ListBuckets(ctx) ([]domain.Bucket, error)`
   - `SaveBucket(ctx, b domain.Bucket, reason string) (domain.Bucket, domain.AuditEvent, error)`
   - `DeleteBucket(ctx, id, reason string) (domain.AuditEvent, error)` — refuse if `is_preset == 1` or referenced by `merchant_groups`, `categorization_rules`, or `transactions`.

3. **Merchant Groups (`merchant_groups`)**
   - `ListMerchantGroups(ctx) ([]domain.MerchantGroup, error)`
   - `SaveMerchantGroup` (already exists; ensure audited)
   - `DeleteMerchantGroup(ctx, id, reason string) (domain.AuditEvent, error)` — refuse if referenced by `categorization_rules` or `transactions`.

4. **Categorization Rules (`categorization_rules`)**
   - `ListCategorizationRules(ctx) ([]domain.CategorizationRule, error)` ordered by `priority ASC, id ASC`.
   - `SaveCategorizationRule` (validate non-empty `Pattern`, valid `MatchMode`: `contains|prefix|exact`, and at least one target of `FlowTypeID`, `MerchantGroupID`, `BucketID` set).
   - `DeleteCategorizationRule(ctx, id, reason string) (domain.AuditEvent, error)`.
   - `CreateRuleFromTransaction(ctx, txID, pattern string, mode domain.MatchMode, priority int, reason string) (domain.CategorizationRule, domain.AuditEvent, error)` — loads `txID`, copies its `FlowTypeID`, `MerchantGroupID`, and `BucketID`, and saves the rule atomically.

5. **Controller Exposure**
   - Expose all taxonomy, rule, and `ApplyRules(ctx)` methods on `Controller`, notifying `AuditObserver`s for all emitted `AuditEvent`s.

## Out of Scope

- CLI subcommands — covered in `PL-014`.
- Spending analytics aggregation — covered in `PL-016`.

## Acceptance Criteria

- [ ] Preset or in-use flow types, buckets, and merchant groups cannot be deleted; unused custom entries can be deleted with an audit event.
- [ ] `ApplyRules` via `Controller` updates unpinned transaction fields, leaves pinned `overridden_fields_json` fields untouched, and notifies `AuditObserver`s.
- [ ] `CreateRuleFromTransaction` creates a valid rule matching the source transaction's taxonomy and fails cleanly if the transaction has no taxonomy assigned.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
