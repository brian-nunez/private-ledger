package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// ReadVaultSnapshot reads a consistent, deterministically ordered read-only
// snapshot of every canonical ledger table (and optionally Layer 1
// raw_artifacts) inside a single SQLite read transaction.
func (r *Repository) ReadVaultSnapshot(
	ctx context.Context,
	includeRawArtifacts bool,
) (ledger.VaultSnapshot, error) {
	var snap ledger.VaultSnapshot

	err := r.withTx(ctx, "read vault snapshot", func(ctx context.Context, tx *sql.Tx) error {
		if err := readVaultSnapshotTx(ctx, tx, includeRawArtifacts, &snap); err != nil {
			return err
		}

		changes, err := readRows(ctx, tx, "account snapshot changes", `
SELECT id, batch_id, account_id, action, prev_balance_cents, prev_annual_rate_micro_pct,
       prev_fee_micro_pct, prev_monthly_contrib_cents, prev_rate_type, prev_account_group,
       prev_tax_bucket, new_balance_cents, created_at
FROM account_snapshot_changes ORDER BY id`, scanSnapshotChange)
		snap.AccountSnapshotChanges = changes

		return err
	})
	if err != nil {
		return ledger.VaultSnapshot{}, err
	}

	return snap, nil
}

func readVaultSnapshotTx(
	ctx context.Context, tx *sql.Tx, includeRawArtifacts bool, snap *ledger.VaultSnapshot,
) error {
	if err := readCoreSnapshotTx(ctx, tx, snap); err != nil {
		return err
	}

	if err := readIncomeAndTaxonomySnapshotTx(ctx, tx, snap); err != nil {
		return err
	}

	return readAuditAndArtifactSnapshotTx(ctx, tx, includeRawArtifacts, snap)
}

func readCoreSnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	snap *ledger.VaultSnapshot,
) error {
	var err error

	snap.Accounts, err = readRows(ctx, tx, "accounts", `
SELECT id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
       annual_rate_micro_pct, fee_micro_pct, monthly_contrib_cents,
       current_balance_cents, archived, created_at, updated_at, management
FROM accounts ORDER BY id ASC`, scanAccount)
	if err != nil {
		return err
	}

	snap.AccountRateSchedules, err = readRows(ctx, tx, "account rate schedules", `
SELECT account_id, year, month, rate_micro_pct, monthly_contrib_cents
FROM account_rate_schedules ORDER BY account_id ASC, year ASC, month ASC`, scanAccountRateSchedule)
	if err != nil {
		return err
	}

	snap.ContributionCaps, err = readRows(ctx, tx, "contribution caps", `
SELECT year, label, account_id, annual_cap_cents
FROM contribution_caps ORDER BY year, label, account_id`, scanContributionCap)
	if err != nil {
		return err
	}

	snap.Statements, err = readRows(ctx, tx, "statements", `
SELECT id, account_id, batch_id, period_start, period_end,
       opening_balance_cents, closing_balance_cents, reconciled, created_at
FROM statements ORDER BY id ASC`, scanStatement)
	if err != nil {
		return err
	}

	snap.Transactions, err = readRows(ctx, tx, "transactions", `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions ORDER BY id ASC`, scanTransaction)
	if err != nil {
		return err
	}

	snap.PayStubs, err = readRows(ctx, tx, "pay stubs", `
SELECT id, batch_id, pay_date, source, stub_type, status,
       gross_cents, pre_tax_cents, fed_cents, state_cents,
       ss_cents, med_cents, net_cents, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM pay_stubs ORDER BY id ASC`, scanPayStub)

	return err
}

func readIncomeAndTaxonomySnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	snap *ledger.VaultSnapshot,
) error {
	var err error

	snap.IncomeBaselines, err = readRows(ctx, tx, "income baselines", `
SELECT year, base_salary_cents, annual_bonus_cents, bonus_month, paychecks_per_year,
       fed_rate_micro_pct, state_rate_micro_pct, ss_rate_micro_pct,
       ss_wage_cap_cents, med_rate_micro_pct, pre_tax_annual_cents
FROM income_baselines ORDER BY year ASC`, scanIncomeBaseline)
	if err != nil {
		return err
	}

	snap.MonthlyIncomePeriods, err = readRows(ctx, tx, "monthly income periods", `
SELECT year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
       pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json
FROM monthly_income_periods ORDER BY year ASC, month ASC`, scanMonthlyIncomePeriod)
	if err != nil {
		return err
	}

	snap.FlowTypes, err = readRows(ctx, tx, "flow types", `
SELECT id, name, behavior, is_preset FROM flow_types ORDER BY id ASC`, scanFlowType)
	if err != nil {
		return err
	}

	snap.Buckets, err = readRows(ctx, tx, "buckets", `
SELECT id, name, is_preset FROM buckets ORDER BY id ASC`, scanBucket)
	if err != nil {
		return err
	}

	snap.MerchantGroups, err = readRows(ctx, tx, "merchant groups", `
SELECT id, bucket_id, name FROM merchant_groups ORDER BY id ASC`, scanMerchantGroup)
	if err != nil {
		return err
	}

	snap.CategorizationRules, err = readRows(ctx, tx, "categorization rules", `
SELECT id, priority, pattern, match_mode,
       COALESCE(flow_type_id, ''), COALESCE(merchant_group_id, ''), COALESCE(bucket_id, ''),
       enabled
FROM categorization_rules ORDER BY id ASC`, scanCategorizationRule)

	return err
}

func readAuditAndArtifactSnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	includeRawArtifacts bool,
	snap *ledger.VaultSnapshot,
) error {
	var err error

	snap.ImportBatches, err = readRows(ctx, tx, "import batches", `
SELECT id, state, source_format, schema_version, artifact_sha256,
       summary_json, created_at, committed_at, rolled_back_at
FROM import_batches ORDER BY id ASC`, scanBatch)
	if err != nil {
		return err
	}

	snap.AuditEvents, err = readRows(ctx, tx, "audit events", `
SELECT id, entity_type, entity_id, field_name, old_value, new_value,
       reason, source, batch_id, created_at
FROM audit_events ORDER BY id ASC`, scanAuditEvent)
	if err != nil {
		return err
	}

	if !includeRawArtifacts {
		return nil
	}

	snap.RawArtifacts, err = readRows(ctx, tx, "raw artifacts", `
SELECT sha256, source_format, schema_version, original_filename, raw_bytes, created_at, profile_json
FROM raw_artifacts ORDER BY sha256 ASC`, scanRawArtifact)

	return err
}

func scanRawArtifact(s rowScanner) (domain.RawArtifact, error) {
	var a domain.RawArtifact

	if err := s.Scan(
		&a.SHA256,
		&a.SourceFormat,
		&a.SchemaVersion,
		&a.OriginalFilename,
		&a.RawBytes,
		&a.CreatedAt,
		&a.ProfileJSON,
	); err != nil {
		return domain.RawArtifact{}, fmt.Errorf("scan raw artifact: %w", err)
	}

	return a, nil
}

func scanSnapshotChange(row rowScanner) (ledger.AccountSnapshotChange, error) {
	var c ledger.AccountSnapshotChange
	if err := row.Scan(
		&c.ID,
		&c.BatchID,
		&c.AccountID,
		&c.Action,
		&c.PreviousBalance,
		&c.PreviousAnnualRate,
		&c.PreviousFee,
		&c.PreviousMonthlyContribution,
		&c.PreviousRateType,
		&c.PreviousAccountGroup,
		&c.PreviousTaxBucket,
		&c.NewBalance,
		&c.CreatedAt,
	); err != nil {
		return ledger.AccountSnapshotChange{}, fmt.Errorf("scan snapshot change: %w", err)
	}

	return c, nil
}
