package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLINewCommandsValidateBeforeCreatingVault(t *testing.T) {
	t.Parallel()

	for _, command := range []string{
		"accounts", "audit", "backup", "check", "commit", "diff", "export", "income",
		"pay-stubs", "reject", "replay-verify", "reset-override", "restore", "rules", "stage", "taxonomy",
	} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			vault := filepath.Join(t.TempDir(), "vault.db")
			requireCLIUsage(t, command, "--vault", vault, "--unknown")
			requireCLIUsage(t, command)

			if _, err := os.Stat(vault); !os.IsNotExist(err) {
				t.Fatalf("argument validation touched the vault: %v", err)
			}
		})
	}
}

func requireCLIUsage(t *testing.T, args ...string) {
	t.Helper()

	code, _, stderr := runCLI(t, args...)
	if code != exitUsage {
		t.Fatalf("%v: code=%d stderr=%s", args, code, stderr)
	}
}

func TestCLIVaultAndImportOptionErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	statement := goldenFixturePath(t, "statement.json")

	for _, args := range [][]string{
		{"import", "--input-format", "csv", statement},
		{"stage", "--input-format", "unknown", statement},
		{"export", "--kind", "bundle", "--output-format", "csv"},
		{"export", "--kind", "unknown"},
		{"export"},
		{"export", "--kind", "transactions", "--output-format", "unknown"},
		{"backup"},
		{"restore"},
		{"commit"},
		{"reject"},
		{"reset-override"},
		{"reset-override", "--entity", "transaction"},
		{"reset-override", "--entity", "transaction", "--id", "example"},
		{"income"},
		{"income", "--year", "bad"},
		{"pay-stubs", "--year", "bad"},
		{"pay-stubs", "--month", "bad"},
	} {
		requireCLIUsage(
			t,
			append(
				append([]string{args[0], "--vault", vault}, args[1:]...),
				"--format",
				"table",
			)...)
	}

	code, _, stderr := runCLI(t, "import", "--vault", vault, "--input-format", "csv", statement)
	if code != exitUsage || !strings.Contains(stderr, "--profile is required") {
		t.Fatalf("missing profile: code=%d stderr=%q", code, stderr)
	}
}

func TestCLIRejectsCorruptRestoreSourceWithoutReplacingVault(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	backup := filepath.Join(dir, "corrupt.db")

	runCLIExpectJSONOK(
		t,
		"import",
		"import",
		"--format",
		"json",
		"--vault",
		vault,
		goldenFixturePath(t, "statement.json"),
	)
	writeCLIWorkflowFile(t, backup, "not a SQLite backup")

	before, err := os.ReadFile(vault)
	if err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI(
		t,
		"restore",
		"--format",
		"json",
		"--vault",
		vault,
		"--from",
		backup,
	)
	if code != exitVerification || !strings.Contains(stdout, "verification_failed") ||
		stderr != "" {
		t.Fatalf("corrupt restore: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	after, err := os.ReadFile(vault)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(before, after) {
		t.Fatal("a failed restore modified the target file")
	}
}

func TestCLILedgerCommandsReportVaultOpenErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	writeCLIWorkflowFile(t, blocker, "regular file")

	path := filepath.Join(blocker, "vault.db")
	statement := goldenFixturePath(t, "statement.json")

	for _, args := range [][]string{
		{"accounts"},
		{"audit"},
		{"backup", "--out", filepath.Join(dir, "backup.db")},
		{"check"},
		{"commit", "--batch", "missing"},
		{"diff", statement},
		{"export", "--kind", "accounts"},
		{"income", "--year", "2026"},
		{"pay-stubs"},
		{"reject", "--batch", "missing"},
		{"replay-verify"},
		{"rules"},
		{"stage", statement},
		{"taxonomy"},
		{"reset-override", "--entity", "transaction", "--id", "missing", "--field", "display_description"},
	} {
		code, _, stderr := runCLI(t, append([]string{args[0], "--vault", path}, args[1:]...)...)
		if code != exitError || stderr == "" {
			t.Fatalf("%v: expected vault open error, got code=%d stderr=%q", args, code, stderr)
		}
	}
}

func TestCLIIngestionReportsInputAndBatchFailures(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	bad := filepath.Join(dir, "bad.json")
	missing := filepath.Join(dir, "missing.json")

	writeCLIWorkflowFile(t, bad, "not json")

	for _, args := range [][]string{
		{"diff", bad},
		{"stage", bad},
		{"diff", missing},
		{"stage", missing},
		{"import", "--input-format", "csv", "--profile", missing, bad},
		{"import", "--input-format", "csv", "--profile", bad, bad},
		{"commit", "--batch", "missing"},
		{"reject", "--batch", "missing"},
		{"backup", "--out", ":memory:"},
		{"export", "--kind", "accounts", "--out", filepath.Join(missing, "output")},
		{"income", "--year", "2026", "--apply-baseline"},
		{"reset-override", "--entity", "pay_stub", "--id", "missing", "--field", "source"},
		{"reset-override", "--entity", "invalid", "--id", "missing", "--field", "source"},
	} {
		code, _, stderr := runCLI(t, append([]string{args[0], "--vault", vault}, args[1:]...)...)
		if code == exitOK || stderr == "" {
			t.Fatalf("%v: code=%d stderr=%q", args, code, stderr)
		}
	}
}

func TestCLIStageReportsRejectedStatementInBothFormats(t *testing.T) {
	t.Parallel()

	for _, format := range []string{"table", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			vault := filepath.Join(dir, "vault.db")
			fixture := goldenFixturePath(t, "statement.json")

			raw, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}

			invalid := filepath.Join(dir, "invalid.json")
			writeCLIWorkflowFile(
				t,
				invalid,
				strings.ReplaceAll(string(raw), "15594.33", "99999.33"),
			)

			code, stdout, stderr := runCLI(
				t,
				"stage",
				"--vault",
				vault,
				"--format",
				format,
				invalid,
			)
			if code != exitVerification || !strings.Contains(stdout+stderr, "rejected") {
				t.Fatalf("stage rejected: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}
