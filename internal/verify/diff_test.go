package verify_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

//go:fix inline

func TestDiffStatementExistingAndNewAccounts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	payload := validStatementPayload(t)

	// New account: IsNew == true, BeforeBalance == nil.
	diffNew, err := verify.Diff(ctx, payload, newStubReader())
	if err != nil {
		t.Fatalf("Diff new account: %v", err)
	}

	if !diffNew.CanCommit || diffNew.Errors != 0 || len(diffNew.Accounts) != 1 {
		t.Fatalf("unexpected diffNew: %+v", diffNew)
	}

	ad := diffNew.Accounts[0]
	if !ad.IsNew || ad.BeforeBalance != nil || ad.AfterBalance == nil ||
		*ad.AfterBalance != *payload.Statement.ClosingBalance {
		t.Fatalf("unexpected new account diff: %+v", ad)
	}

	// Existing account: exact BeforeBalance, AfterBalance, and Delta.
	reader := newStubReader()
	ref := payload.Statement.Account
	reader.accounts[domain.AccountKey(ref.Institution, ref.Name, ref.MaskLast4)] = domain.Account{
		ID:             "acc-1",
		Institution:    ref.Institution,
		Name:           ref.Name,
		MaskLast4:      ref.MaskLast4,
		CurrentBalance: 100_000,
	}

	diffExisting, err := verify.Diff(ctx, payload, reader)
	if err != nil {
		t.Fatalf("Diff existing account: %v", err)
	}

	ex := diffExisting.Accounts[0]
	wantAfter := *payload.Statement.ClosingBalance
	wantDelta := wantAfter - 100_000

	if ex.IsNew || ex.AccountID != "acc-1" || *ex.BeforeBalance != 100_000 ||
		*ex.AfterBalance != wantAfter || *ex.Delta != wantDelta {
		t.Fatalf("unexpected existing account diff: %+v", ex)
	}
}

func TestDiffStatementBalanceFallbacksAndSnapshot(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Statement without closing balance: falls back to opening + sum(txs).
	pOpen := validStatementPayload(t)
	pOpen.Statement.ClosingBalance = nil
	pOpen.Statement.OpeningBalance = new(domain.Money(50_000))

	dOpen, err := verify.Diff(ctx, pOpen, newStubReader())
	if err != nil {
		t.Fatalf("Diff opening fallback: %v", err)
	}

	var txSum domain.Money
	for _, tx := range pOpen.Statement.Transactions {
		txSum += tx.Amount
	}

	if *dOpen.Accounts[0].AfterBalance != 50_000+txSum {
		t.Fatalf(
			"opening fallback after = %d, want %d",
			*dOpen.Accounts[0].AfterBalance,
			50_000+txSum,
		)
	}

	// Statement without opening or closing balance: existing account -> existing + sum(txs).
	pNone := validStatementPayload(t)
	pNone.Statement.OpeningBalance = nil
	pNone.Statement.ClosingBalance = nil

	reader := newStubReader()
	ref := pNone.Statement.Account
	reader.accounts[domain.AccountKey(ref.Institution, ref.Name, ref.MaskLast4)] = domain.Account{
		ID:             "acc-2",
		CurrentBalance: 200_000,
	}

	dEx, err := verify.Diff(ctx, pNone, reader)
	if err != nil || *dEx.Accounts[0].AfterBalance != 200_000+txSum {
		t.Fatalf("existing fallback = (%+v, %v)", dEx, err)
	}

	// Brand-new account without balances -> sum(txs).
	dBrandNew, err := verify.Diff(ctx, pNone, newStubReader())
	if err != nil || *dBrandNew.Accounts[0].AfterBalance != txSum {
		t.Fatalf("new fallback = (%+v, %v)", dBrandNew, err)
	}

	// Account snapshot with one existing and one new account.
	snapPayload := &schema.ImportPayload{
		PayloadType: domain.PayloadTypeAccountSnapshot,
		AccountSnapshot: &schema.AccountSnapshotPayload{
			AsOfDate: mustDate(t, "2026-11-30"),
			Accounts: []schema.AccountSnapshotEntry{
				{
					Institution:  "Chase",
					Name:         "Checking",
					MaskLast4:    "1234",
					AccountGroup: domain.AccountGroupCash,
					TaxBucket:    domain.TaxBucketTaxable,
					RateType:     domain.RateTypeAPY,
					Balance:      550_000,
				},
				{
					Institution:  "Vanguard",
					Name:         "Roth IRA",
					MaskLast4:    "9876",
					AccountGroup: domain.AccountGroupRetirement,
					TaxBucket:    domain.TaxBucketTaxFree,
					RateType:     domain.RateTypeReturn,
					Balance:      1_200_000,
				},
			},
		},
	}

	snapReader := newStubReader()
	snapReader.accounts[domain.AccountKey("Chase", "Checking", "1234")] = domain.Account{
		ID:             "acc-chase",
		CurrentBalance: 500_000,
	}

	dSnap, err := verify.Diff(ctx, snapPayload, snapReader)
	if err != nil || !dSnap.CanCommit || len(dSnap.Accounts) != 2 {
		t.Fatalf("snapshot diff = (%+v, %v)", dSnap, err)
	}

	if dSnap.Accounts[0].IsNew || *dSnap.Accounts[0].Delta != 50_000 ||
		!dSnap.Accounts[1].IsNew || dSnap.Accounts[1].BeforeBalance != nil {
		t.Fatalf("snapshot account diffs unexpected: %+v", dSnap.Accounts)
	}
}

