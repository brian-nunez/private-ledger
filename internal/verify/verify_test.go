package verify_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

type stubReader struct {
	committedSHAs  map[string]bool
	accounts       map[string]domain.Account
	latestStmts    map[string]domain.Statement
	txByFP         map[string]domain.Transaction
	stubByFP       map[string]domain.PayStub
	baselines      map[int]domain.IncomeBaseline
	ytdGross       map[int]domain.Money
	hasArtifactErr error
	findAccountErr error
	latestStmtErr  error
	findTxErr      error
	findPayStubErr error
	baselineErr    error
	ytdGrossErr    error
}

func newStubReader() *stubReader {
	return &stubReader{
		committedSHAs: make(map[string]bool),
		accounts:      make(map[string]domain.Account),
		latestStmts:   make(map[string]domain.Statement),
		txByFP:        make(map[string]domain.Transaction),
		stubByFP:      make(map[string]domain.PayStub),
		baselines:     make(map[int]domain.IncomeBaseline),
		ytdGross:      make(map[int]domain.Money),
	}
}

func (s *stubReader) HasCommittedArtifact(_ context.Context, sha256 string) (bool, error) {
	if s.hasArtifactErr != nil {
		return false, s.hasArtifactErr
	}

	return s.committedSHAs[sha256], nil
}

func (s *stubReader) FindAccountByKey(
	_ context.Context,
	institution, name, maskLast4 string,
) (domain.Account, bool, error) {
	if s.findAccountErr != nil {
		return domain.Account{}, false, s.findAccountErr
	}

	acct, ok := s.accounts[domain.AccountKey(institution, name, maskLast4)]

	return acct, ok, nil
}

func (s *stubReader) LatestStatementForAccount(
	_ context.Context,
	accountID string,
) (domain.Statement, bool, error) {
	if s.latestStmtErr != nil {
		return domain.Statement{}, false, s.latestStmtErr
	}

	stmt, ok := s.latestStmts[accountID]

	return stmt, ok, nil
}

func (s *stubReader) FindTransactionByFingerprint(
	_ context.Context,
	fingerprint string,
) (domain.Transaction, bool, error) {
	if s.findTxErr != nil {
		return domain.Transaction{}, false, s.findTxErr
	}

	tx, ok := s.txByFP[fingerprint]

	return tx, ok, nil
}

func (s *stubReader) FindPayStubByFingerprint(
	_ context.Context,
	fingerprint string,
) (domain.PayStub, bool, error) {
	if s.findPayStubErr != nil {
		return domain.PayStub{}, false, s.findPayStubErr
	}

	ps, ok := s.stubByFP[fingerprint]

	return ps, ok, nil
}

func (s *stubReader) GetIncomeBaseline(
	_ context.Context,
	year int,
) (domain.IncomeBaseline, bool, error) {
	if s.baselineErr != nil {
		return domain.IncomeBaseline{}, false, s.baselineErr
	}

	b, ok := s.baselines[year]

	return b, ok, nil
}

func (s *stubReader) YTDActualPayStubGross(
	_ context.Context,
	year int,
) (domain.Money, error) {
	if s.ytdGrossErr != nil {
		return 0, s.ytdGrossErr
	}

	return s.ytdGross[year], nil
}

func mustDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("parse date %q: %v", raw, err)
	}

	return d
}

func validStatementPayload(t *testing.T) *schema.ImportPayload {
	t.Helper()

	return &schema.ImportPayload{
		SchemaVersion:  1,
		PayloadType:    domain.PayloadTypeStatement,
		Source:         "test-converter",
		SourceFormat:   "json_v1",
		ArtifactSHA256: "abc123",
		Statement: &schema.StatementPayload{
			Account: schema.AccountRef{
				Institution:  "Amex",
				Name:         "Checking",
				MaskLast4:    "7710",
				AccountGroup: domain.AccountGroupCash,
				TaxBucket:    domain.TaxBucketTaxable,
			},
			Period: schema.PeriodRange{
				StartDate: mustDate(t, "2026-11-01"),
				EndDate:   mustDate(t, "2026-11-30"),
			},
			OpeningBalance: new(domain.Money(100000)),
			ClosingBalance: new(domain.Money(85000)),
			Transactions: []schema.StatementTransaction{
				{
					PostedDate:  mustDate(t, "2026-11-10"),
					Description: "WHOLE FOODS",
					Amount:      -15000,
				},
			},
		},
	}
}

