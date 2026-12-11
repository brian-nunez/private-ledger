package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestListTransactionsExtendedFiltersAndWildcardEscaping(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution: "Chase", Name: "Checking", AccountGroup: domain.AccountGroupCash,
		TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY,
	}, "init")
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	bkt, _, err := repo.SaveBucket(ctx, domain.Bucket{Name: "Filter Bucket"}, "add")
	if err != nil {
		t.Fatalf("SaveBucket: %v", err)
	}

	if err = repo.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID: "mg-flt-1", BucketID: bkt.ID, Name: "Filter Group",
	}); err != nil {
		t.Fatalf("SaveMerchantGroup: %v", err)
	}

	if err = repo.StageBatch(ctx, domain.RawArtifact{
		SHA256: "sha-flt-1", SourceFormat: "json_v1", SchemaVersion: 1,
		OriginalFilename: "flt.json", RawBytes: []byte(`{}`), CreatedAt: "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID: "b-flt-1", State: domain.BatchStateVerified, SourceFormat: "json_v1",
		SchemaVersion: 1, ArtifactSHA256: "sha-flt-1", CreatedAt: "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	if _, _, err = repo.CommitStatement(ctx, "b-flt-1", acct, domain.Statement{
		ID: "st-flt-1", AccountID: acct.ID, BatchID: "b-flt-1",
		PeriodStart: mustDate(t, "2026-11-01"), PeriodEnd: mustDate(t, "2026-11-30"),
		CreatedAt: "2026-11-30T00:00:00Z",
	}, []domain.Transaction{
		{
			ID: "tx-f1", AccountID: acct.ID, StatementID: "st-flt-1", BatchID: "b-flt-1",
			PostedDate: mustDate(t, "2026-11-05"), RawDescription: "100% BONUS_PAY 'O'Reilly'",
			DisplayDescription: "100% Bonus_Pay 'O'Reilly'", Amount: 10_000,
			FlowTypeID: "ft_income", MerchantGroupID: "mg-flt-1", BucketID: bkt.ID,
			DedupeFingerprint: "fp-f1",
		},
		{
			ID: "tx-f2", AccountID: acct.ID, StatementID: "st-flt-1", BatchID: "b-flt-1",
			PostedDate: mustDate(t, "2026-11-20"), RawDescription: "REGULAR COFFEE",
			DisplayDescription: "Regular Coffee", Amount: -500,
			FlowTypeID: "ft_spending", BucketID: "bkt_food",
			DedupeFingerprint: "fp-f2",
		},
	}); err != nil {
		t.Fatalf("CommitStatement: %v", err)
	}

	all, err := repo.ListTransactions(ctx, ledger.TransactionFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("all = (%d, %v)", len(all), err)
	}

	// Pin display_description on the 2026-11-05 transaction (all[1], since ordered DESC).
	if _, err = repo.EditTransactionField(
		ctx,
		all[1].ID,
		ledger.FieldDisplayDescription,
		"100% Bonus_Pay 'O'Reilly'",
		"pin",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	// Combined filter matching only tx-f1 with LIKE wildcard characters in Search.
	filtered, err := repo.ListTransactions(ctx, ledger.TransactionFilter{
		AccountID:       acct.ID,
		BatchID:         "b-flt-1",
		DateFrom:        mustDate(t, "2026-11-01"),
		DateTo:          mustDate(t, "2026-11-10"),
		BucketID:        bkt.ID,
		FlowTypeID:      "ft_income",
		MerchantGroupID: "mg-flt-1",
		OnlyOverridden:  true,
		Search:          "100% bonus_pay 'o'reilly'",
	})
	if err != nil || len(filtered) != 1 || filtered[0].ID != all[1].ID {
		t.Fatalf("filtered = (%+v, %v)", filtered, err)
	}

	// Wildcard '%' in Search must NOT match 'Regular Coffee'.
	noMatch, err := repo.ListTransactions(ctx, ledger.TransactionFilter{Search: "Coffee%"})
	if err != nil || len(noMatch) != 0 {
		t.Fatalf("escaped wildcard matched unexpectedly: (%+v, %v)", noMatch, err)
	}

	// DateFrom > DateTo fails before querying SQLite.
	if _, err = repo.ListTransactions(ctx, ledger.TransactionFilter{
		DateFrom: mustDate(t, "2026-11-20"),
		DateTo:   mustDate(t, "2026-11-01"),
	}); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("expected ErrInvalidDate, got %v", err)
	}
}
