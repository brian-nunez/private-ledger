package export_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/export"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openExportTestVault(t *testing.T) (*sqlitevault.Vault, *sqlite.Repository) {
	t.Helper()

	ctx := t.Context()

	v, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatalf("Build vault: %v", err)
	}

	if err = v.Open(ctx); err != nil {
		t.Fatalf("Open vault: %v", err)
	}

	t.Cleanup(func() { _ = v.Close() })

	repo, err := sqlite.NewRepository(v)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}

	return v, repo
}

func mustExportDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", raw, err)
	}

	return d
}

func seedFullVault(t *testing.T, repo *sqlite.Repository) {
	t.Helper()

	ctx := t.Context()

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:    "Chase",
		Name:           "Checking",
		MaskLast4:      "1234",
		AccountGroup:   domain.AccountGroupCash,
		Management:     domain.AccountManagementManaged,
		TaxBucket:      domain.TaxBucketTaxable,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     42_500,
		Fee:            500,
		MonthlyContrib: 50_000,
		CurrentBalance: 1_000_000,
	}, "init")
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	seedContributionCap(t, repo, acct.ID)

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 11, Rate: 45_000, MonthlyContrib: 60_000,
	}, "rate bump"); err != nil {
		t.Fatalf("UpsertAccountRateSchedule: %v", err)
	}

	csvBytes := []byte("Date,Desc,Amount\n2026-11-01,Payroll,1000.00\n")

	if err = repo.StageBatch(ctx, domain.RawArtifact{
		SHA256:           domain.SHA256Hex(csvBytes),
		SourceFormat:     "csv",
		SchemaVersion:    1,
		OriginalFilename: "stmt.csv",
		RawBytes:         csvBytes,
		ProfileJSON:      `{"account":{"institution":"Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"Date","description":"Desc","amount":"Amount"}}`,
		CreatedAt:        "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-rt-1",
		State:          domain.BatchStateVerified,
		SourceFormat:   "csv",
		SchemaVersion:  1,
		ArtifactSHA256: domain.SHA256Hex(csvBytes),
		SummaryJSON:    `{}`,
		CreatedAt:      "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	openBal := domain.Money(900_000)
	closeBal := domain.Money(1_000_000)
	runBal := domain.Money(1_000_000)

	if _, _, err = repo.CommitStatement(ctx, "b-rt-1", acct, domain.Statement{
		ID:             "st-rt-1",
		AccountID:      acct.ID,
		BatchID:        "b-rt-1",
		PeriodStart:    mustExportDate(t, "2026-11-01"),
		PeriodEnd:      mustExportDate(t, "2026-11-30"),
		OpeningBalance: &openBal,
		ClosingBalance: &closeBal,
		Reconciled:     true,
		CreatedAt:      "2026-11-30T00:00:00Z",
	}, []domain.Transaction{
		{
			ID:                 "tx-rt-1",
			AccountID:          acct.ID,
			StatementID:        "st-rt-1",
			BatchID:            "b-rt-1",
			PostedDate:         mustExportDate(t, "2026-11-15"),
			RawDescription:     "PAYROLL",
			DisplayDescription: "Payroll",
			Amount:             100_000,
			RunningBalance:     &runBal,
			DedupeFingerprint:  "fp-tx-rt-1",
		},
	}); err != nil {
		t.Fatalf("CommitStatement: %v", err)
	}

	txs, err := repo.ListTransactions(ctx, ledger.TransactionFilter{})
	if err != nil || len(txs) != 1 {
		t.Fatalf("ListTransactions = (%d, %v)", len(txs), err)
	}

	if _, err = repo.EditTransactionField(
		ctx,
		txs[0].ID,
		ledger.FieldDisplayDescription,
		"Acme Payroll",
		"clean",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	stubBytes := []byte(`{"stubs":[]}`)

	if err = repo.StageBatch(ctx, domain.RawArtifact{
		SHA256:           domain.SHA256Hex(stubBytes),
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "stubs.json",
		RawBytes:         stubBytes,
		CreatedAt:        "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-rt-2",
		State:          domain.BatchStateVerified,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: domain.SHA256Hex(stubBytes),
		SummaryJSON:    `{}`,
		CreatedAt:      "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch 2: %v", err)
	}

	if _, err = repo.CommitPayStubs(ctx, "b-rt-2", []domain.PayStub{
		{
			ID:                "ps-rt-1",
			BatchID:           "b-rt-2",
			PayDate:           mustExportDate(t, "2026-11-15"),
			Source:            "Acme",
			StubType:          domain.StubTypePaycheck,
			Status:            domain.StubStatusActual,
			Gross:             500_000,
			Net:               500_000,
			DedupeFingerprint: "fp-ps-rt-1",
		},
	}); err != nil {
		t.Fatalf("CommitPayStubs: %v", err)
	}

	if _, err = repo.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BaseSalary: 12_000_000, BonusMonth: 3, PaychecksPerYear: 24,
	}, "base"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	if _, err = repo.ApplyBaselineToProjectedMonths(ctx, 2026, "seed"); err != nil {
		t.Fatalf("ApplyBaselineToProjectedMonths: %v", err)
	}

	bkt, _, err := repo.SaveBucket(ctx, domain.Bucket{Name: "RT Custom"}, "add")
	if err != nil {
		t.Fatalf("SaveBucket: %v", err)
	}

	if err = repo.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID: "mg-rt-1", BucketID: bkt.ID, Name: "Acme Corp",
	}); err != nil {
		t.Fatalf("SaveMerchantGroup: %v", err)
	}

	if err = repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID: "rule-rt-1", Priority: 1, Pattern: "PAYROLL", MatchMode: domain.MatchModeContains,
		BucketID: bkt.ID, Enabled: true,
	}); err != nil {
		t.Fatalf("SaveCategorizationRule: %v", err)
	}
}