func TestEvaluateNilGuards(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	reader := newStubReader()
	payload := validStatementPayload(t)

	if _, err := verify.Evaluate(ctx, nil, reader); !errors.Is(err, domain.ErrEmptyField) {
		t.Fatalf("expected ErrEmptyField for nil payload, got %v", err)
	}

	if _, err := verify.Evaluate(ctx, payload, nil); !errors.Is(err, domain.ErrEmptyField) {
		t.Fatalf("expected ErrEmptyField for nil reader, got %v", err)
	}

	var nilReport *verify.Report
	if nilReport.HasErrors() {
		t.Fatal("nil report should not report errors")
	}

	if nilReport.BlockingError() != nil {
		t.Fatal("nil report BlockingError should be nil")
	}
}

func TestEvaluateDuplicateArtifact(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	reader.committedSHAs["abc123"] = true

	report, err := verify.Evaluate(t.Context(), validStatementPayload(t), reader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !report.HasErrors() {
		t.Fatal("expected blocking error for duplicate artifact")
	}

	if !errors.Is(report.BlockingError(), domain.ErrDuplicateArtifact) {
		t.Fatalf("expected ErrDuplicateArtifact, got %v", report.BlockingError())
	}
}

func TestEvaluateStatementReconciliation(t *testing.T) {
	t.Parallel()

	payload := validStatementPayload(t)
	payload.Statement.MarketChangeAmount = new(domain.Money(2500))
	payload.Statement.ClosingBalance = new(domain.Money(87500))

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("expected zero errors, got %+v", report.Errors)
	}

	if len(report.ToAdd) != 1 {
		t.Fatalf("expected 1 record to add, got %d", len(report.ToAdd))
	}
}

func TestEvaluateStatementBalanceMismatch(t *testing.T) {
	t.Parallel()

	payload := validStatementPayload(t)
	payload.Statement.ClosingBalance = new(domain.Money(84999))

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !report.HasErrors() {
		t.Fatal("expected blocking error on balance mismatch")
	}

	if !errors.Is(report.BlockingError(), domain.ErrVerificationFailed) {
		t.Fatalf("expected ErrVerificationFailed, got %v", report.BlockingError())
	}
}

func TestEvaluateStatementPeriodChecks(t *testing.T) {
	t.Parallel()

	payload := validStatementPayload(t)
	payload.Statement.Transactions[0].PostedDate = mustDate(t, "2026-12-01")

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("out-of-period date should be warning only, got errors %+v", report.Errors)
	}

	if len(report.Warnings) != 1 || report.Warnings[0].Code != verify.CodeOutOfPeriodDate {
		t.Fatalf("expected out_of_period_date warning, got %+v", report.Warnings)
	}

	payload.Statement.Period.StartDate = mustDate(t, "2026-12-01")
	payload.Statement.Period.EndDate = mustDate(t, "2026-11-30")

	report, err = verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !report.HasErrors() {
		t.Fatal("expected error when start_date > end_date")
	}
}

func TestEvaluateStatementContinuityAndConflicts(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	acct := domain.Account{
		ID:          "acct-1",
		Institution: "Amex",
		Name:        "Checking",
		MaskLast4:   "7710",
	}
	reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = acct
	reader.latestStmts["acct-1"] = domain.Statement{
		ID:             "stmt-prev",
		AccountID:      "acct-1",
		PeriodEnd:      mustDate(t, "2026-11-05"),
		ClosingBalance: new(domain.Money(99000)),
	}

	tx1Date := mustDate(t, "2026-11-10")
	tx2Date := mustDate(t, "2026-11-12")
	fp1 := domain.TransactionFingerprint("acct-1", tx1Date, -10000, "WHOLE FOODS", 0)
	fp2 := domain.TransactionFingerprint("acct-1", tx2Date, -5000, "DUNKIN", 0)

	reader.txByFP[fp1] = domain.Transaction{ID: "tx-dup"}
	reader.txByFP[fp2] = domain.Transaction{
		ID:               "tx-edited",
		OverriddenFields: []string{"bucket_name"},
	}

	payload := validStatementPayload(t)
	payload.Statement.Transactions = []schema.StatementTransaction{
		{PostedDate: tx1Date, Description: "WHOLE FOODS", Amount: -10000},
		{PostedDate: tx2Date, Description: "DUNKIN", Amount: -5000},
	}

	report, err := verify.Evaluate(t.Context(), payload, reader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("unexpected errors: %+v", report.Errors)
	}

	if len(report.Warnings) != 2 {
		t.Fatalf("expected continuity + overlap warnings, got %+v", report.Warnings)
	}

	if len(report.Duplicates) != 1 || report.Duplicates[0].Fingerprint != fp1 {
		t.Fatalf("expected 1 duplicate, got %+v", report.Duplicates)
	}

	if len(report.Conflicts) != 1 || report.Conflicts[0].EntityID != "tx-edited" {
		t.Fatalf("expected 1 conflict on tx-edited, got %+v", report.Conflicts)
	}
}

