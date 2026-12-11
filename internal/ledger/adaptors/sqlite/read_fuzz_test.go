package sqlite_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func FuzzListTransactionFilters(f *testing.F) {
	repo, vault := openWriteRepoAt(f, ":memory:")

	execWriteFixture(f, vault, `
INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
VALUES ('hash', 'json_v1', 1, 'import.json', X'7B7D', '');
INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, created_at)
VALUES ('fall ''26', 'committed', 'json_v1', 1, 'hash', ''),
       ('winter', 'committed', 'json_v1', 1, 'hash', '');
INSERT INTO accounts (id, institution, name, account_group, tax_bucket, rate_type, created_at, updated_at)
VALUES ('bank-a', 'Bank', 'Checking', 'cash', 'taxable', 'apy', '', ''),
       ('bank-b', 'Bank', 'Savings', 'cash', 'taxable', 'apy', '', '');
INSERT INTO transactions (id, account_id, batch_id, posted_date, raw_description, display_description,
                          amount_cents, dedupe_fingerprint, created_at, updated_at)
VALUES ('tx-1', 'bank-a', 'fall ''26', '2026-11-01', 'first', 'first', 100, 'fp-1', '', ''),
       ('tx-3', 'bank-a', 'winter', '2026-12-01', 'third', 'third', 300, 'fp-3', '', ''),
       ('tx-2', 'bank-b', 'fall ''26', '2026-11-02', 'second', 'second', 200, 'fp-2', '', ''),
       ('tx-4', 'bank-b', 'winter', '2026-12-01', 'fourth', 'fourth', 400, 'fp-4', '', '');
`)

	f.Add("", "")
	f.Add("bank-a", "")
	f.Add("", "fall '26")
	f.Add("bank-b", "winter")
	f.Add(" ", " ")
	f.Add("bank-b", "missing")

	fixture := []struct {
		id, account, batch string
	}{
		{"tx-3", "bank-a", "winter"},
		{"tx-4", "bank-b", "winter"},
		{"tx-2", "bank-b", "fall '26"},
		{"tx-1", "bank-a", "fall '26"},
	}

	f.Fuzz(func(t *testing.T, account, batch string) {
		got, err := repo.ListTransactions(t.Context(), ledger.TransactionFilter{
			AccountID: account,
			BatchID:   batch,
		})
		if err != nil {
			t.Fatalf("ListTransactions(%q, %q): %v", account, batch, err)
		}

		var want []string

		for _, tx := range fixture {
			if (strings.TrimSpace(account) == "" || account == tx.account) &&
				(strings.TrimSpace(batch) == "" || batch == tx.batch) {
				want = append(want, tx.id)
			}
		}

		ids := make([]string, 0, len(got))
		for _, tx := range got {
			ids = append(ids, tx.ID)
		}

		if !slices.Equal(ids, want) {
			t.Errorf("ListTransactions(%q, %q) ids = %v, want %v", account, batch, ids, want)
		}
	})
}

func FuzzListTransactionsOnClosedVault(f *testing.F) {
	f.Add("", "")
	f.Add("bank-a", "winter")

	repo, vault := openWriteRepoAt(f, ":memory:")
	if err := vault.Close(); err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, account, batch string) {
		filter := ledger.TransactionFilter{AccountID: account, BatchID: batch}

		rows, err := repo.ListTransactions(t.Context(), filter)
		if rows != nil || !errors.Is(err, sqlitevault.ErrVaultNotOpen) {
			t.Fatalf("closed vault returned rows=%v, error=%v", rows, err)
		}
	})
}

func FuzzListTransactionsRejectsReversedDates(f *testing.F) {
	f.Add("2026-12-01", "2026-11-01")

	repo, _ := openWriteRepoAt(f, filepath.Join(f.TempDir(), "vault.db"))

	f.Fuzz(func(t *testing.T, fromRaw, toRaw string) {
		from, fromErr := domain.ParseDate(fromRaw)
		to, toErr := domain.ParseDate(toRaw)

		if fromErr != nil || toErr != nil || fromRaw <= toRaw {
			return
		}

		rows, err := repo.ListTransactions(t.Context(), ledger.TransactionFilter{
			DateFrom: from,
			DateTo:   to,
		})
		if rows != nil || !errors.Is(err, domain.ErrInvalidDate) {
			t.Fatalf(
				"reversed dates %q to %q returned rows=%v, error=%v",
				fromRaw,
				toRaw,
				rows,
				err,
			)
		}
	})
}
