package sqlitevault_test

import (
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func TestManagementMigrationDoesNotInferFromAccountName(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "vault.db")
	files := readLegacyMigrations(t, "0001_initial.sql", "0002_account_snapshot_history.sql",
		"0003_raw_artifact_profile.sql", "0004_contribution_caps.sql")

	legacy, err := sqlitevault.NewVaultBuilder().WithPath(path).
		WithMigrations(files, "migrations").Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = legacy.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err = legacy.DB().ExecContext(t.Context(), `
INSERT INTO accounts (id, institution, name, account_group, tax_bucket, rate_type, created_at, updated_at)
VALUES ('acct', 'Bank', 'Managed Brokerage', 'brokerage', 'taxable', 'return', '', '')`); err != nil {
		t.Fatal(err)
	}

	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}

	verifyManagementUpgrade(t, path)
}

func verifyManagementUpgrade(t *testing.T, path string) {
	t.Helper()

	vault, err := sqlitevault.NewVaultBuilder().WithPath(path).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = vault.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = vault.Close() })

	if count := queryInt(
		t,
		vault.DB(),
		"SELECT COUNT(*) FROM accounts WHERE id = 'acct' AND management = ''",
	); count != 1 {
		t.Fatalf("legacy account did not remain unspecified: count=%d", count)
	}
}