func TestEvaluatePayStubs(t *testing.T) {
	t.Parallel()

	t.Run("valid pay stub and math mismatch", func(t *testing.T) {
		t.Parallel()

		payload := &schema.ImportPayload{
			SchemaVersion: 1,
			PayloadType:   domain.PayloadTypePayStubs,
			Source:        "adp",
			PayStubs: &schema.PayStubsPayload{
				Records: []schema.PayStubRecord{
					{
						PayDate:        mustDate(t, "2026-11-28"),
						Source:         "Acme Corp",
						StubType:       domain.StubTypePaycheck,
						Status:         domain.StubStatusActual,
						Gross:          634615,
						PreTax:         106923,
						FederalTax:     91840,
						StateTax:       30460,
						SocialSecurity: 0,
						Medicare:       9202,
						Net:            396190,
						ExternalID:     "adp-1",
					},
				},
			},
		}

		report, err := verify.Evaluate(t.Context(), payload, newStubReader())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if report.HasErrors() {
			t.Fatalf("expected zero errors, got %+v", report.Errors)
		}

		if len(report.ToAdd) != 1 {
			t.Fatalf("expected 1 pay stub to add, got %d", len(report.ToAdd))
		}

		payload.PayStubs.Records[0].Net = 396191
		payload.PayStubs.Records[0].StateTax = -10

		report, err = verify.Evaluate(t.Context(), payload, newStubReader())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(report.Errors) < 2 {
			t.Fatalf(
				"expected math mismatch and negative withholding errors, got %+v",
				report.Errors,
			)
		}
	})
}

func TestEvaluatePayStubsDuplicateAndConflict(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	date := mustDate(t, "2026-11-28")
	fpDup := domain.PayStubFingerprint(
		date,
		"Acme",
		domain.StubTypePaycheck,
		1000,
		800,
		"ext-1",
	)
	fpConflict := domain.PayStubFingerprint(
		date,
		"Acme",
		domain.StubTypeBonus,
		2000,
		1500,
		"ext-2",
	)

	reader.stubByFP[fpDup] = domain.PayStub{ID: "ps-dup"}
	reader.stubByFP[fpConflict] = domain.PayStub{
		ID:               "ps-edited",
		OverriddenFields: []string{"gross_cents"},
	}

	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypePayStubs,
		Source:        "adp",
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{
				{
					PayDate:    date,
					Source:     "Acme",
					StubType:   domain.StubTypePaycheck,
					Status:     domain.StubStatusActual,
					Gross:      1000,
					FederalTax: 200,
					Net:        800,
					ExternalID: "ext-1",
				},
				{
					PayDate:    date,
					Source:     "Acme",
					StubType:   domain.StubTypeBonus,
					Status:     domain.StubStatusActual,
					Gross:      2000,
					FederalTax: 500,
					Net:        1500,
					ExternalID: "ext-2",
				},
			},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, reader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(report.Duplicates) != 1 || report.Duplicates[0].Fingerprint != fpDup {
		t.Fatalf("expected 1 duplicate with fp %s, got %+v", fpDup, report.Duplicates)
	}

	if len(report.Conflicts) != 1 || report.Conflicts[0].EntityID != "ps-edited" {
		t.Fatalf("expected 1 conflict on ps-edited, got %+v", report.Conflicts)
	}
}

