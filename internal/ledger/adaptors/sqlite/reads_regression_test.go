package sqlite_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type repositoryRead struct {
	name string
	run  func(context.Context) error
}

func readError[T any](_ T, err error) error {
	return err
}

func lookupError[T any](_ T, _ bool, err error) error {
	return err
}

func repositoryReads(repo *sqlite.Repository) []repositoryRead {
	return []repositoryRead{
		{"has artifact", func(ctx context.Context) error {
			return readError(repo.HasCommittedArtifact(ctx, "hash"))
		}},
		{"find account", func(ctx context.Context) error {
			return lookupError(repo.FindAccountByKey(ctx, "bank", "name", "1234"))
		}},
		{"latest statement", func(ctx context.Context) error {
			return lookupError(repo.LatestStatementForAccount(ctx, "account"))
		}},
		{"find transaction", func(ctx context.Context) error {
			return lookupError(repo.FindTransactionByFingerprint(ctx, "fingerprint"))
		}},
		{"find pay stub", func(ctx context.Context) error {
			return lookupError(repo.FindPayStubByFingerprint(ctx, "fingerprint"))
		}},
		{"list accounts", func(ctx context.Context) error {
			return readError(repo.ListAccounts(ctx))
		}},
		{"list transactions", func(ctx context.Context) error {
			return readError(repo.ListTransactions(ctx, ledger.TransactionFilter{}))
		}},
		{"get transaction", func(ctx context.Context) error {
			return readError(repo.GetTransaction(ctx, "transaction"))
		}},
		{"list pay stubs", func(ctx context.Context) error {
			return readError(repo.ListPayStubs(ctx))
		}},
		{"list batches", func(ctx context.Context) error {
			return readError(repo.ListBatches(ctx))
		}},
		{"get batch", func(ctx context.Context) error {
			return readError(repo.GetBatch(ctx, "batch"))
		}},
		{"list audit events", func(ctx context.Context) error {
			return readError(repo.ListAuditEvents(ctx, "", ""))
		}},
	}
}

func TestRepositoryReadsWithClosedVault(t *testing.T) {
	t.Parallel()

	repo, err := sqlite.NewRepository(new(sqlitevault.Vault))
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}

	for _, read := range repositoryReads(repo) {
		if readErr := read.run(t.Context()); !errors.Is(readErr, sqlitevault.ErrVaultNotOpen) {
			t.Errorf("%s: got %v, want ErrVaultNotOpen", read.name, readErr)
		}
	}
}

func TestRepositoryReadsHonorCancellation(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, read := range repositoryReads(repo) {
		if err := read.run(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: got %v, want context.Canceled", read.name, err)
		}
	}
}

func TestRepositoryMissingLookups(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	stageBatchHelper(t, repo, "batch", "hash")

	committed, err := repo.HasCommittedArtifact(ctx, "hash")
	if err != nil || committed {
		t.Fatalf("staged artifact appeared committed: %v, %v", committed, err)
	}

	if _, found, lookupErr := repo.FindAccountByKey(
		ctx,
		"missing",
		"",
		"",
	); lookupErr != nil ||
		found {
		t.Errorf("missing account: found=%v, err=%v", found, lookupErr)
	}

	if _, found, lookupErr := repo.LatestStatementForAccount(
		ctx,
		"missing",
	); lookupErr != nil ||
		found {
		t.Errorf("missing statement: found=%v, err=%v", found, lookupErr)
	}

	if _, found, lookupErr := repo.FindTransactionByFingerprint(
		ctx,
		"missing",
	); lookupErr != nil ||
		found {
		t.Errorf("missing transaction: found=%v, err=%v", found, lookupErr)
	}

	if _, found, lookupErr := repo.FindPayStubByFingerprint(
		ctx,
		"missing",
	); lookupErr != nil ||
		found {
		t.Errorf("missing pay stub: found=%v, err=%v", found, lookupErr)
	}

	if _, err = repo.GetTransaction(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("GetTransaction: got %v, want ErrNotFound", err)
	}

	if _, err = repo.GetBatch(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("GetBatch: got %v, want ErrNotFound", err)
	}
}

func TestRepositoryReadTransactionFilters(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()
	txID := commitSampleStatement(t, repo, "batch", "hash")

	tx, err := repo.GetTransaction(ctx, txID)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		filter ledger.TransactionFilter
		want   int
	}{
		{"unfiltered", ledger.TransactionFilter{}, 1},
		{"account only", ledger.TransactionFilter{AccountID: tx.AccountID}, 1},
		{"missing account", ledger.TransactionFilter{AccountID: "missing"}, 0},
		{
			"account and batch",
			ledger.TransactionFilter{AccountID: tx.AccountID, BatchID: tx.BatchID},
			1,
		},
		{
			"account and wrong batch",
			ledger.TransactionFilter{AccountID: tx.AccountID, BatchID: "missing"},
			0,
		},
		{"blank filters", ledger.TransactionFilter{AccountID: " ", BatchID: " "}, 1},
	}

	for _, tc := range tests {
		got, listErr := repo.ListTransactions(ctx, tc.filter)
		if listErr != nil || len(got) != tc.want {
			t.Errorf("%s: got %v, %v, want %d rows", tc.name, got, listErr, tc.want)
		}
	}
}

