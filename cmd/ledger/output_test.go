package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

func decodeJSONObject(t *testing.T, raw string) map[string]any {
	t.Helper()

	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		t.Fatalf("stdout is not a single valid JSON object: %v\nraw=%q", err, raw)
	}

	return obj
}

func runCLIExpectJSONOK(t *testing.T, wantCmd string, args ...string) string {
	t.Helper()

	code, stdout, stderr := runCLI(t, args...)
	if code != exitOK || stderr != "" {
		t.Fatalf("%s json = (%d, %q, %q)", wantCmd, code, stdout, stderr)
	}

	obj := decodeJSONObject(t, stdout)
	if obj["ok"] != true || obj["command"] != wantCmd {
		t.Fatalf("unexpected %s json: %+v", wantCmd, obj)
	}

	return stdout
}

func TestCLIJSONVerifyImportAndBatches(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")
	stmtPath := goldenFixturePath(t, "statement.json")

	runCLIExpectJSONOK(t, "verify", "verify", "--format", "json", "--vault", vaultPath, stmtPath)
	runCLIExpectJSONOK(t, "import", "--format=json", "import", "--vault", vaultPath, stmtPath)

	// Duplicate import fails with exitConflict (4) and single JSON error envelope.
	code, stdout, stderr := runCLI(t, "import", "--format", "json", "--vault", vaultPath, stmtPath)
	if code != exitConflict || stderr != "" {
		t.Fatalf("dup import json = (%d, %q, %q), want exit %d", code, stdout, stderr, exitConflict)
	}

	dupObj := decodeJSONObject(t, stdout)
	if dupObj["ok"] != false || dupObj["command"] != "import" {
		t.Fatalf("unexpected dup import error json: %+v", dupObj)
	}

	batchesOut := runCLIExpectJSONOK(
		t,
		"batches",
		"batches",
		"--format",
		"json",
		"--vault",
		vaultPath,
	)

	var env struct {
		Data []cliBatchJSON `json:"data"`
	}
	if err := json.Unmarshal([]byte(batchesOut), &env); err != nil || len(env.Data) < 2 {
		t.Fatalf("decode batches data: (%+v, %v)", env, err)
	}
}

func TestCLIJSONTransactionsEditAndRollback(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")
	stmtPath := goldenFixturePath(t, "statement.json")

	impOut := runCLIExpectJSONOK(
		t,
		"import",
		"import",
		"--format",
		"json",
		"--vault",
		vaultPath,
		stmtPath,
	)

	var impEnv struct {
		Data cliImportJSON `json:"data"`
	}
	if err := json.Unmarshal([]byte(impOut), &impEnv); err != nil {
		t.Fatalf("decode import data: %v", err)
	}

	txOut := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vaultPath,
	)

	var txEnv struct {
		Data []cliTransactionJSON `json:"data"`
	}
	if err := json.Unmarshal([]byte(txOut), &txEnv); err != nil || len(txEnv.Data) == 0 {
		t.Fatalf("decode transactions data: (%+v, %v)", txEnv, err)
	}

	runCLIExpectJSONOK(
		t,
		"edit",
		"edit",
		"--format",
		"json",
		"--vault",
		vaultPath,
		"--tx",
		txEnv.Data[0].ID,
		"--field",
		"display_description",
		"--value",
		"Edited Desc",
		"--reason",
		"test",
	)

	reset := runCLIExpectJSONOK(t, "reset-override", "reset-override", "--format", "json",
		"--vault", vaultPath, "--entity", "transaction", "--id", txEnv.Data[0].ID,
		"--field", "display_description", "--reason", "release pin")
	if !strings.Contains(reset, `"reason":"release pin"`) {
		t.Fatalf("reset audit missing reason: %s", reset)
	}

	runCLIExpectJSONOK(
		t, "rollback", "rollback", "--format", "json", "--vault", vaultPath,
		"--batch", impEnv.Data.Batch.ID, "--force",
	)
}

func TestCLITransactionsFilterFlagsAndInvalidDates(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")
	stmtPath := goldenFixturePath(t, "statement.json")

	unopenedVault := filepath.Join(tmpDir, "should-not-exist.db")

	code, _, stderr := runCLI(t, "transactions", "--vault", unopenedVault, "--from", "11/01/2026")
	if code != exitUsage || stderr == "" {
		t.Fatalf("bad --from = (%d, %q), want exit %d", code, stderr, exitUsage)
	}

	if _, statErr := os.Stat(unopenedVault); !os.IsNotExist(statErr) {
		t.Fatalf("vault should not have been opened/created on bad --from")
	}

	if c, _, _ := runCLI(
		t,
		"transactions",
		"--vault",
		unopenedVault,
		"--to",
		"bad-date",
	); c != exitUsage {
		t.Fatalf("bad --to = %d, want exit %d", c, exitUsage)
	}

	if c, _, s := runCLI(t, "import", "--vault", vaultPath, stmtPath); c != exitOK {
		t.Fatalf("import failed: %d %s", c, s)
	}

	filteredOut := runCLIExpectJSONOK(
		t, "transactions", "transactions", "--format", "json", "--vault", vaultPath,
		"--from", "2026-11-01", "--to", "2026-11-30", "--search", "DUNKIN",
	)

	var filteredEnv struct {
		Data []cliTransactionJSON `json:"data"`
	}
	if err := json.Unmarshal(
		[]byte(filteredOut),
		&filteredEnv,
	); err != nil ||
		len(filteredEnv.Data) == 0 {
		t.Fatalf("expected matching DUNKIN transaction, got (%+v, %v)", filteredEnv, err)
	}

	emptyOut := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vaultPath,
		"--overridden-only",
	)

	var emptyEnv struct {
		Data []cliTransactionJSON `json:"data"`
	}
	if err := json.Unmarshal([]byte(emptyOut), &emptyEnv); err != nil || len(emptyEnv.Data) != 0 {
		t.Fatalf("expected 0 overridden transactions, got (%+v, %v)", emptyEnv, err)
	}

	if c, _, _ := runCLI(
		t, "transactions", "--vault", vaultPath, "--from", "2026-11-30", "--to", "2026-11-01",
	); c != exitVerification {
		t.Fatalf("inverted date range exit = %d, want %d", c, exitVerification)
	}
}