func TestEvaluatePayStubValidationErrors(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypePayStubs,
		Source:        "adp",
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{
				{
					PayDate:  domain.Date{},
					Source:   "   ",
					StubType: domain.StubType("invalid"),
					Status:   domain.StubStatus("invalid"),
					Gross:    1000,
					Net:      1000,
				},
			},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(report.Errors) != 4 {
		t.Fatalf("expected 4 validation errors, got %+v", report.Errors)
	}
}

func TestEvaluateAccountSnapshot(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypeAccountSnapshot,
		Source:        "bootstrap",
		AccountSnapshot: &schema.AccountSnapshotPayload{
			AsOfDate: mustDate(t, "2026-11-30"),
			Accounts: []schema.AccountSnapshotEntry{
				{
					Institution:  "Amex",
					Name:         "HYSA",
					MaskLast4:    "0279",
					AccountGroup: domain.AccountGroupCash,
					TaxBucket:    domain.TaxBucketTaxable,
					RateType:     domain.RateTypeAPY,
					Balance:      5840000,
				},
			},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("expected valid snapshot, got errors %+v", report.Errors)
	}

	payload.AccountSnapshot.Accounts[0].MaskLast4 = "12ab"
	payload.AccountSnapshot.Accounts[0].Institution = ""
	payload.AccountSnapshot.Accounts[0].Name = " "
	payload.AccountSnapshot.Accounts[0].AccountGroup = "invalid"
	payload.AccountSnapshot.Accounts[0].TaxBucket = "invalid"
	payload.AccountSnapshot.Accounts[0].RateType = "invalid"

	report, err = verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(report.Errors) != 6 {
		t.Fatalf("expected 6 validation errors, got %+v", report.Errors)
	}
}

func TestEvaluatePayStubsIntraBatchDuplicate(t *testing.T) {
	t.Parallel()

	rec := schema.PayStubRecord{
		PayDate:        mustDate(t, "2026-11-28"),
		Source:         "Acme Corp",
		StubType:       domain.StubTypePaycheck,
		Status:         domain.StubStatusActual,
		Gross:          100000,
		PreTax:         10000,
		FederalTax:     10000,
		StateTax:       5000,
		SocialSecurity: 5000,
		Medicare:       1000,
		Net:            69000,
		ExternalID:     "adp-dup",
	}
	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypePayStubs,
		Source:        "adp",
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{rec, rec},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("expected zero errors, got %+v", report.Errors)
	}

	if len(report.ToAdd) != 1 || len(report.Duplicates) != 1 {
		t.Fatalf(
			"expected 1 ToAdd and 1 Duplicate for intra-batch duplicate, got ToAdd=%d Duplicates=%d",
			len(report.ToAdd),
			len(report.Duplicates),
		)
	}
}

func TestEvaluateStatementDateGapAndHistoricalBackfill(t *testing.T) {
	t.Parallel()

	t.Run("emits statement_gap when more than 1 day after prior period_end", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = domain.Account{
			ID:          "acct-1",
			Institution: "Amex",
			Name:        "Checking",
			MaskLast4:   "7710",
		}
		reader.latestStmts["acct-1"] = domain.Statement{
			ID:             "stmt-oct",
			AccountID:      "acct-1",
			PeriodStart:    mustDate(t, "2026-10-01"),
			PeriodEnd:      mustDate(t, "2026-10-31"),
			ClosingBalance: new(domain.Money(100000)),
		}

		payload := validStatementPayload(t)
		payload.Statement.Period.StartDate = mustDate(t, "2026-12-01")
		payload.Statement.Period.EndDate = mustDate(t, "2026-12-31")
		payload.Statement.Transactions[0].PostedDate = mustDate(t, "2026-12-10")

		report, err := verify.Evaluate(t.Context(), payload, reader)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}

		if report.HasErrors() {
			t.Fatalf("unexpected errors: %+v", report.Errors)
		}

		if len(report.Warnings) != 1 || report.Warnings[0].Code != verify.CodeStatementGap {
			t.Fatalf("expected single statement_gap warning, got %+v", report.Warnings)
		}
	})

	t.Run("historical backfill emits no false overlap or continuity warning", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = domain.Account{
			ID:          "acct-1",
			Institution: "Amex",
			Name:        "Checking",
			MaskLast4:   "7710",
		}
		reader.latestStmts["acct-1"] = domain.Statement{
			ID:             "stmt-nov",
			AccountID:      "acct-1",
			PeriodStart:    mustDate(t, "2026-11-01"),
			PeriodEnd:      mustDate(t, "2026-11-30"),
			ClosingBalance: new(domain.Money(50000)),
		}

		payload := validStatementPayload(t)
		payload.Statement.Period.StartDate = mustDate(t, "2026-10-01")
		payload.Statement.Period.EndDate = mustDate(t, "2026-10-31")
		payload.Statement.Transactions[0].PostedDate = mustDate(t, "2026-10-10")

		report, err := verify.Evaluate(t.Context(), payload, reader)
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}

		if report.HasErrors() {
			t.Fatalf("unexpected errors: %+v", report.Errors)
		}

		if len(report.Warnings) != 0 {
			t.Fatalf("expected 0 warnings on historical backfill, got %+v", report.Warnings)
		}
	})
}

