package sqlite_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openIntegrityRepo(t *testing.T) (*sqlitevault.Vault, *sqlite.Repository) {
	t.Helper()

	v, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatalf("build vault: %v", err)
	}

	if err = v.Open(t.Context()); err != nil {
		t.Fatalf("open vault: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := v.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	repo, err := sqlite.NewRepository(v)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}

	return v, repo
}

func seedHealthyCommittedData(t *testing.T, db *sql.DB) {
	t.Helper()

	ctx := t.Context()
	raw := []byte(`{"schema_version":1}`)
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])

	stmts := []struct {
		query string
		args  []any
	}{
		{
			`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
			 VALUES (?, 'jsonv1', 1, 'stmt.json', ?, '2026-01-01T00:00:00Z')`,
			[]any{sha, raw},
		},
		{
			`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, committed_at)
			 VALUES ('b_1', 'committed', 'jsonv1', 1, ?, '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:01Z')`,
			[]any{sha},
		},
		{
			`INSERT INTO accounts (id, institution, name, mask_last4, account_group, tax_bucket, rate_type, created_at, updated_at)
			 VALUES ('acct_1', 'Amex', 'Checking', '1234', 'cash', 'taxable', 'apy', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			nil,
		},
		{
			`INSERT INTO statements (id, account_id, batch_id, period_start, period_end, opening_balance_cents, closing_balance_cents, reconciled, created_at)
			 VALUES ('stmt_1', 'acct_1', 'b_1', '2026-01-01', '2026-01-31', 10000, 9000, 1, '2026-01-01T00:00:00Z')`,
			nil,
		},
		{
			`INSERT INTO transactions (id, account_id, statement_id, batch_id, posted_date, raw_description, display_description, amount_cents, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
			 VALUES ('tx_1', 'acct_1', 'stmt_1', 'b_1', '2026-01-15', 'COFFEE', 'Coffee', -1000, 'fp_tx_1', '["display_description"]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			nil,
		},
		{
			`INSERT INTO pay_stubs (id, batch_id, pay_date, source, stub_type, status, gross_cents, pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, net_cents, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
			 VALUES ('ps_1', 'b_1', '2026-01-15', 'Acme', 'paycheck', 'actual', 10000, 0, 1000, 500, 620, 145, 7735, 'fp_ps_1', '["source"]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			nil,
		},
	}

	for _, s := range stmts {
		if _, err := db.ExecContext(ctx, s.query, s.args...); err != nil {
			t.Fatalf("seed statement %q: %v", s.query, err)
		}
	}
}

func hasIssueCode(issues []ledger.IntegrityIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}

	return false
}

func TestRepositoryCheckIntegrityEmptyAndHealthy(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)

	emptyReport, err := repo.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("empty CheckIntegrity: %v", err)
	}

	if !emptyReport.Healthy || len(emptyReport.Errors) != 0 || len(emptyReport.Warnings) != 0 {
		t.Fatalf("unexpected empty report: %+v", emptyReport)
	}

	seedHealthyCommittedData(t, v.DB())

	healthyReport, err := repo.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("healthy CheckIntegrity: %v", err)
	}

	if !healthyReport.Healthy || len(healthyReport.Errors) != 0 ||
		len(healthyReport.Warnings) != 0 {
		t.Fatalf("unexpected healthy report: %+v", healthyReport)
	}

	if len(healthyReport.ChecksRun) != 7 {
		t.Fatalf(
			"ChecksRun len = %d, want 7 (%v)",
			len(healthyReport.ChecksRun),
			healthyReport.ChecksRun,
		)
	}
}

func TestRepositoryCheckIntegrityDetectsAllCorruptionAndDrift(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	db := v.DB()
	seedHealthyCommittedData(t, db)

	// 1. Tamper raw_artifacts bytes, bad override JSON, unknown override field,
	//    missing committed_at, rolled_back batch with orphan rows, FK violation,
	//    and post-import statement drift.
	mutations := []string{
		`UPDATE raw_artifacts SET raw_bytes = X'deadbeef'`,
		`UPDATE transactions SET overridden_fields_json = 'not-json', amount_cents = -500 WHERE id = 'tx_1'`,
		`UPDATE pay_stubs SET overridden_fields_json = '["nonexistent_field"]' WHERE id = 'ps_1'`,
		`UPDATE import_batches SET committed_at = NULL WHERE id = 'b_1'`,
		`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, rolled_back_at)
		 SELECT 'b_rb', 'rolled_back', 'jsonv1', 1, sha256, '{}', '2026-01-01T00:00:00Z', NULL FROM raw_artifacts LIMIT 1`,
		`INSERT INTO transactions (id, account_id, statement_id, batch_id, posted_date, raw_description, display_description, amount_cents, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
		 VALUES ('tx_orphan', 'acct_1', NULL, 'b_rb', '2026-01-16', 'ORPHAN', 'Orphan', -100, 'fp_orphan', '[]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`PRAGMA foreign_keys = OFF`,
		`INSERT INTO merchant_groups (id, bucket_id, name) VALUES ('mg_bad', 'missing_bkt', 'OrphanGroup')`,
	}

	for _, q := range mutations {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("inject %q: %v", q, err)
		}
	}

	report, err := repo.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("CheckIntegrity: %v", err)
	}

	if report.Healthy {
		t.Fatalf("expected Healthy=false, got %+v", report)
	}

	for _, wantCode := range []string{
		ledger.CodeForeignKeyViolation,
		ledger.CodeRawArtifactChecksumMismatch,
		ledger.CodeInvalidOverrideJSON,
		ledger.CodeBatchTimestampMissing,
		ledger.CodeRolledBackBatchHasRows,
	} {
		if !hasIssueCode(report.Errors, wantCode) {
			t.Errorf("missing expected error code %q in %+v", wantCode, report.Errors)
		}
	}

	if !hasIssueCode(report.Warnings, ledger.CodeStatementPostImportDrift) {
		t.Errorf(
			"missing expected warning %q in %+v",
			ledger.CodeStatementPostImportDrift,
			report.Warnings,
		)
	}
}

func TestRepositoryCheckIntegrityStatementDriftKeepsHealthyTrue(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())

	if _, err := v.DB().ExecContext(
		ctx,
		`UPDATE transactions SET amount_cents = -500 WHERE id = 'tx_1'`,
	); err != nil {
		t.Fatal(err)
	}

	report, err := repo.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("CheckIntegrity: %v", err)
	}

	if !report.Healthy {
		t.Fatalf("expected Healthy=true on warning-only drift, got errors=%+v", report.Errors)
	}

	if !hasIssueCode(report.Warnings, ledger.CodeStatementPostImportDrift) {
		t.Fatalf("expected statement drift warning, got %+v", report.Warnings)
	}
}

