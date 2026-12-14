package export_test

import (
	"bytes"
	"database/sql"
	"reflect"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/export"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
)

func seedOverrides(t *testing.T, repo *sqlite.Repository) {
	t.Helper()
	ctx := t.Context()

	stubs, err := repo.ListPayStubsFiltered(ctx, ledger.PayStubFilter{})
	if err != nil || len(stubs) != 1 {
		t.Fatalf("pay stubs: %v", err)
	}

	if _, err = repo.EditPayStubField(
		ctx,
		stubs[0].ID,
		ledger.PayStubFieldSource,
		"Corrected source",
		"correction",
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.EditMonthlyIncomeField(
		ctx,
		2026,
		11,
		ledger.IncomePeriodFieldPayCents,
		"77777",
		"monthly correction",
	); err != nil {
		t.Fatal(err)
	}
}

func seedHistory(t *testing.T, repo *sqlite.Repository) {
	t.Helper()
	ctx := t.Context()

	raw := []byte(`{"payload_type":"account_snapshot","payload":{"as_of_date":"2026-12-01"}}`)
	artifact := domain.RawArtifact{
		SHA256:           domain.SHA256Hex(raw),
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "balances.json",
		RawBytes:         raw,
	}

	batch := domain.ImportBatch{
		ID:             "balances",
		SourceFormat:   artifact.SourceFormat,
		SchemaVersion:  1,
		State:          domain.BatchStateVerified,
		ArtifactSHA256: artifact.SHA256,
	}
	if err := repo.StageBatch(ctx, artifact, batch); err != nil {
		t.Fatal(err)
	}

	accounts, err := repo.ListAccounts(ctx)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts: %v", err)
	}

	updated := accounts[0]
	updated.CurrentBalance = -12345
	updated.AnnualRate = 12001
	created := updated
	created.ID = ""
	created.Name = "New savings"

	created.CurrentBalance = 9007199254740993
	if _, err = repo.CommitAccountSnapshot(
		ctx,
		batch.ID,
		[]domain.Account{updated, created},
	); err != nil {
		t.Fatal(err)
	}
}

func readTable(t *testing.T, db *sql.DB, table string) [][]any {
	t.Helper()

	var projection string
	if err := db.QueryRowContext(t.Context(), `SELECT group_concat(printf('"%w"',name), ',') FROM pragma_table_info(?)`, table).
		Scan(&projection); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryContext(
		t.Context(),
		"SELECT "+projection+" FROM "+table+" ORDER BY 1, 2, 3",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}

	var records [][]any

	for rows.Next() {
		record := make([]any, len(cols))

		args := make([]any, len(cols))
		for i := range record {
			args[i] = &record[i]
		}

		if err = rows.Scan(args...); err != nil {
			t.Fatal(err)
		}

		records = append(records, record)
	}

	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}

	return records
}

func compareStoredRecords(t *testing.T, src, dst *sql.DB) {
	t.Helper()

	rows, err := src.QueryContext(t.Context(), `SELECT name FROM sqlite_schema
 WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations'
 ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	var tables []string

	for rows.Next() {
		var table string
		if err = rows.Scan(&table); err != nil {
			t.Fatal(err)
		}

		tables = append(tables, table)
	}

	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}

	for _, table := range tables {
		original := readTable(t, src, table)

		restored := readTable(t, dst, table)
		if !reflect.DeepEqual(original, restored) {
			t.Errorf(
				"%s mismatch: %d source rows, %d reconstructed rows",
				table,
				len(original),
				len(restored),
			)
		}
	}
}

func loadHistory(t *testing.T, db *sql.DB, changes []ledger.AccountSnapshotChange) {
	t.Helper()

	for _, c := range changes {
		_, err := db.ExecContext(
			t.Context(),
			`INSERT INTO account_snapshot_changes (
  id, batch_id, account_id, action, prev_balance_cents, prev_annual_rate_micro_pct,
  prev_fee_micro_pct, prev_monthly_contrib_cents, prev_rate_type, prev_account_group,
  prev_tax_bucket, new_balance_cents, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.ID,
			c.BatchID,
			c.AccountID,
			c.Action,
			c.PreviousBalance,
			c.PreviousAnnualRate,
			c.PreviousFee,
			c.PreviousMonthlyContribution,
			c.PreviousRateType,
			c.PreviousAccountGroup,
			c.PreviousTaxBucket,
			c.NewBalance,
			c.CreatedAt,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestReconstructedSnapshotRetainsRollback(t *testing.T) {
	t.Parallel()
	src, repo := openExportTestVault(t)
	seedFullVault(t, repo)
	seedOverrides(t, repo)
	seedHistory(t, repo)

	snap, err := repo.ReadVaultSnapshot(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}

	var bundle bytes.Buffer
	if err = export.EncodeBundleV1(
		&bundle,
		snap,
		export.Options{IncludeRawArtifacts: true},
	); err != nil {
		t.Fatal(err)
	}

	_, decoded, err := export.DecodeBundleV1(&bundle)
	if err != nil {
		t.Fatal(err)
	}

	dst, restored := openExportTestVault(t)
	loadSnapshotIntoFreshVault(t, dst.DB(), decoded)
	compareStoredRecords(t, src.DB(), dst.DB())

	if len(decoded.AccountSnapshotChanges) != 2 {
		t.Fatal("missing account history")
	}

	if _, err = restored.RollbackBatch(t.Context(), "balances", false); err != nil {
		t.Fatal(err)
	}

	accounts, err := restored.ListAccounts(t.Context())
	if err != nil || len(accounts) != 1 || accounts[0].CurrentBalance != 1000000 ||
		accounts[0].AnnualRate != 42500 {
		t.Fatalf("rollback: %+v, %v", accounts, err)
	}
}