func TestEvaluateStatementOccurrenceIndexAndInvalidTransactions(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = domain.Account{
		ID:          "acct-1",
		Institution: "Amex",
		Name:        "Checking",
		MaskLast4:   "7710",
	}

	txDate := mustDate(t, "2026-11-10")
	fpSecond := domain.TransactionFingerprint("acct-1", txDate, -7500, "COFFEE SHOP", 1)
	reader.txByFP[fpSecond] = domain.Transaction{ID: "tx-second"}

	payload := validStatementPayload(t)
	payload.Statement.OpeningBalance = new(domain.Money(100000))
	payload.Statement.ClosingBalance = new(domain.Money(85000))
	payload.Statement.Transactions = []schema.StatementTransaction{
		{PostedDate: txDate, Description: "COFFEE SHOP", Amount: -7500},
		{PostedDate: txDate, Description: "COFFEE SHOP", Amount: -7500},
	}

	report, err := verify.Evaluate(t.Context(), payload, reader)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("unexpected errors: %+v", report.Errors)
	}

	if len(report.ToAdd) != 1 || len(report.Duplicates) != 1 ||
		report.Duplicates[0].Fingerprint != fpSecond {
		t.Fatalf(
			"expected 1 ToAdd and 1 Duplicate for second occurrence, got ToAdd=%+v Duplicates=%+v",
			report.ToAdd,
			report.Duplicates,
		)
	}

	invalidPayload := validStatementPayload(t)
	invalidPayload.Statement.OpeningBalance = nil
	invalidPayload.Statement.ClosingBalance = nil
	invalidPayload.Statement.Transactions = []schema.StatementTransaction{
		{PostedDate: domain.Date{}, Description: "   ", Amount: -100},
	}

	invalidReport, invalidErr := verify.Evaluate(t.Context(), invalidPayload, newStubReader())
	if invalidErr != nil {
		t.Fatalf("Evaluate invalid tx: %v", invalidErr)
	}

	if len(invalidReport.Errors) != 2 {
		t.Fatalf("expected 2 transaction validation errors, got %+v", invalidReport.Errors)
	}
}

func TestEvaluateReaderErrors(t *testing.T) {
	t.Parallel()

	boom := errors.New("storage failure")

	t.Run("HasCommittedArtifact error", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.hasArtifactErr = boom

		if _, err := verify.Evaluate(t.Context(), validStatementPayload(t), reader); !errors.Is(
			err,
			boom,
		) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
	})

	t.Run("FindAccountByKey error", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.findAccountErr = boom

		if _, err := verify.Evaluate(t.Context(), validStatementPayload(t), reader); !errors.Is(
			err,
			boom,
		) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
	})

	t.Run("LatestStatementForAccount error", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = domain.Account{
			ID: "acct-1",
		}
		reader.latestStmtErr = boom

		if _, err := verify.Evaluate(t.Context(), validStatementPayload(t), reader); !errors.Is(
			err,
			boom,
		) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
	})

	t.Run("FindTransactionByFingerprint error", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.accounts[domain.AccountKey("Amex", "Checking", "7710")] = domain.Account{
			ID: "acct-1",
		}
		reader.findTxErr = boom

		if _, err := verify.Evaluate(t.Context(), validStatementPayload(t), reader); !errors.Is(
			err,
			boom,
		) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
	})

	t.Run("FindPayStubByFingerprint error", func(t *testing.T) {
		t.Parallel()

		reader := newStubReader()
		reader.findPayStubErr = boom

		payload := &schema.ImportPayload{
			SchemaVersion: 1,
			PayloadType:   domain.PayloadTypePayStubs,
			Source:        "adp",
			PayStubs: &schema.PayStubsPayload{
				Records: []schema.PayStubRecord{
					{
						PayDate:  mustDate(t, "2026-11-28"),
						Source:   "Acme",
						StubType: domain.StubTypePaycheck,
						Status:   domain.StubStatusActual,
						Gross:    1000,
						Net:      1000,
					},
				},
			},
		}

		if _, err := verify.Evaluate(t.Context(), payload, reader); !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
	})
}

