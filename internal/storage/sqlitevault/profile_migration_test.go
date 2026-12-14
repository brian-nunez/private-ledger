package sqlitevault_test

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func TestProfileMigrationPreservesLegacyArtifact(t *testing.T) {
	t.Parallel()

	legacyMigrations := readLegacyMigrations(
		t,
		"0001_initial.sql",
		"0002_account_snapshot_history.sql",
	)

	path := filepath.Join(t.TempDir(), "vault.db")

	legacy, err := sqlitevault.NewVaultBuilder().WithPath(path).
		WithMigrations(legacyMigrations, "migrations").Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = legacy.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if _, err = legacy.DB().ExecContext(t.Context(), `
		INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
		VALUES ('legacy-csv', 'csv', 1, 'ledger.csv', X'446174652C416D74', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}

	verifyUpgradedProfile(t, path)
}

func verifyUpgradedProfile(t *testing.T, path string) {
	t.Helper()

	upgraded, err := sqlitevault.NewVaultBuilder().WithPath(path).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = upgraded.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := upgraded.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	var raw []byte

	var profile string

	err = upgraded.DB().QueryRowContext(t.Context(), `
		SELECT raw_bytes, profile_json FROM raw_artifacts WHERE sha256 = 'legacy-csv'`).Scan(&raw, &profile)
	if err != nil || string(raw) != "Date,Amt" || profile != "" {
		t.Fatalf("legacy artifact bytes=%q profile=%q error=%v", raw, profile, err)
	}
}

func readLegacyMigrations(t *testing.T, files ...string) fstest.MapFS {
	t.Helper()

	legacyMigrations := make(fstest.MapFS)

	for _, file := range files {
		name := filepath.Join("migrations", file)

		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}

		legacyMigrations[name] = &fstest.MapFile{Data: source}
	}

	return legacyMigrations
}
