package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestCLITableOutputErrors(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"diff", "stage", "commit", "reject", "backup", "restore", "check", "replay-verify", "taxonomy", "rules", "export", "income", "export-stdout"} {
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
	case "income":
		runCLIExpectJSONOK(t, "batches", "batches", "--format", "json", "--vault", vault)
		execFixtureSQL(
			t,
			vault,
			"INSERT INTO income_baselines (year,base_salary_cents,bonus_month,paychecks_per_year) VALUES (2026,12000000,12,12)",
		)

		return append(args, "--year", "2026", "--apply-baseline")
	case "export-stdout":
		return []string{"export", "--vault", vault, "--kind", "transactions"}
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

func TestWriteResetOverrideReportsTableFailure(t *testing.T) {
	t.Parallel()

	event := domain.AuditEvent{ID: "reset"}

	var out bytes.Buffer

	if err := writeResetOverride(
		&out,
		formatTable,
		"transaction",
		"tx",
		"display_description",
		event,
	); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "audit=reset") {
		t.Fatalf("missing audit ID: %s", out.String())
	}

	writer := &nthFailWriter{failOn: 1}
	if err := writeResetOverride(
		writer,
		formatTable,
		"transaction",
		"tx",
		"display_description",
		event,
	); err == nil {
		t.Fatal("failed write reported success")
	}
}

func TestCLIIntegrityAndReplayReportCorruptedArtifact(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault,
		goldenFixturePath(t, "statement.json"))

	execFixtureSQL(t, vault, "UPDATE raw_artifacts SET raw_bytes = X'7B7D'")

	for _, command := range []string{"check", "replay-verify"} {
		for _, format := range []string{"json", "table"} {
			code, stdout, stderr := runCLI(t, command, "--format", format, "--vault", vault)
			if code != exitVerification || !strings.Contains(stdout+stderr, "failed") {
				t.Fatalf(
					"%s %s: code=%d stdout=%q stderr=%q",
					command,
					format,
					code,
					stdout,
					stderr,
				)
			}
		}
	}
}