func TestEvaluateMissingPayloadBodies(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		payloadType domain.PayloadType
	}{
		{name: "statement", payloadType: domain.PayloadTypeStatement},
		{name: "pay_stubs", payloadType: domain.PayloadTypePayStubs},
		{name: "account_snapshot", payloadType: domain.PayloadTypeAccountSnapshot},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			payload := &schema.ImportPayload{
				SchemaVersion: 1,
				PayloadType:   tc.payloadType,
			}

			report, err := verify.Evaluate(t.Context(), payload, newStubReader())
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}

			if len(report.Errors) != 1 || report.Errors[0].Code != verify.CodeInvalidPayload {
				t.Fatalf("expected CodeInvalidPayload, got %+v", report.Errors)
			}
		})
	}
}

func TestEvaluateRejectsUnsupportedPayloadType(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{SchemaVersion: 1, PayloadType: "unknown"}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatal(err)
	}

	if blockingErr := report.BlockingError(); !errors.Is(
		blockingErr,
		domain.ErrInvalidPayloadType,
	) {
		t.Fatalf("blocking error = %v, want %v", blockingErr, domain.ErrInvalidPayloadType)
	}
}

func TestEvaluateSnapshotZeroAsOfDateAndEmptyMask(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypeAccountSnapshot,
		AccountSnapshot: &schema.AccountSnapshotPayload{
			AsOfDate: domain.Date{},
			Accounts: []schema.AccountSnapshotEntry{
				{
					Institution:  "Amex",
					Name:         "Checking",
					MaskLast4:    "",
					AccountGroup: domain.AccountGroupCash,
					TaxBucket:    domain.TaxBucketTaxable,
					RateType:     domain.RateTypeAPY,
				},
			},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if len(report.Errors) != 1 || report.Errors[0].Field != "as_of_date" {
		t.Fatalf("expected as_of_date error, got %+v", report.Errors)
	}
}

func TestEvaluateStatementInvalidAccountRefAndZeroPeriod(t *testing.T) {
	t.Parallel()

	payload := validStatementPayload(t)
	payload.Statement.Account = schema.AccountRef{
		Institution:  " ",
		Name:         "",
		MaskLast4:    "123",
		AccountGroup: domain.AccountGroup("bad"),
		TaxBucket:    domain.TaxBucket("bad"),
	}
	payload.Statement.Period = schema.PeriodRange{
		StartDate: domain.Date{},
		EndDate:   domain.Date{},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if len(report.Errors) != 7 {
		t.Fatalf("expected 7 validation errors, got %d: %+v", len(report.Errors), report.Errors)
	}
}

func TestReportBlockingErrorFallback(t *testing.T) {
	t.Parallel()

	report := &verify.Report{
		Errors: []verify.Issue{
			{
				Code:    verify.CodeEmptyField,
				Field:   "source",
				Message: "missing source",
				Err:     nil,
			},
		},
	}

	if err := report.BlockingError(); !errors.Is(err, domain.ErrVerificationFailed) {
		t.Fatalf("expected ErrVerificationFailed fallback, got %v", err)
	}
}

func TestEvaluatePayStubsOASDIWageCapWarning(t *testing.T) {
	t.Parallel()

	reader := newStubReader()
	reader.baselines[2026] = domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       20_000_000,
		BonusMonth:       3,
		PaychecksPerYear: 24,
		SSRate:           62_000,
		SSWageCap:        17_610_000,
	}
	reader.ytdGross[2026] = 17_610_000

	payload := &schema.ImportPayload{
		PayloadType: domain.PayloadTypePayStubs,
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{
				{
					PayDate:        mustDate(t, "2026-11-15"),
					Source:         "Acme Payroll",
					StubType:       domain.StubTypePaycheck,
					Status:         domain.StubStatusActual,
					Gross:          800_000,
					PreTax:         100_000,
					FederalTax:     150_000,
					StateTax:       40_000,
					SocialSecurity: 49_600,
					Medicare:       11_600,
					Net:            448_800,
				},
				{
					PayDate:        mustDate(t, "2026-11-30"),
					Source:         "Acme Payroll",
					StubType:       domain.StubTypePaycheck,
					Status:         domain.StubStatusActual,
					Gross:          800_000,
					PreTax:         100_000,
					FederalTax:     150_000,
					StateTax:       40_000,
					SocialSecurity: 0,
					Medicare:       11_600,
					Net:            498_400,
				},
				{
					PayDate:  mustDate(t, "2026-11-30"),
					Source:   "Dividends",
					StubType: domain.StubTypePassive,
					Status:   domain.StubStatusActual,
					Gross:    50_000,
					Net:      50_000,
				},
			},
		},
	}

	report, err := verify.Evaluate(t.Context(), payload, reader)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if report.HasErrors() {
		t.Fatalf("expected zero errors, got %+v", report.Errors)
	}

	if len(report.Warnings) != 1 || report.Warnings[0].Code != verify.CodeOASDIWageCapExceeded {
		t.Fatalf("expected 1 OASDI warning, got %+v", report.Warnings)
	}
}