func loadSnapshotIntoFreshVault(t *testing.T, db *sql.DB, snap ledger.VaultSnapshot) {
	t.Helper()

	ctx := t.Context()

	// Clear seeded presets so we load exact exported flow_types and buckets.
	for _, tbl := range []string{"buckets", "flow_types"} {
		if _, err := db.ExecContext(ctx, "DELETE FROM "+tbl); err != nil {
			t.Fatalf("clear %s: %v", tbl, err)
		}
	}

	loadTaxonomy(t, db, snap)
	loadRawAndBatches(t, db, snap)
	loadAccountsAndStatements(t, db, snap)
	loadHistory(t, db, snap.AccountSnapshotChanges)
	loadIncomeAndAudits(t, db, snap)
}

func mustMarshalStrings(t *testing.T, s []string) string {
	t.Helper()

	if s == nil {
		return "[]"
	}

	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}

	return string(raw)
}

func loadTaxonomy(t *testing.T, db *sql.DB, snap ledger.VaultSnapshot) {
	t.Helper()

	ctx := t.Context()

	for _, f := range snap.FlowTypes {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO flow_types (id, name, behavior, is_preset) VALUES (?, ?, ?, ?)`,
			f.ID, f.Name, string(f.Behavior), f.IsPreset); err != nil {
			t.Fatalf("insert flow_type: %v", err)
		}
	}

	for _, b := range snap.Buckets {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO buckets (id, name, is_preset) VALUES (?, ?, ?)`,
			b.ID, b.Name, b.IsPreset); err != nil {
			t.Fatalf("insert bucket: %v", err)
		}
	}

	for _, g := range snap.MerchantGroups {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO merchant_groups (id, bucket_id, name) VALUES (?, ?, ?)`,
			g.ID, g.BucketID, g.Name); err != nil {
			t.Fatalf("insert merchant_group: %v", err)
		}
	}

	for _, r := range snap.CategorizationRules {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO categorization_rules (id, priority, pattern, match_mode, flow_type_id, merchant_group_id, bucket_id, enabled)
			 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?)`,
			r.ID,
			r.Priority,
			r.Pattern,
			string(r.MatchMode),
			r.FlowTypeID,
			r.MerchantGroupID,
			r.BucketID,
			r.Enabled,
		); err != nil {
			t.Fatalf("insert rule: %v", err)
		}
	}
}