func TestDiffBlockingErrorPayStubsAndReaderErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Nil payload returns error from Evaluate.
	if _, err := verify.Diff(ctx, nil, newStubReader()); err == nil {
		t.Fatal("expected error for nil payload")
	}

	// Nil statement body -> blocking error, CanCommit == false, no accounts.
	dNilStmt, err := verify.Diff(ctx, &schema.ImportPayload{
		PayloadType: domain.PayloadTypeStatement,
		Statement:   nil,
	}, newStubReader())
	if err != nil || dNilStmt.CanCommit || dNilStmt.Errors == 0 || len(dNilStmt.Accounts) != 0 {
		t.Fatalf("nil statement diff unexpected: (%+v, %v)", dNilStmt, err)
	}

	// Nil snapshot body -> blocking error, CanCommit == false.
	dNilSnap, err := verify.Diff(ctx, &schema.ImportPayload{
		PayloadType:     domain.PayloadTypeAccountSnapshot,
		AccountSnapshot: nil,
	}, newStubReader())
	if err != nil || dNilSnap.CanCommit || dNilSnap.Errors == 0 {
		t.Fatalf("nil snapshot diff unexpected: (%+v, %v)", dNilSnap, err)
	}

	// Pay stubs payload -> Accounts is nil.
	dStubs, err := verify.Diff(ctx, &schema.ImportPayload{
		PayloadType: domain.PayloadTypePayStubs,
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{
				{
					PayDate:  mustDate(t, "2026-11-15"),
					Source:   "Acme",
					StubType: domain.StubTypePaycheck,
					Status:   domain.StubStatusActual,
					Gross:    100_000,
					Net:      100_000,
				},
			},
		},
	}, newStubReader())
	if err != nil || !dStubs.CanCommit || len(dStubs.Accounts) != 0 {
		t.Fatalf("pay stubs diff unexpected: (%+v, %v)", dStubs, err)
	}

	// Unknown payload type -> blocking error, no account diffs.
	dUnknown, err := verify.Diff(ctx, &schema.ImportPayload{
		PayloadType: domain.PayloadType("unknown"),
	}, newStubReader())
	if err != nil || dUnknown.CanCommit || len(dUnknown.Accounts) != 0 {
		t.Fatalf("unknown payload diff unexpected: (%+v, %v)", dUnknown, err)
	}
}

func TestDiffReaderErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Snapshot account lookup error propagates.
	boom := errors.New("lookup failed")
	errReader := newStubReader()
	errReader.findAccountErr = boom

	_, snapErr := verify.Diff(ctx, &schema.ImportPayload{
		PayloadType: domain.PayloadTypeAccountSnapshot,
		AccountSnapshot: &schema.AccountSnapshotPayload{
			AsOfDate: mustDate(t, "2026-11-30"),
			Accounts: []schema.AccountSnapshotEntry{
				{
					Institution:  "Chase",
					Name:         "Checking",
					AccountGroup: domain.AccountGroupCash,
					TaxBucket:    domain.TaxBucketTaxable,
					RateType:     domain.RateTypeAPY,
				},
			},
		},
	}, errReader)
	if !errors.Is(snapErr, boom) {
		t.Fatalf("expected snapshot lookup error, got %v", snapErr)
	}

	// Statement lookup error propagates through diffStatementAccount.
	stmtErrReader := &failOnSecondAccountLookupReader{
		stubReader: newStubReader(),
		err:        boom,
	}

	_, stmtErr := verify.Diff(ctx, validStatementPayload(t), stmtErrReader)
	if !errors.Is(stmtErr, boom) {
		t.Fatalf("expected statement lookup error, got %v", stmtErr)
	}
}

type failOnSecondAccountLookupReader struct {
	*stubReader

	calls int
	err   error
}

func (f *failOnSecondAccountLookupReader) FindAccountByKey(
	ctx context.Context,
	institution, name, maskLast4 string,
) (domain.Account, bool, error) {
	f.calls++
	if f.calls >= 2 {
		return domain.Account{}, false, f.err
	}

	return f.stubReader.FindAccountByKey(ctx, institution, name, maskLast4)
}