func TestEvaluatePayStubsOASDIReaderErrorsAndNoBaseline(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{
		PayloadType: domain.PayloadTypePayStubs,
		PayStubs: &schema.PayStubsPayload{
			Records: []schema.PayStubRecord{
				{
					PayDate:        mustDate(t, "2026-11-15"),
					Source:         "Acme Payroll",
					StubType:       domain.StubTypePaycheck,
					Status:         domain.StubStatusActual,
					Gross:          500_000,
					SocialSecurity: 31_000,
					Net:            469_000,
				},
			},
		},
	}

	// No baseline -> no warning.
	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil {
		t.Fatalf("Evaluate without baseline: %v", err)
	}

	if len(report.Warnings) != 0 {
		t.Fatalf("expected no warnings without baseline, got %+v", report.Warnings)
	}

	// GetIncomeBaseline error propagates.
	r1 := newStubReader()
	r1.baselineErr = errors.New("baseline db down")

	if _, evalErr := verify.Evaluate(t.Context(), payload, r1); evalErr == nil {
		t.Fatal("expected GetIncomeBaseline error")
	}

	// YTDActualPayStubGross error propagates.
	r2 := newStubReader()
	r2.baselines[2026] = domain.IncomeBaseline{Year: 2026, SSWageCap: 17_610_000}
	r2.ytdGrossErr = errors.New("ytd db down")

	if _, evalErr := verify.Evaluate(t.Context(), payload, r2); evalErr == nil {
		t.Fatal("expected YTDActualPayStubGross error")
	}
}

func TestEvaluatePayStubRejectsNetOutsideIntegerRange(t *testing.T) {
	t.Parallel()

	payload := &schema.ImportPayload{
		SchemaVersion: 1,
		PayloadType:   domain.PayloadTypePayStubs,
		Source:        "fixture",
		PayStubs: &schema.PayStubsPayload{Records: []schema.PayStubRecord{{
			PayDate:    mustDate(t, "2026-11-28"),
			Source:     "Employer",
			StubType:   domain.StubTypePaycheck,
			Status:     domain.StubStatusActual,
			PreTax:     math.MaxInt64,
			FederalTax: math.MaxInt64,
			Net:        2,
		}}},
	}

	report, err := verify.Evaluate(t.Context(), payload, newStubReader())
	if err != nil || len(report.Errors) != 1 ||
		report.Errors[0].Code != verify.CodePayStubMathMismatch {
		t.Fatalf("overflow report=%+v, %v", report, err)
	}
}