func TestRepositoryReadAuditFilters(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()
	txID := commitSampleStatement(t, repo, "batch", "hash")

	mustEditField(t, repo, txID, ledger.FieldDisplayDescription, "Edited", "test")

	tests := []struct {
		kind string
		id   string
		want int
	}{
		{"", "", 1},
		{" ", " ", 1},
		{"transaction", "", 1},
		{"transaction", "missing", 0},
		{"missing", txID, 0},
		{"", txID, 1},
	}

	for _, tc := range tests {
		got, err := repo.ListAuditEvents(ctx, tc.kind, tc.id)
		if err != nil || len(got) != tc.want {
			t.Errorf("(%q, %q): got %v, %v, want %d rows", tc.kind, tc.id, got, err, tc.want)
		}
	}
}

func requireReadError(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("read error = %v, want %q", err, want)
	}
}

func TestRepositoryRejectsMalformedStatementData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write string
		want  string
	}{
		{"balance", "UPDATE statements SET opening_balance_cents = 'invalid'", "scan statement"},
		{"start", "UPDATE statements SET period_start = 'invalid'", "parse statement period_start"},
		{"end", "UPDATE statements SET period_end = 'invalid'", "parse statement period_end"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			id := commitSampleStatement(t, repo, "batch", "hash")

			tx, err := repo.GetTransaction(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}

			execWriteFixture(t, vault, tc.write)
			requireReadError(
				t,
				lookupError(repo.LatestStatementForAccount(t.Context(), tx.AccountID)),
				tc.want,
			)
		})
	}
}

func TestRepositoryRejectsMalformedTransactionData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write string
		want  string
	}{
		{"amount", "UPDATE transactions SET amount_cents = 'invalid'", "scan transaction"},
		{
			"date",
			"UPDATE transactions SET posted_date = 'invalid'",
			"parse transaction posted_date",
		},
		{
			"overrides",
			"UPDATE transactions SET overridden_fields_json = '{'",
			"unmarshal overridden fields",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			ctx := t.Context()
			id := commitSampleStatement(t, repo, "batch", "hash")

			tx, err := repo.GetTransaction(ctx, id)
			if err != nil {
				t.Fatal(err)
			}

			execWriteFixture(t, vault, tc.write)
			requireReadError(t, readError(repo.GetTransaction(ctx, id)), tc.want)
			requireReadError(
				t,
				lookupError(repo.FindTransactionByFingerprint(ctx, tx.DedupeFingerprint)),
				tc.want,
			)
			requireReadError(
				t,
				readError(repo.ListTransactions(ctx, ledger.TransactionFilter{})),
				tc.want,
			)
		})
	}
}

func TestRepositoryRejectsMalformedPayStubData(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write string
		want  string
	}{
		{"gross", "UPDATE pay_stubs SET gross_cents = 'invalid'", "scan pay stub"},
		{"date", "UPDATE pay_stubs SET pay_date = 'invalid'", "parse pay_stub pay_date"},
		{
			"overrides",
			"UPDATE pay_stubs SET overridden_fields_json = '{'",
			"unmarshal overridden fields",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			ctx := t.Context()
			stageAndVerifyBatchHelper(t, repo, "batch", "hash")
			insertReadPayStub(t, vault)

			execWriteFixture(t, vault, tc.write)
			requireReadError(
				t,
				lookupError(repo.FindPayStubByFingerprint(ctx, "fingerprint")),
				tc.want,
			)
			requireReadError(t, readError(repo.ListPayStubs(ctx)), tc.want)
		})
	}
}

func insertReadPayStub(t *testing.T, vault *sqlitevault.Vault) {
	t.Helper()

	execWriteFixture(t, vault, `
INSERT INTO pay_stubs (
    id, batch_id, pay_date, source, stub_type, status, gross_cents,
    pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, net_cents,
    dedupe_fingerprint, created_at, updated_at
) VALUES ('stub', 'batch', '2026-11-28', 'Acme', 'paycheck', 'actual',
          10000, 0, 0, 0, 0, 0, 10000, 'fingerprint', '', '')
`)
}

