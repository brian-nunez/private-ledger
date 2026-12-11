package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIBackupRestoreRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	backup := filepath.Join(dir, "backup.db")
	restored := filepath.Join(dir, "restored.db")
	statement := goldenFixturePath(t, "statement.json")

	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault, statement)
	runCLIExpectJSONOK(t, "check", "check", "--format", "json", "--vault", vault)
	runCLIExpectJSONOK(t, "replay-verify", "replay-verify", "--format", "json", "--vault", vault)
	runCLIExpectJSONOK(t, "backup", "backup", "--format", "json", "--vault", vault, "--out", backup)
	runCLIExpectJSONOK(
		t,
		"restore",
		"restore",
		"--format",
		"json",
		"--vault",
		restored,
		"--from",
		backup,
	)

	before := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vault,
	)

	after := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		restored,
	)
	if before != after {
		t.Fatalf("transactions changed across restore: before=%s after=%s", before, after)
	}
}

func TestCLIExportPreservesExistingVaultFile(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	statement := goldenFixturePath(t, "statement.json")
	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault, statement)

	before, err := os.ReadFile(vault)
	if err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runCLI(
		t,
		"export",
		"--vault",
		vault,
		"--kind",
		"transactions",
		"--out",
		vault,
	)
	if code != exitError {
		t.Fatalf("export over vault: code=%d stderr=%q", code, stderr)
	}

	after, err := os.ReadFile(vault)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(before, after) {
		t.Fatal("export modified the vault")
	}
}

func TestCLIUsesExplicitCSVProfile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	profile := filepath.Join(dir, "profile.json")
	input := filepath.Join(dir, "bank.csv")

	writeCLIWorkflowFile(t, profile, `{
		"account":{"institution":"Test Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`)
	writeCLIWorkflowFile(t, input, "Date,Desc,Amt\n2026-11-01,Pay,100.00\n")

	csvArgs := []string{
		"--format",
		"json",
		"--vault",
		vault,
		"--input-format",
		"csv",
		"--profile",
		profile,
		input,
	}

	runCLIExpectJSONOK(t, "verify", append([]string{"verify"}, csvArgs...)...)
	runCLIExpectJSONOK(t, "import", append([]string{"import"}, csvArgs...)...)

	txs := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vault,
	)
	if !strings.Contains(txs, `"amount":"100.00"`) {
		t.Fatalf("CSV transaction missing from vault: %s", txs)
	}
}

func TestCLICSVStageCommitAndReplayUseStoredProfile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	profile := filepath.Join(dir, "profile.json")
	input := filepath.Join(dir, "bank.csv")

	writeCLIWorkflowFile(t, profile, `{
		"account":{"institution":"Test Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"invert_sign":true,
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`)
	writeCLIWorkflowFile(t, input, "Date,Desc,Amt\n2026-11-01,Payment,100.00\n")

	staged := runCLIExpectJSONOK(t, "stage", "stage", "--format", "json", "--vault", vault,
		"--input-format", "csv", "--profile", profile, input)

	id := stagedCLIBatchID(t, staged)

	if err := os.Remove(profile); err != nil {
		t.Fatal(err)
	}

	runCLIExpectJSONOK(
		t,
		"commit",
		"commit",
		"--format",
		"json",
		"--vault",
		vault,
		"--batch",
		id,
	)
	runCLIExpectJSONOK(t, "replay-verify", "replay-verify", "--format", "json", "--vault", vault)

	txs := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vault,
	)
	if !strings.Contains(txs, `"amount":"-100.00"`) {
		t.Fatalf("stored sign inversion was lost: %s", txs)
	}
}

func writeCLIWorkflowFile(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCLIReadsLedgerInBothFormats(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"accounts"},
		{"pay-stubs"},
		{"rules"},
		{"rules", "--apply"},
		{"taxonomy"},
		{"income", "--year", "2026"},
		{"audit"},
		{"check"},
		{"replay-verify"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()

			vault := filepath.Join(t.TempDir(), "vault.db")
			statement := goldenFixturePath(t, "statement.json")
			runCLIExpectJSONOK(
				t,
				"import",
				"import",
				"--format",
				"json",
				"--vault",
				vault,
				statement,
			)

			vaultArgs := append([]string{"--vault", vault}, args[1:]...)

			code, stdout, stderr := runCLI(t, append([]string{args[0]}, vaultArgs...)...)
			if code != exitOK || stdout == "" || stderr != "" {
				t.Fatalf("table output: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}

			runCLIExpectJSONOK(
				t,
				args[0],
				append([]string{args[0], "--format", "json"}, vaultArgs...)...)
		})
	}
}
