package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestCLITableOutputErrors(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"diff", "stage", "commit", "reject", "backup", "restore", "check", "replay-verify", "taxonomy", "rules", "export"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			vault := filepath.Join(dir, "vault.db")
			args := cliWriterWorkflowArgs(t, command, vault, dir)

			code, stdout, errText := runCLI(t, args...)
			if code != exitOK || stdout == "" || errText != "" {
				t.Fatalf("table result: code=%d stdout=%q stderr=%q", code, stdout, errText)
			}

			dir = t.TempDir()
			vault = filepath.Join(dir, "vault.db")
			args = cliWriterWorkflowArgs(t, command, vault, dir)

			var stderr bytes.Buffer

			if failCode := run(
				t.Context(),
				args,
				&nthFailWriter{failOn: 1},
				&stderr,
			); failCode != exitError {
				t.Fatalf("code=%d stderr=%q", failCode, stderr.String())
			}
		})
	}
}

func cliWriterWorkflowArgs(t *testing.T, command, vault, dir string) []string {
	t.Helper()

	args := []string{command, "--vault", vault}
	statement := goldenFixturePath(t, "statement.json")

	switch command {
	case "diff", "stage":
		return append(args, statement)
	case "commit", "reject":
		staged := runCLIExpectJSONOK(
			t,
			"stage",
			"stage",
			"--format",
			"json",
			"--vault",
			vault,
			statement,
		)

		return append(args, "--batch", stagedCLIBatchID(t, staged))
	case "backup":
		return append(args, "--out", filepath.Join(dir, "backup.db"))
	case "restore":
		backup := filepath.Join(dir, "backup.db")
		runCLIExpectJSONOK(
			t,
			"backup",
			"backup",
			"--format",
			"json",
			"--vault",
			vault,
			"--out",
			backup,
		)

		return append(args, "--from", backup)
	case "rules":
		return append(args, "--apply")
	case "export":
		return append(
			args,
			"--kind",
			"transactions",
			"--out",
			filepath.Join(dir, "transactions.json"),
		)
	}

	return args
}

func TestCLIDamagedVaultReadFailures(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		table string
		args  []string
	}{
		{"accounts", []string{"accounts"}},
		{"pay_stubs", []string{"pay-stubs"}},
		{"categorization_rules", []string{"rules"}},
		{"categorization_rules", []string{"rules", "--apply"}},
		{"flow_types", []string{"taxonomy"}},
		{"buckets", []string{"taxonomy"}},
		{"merchant_groups", []string{"taxonomy"}},
		{"monthly_income_periods", []string{"income", "--year", "2026"}},
		{"audit_events", []string{"audit"}},
		{"transactions", []string{"export", "--kind", "transactions"}},
		{"accounts", []string{"export", "--kind", "bundle"}},
		{"import_batches", []string{"replay-verify"}},
		{"raw_artifacts", []string{"check"}},
	} {
		t.Run(tc.args[0]+"/"+tc.table, func(t *testing.T) {
			t.Parallel()

			vault := filepath.Join(t.TempDir(), "vault.db")
			runCLIExpectJSONOK(t, "batches", "batches", "--format", "json", "--vault", vault)
			execFixtureSQL(t, vault, "ALTER TABLE "+tc.table+" RENAME TO damaged_table")

			code, _, stderr := runCLI(
				t,
				append([]string{tc.args[0], "--vault", vault}, tc.args[1:]...)...)
			if code == exitOK || stderr == "" {
				t.Fatalf("%v on damaged vault: code=%d stderr=%q", tc.args, code, stderr)
			}
		})
	}
}