func TestRepositoryCheckIntegrityQueryAndClosedErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)

	if err := v.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.CheckIntegrity(ctx); err == nil {
		t.Fatal("expected CheckIntegrity error on closed vault")
	}

	// Table drop error branches (each integrity query fails when its table is missing).
	for _, dropTable := range []string{
		"schema_migrations",
		"raw_artifacts",
		"transactions",
		"pay_stubs",
		"import_batches",
		"statements",
	} {
		v2, repo2 := openIntegrityRepo(t)
		if _, err := v2.DB().ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
			t.Fatal(err)
		}

		if _, err := v2.DB().ExecContext(ctx, "DROP TABLE "+dropTable); err != nil {
			t.Fatalf("drop %s: %v", dropTable, err)
		}

		if _, err := repo2.CheckIntegrity(ctx); err == nil {
			t.Fatalf("expected error when %s is dropped", dropTable)
		}
	}

	// Ensure domain import used if needed.
	_ = domain.BatchStateCommitted
}

func TestIntegrityUsesMarketChangeWithoutMaskingDrift(t *testing.T) {
	t.Parallel()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())
	ctx := t.Context()

	for _, tc := range []struct {
		change   string
		closing  int
		warnings int
	}{
		{"10.01", 10001, 0}, {"-10.01", 7999, 0}, {"10.01", 10000, 1}, {"bad", 9000, 0},
	} {
		raw := []byte(`{"payload":{"market_change_amount":"` + tc.change + `"}}`)

		hash := domain.SHA256Hex(raw)
		if _, err := v.DB().
			ExecContext(ctx, `INSERT OR IGNORE INTO raw_artifacts (sha256,source_format,schema_version,original_filename,raw_bytes,created_at) VALUES (?,'json_v1',1,'market.json',?,'2026-01-01T00:00:00Z')`, hash, raw); err != nil {
			t.Fatal(err)
		}

		if _, err := v.DB().
			ExecContext(ctx, `UPDATE import_batches SET source_format='json_v1',artifact_sha256=?1; UPDATE statements SET closing_balance_cents=?2`, hash, tc.closing); err != nil {
			t.Fatal(err)
		}

		report, err := repo.CheckIntegrity(ctx)
		if tc.change == "bad" {
			if err == nil {
				t.Fatal("accepted corrupt market change")
			}

			continue
		}

		if err != nil || !report.Healthy || len(report.Warnings) != tc.warnings {
			t.Fatalf("market case %+v: %+v %v", tc, report, err)
		}
	}
}