func TestCLIFormatErrorsAndExitCodes(t *testing.T) {
	t.Parallel()

	if c, _, s := runCLI(t, "--format", "xml", "batches"); c != exitUsage || s == "" {
		t.Fatalf("--format xml = (%d, %q), want exit %d", c, s, exitUsage)
	}

	if c, _, _ := runCLI(t, "--format"); c != exitUsage {
		t.Fatalf("bare --format = %d, want exit %d", c, exitUsage)
	}

	code, stdout, _ := runCLI(t, "--format", "json")
	if code != exitUsage || decodeJSONObject(t, stdout)["ok"] != false {
		t.Fatalf("--format json missing cmd = (%d, %q)", code, stdout)
	}

	if c, _, _ := runCLI(t, "batches", "--", "--format=xml"); c != exitUsage {
		t.Fatalf("post-separator arg = %d, want exit %d", c, exitUsage)
	}

	tmpDir := t.TempDir()

	badStmt := filepath.Join(tmpDir, "bad.json")
	if err := os.WriteFile(badStmt, []byte(`{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "test",
		"exported_at": "2026-12-01T00:00:00Z",
		"payload": {
			"account": {"institution":"A","name":"B","account_group":"cash","tax_bucket":"taxable"},
			"period": {"start_date":"2026-11-01","end_date":"2026-11-30"},
			"opening_balance": "10.00",
			"closing_balance": "999.00",
			"transactions": [{"posted_date":"2026-11-02","description":"X","amount":"-1.00"}]
		}
	}`), 0o600); err != nil {
		t.Fatalf("write badStmt: %v", err)
	}

	code, stdout, stderr := runCLI(
		t,
		"verify",
		"--format",
		"json",
		"--vault",
		filepath.Join(tmpDir, "v.db"),
		badStmt,
	)
	if code != exitVerification || stderr != "" {
		t.Fatalf(
			"verify bad json = (%d, %q, %q), want exit %d",
			code,
			stdout,
			stderr,
			exitVerification,
		)
	}

	_ = decodeJSONObject(t, stdout)

	if c, _, _ := runCLI(
		t,
		"rollback",
		"--vault",
		filepath.Join(tmpDir, "v.db"),
		"--batch",
		"missing",
	); c != exitNotFound {
		t.Fatalf("missing batch exit = %d, want %d", c, exitNotFound)
	}
}

func TestCLIJSONWriteFailuresAndReportConversion(t *testing.T) {
	t.Parallel()

	if gotCode, gotStr := resolveExitAndCode(
		errors.New("disk io"),
	); gotCode != exitError ||
		gotStr != "runtime_error" {
		t.Fatalf("resolveExitAndCode(runtime) = (%d, %q)", gotCode, gotStr)
	}

	var errBuf bytes.Buffer
	if c := handleMissingCommand(
		formatJSON,
		&nthFailWriter{failOn: 1},
		&errBuf,
	); c != exitUsage ||
		errBuf.Len() == 0 {
		t.Fatalf("handleMissingCommand write fail = (%d, %q)", c, errBuf.String())
	}

	errBuf.Reset()

	if c := handleCommandError(
		"verify",
		formatJSON,
		domain.ErrNotFound,
		&nthFailWriter{failOn: 1},
		&errBuf,
	); c != exitNotFound ||
		errBuf.Len() == 0 {
		t.Fatalf("handleCommandError write fail = (%d, %q)", c, errBuf.String())
	}

	repJSON := reportToCLIJSON(&controller.VerificationReport{
		Errors:   []verify.Issue{{Code: "e1", Field: "f1", Message: "m1"}},
		Warnings: []verify.Issue{{Code: "w1", Field: "f2", Message: "m2"}},
		Conflicts: []verify.Conflict{
			{
				Kind:             "transaction",
				EntityID:         "tx-1",
				Fingerprint:      "fp",
				OverriddenFields: nil,
				Message:          "c1",
			},
		},
	})
	if len(repJSON.Errors) != 1 || len(repJSON.Warnings) != 1 || len(repJSON.Conflicts) != 1 {
		t.Fatalf("unexpected repJSON: %+v", repJSON)
	}
}
