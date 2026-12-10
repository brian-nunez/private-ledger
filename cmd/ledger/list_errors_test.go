package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestListCommandsReturnVaultReadErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		command string
		query   string
	}{
		{command: "batches", query: "ALTER TABLE import_batches RENAME TO damaged_batches"},
		{command: "transactions", query: "ALTER TABLE transactions RENAME TO damaged_transactions"},
	}

	for _, tc := range cases {
		t.Run(tc.command, func(t *testing.T) {
			t.Parallel()

			vaultPath := filepath.Join(t.TempDir(), "vault.db")

			ctrl, err := openController(t.Context(), vaultPath)
			if err != nil {
				t.Fatal(err)
			}

			if closeErr := ctrl.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}

			execFixtureSQL(t, vaultPath, tc.query)

			code, stdout, stderr := runCLI(t, tc.command, "--vault", vaultPath)
			if code != exitError || stdout != "" || !strings.Contains(stderr, "list "+tc.command) {
				t.Fatalf(
					"list %s = (%d, %q, %q), want read error",
					tc.command,
					code,
					stdout,
					stderr,
				)
			}
		})
	}
}

func execFixtureSQL(t *testing.T, path, query string) {
	t.Helper()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	if _, execErr := db.ExecContext(t.Context(), query); execErr != nil {
		t.Fatal(execErr)
	}
}

func TestWriteTableReturnsErrorWhileWritingRow(t *testing.T) {
	t.Parallel()

	err := writeTable(
		&nthFailWriter{failOn: 1}, "entries", "HEADER", []string{"first\tcell\f"},
		func(row string) string { return row },
	)
	if err == nil || !strings.Contains(err.Error(), "write entries table row") {
		t.Fatalf("write table = %v, want row write error", err)
	}
}
