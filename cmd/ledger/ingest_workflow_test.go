package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIDiffAndRejectPreserveCanonicalLedger(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	statement := goldenFixturePath(t, "statement.json")

	before := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vault,
	)

	preview := runCLIExpectJSONOK(
		t,
		"diff",
		"diff",
		"--format",
		"json",
		"--vault",
		vault,
		statement,
	)
	if !strings.Contains(preview, `"to_add":2`) || !strings.Contains(preview, `"can_commit":true`) {
		t.Fatalf("unexpected preview: %s", preview)
	}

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
	id := stagedCLIBatchID(t, staged)

	rejected := runCLIExpectJSONOK(
		t,
		"reject",
		"reject",
		"--format",
		"json",
		"--vault",
		vault,
		"--batch",
		id,
	)
	if !strings.Contains(rejected, `"state":"rejected"`) {
		t.Fatalf("unexpected rejection: %s", rejected)
	}

	after := runCLIExpectJSONOK(
		t,
		"transactions",
		"transactions",
		"--format",
		"json",
		"--vault",
		vault,
	)
	if before != after {
		t.Fatalf(
			"staging or rejecting changed canonical transactions: before=%s after=%s",
			before,
			after,
		)
	}
}

func stagedCLIBatchID(t *testing.T, raw string) string {
	t.Helper()

	var envelope struct {
		Data struct {
			Batch cliBatchJSON `json:"batch"`
		} `json:"data"`
	}

	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatal(err)
	}

	if envelope.Data.Batch.ID == "" {
		t.Fatalf("missing batch ID: %s", raw)
	}

	return envelope.Data.Batch.ID
}

func TestCLIIncomeAppliesBaselineAndPreservesActuals(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	runCLIExpectJSONOK(t, "batches", "batches", "--format", "json", "--vault", vault)

	execFixtureSQL(t, vault, `
		INSERT INTO income_baselines (year, base_salary_cents, bonus_month, paychecks_per_year)
		VALUES (2026, 12000000, 12, 12);
		INSERT INTO monthly_income_periods (year, month, status, pay_cents)
		VALUES (2026, 1, 'actual', 123400), (2026, 2, 'projected', 0);
	`)

	runCLIExpectJSONOK(
		t,
		"income",
		"income",
		"--format",
		"json",
		"--vault",
		vault,
		"--year",
		"2026",
		"--apply-baseline",
	)

	out := runCLIExpectJSONOK(
		t,
		"income",
		"income",
		"--format",
		"json",
		"--vault",
		vault,
		"--year",
		"2026",
	)
	if !strings.Contains(out, "1234.00") || !strings.Contains(out, "10000.00") {
		t.Fatalf("unexpected actual or projected pay: %s", out)
	}

	code, stdout, stderr := runCLI(
		t,
		"income",
		"--vault",
		vault,
		"--year",
		"2026",
		"--apply-baseline",
	)
	if code != exitOK || !strings.Contains(stdout, "months_updated=") || stderr != "" {
		t.Fatalf("apply baseline in table mode: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestCLIRendersPopulatedLedgerInBothFormats(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault,
		goldenFixturePath(t, "pay_stubs.json"))
	execFixtureSQL(t, vault, `
		INSERT INTO categorization_rules (id, pattern, match_mode) VALUES ('sample-rule', 'Market', 'contains');
		INSERT INTO monthly_income_periods (year, month, status, pay_cents) VALUES (2026, 1, 'actual', 123400);
		INSERT INTO audit_events (id, entity_type, entity_id, field_name, source, created_at)
		VALUES ('sample-audit', 'transaction', 'tx', 'bucket', 'manual', '2026-01-01T00:00:00Z');
	`)

	for _, args := range [][]string{
		{"pay-stubs", "--year", "2026"}, {"rules"}, {"income", "--year", "2026"}, {"audit"},
	} {
		for _, format := range []string{"table", "json"} {
			code, stdout, stderr := runCLI(
				t,
				append([]string{args[0], "--vault", vault, "--format", format}, args[1:]...)...)
			if code != exitOK || stdout == "" || stderr != "" {
				t.Fatalf("%v %s: code=%d stdout=%q stderr=%q", args, format, code, stdout, stderr)
			}
		}
	}
}

func TestCLIDiffIncludesExistingBalance(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	statement := goldenFixturePath(t, "statement.json")
	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault, statement)

	out := runCLIExpectJSONOK(t, "diff", "diff", "--format", "json", "--vault", vault, statement)
	if !strings.Contains(out, `"before_balance":"15594.33"`) {
		t.Fatalf("missing current balance: %s", out)
	}
}
