package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestRepositoryAccountsCreateConflictAndArchive(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	acct, ev, err := repo.CreateAccount(ctx, domain.Account{
		Institution:    "Amex",
		Name:           "HYSA",
		MaskLast4:      "2270",
		AccountGroup:   domain.AccountGroupCash,
		TaxBucket:      domain.TaxBucketTaxable,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     34000,
		Fee:            0,
		MonthlyContrib: 80000,
		CurrentBalance: 5840000,
	}, "initial account")
	if err != nil || acct.ID == "" || ev.Source != domain.AuditSourceManual {
		t.Fatalf("CreateAccount = (%+v, %+v, %v)", acct, ev, err)
	}

	if _, _, err = repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "dup"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate CreateAccount = %v, want ErrConflict", err)
	}

	if _, err = repo.SetAccountArchived(ctx, acct.ID, true, "archive"); err != nil {
		t.Fatalf("SetAccountArchived: %v", err)
	}

	got, err := repo.GetAccount(ctx, acct.ID)
	if err != nil || !got.Archived {
		t.Fatalf("expected archived=true, got %+v err=%v", got, err)
	}
}

func TestRepositoryAccountsEditFieldsAndKeyConflict(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "first")
	if err != nil {
		t.Fatal(err)
	}

	acct2, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Chase",
		Name:         "Checking",
		MaskLast4:    "4821",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "second")
	if err != nil {
		t.Fatal(err)
	}

	edits := []struct{ field, val string }{
		{ledger.AccountFieldInstitution, "American Express"},
		{ledger.AccountFieldName, "High Yield Savings"},
		{ledger.AccountFieldMaskLast4, "9999"},
		{ledger.AccountFieldAccountGroup, string(domain.AccountGroupBrokerage)},
		{ledger.AccountFieldManagement, string(domain.AccountManagementSelfDirected)},

		{ledger.AccountFieldTaxBucket, string(domain.TaxBucketTaxFree)},
		{ledger.AccountFieldRateType, string(domain.RateTypeReturn)},
		{ledger.AccountFieldAnnualRateMicroPct, "42500"},
		{ledger.AccountFieldFeeMicroPct, "3500"},
		{ledger.AccountFieldMonthlyContribCents, "100000"},
		{ledger.AccountFieldCurrentBalanceCents, "6000000"},
	}

	for _, e := range edits {
		if _, err = repo.EditAccountField(
			ctx,
			acct.ID,
			e.field,
			e.val,
			"update "+e.field,
		); err != nil {
			t.Fatalf("EditAccountField(%s=%s): %v", e.field, e.val, err)
		}
	}

	got, err := repo.GetAccount(ctx, acct.ID)
	if err != nil || got.Institution != "American Express" || got.CurrentBalance != 6000000 ||
		got.Fee != 3500 || got.Management != domain.AccountManagementSelfDirected {
		t.Fatalf("unexpected edited account: %+v (err=%v)", got, err)
	}

	if _, err = repo.EditAccountField(
		ctx,
		acct.ID,
		ledger.AccountFieldManagement,
		"unknown",
		"invalid",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("invalid classification: %v", err)
	}

	if _, err = repo.EditAccountField(
		ctx,
		acct2.ID,
		ledger.AccountFieldInstitution,
		"American Express",
		"c1",
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.EditAccountField(
		ctx,
		acct2.ID,
		ledger.AccountFieldName,
		"High Yield Savings",
		"c2",
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.EditAccountField(
		ctx,
		acct2.ID,
		ledger.AccountFieldMaskLast4,
		"9999",
		"dup",
	); !errors.Is(
		err,
		domain.ErrConflict,
	) {
		t.Fatalf("EditAccountField duplicate key = %v, want ErrConflict", err)
	}
}

func TestRepositoryAccountsValidationAndNotFoundErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	if _, err := repo.GetAccount(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetAccount(missing) = %v, want ErrNotFound", err)
	}

	if _, err := repo.SetAccountArchived(
		ctx,
		"missing",
		true,
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("SetAccountArchived(missing) = %v, want ErrNotFound", err)
	}

	if _, err := repo.EditAccountField(
		ctx,
		"missing",
		ledger.AccountFieldName,
		"X",
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("EditAccountField(missing) = %v, want ErrNotFound", err)
	}

	badAccounts := []domain.Account{
		{
			Name:         "N",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			Name:         "N",
			MaskLast4:    "123",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			Name:         "N",
			MaskLast4:    "abcd",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			Name:         "N",
			AccountGroup: "bad",
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			Name:         "N",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    "bad",
			RateType:     domain.RateTypeAPY,
		},
		{
			Institution:  "I",
			Name:         "N",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     "bad",
		},
		{
			Institution:  "I",
			Name:         "N",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
			RateType:     domain.RateTypeAPY,
			Fee:          -1,
		},
	}

	for i, bad := range badAccounts {
		if _, _, err := repo.CreateAccount(ctx, bad, "bad"); err == nil {
			t.Errorf("badAccounts[%d]: expected validation error", i)
		}
	}

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "Checking",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	badEdits := []struct{ field, val string }{
		{"invalid_field", "x"},
		{ledger.AccountFieldInstitution, "   "},
		{ledger.AccountFieldName, ""},
		{ledger.AccountFieldMaskLast4, "12a4"},
		{ledger.AccountFieldAccountGroup, "invalid"},
		{ledger.AccountFieldTaxBucket, "invalid"},
		{ledger.AccountFieldRateType, "invalid"},
		{ledger.AccountFieldAnnualRateMicroPct, "not-an-int"},
		{ledger.AccountFieldFeeMicroPct, "-5"},
	}

	for _, e := range badEdits {
		if _, err = repo.EditAccountField(ctx, acct.ID, e.field, e.val, "bad"); err == nil {
			t.Errorf("EditAccountField(%s=%q): expected error", e.field, e.val)
		}
	}
}