func loadRawAndBatches(t *testing.T, db *sql.DB, snap ledger.VaultSnapshot) {
	t.Helper()

	ctx := t.Context()

	for _, a := range snap.RawArtifacts {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at, profile_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			a.SHA256,
			a.SourceFormat,
			a.SchemaVersion,
			a.OriginalFilename,
			a.RawBytes,
			a.CreatedAt,
			a.ProfileJSON,
		); err != nil {
			t.Fatalf("insert raw_artifact: %v", err)
		}
	}

	for _, b := range snap.ImportBatches {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, committed_at, rolled_back_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''))`,
			b.ID,
			string(b.State),
			b.SourceFormat,
			b.SchemaVersion,
			b.ArtifactSHA256,
			b.SummaryJSON,
			b.CreatedAt,
			b.CommittedAt,
			b.RolledBackAt,
		); err != nil {
			t.Fatalf("insert import_batch: %v", err)
		}
	}
}

func loadAccountsAndStatements(t *testing.T, db *sql.DB, snap ledger.VaultSnapshot) {
	t.Helper()

	ctx := t.Context()

	for _, a := range snap.Accounts {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO accounts (id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
			 annual_rate_micro_pct, fee_micro_pct, monthly_contrib_cents, current_balance_cents, archived, created_at, updated_at, management)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.ID,
			a.Institution,
			a.Name,
			a.MaskLast4,
			string(a.AccountGroup),
			string(a.TaxBucket),
			string(a.RateType),
			a.AnnualRate,
			a.Fee,
			a.MonthlyContrib,
			a.CurrentBalance,
			a.Archived,
			a.CreatedAt,
			a.UpdatedAt,
			a.Management,
		); err != nil {
			t.Fatalf("insert account: %v", err)
		}
	}

	loadContributionCaps(t, db, snap.ContributionCaps)

	for _, s := range snap.AccountRateSchedules {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO account_rate_schedules (account_id, year, month, rate_micro_pct, monthly_contrib_cents)
			 VALUES (?, ?, ?, ?, ?)`,
			s.AccountID,
			s.Year,
			s.Month,
			s.Rate,
			s.MonthlyContrib,
		); err != nil {
			t.Fatalf("insert rate_schedule: %v", err)
		}
	}

	for _, s := range snap.Statements {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO statements (id, account_id, batch_id, period_start, period_end, opening_balance_cents, closing_balance_cents, reconciled, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID,
			s.AccountID,
			s.BatchID,
			s.PeriodStart.String(),
			s.PeriodEnd.String(),
			s.OpeningBalance,
			s.ClosingBalance,
			s.Reconciled,
			s.CreatedAt,
		); err != nil {
			t.Fatalf("insert statement: %v", err)
		}
	}

	for _, tx := range snap.Transactions {
		ov := mustMarshalStrings(t, tx.OverriddenFields)
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO transactions (id, account_id, statement_id, batch_id, posted_date, raw_description, display_description,
			 amount_cents, running_balance_cents, flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
			 VALUES (?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?)`,
			tx.ID,
			tx.AccountID,
			tx.StatementID,
			tx.BatchID,
			tx.PostedDate.String(),
			tx.RawDescription,
			tx.DisplayDescription,
			tx.Amount,
			tx.RunningBalance,
			tx.FlowTypeID,
			tx.MerchantGroupID,
			tx.BucketID,
			tx.DedupeFingerprint,
			ov,
			tx.CreatedAt,
			tx.UpdatedAt,
		); err != nil {
			t.Fatalf("insert transaction: %v", err)
		}
	}

	for _, ps := range snap.PayStubs {
		ov := mustMarshalStrings(t, ps.OverriddenFields)
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO pay_stubs (id, batch_id, pay_date, source, stub_type, status, gross_cents, pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, net_cents, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ps.ID,
			ps.BatchID,
			ps.PayDate.String(),
			ps.Source,
			string(ps.StubType),
			string(ps.Status),
			ps.Gross,
			ps.PreTax,
			ps.Fed,
			ps.State,
			ps.SS,
			ps.Med,
			ps.Net,
			ps.DedupeFingerprint,
			ov,
			ps.CreatedAt,
			ps.UpdatedAt,
		); err != nil {
			t.Fatalf("insert pay_stub: %v", err)
		}
	}
}

func loadIncomeAndAudits(t *testing.T, db *sql.DB, snap ledger.VaultSnapshot) {
	t.Helper()

	ctx := t.Context()

	for _, b := range snap.IncomeBaselines {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO income_baselines (year, base_salary_cents, annual_bonus_cents, bonus_month, paychecks_per_year,
			 fed_rate_micro_pct, state_rate_micro_pct, ss_rate_micro_pct, ss_wage_cap_cents, med_rate_micro_pct, pre_tax_annual_cents)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.Year,
			b.BaseSalary,
			b.AnnualBonus,
			b.BonusMonth,
			b.PaychecksPerYear,
			b.FedRate,
			b.StateRate,
			b.SSRate,
			b.SSWageCap,
			b.MedRate,
			b.PreTaxAnnual,
		); err != nil {
			t.Fatalf("insert income_baseline: %v", err)
		}
	}

	for _, m := range snap.MonthlyIncomePeriods {
		ov := mustMarshalStrings(t, m.OverriddenFields)
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO monthly_income_periods (year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
			 pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.Year,
			m.Month,
			string(m.Status),
			m.PaychecksCount,
			m.Pay,
			m.Bonus,
			m.Passive,
			m.PreTax,
			m.Fed,
			m.State,
			m.SS,
			m.Med,
			ov,
		); err != nil {
			t.Fatalf("insert monthly_income_period: %v", err)
		}
	}

	for _, e := range snap.AuditEvents {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO audit_events (id, entity_type, entity_id, field_name, old_value, new_value, reason, source, batch_id, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?)`,
			e.ID,
			e.EntityType,
			e.EntityID,
			e.FieldName,
			e.OldValue,
			e.NewValue,
			e.Reason,
			string(e.Source),
			e.BatchID,
			e.CreatedAt,
		); err != nil {
			t.Fatalf("insert audit_event: %v", err)
		}
	}
}

func TestExportBundleFullSQLiteRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	srcVault, srcRepo := openExportTestVault(t)
	seedFullVault(t, srcRepo)
	seedOverrides(t, srcRepo)
	seedHistory(t, srcRepo)

	origSnap, err := srcRepo.ReadVaultSnapshot(ctx, true)
	if err != nil {
		t.Fatalf("ReadVaultSnapshot orig: %v", err)
	}

	var buf bytes.Buffer
	if err = export.EncodeBundleV1(&buf, origSnap, export.Options{
		IncludeRawArtifacts: true,
		ExportedAt:          "2026-12-01T12:00:00Z",
	}); err != nil {
		t.Fatalf("EncodeBundleV1: %v", err)
	}

	_, decodedSnap, err := export.DecodeBundleV1(&buf)
	if err != nil {
		t.Fatalf("DecodeBundleV1: %v", err)
	}

	dstVault, dstRepo := openExportTestVault(t)
	loadSnapshotIntoFreshVault(t, dstVault.DB(), decodedSnap)
	compareStoredRecords(t, srcVault.DB(), dstVault.DB())

	restoredSnap, err := dstRepo.ReadVaultSnapshot(ctx, true)
	if err != nil {
		t.Fatalf("ReadVaultSnapshot restored: %v", err)
	}

	if !reflect.DeepEqual(origSnap, restoredSnap) {
		t.Fatalf(
			"round-trip snapshot mismatch:\norig:     %+v\nrestored: %+v",
			origSnap,
			restoredSnap,
		)
	}
}

func seedContributionCap(t *testing.T, repo *sqlite.Repository, accountID string) {
	t.Helper()

	if _, err := repo.SaveContributionCap(t.Context(), domain.ContributionCap{
		Year: 2026, Label: "HSA", AccountID: accountID, AnnualCap: 430_000,
	}, "annual cap"); err != nil {
		t.Fatalf("SaveContributionCap: %v", err)
	}
}

func loadContributionCaps(t *testing.T, db *sql.DB, caps []domain.ContributionCap) {
	t.Helper()

	for _, limitConfig := range caps {
		if _, err := db.ExecContext(
			t.Context(),
			"INSERT INTO contribution_caps (year, label, account_id, annual_cap_cents) VALUES (?, ?, ?, ?)",
			limitConfig.Year,
			limitConfig.Label,
			limitConfig.AccountID,
			limitConfig.AnnualCap,
		); err != nil {
			t.Fatalf("insert contribution cap: %v", err)
		}
	}
}