func TestRepositoryRejectsMalformedAccountAndBatchData(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	commitSampleStatement(t, repo, "batch", "hash")

	execWriteFixture(t, vault, "UPDATE accounts SET current_balance_cents = 'invalid'")
	requireReadError(t, readError(repo.ListAccounts(t.Context())), "scan account")

	execWriteFixture(t, vault, "UPDATE import_batches SET schema_version = 'invalid'")
	requireReadError(t, readError(repo.GetBatch(t.Context(), "batch")), "scan import batch")
}

func TestRepositoryRejectsMalformedAuditEventData(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	txID := commitSampleStatement(t, repo, "batch", "hash")
	mustEditField(t, repo, txID, ledger.FieldDisplayDescription, "Edited", "test")

	execWriteFixture(t, vault, `
ALTER TABLE audit_events RENAME TO saved_audit_events;
CREATE VIEW audit_events AS
SELECT id, entity_type, entity_id, field_name, NULL AS old_value, new_value,
       reason, source, batch_id, created_at
FROM saved_audit_events;
`)
	requireReadError(t, readError(repo.ListAuditEvents(t.Context(), "", "")), "scan audit event")
}

func TestRepositoryDoesNotReturnPartialAccountList(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)

	execWriteFixture(t, vault, `
INSERT INTO accounts (id, institution, name, account_group, tax_bucket, rate_type, created_at, updated_at)
VALUES ('first', 'A', 'Checking', 'cash', 'taxable', 'apy', '', ''),
       ('later', 'B', 'Checking', 'cash', 'taxable', 'apy', '', '');
ALTER TABLE accounts RENAME TO saved_accounts;
CREATE VIEW accounts AS
SELECT id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
       annual_rate_micro_pct, fee_micro_pct, monthly_contrib_cents, archived, created_at, updated_at, management,
       CASE id WHEN 'later' THEN abs(-9223372036854775808) ELSE 0 END AS current_balance_cents
FROM saved_accounts;
`)

	accounts, err := repo.ListAccounts(t.Context())
	requireReadError(t, err, "iterate accounts")

	if accounts != nil {
		t.Errorf("ListAccounts yielded a partial result: %v", accounts)
	}
}

func TestRepositoryPreservesReadFlagsAndNullableFields(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	ctx := t.Context()
	id := commitSampleStatement(t, repo, "batch", "hash")

	execWriteFixture(t, vault, `
UPDATE accounts SET archived = 1;
UPDATE transactions SET overridden_fields_json = '  ', running_balance_cents = 81540;
`)

	accounts, err := repo.ListAccounts(ctx)
	if err != nil || len(accounts) != 1 || !accounts[0].Archived {
		t.Fatalf("ListAccounts = %v, %v, want archived account", accounts, err)
	}

	statement, found, err := repo.LatestStatementForAccount(ctx, accounts[0].ID)
	if err != nil || !found || !statement.Reconciled {
		t.Errorf(
			"LatestStatementForAccount = %v, %v, %v, want reconciled statement",
			statement,
			found,
			err,
		)
	}

	tx, err := repo.GetTransaction(ctx, id)
	if err != nil || tx.OverriddenFields != nil || tx.RunningBalance == nil ||
		*tx.RunningBalance != 81540 {
		t.Errorf(
			"GetTransaction = %v, %v, want no overrides and a running balance of 81540",
			tx,
			err,
		)
	}
}

func TestRepositoryStoresEmptyOverridesAsJSONArray(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	ctx := t.Context()
	id := commitSampleStatement(t, repo, "batch", "hash")

	mustEditField(t, repo, id, ledger.FieldDisplayDescription, "Edited", "test")

	if _, err := repo.ResetTransactionOverride(
		ctx,
		id,
		ledger.FieldDisplayDescription,
		"test",
	); err != nil {
		t.Fatal(err)
	}

	var encoded string

	err := vault.DB().
		QueryRowContext(ctx, "SELECT overridden_fields_json FROM transactions WHERE id = ?", id).
		Scan(&encoded)
	if err != nil || encoded != "[]" {
		t.Errorf("persisted overrides = %q, %v, want an empty JSON array", encoded, err)
	}
}

func TestRepositoryRollsBackEditWhenAuditWriteFails(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	ctx := t.Context()
	id := commitSampleStatement(t, repo, "batch", "hash")

	execWriteFixture(t, vault, `
CREATE TRIGGER reject_audit BEFORE INSERT ON audit_events
BEGIN SELECT RAISE(ABORT, 'audit is unavailable'); END;
`)

	_, err := repo.EditTransactionField(ctx, id, ledger.FieldDisplayDescription, "Edited", "test")
	requireReadError(t, err, "insert audit event")

	tx, err := repo.GetTransaction(ctx, id)
	if err != nil || tx.DisplayDescription != tx.RawDescription || len(tx.OverriddenFields) != 0 {
		t.Errorf("failed edit changed transaction: %+v, %v", tx, err)
	}
}