func TestRepositoryAccountRateSchedulesCRUDAndFillForward(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 1, Rate: 42500, MonthlyContrib: 80000,
	}, "jan rate"); err != nil {
		t.Fatalf("UpsertAccountRateSchedule: %v", err)
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 1, Rate: 41000, MonthlyContrib: 85000,
	}, "jan update"); err != nil {
		t.Fatalf("UpsertAccountRateSchedule update: %v", err)
	}

	events, err := repo.FillForwardAccountRate(ctx, acct.ID, 2026, 6, 38000, 90000, "h2 rate")
	if err != nil || len(events) != 7 {
		t.Fatalf("FillForwardAccountRate = (%d events, %v), want 7", len(events), err)
	}

	listAll, err := repo.ListAccountRateSchedules(ctx, acct.ID, 0)
	if err != nil || len(listAll) != 8 {
		t.Fatalf("ListAccountRateSchedules(0) = (%d, %v), want 8", len(listAll), err)
	}

	listYear, err := repo.ListAccountRateSchedules(ctx, acct.ID, 2026)
	if err != nil || len(listYear) != 8 || listYear[0].Rate != 41000 || listYear[7].Month != 12 {
		t.Fatalf("ListAccountRateSchedules(2026) = (%+v, %v)", listYear, err)
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 1, "remove jan"); err != nil {
		t.Fatalf("DeleteAccountRateSchedule: %v", err)
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 1, "missing"); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("DeleteAccountRateSchedule(missing) = %v, want ErrNotFound", err)
	}
}

func TestRepositoryAccountRateSchedulesValidationAndNotFound(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 13,
	}, "bad"); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("bad month = %v, want ErrInvalidDate", err)
	}

	if _, err = repo.FillForwardAccountRate(ctx, acct.ID, 2026, 0, 0, 0, "bad"); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("bad fill month = %v, want ErrInvalidDate", err)
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 13, "bad"); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("bad del month = %v, want ErrInvalidDate", err)
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: "missing", Year: 2026, Month: 1,
	}, "r"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("upsert missing account = %v, want ErrNotFound", err)
	}

	if _, err = repo.FillForwardAccountRate(ctx, "missing", 2026, 6, 0, 0, "r"); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("fill missing account = %v, want ErrNotFound", err)
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, "missing", 2026, 1, "r"); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("delete missing account = %v, want ErrNotFound", err)
	}
}
