package ledger_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type spyObserver struct {
	mu     sync.Mutex
	events []domain.AuditEvent
}

func (s *spyObserver) OnAuditEvent(event domain.AuditEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.events = append(s.events, event)
}

func (s *spyObserver) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.events)
}

type stubRepo struct {
	editEvent     domain.AuditEvent
	resetEvent    domain.AuditEvent
	rollbackEvent domain.AuditEvent
	ruleResult    ledger.RuleApplyResult
	err           error
}

func (s *stubRepo) ListAccounts(_ context.Context) ([]domain.Account, error) {
	return nil, s.err
}

func (s *stubRepo) ListTransactions(
	_ context.Context,
	_ ledger.TransactionFilter,
) ([]domain.Transaction, error) {
	return nil, s.err
}

func (s *stubRepo) GetTransaction(_ context.Context, _ string) (domain.Transaction, error) {
	return domain.Transaction{}, s.err
}

func (s *stubRepo) ListPayStubs(_ context.Context) ([]domain.PayStub, error) {
	return nil, s.err
}

func (s *stubRepo) ListBatches(_ context.Context) ([]domain.ImportBatch, error) {
	return nil, s.err
}

func (s *stubRepo) GetBatch(_ context.Context, _ string) (domain.ImportBatch, error) {
	return domain.ImportBatch{}, s.err
}

func (s *stubRepo) ListAuditEvents(
	_ context.Context,
	_, _ string,
) ([]domain.AuditEvent, error) {
	return nil, s.err
}

func (s *stubRepo) CheckIntegrity(_ context.Context) (ledger.VaultIntegrityReport, error) {
	return ledger.VaultIntegrityReport{Healthy: true}, s.err
}

func (s *stubRepo) GetAccount(_ context.Context, _ string) (domain.Account, error) {
	return domain.Account{}, s.err
}

func (s *stubRepo) ListAccountRateSchedules(
	_ context.Context,
	_ string,
	_ int,
) ([]domain.AccountRateSchedule, error) {
	return nil, s.err
}

func (s *stubRepo) CreateAccount(
	_ context.Context,
	acct domain.Account,
	_ string,
) (domain.Account, domain.AuditEvent, error) {
	return acct, s.editEvent, s.err
}

func (s *stubRepo) EditAccountField(
	_ context.Context,
	_, _, _, _ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) SetAccountArchived(
	_ context.Context,
	_ string,
	_ bool,
	_ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) UpsertAccountRateSchedule(
	_ context.Context,
	_ domain.AccountRateSchedule,
	_ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) FillForwardAccountRate(
	_ context.Context,
	_ string,
	_, _ int,
	_ domain.MicroPct,
	_ domain.Money,
	_ string,
) ([]domain.AuditEvent, error) {
	return s.ruleResult.Events, s.err
}

func (s *stubRepo) DeleteAccountRateSchedule(
	_ context.Context,
	_ string,
	_, _ int,
	_ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) GetPayStub(_ context.Context, _ string) (domain.PayStub, error) {
	return domain.PayStub{}, s.err
}

func (s *stubRepo) ListPayStubsFiltered(
	_ context.Context,
	_ ledger.PayStubFilter,
) ([]domain.PayStub, error) {
	return nil, s.err
}

func (s *stubRepo) EditPayStubField(
	_ context.Context,
	_, _, _, _ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) EditPayStubAmounts(
	_ context.Context,
	_ string,
	_ ledger.PayStubAmounts,
	_ string,
) ([]domain.AuditEvent, error) {
	return s.ruleResult.Events, s.err
}

func (s *stubRepo) ResetPayStubOverride(
	_ context.Context,
	_, _, _ string,
) (domain.AuditEvent, error) {
	return s.resetEvent, s.err
}

func (s *stubRepo) ListFlowTypes(_ context.Context) ([]domain.FlowType, error) {
	return nil, s.err
}

func (s *stubRepo) SaveFlowType(
	_ context.Context,
	ft domain.FlowType,
	_ string,
) (domain.FlowType, domain.AuditEvent, error) {
	return ft, s.editEvent, s.err
}

func (s *stubRepo) DeleteFlowType(_ context.Context, _, _ string) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) ListBuckets(_ context.Context) ([]domain.Bucket, error) {
	return nil, s.err
}

func (s *stubRepo) SaveBucket(
	_ context.Context,
	b domain.Bucket,
	_ string,
) (domain.Bucket, domain.AuditEvent, error) {
	return b, s.editEvent, s.err
}

func (s *stubRepo) DeleteBucket(_ context.Context, _, _ string) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) ListMerchantGroups(_ context.Context) ([]domain.MerchantGroup, error) {
	return nil, s.err
}

func (s *stubRepo) DeleteMerchantGroup(_ context.Context, _, _ string) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) ListCategorizationRules(_ context.Context) ([]domain.CategorizationRule, error) {
	return nil, s.err
}

func (s *stubRepo) DeleteCategorizationRule(
	_ context.Context,
	_, _ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) CreateRuleFromTransaction(
	_ context.Context,
	_, _ string,
	_ domain.MatchMode,
	_ int,
	_ string,
) (domain.CategorizationRule, domain.AuditEvent, error) {
	return domain.CategorizationRule{}, s.editEvent, s.err
}

func (s *stubRepo) EditTransactionField(
	_ context.Context,
	_, _, _, _ string,
) (domain.AuditEvent, error) {
	return s.editEvent, s.err
}

func (s *stubRepo) ResetTransactionOverride(
	_ context.Context,
	_, _, _ string,
) (domain.AuditEvent, error) {
	return s.resetEvent, s.err
}

func (s *stubRepo) ApplyRules(_ context.Context) (ledger.RuleApplyResult, error) {
	return s.ruleResult, s.err
}

func (s *stubRepo) RollbackBatch(
	_ context.Context,
	_ string,
	_ bool,
) (domain.AuditEvent, error) {
	return s.rollbackEvent, s.err
}

func (s *stubRepo) SaveCategorizationRule(
	_ context.Context,
	_ domain.CategorizationRule,
) error {
	return s.err
}

func (s *stubRepo) SaveMerchantGroup(_ context.Context, _ domain.MerchantGroup) error {
	return s.err
}

func TestOverrideHelpersAndMatchRule(t *testing.T) {
	t.Parallel()

	pinned := ledger.PinField(nil, ledger.FieldBucketName)
	pinned = ledger.PinField(pinned, ledger.FieldAmountCents)
	pinned = ledger.PinField(pinned, ledger.FieldBucketName)

	want := []string{ledger.FieldAmountCents, ledger.FieldBucketName}
	if !slices.Equal(pinned, want) {
		t.Fatalf("PinField = %v, want %v", pinned, want)
	}

	if !ledger.IsFieldOverridden(pinned, ledger.FieldBucketName) {
		t.Fatal("expected bucket_name to be overridden")
	}

	unpinned, removed := ledger.UnpinField(pinned, ledger.FieldBucketName)
	if !removed || ledger.IsFieldOverridden(unpinned, ledger.FieldBucketName) {
		t.Fatalf("expected bucket_name to be removed, got %v (removed=%v)", unpinned, removed)
	}

	if _, removedAgain := ledger.UnpinField(unpinned, ledger.FieldBucketName); removedAgain {
		t.Fatal("expected second unpin to report removed=false")
	}

	if err := ledger.ValidateEditableField(ledger.FieldDisplayDescription); err != nil {
		t.Fatalf("expected valid field, got %v", err)
	}

	if err := ledger.ValidateEditableField(
		"unknown_field",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("expected ErrInvalidField, got %v", err)
	}

	cases := []struct {
		mode    domain.MatchMode
		pattern string
		text    string
		want    bool
	}{
		{domain.MatchModeContains, "whole foods", "WHOLE FOODS MKT #10421", true},
		{domain.MatchModePrefix, "dunkin", "DUNKIN #342191", true},
		{domain.MatchModePrefix, "342191", "DUNKIN #342191", false},
		{domain.MatchModeExact, "whole foods", "  WHOLE   FOODS ", true},
		{domain.MatchModeExact, "whole", "WHOLE FOODS", false},
		{domain.MatchModeContains, "   ", "WHOLE FOODS", false},
		{domain.MatchMode("invalid"), "whole", "WHOLE FOODS", false},
	}

	for _, tc := range cases {
		if got := ledger.MatchRule(tc.mode, tc.pattern, tc.text); got != tc.want {
			t.Errorf(
				"MatchRule(%q, %q, %q) = %v, want %v",
				tc.mode,
				tc.pattern,
				tc.text,
				got,
				tc.want,
			)
		}
	}
}

func TestServiceBuilderAndObservers(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	if _, err := ledger.NewServiceBuilder().Build(); !errors.Is(err, ledger.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig when reader missing, got %v", err)
	}

	repo := &stubRepo{
		editEvent:     domain.AuditEvent{ID: "ev-edit", Source: domain.AuditSourceManual},
		resetEvent:    domain.AuditEvent{ID: "ev-reset", Source: domain.AuditSourceManual},
		rollbackEvent: domain.AuditEvent{ID: "ev-rb", Source: domain.AuditSourceRollback},
		ruleResult: ledger.RuleApplyResult{
			UpdatedCount: 1,
			Events:       []domain.AuditEvent{{ID: "ev-rule", Source: domain.AuditSourceRule}},
		},
	}

	if _, err := ledger.NewServiceBuilder().
		WithReader(repo).
		Build(); !errors.Is(
		err,
		ledger.ErrInvalidConfig,
	) {
		t.Fatalf("expected ErrInvalidConfig when writer missing, got %v", err)
	}

	obs1 := &spyObserver{}
	obs2 := &spyObserver{}

	svc, err := ledger.NewServiceBuilder().
		WithReader(repo).
		WithWriter(repo).
		WithObserver(nil).
		WithObserver(obs1).
		Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	svc.Subscribe(nil)
	svc.Unsubscribe(nil)
	svc.Subscribe(obs2)
	svc.Subscribe(obs2)

	if _, err = svc.EditTransactionField(
		ctx,
		"tx-1",
		ledger.FieldBucketName,
		"Food",
		"fix",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	if _, err = svc.EditTransactionField(
		ctx,
		"tx-1",
		"bad_field",
		"x",
		"fix",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("expected ErrInvalidField, got %v", err)
	}

	if _, err = svc.ResetTransactionOverride(
		ctx,
		"tx-1",
		ledger.FieldBucketName,
		"reset",
	); err != nil {
		t.Fatalf("ResetTransactionOverride: %v", err)
	}

	if _, err = svc.ApplyRules(ctx); err != nil {
		t.Fatalf("ApplyRules: %v", err)
	}

	svc.Unsubscribe(obs2)

	if _, err = svc.RollbackBatch(ctx, "b-1", false); err != nil {
		t.Fatalf("RollbackBatch: %v", err)
	}

	if obs1.count() != 4 {
		t.Fatalf("obs1 received %d events, want 4", obs1.count())
	}

	if obs2.count() != 3 {
		t.Fatalf("obs2 received %d events, want 3 (unsubscribed before rollback)", obs2.count())
	}

	assertNoErr := func(name string, callErr error) {
		t.Helper()

		if callErr != nil {
			t.Errorf("%s failed: %v", name, callErr)
		}
	}

	_, err = svc.ListAccounts(ctx)
	assertNoErr("ListAccounts", err)
	_, err = svc.ListTransactions(ctx, ledger.TransactionFilter{})
	assertNoErr("ListTransactions", err)
	_, err = svc.GetTransaction(ctx, "tx-1")
	assertNoErr("GetTransaction", err)
	_, err = svc.ListPayStubs(ctx)
	assertNoErr("ListPayStubs", err)
	_, err = svc.ListBatches(ctx)
	assertNoErr("ListBatches", err)
	_, err = svc.GetBatch(ctx, "b-1")
	assertNoErr("GetBatch", err)
	_, err = svc.ListAuditEvents(ctx, "", "")
	assertNoErr("ListAuditEvents", err)
	_, err = svc.CheckIntegrity(ctx)
	assertNoErr("CheckIntegrity", err)

	for _, field := range []string{
		ledger.PayStubFieldSource,
		ledger.PayStubFieldStubType,
		ledger.PayStubFieldStatus,
		ledger.PayStubFieldGrossCents,
		ledger.PayStubFieldPreTaxCents,
		ledger.PayStubFieldFedCents,
		ledger.PayStubFieldStateCents,
		ledger.PayStubFieldSSCents,
		ledger.PayStubFieldMedCents,
		ledger.PayStubFieldNetCents,
	} {
		assertNoErr(
			"ValidatePayStubEditableField("+field+")",
			ledger.ValidatePayStubEditableField(field),
		)
	}

	if err = ledger.ValidatePayStubEditableField("unknown_field"); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("expected ErrInvalidField for unknown pay stub field, got %v", err)
	}

	validAcct := domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}

	_, err = svc.GetAccount(ctx, "acct-1")
	assertNoErr("GetAccount", err)
	_, _, err = svc.CreateAccount(ctx, validAcct, "new")
	assertNoErr("CreateAccount", err)
	_, err = svc.EditAccountField(ctx, "acct-1", ledger.AccountFieldName, "HYSA 2", "rename")
	assertNoErr("EditAccountField", err)
	_, err = svc.SetAccountArchived(ctx, "acct-1", true, "close")
	assertNoErr("SetAccountArchived", err)
	_, err = svc.ListAccountRateSchedules(ctx, "acct-1", 2026)
	assertNoErr("ListAccountRateSchedules", err)
	_, err = svc.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: "acct-1", Year: 2026, Month: 1, Rate: 42500, MonthlyContrib: 50000,
	}, "set rate")
	assertNoErr("UpsertAccountRateSchedule", err)
	_, err = svc.FillForwardAccountRate(ctx, "acct-1", 2026, 6, 40000, 50000, "fill")
	assertNoErr("FillForwardAccountRate", err)
	_, err = svc.DeleteAccountRateSchedule(ctx, "acct-1", 2026, 1, "del")
	assertNoErr("DeleteAccountRateSchedule", err)

	assertNoErr(
		"SaveCategorizationRule",
		svc.SaveCategorizationRule(ctx, domain.CategorizationRule{}),
	)
	assertNoErr("SaveMerchantGroup", svc.SaveMerchantGroup(ctx, domain.MerchantGroup{}))
}

func TestServiceErrorPathsAndEmptyEvents(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("storage failure")

	errRepo := &stubRepo{err: boom}

	svc, err := ledger.NewServiceBuilder().
		WithReader(errRepo).
		WithWriter(errRepo).
		WithAccounts(errRepo).
		WithPayStubs(errRepo).
		Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if _, err = svc.ResetTransactionOverride(
		ctx,
		"tx-1",
		"bad_field",
		"reset",
	); !errors.Is(err, ledger.ErrInvalidField) {
		t.Fatalf("expected ErrInvalidField, got %v", err)
	}

	assertErr := func(name string, callErr error) {
		t.Helper()

		if !errors.Is(callErr, boom) {
			t.Errorf("%s error = %v, want %v", name, callErr, boom)
		}
	}

	_, err = svc.EditTransactionField(ctx, "tx-1", ledger.FieldBucketName, "Food", "fix")
	assertErr("EditTransactionField", err)
	_, err = svc.ResetTransactionOverride(ctx, "tx-1", ledger.FieldBucketName, "reset")
	assertErr("ResetTransactionOverride", err)
	_, err = svc.ApplyRules(ctx)
	assertErr("ApplyRules", err)
	_, err = svc.RollbackBatch(ctx, "b-1", false)
	assertErr("RollbackBatch", err)
	assertErr(
		"SaveCategorizationRule",
		svc.SaveCategorizationRule(ctx, domain.CategorizationRule{}),
	)
	assertErr("SaveMerchantGroup", svc.SaveMerchantGroup(ctx, domain.MerchantGroup{}))
	_, err = svc.ListAccounts(ctx)
	assertErr("ListAccounts", err)
	_, err = svc.ListTransactions(ctx, ledger.TransactionFilter{})
	assertErr("ListTransactions", err)
	_, err = svc.GetTransaction(ctx, "tx-1")
	assertErr("GetTransaction", err)
	_, err = svc.ListPayStubs(ctx)
	assertErr("ListPayStubs", err)
	_, err = svc.ListBatches(ctx)
	assertErr("ListBatches", err)
	_, err = svc.GetBatch(ctx, "b-1")
	assertErr("GetBatch", err)
	_, err = svc.ListAuditEvents(ctx, "", "")
	assertErr("ListAuditEvents", err)
	_, err = svc.CheckIntegrity(ctx)
	assertErr("CheckIntegrity", err)

	validAcct := domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}

	_, err = svc.GetAccount(ctx, "acct-1")
	assertErr("GetAccount", err)
	_, _, err = svc.CreateAccount(ctx, validAcct, "new")
	assertErr("CreateAccount", err)
	_, err = svc.EditAccountField(ctx, "acct-1", ledger.AccountFieldName, "New", "rename")
	assertErr("EditAccountField", err)
	_, err = svc.SetAccountArchived(ctx, "acct-1", true, "close")
	assertErr("SetAccountArchived", err)
	_, err = svc.ListAccountRateSchedules(ctx, "acct-1", 2026)
	assertErr("ListAccountRateSchedules", err)
	_, err = svc.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: "acct-1", Year: 2026, Month: 1,
	}, "rate")
	assertErr("UpsertAccountRateSchedule", err)
	_, err = svc.FillForwardAccountRate(ctx, "acct-1", 2026, 6, 0, 0, "fill")
	assertErr("FillForwardAccountRate", err)
	_, err = svc.DeleteAccountRateSchedule(ctx, "acct-1", 2026, 1, "del")
	assertErr("DeleteAccountRateSchedule", err)

	// Pure validation failures on service account & rate-schedule helpers.
	if _, _, err = svc.CreateAccount(
		ctx,
		domain.Account{},
		"empty",
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Fatalf("CreateAccount empty = %v, want ErrEmptyField", err)
	}

	if _, err = svc.EditAccountField(
		ctx,
		"acct-1",
		"bad_field",
		"x",
		"r",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("EditAccountField bad = %v, want ErrInvalidField", err)
	}

	if _, err = svc.UpsertAccountRateSchedule(
		ctx,
		domain.AccountRateSchedule{Year: 2026, Month: 13},
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("UpsertAccountRateSchedule bad month = %v, want ErrInvalidDate", err)
	}

	if _, err = svc.FillForwardAccountRate(
		ctx,
		"acct-1",
		1899,
		1,
		0,
		0,
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("FillForwardAccountRate bad year = %v, want ErrInvalidDate", err)
	}

	if _, err = svc.DeleteAccountRateSchedule(
		ctx,
		"acct-1",
		2026,
		0,
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("DeleteAccountRateSchedule bad month = %v, want ErrInvalidDate", err)
	}

	emptyRepo := &stubRepo{}
	obs := &spyObserver{}

	emptySvc, err := ledger.NewServiceBuilder().
		WithReader(emptyRepo).
		WithWriter(emptyRepo).
		WithObserver(obs).
		Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if _, err = emptySvc.EditTransactionField(
		ctx,
		"tx-1",
		ledger.FieldBucketName,
		"Food",
		"fix",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	if _, err = emptySvc.ResetTransactionOverride(
		ctx,
		"tx-1",
		ledger.FieldBucketName,
		"reset",
	); err != nil {
		t.Fatalf("ResetTransactionOverride: %v", err)
	}

	if _, err = emptySvc.RollbackBatch(ctx, "b-1", true); err != nil {
		t.Fatalf("RollbackBatch: %v", err)
	}

	if obs.count() != 0 {
		t.Fatalf("expected 0 notifications for empty event IDs, got %d", obs.count())
	}
}

func TestValidateAccountAndMaskRules(t *testing.T) {
	t.Parallel()

	for _, bad := range []domain.Account{
		{Institution: "I", Name: "", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY},
		{Institution: "I", Name: "N", MaskLast4: "123", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY},
		{Institution: "I", Name: "N", MaskLast4: "12a4", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY},
		{Institution: "I", Name: "N", AccountGroup: "bad", TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY},
		{Institution: "I", Name: "N", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY, Management: "bad"},

		{Institution: "I", Name: "N", AccountGroup: domain.AccountGroupCash, TaxBucket: "bad", RateType: domain.RateTypeAPY},
		{Institution: "I", Name: "N", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: "bad"},
		{Institution: "I", Name: "N", AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY, Fee: -1},
	} {
		if err := ledger.ValidateAccount(bad); err == nil {
			t.Errorf("ValidateAccount(%+v) = nil, want error", bad)
		}
	}

	if err := ledger.ValidateMaskLast4(""); err != nil {
		t.Errorf("ValidateMaskLast4(\"\") = %v, want nil", err)
	}
}

func TestServicePayStubOperationsAndValidation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	okRepo := &stubRepo{
		editEvent:  domain.AuditEvent{ID: "ev-1"},
		resetEvent: domain.AuditEvent{ID: "ev-2"},
		ruleResult: ledger.RuleApplyResult{Events: []domain.AuditEvent{{ID: "ev-3"}}},
	}

	svc, err := ledger.NewServiceBuilder().
		WithReader(okRepo).
		WithWriter(okRepo).
		WithPayStubs(okRepo).
		Build()
	if err != nil {
		t.Fatal(err)
	}

	validAmounts := ledger.PayStubAmounts{
		Gross: 10000, PreTax: 1000, Fed: 1000, State: 500, SS: 620, Med: 145, Net: 6735,
	}

	if _, err = svc.GetPayStub(ctx, "ps-1"); err != nil {
		t.Fatalf("GetPayStub: %v", err)
	}

	if _, err = svc.ListPayStubsFiltered(ctx, ledger.PayStubFilter{Year: 2026}); err != nil {
		t.Fatalf("ListPayStubsFiltered: %v", err)
	}

	if _, err = svc.EditPayStubField(
		ctx,
		"ps-1",
		ledger.PayStubFieldSource,
		"Acme",
		"r",
	); err != nil {
		t.Fatalf("EditPayStubField: %v", err)
	}

	if _, err = svc.EditPayStubAmounts(ctx, "ps-1", validAmounts, "r"); err != nil {
		t.Fatalf("EditPayStubAmounts: %v", err)
	}

	if _, err = svc.ResetPayStubOverride(ctx, "ps-1", ledger.PayStubFieldSource, "r"); err != nil {
		t.Fatalf("ResetPayStubOverride: %v", err)
	}

	// Validation errors.
	if _, err = svc.EditPayStubField(
		ctx,
		"ps-1",
		"gross_cents",
		"100",
		"r",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("EditPayStubField non-metadata = %v, want ErrInvalidField", err)
	}

	if _, err = svc.EditPayStubAmounts(
		ctx,
		"ps-1",
		ledger.PayStubAmounts{Gross: 100, PreTax: -1, Net: 101},
		"r",
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("negative withholding = %v, want ErrVerificationFailed", err)
	}

	if _, err = svc.EditPayStubAmounts(
		ctx,
		"ps-1",
		ledger.PayStubAmounts{Gross: 100, Net: 50},
		"r",
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("math mismatch = %v, want ErrVerificationFailed", err)
	}

	if _, err = svc.ResetPayStubOverride(
		ctx,
		"ps-1",
		"bad_field",
		"r",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("ResetPayStubOverride bad = %v, want ErrInvalidField", err)
	}
}

func TestServicePayStubRepositoryErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("pay stub store error")
	errRepo := &stubRepo{err: boom}
	validAmounts := ledger.PayStubAmounts{
		Gross: 10000, PreTax: 1000, Fed: 1000, State: 500, SS: 620, Med: 145, Net: 6735,
	}

	errSvc, err := ledger.NewServiceBuilder().WithReader(errRepo).WithWriter(errRepo).Build()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = errSvc.GetPayStub(ctx, "ps-1"); !errors.Is(err, boom) {
		t.Errorf("GetPayStub err = %v", err)
	}

	if _, err = errSvc.ListPayStubsFiltered(ctx, ledger.PayStubFilter{}); !errors.Is(err, boom) {
		t.Errorf("ListPayStubsFiltered err = %v", err)
	}

	if _, err = errSvc.EditPayStubField(
		ctx,
		"ps-1",
		ledger.PayStubFieldSource,
		"X",
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Errorf("EditPayStubField err = %v", err)
	}

	if _, err = errSvc.EditPayStubAmounts(ctx, "ps-1", validAmounts, "r"); !errors.Is(err, boom) {
		t.Errorf("EditPayStubAmounts err = %v", err)
	}

	if _, err = errSvc.ResetPayStubOverride(
		ctx,
		"ps-1",
		ledger.PayStubFieldSource,
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Errorf("ResetPayStubOverride err = %v", err)
	}
}

func TestServiceTaxonomyAndRulesSuccess(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	okRepo := &stubRepo{editEvent: domain.AuditEvent{ID: "ev-tax"}}

	svc, err := ledger.NewServiceBuilder().
		WithReader(okRepo).
		WithWriter(okRepo).
		WithTaxonomy(okRepo).
		WithRules(okRepo).
		Build()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = svc.ListFlowTypes(ctx); err != nil {
		t.Errorf("ListFlowTypes: %v", err)
	}

	if _, _, err = svc.SaveFlowType(
		ctx,
		domain.FlowType{Name: "X", Behavior: domain.FlowBehaviorSpending},
		"r",
	); err != nil {
		t.Errorf("SaveFlowType: %v", err)
	}

	if _, err = svc.DeleteFlowType(ctx, "ft1", "r"); err != nil {
		t.Errorf("DeleteFlowType: %v", err)
	}

	if _, err = svc.ListBuckets(ctx); err != nil {
		t.Errorf("ListBuckets: %v", err)
	}

	if _, _, err = svc.SaveBucket(ctx, domain.Bucket{Name: "B"}, "r"); err != nil {
		t.Errorf("SaveBucket: %v", err)
	}

	if _, err = svc.DeleteBucket(ctx, "b1", "r"); err != nil {
		t.Errorf("DeleteBucket: %v", err)
	}

	if _, err = svc.ListMerchantGroups(ctx); err != nil {
		t.Errorf("ListMerchantGroups: %v", err)
	}

	if _, err = svc.DeleteMerchantGroup(ctx, "mg1", "r"); err != nil {
		t.Errorf("DeleteMerchantGroup: %v", err)
	}

	if _, err = svc.ListCategorizationRules(ctx); err != nil {
		t.Errorf("ListCategorizationRules: %v", err)
	}

	if _, err = svc.DeleteCategorizationRule(ctx, "r1", "r"); err != nil {
		t.Errorf("DeleteCategorizationRule: %v", err)
	}

	if _, _, err = svc.CreateRuleFromTransaction(
		ctx,
		"tx1",
		"coffee",
		domain.MatchModeContains,
		10,
		"r",
	); err != nil {
		t.Errorf("CreateRuleFromTransaction: %v", err)
	}
}

func TestServiceTaxonomyAndRulesErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("taxonomy error")
	errRepo := &stubRepo{err: boom}

	svc, err := ledger.NewServiceBuilder().WithReader(errRepo).WithWriter(errRepo).Build()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = svc.ListFlowTypes(ctx); !errors.Is(err, boom) {
		t.Errorf("ListFlowTypes: %v", err)
	}

	if _, _, err = svc.SaveFlowType(ctx, domain.FlowType{}, "r"); !errors.Is(err, boom) {
		t.Errorf("SaveFlowType: %v", err)
	}

	if _, err = svc.DeleteFlowType(ctx, "ft1", "r"); !errors.Is(err, boom) {
		t.Errorf("DeleteFlowType: %v", err)
	}

	if _, err = svc.ListBuckets(ctx); !errors.Is(err, boom) {
		t.Errorf("ListBuckets: %v", err)
	}

	if _, _, err = svc.SaveBucket(ctx, domain.Bucket{}, "r"); !errors.Is(err, boom) {
		t.Errorf("SaveBucket: %v", err)
	}

	if _, err = svc.DeleteBucket(ctx, "b1", "r"); !errors.Is(err, boom) {
		t.Errorf("DeleteBucket: %v", err)
	}

	if _, err = svc.ListMerchantGroups(ctx); !errors.Is(err, boom) {
		t.Errorf("ListMerchantGroups: %v", err)
	}

	if _, err = svc.DeleteMerchantGroup(ctx, "mg1", "r"); !errors.Is(err, boom) {
		t.Errorf("DeleteMerchantGroup: %v", err)
	}

	if _, err = svc.ListCategorizationRules(ctx); !errors.Is(err, boom) {
		t.Errorf("ListCategorizationRules: %v", err)
	}

	if _, err = svc.DeleteCategorizationRule(ctx, "r1", "r"); !errors.Is(err, boom) {
		t.Errorf("DeleteCategorizationRule: %v", err)
	}

	if _, _, err = svc.CreateRuleFromTransaction(
		ctx,
		"tx1",
		"p",
		domain.MatchModeContains,
		10,
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Errorf("CreateRuleFromTransaction: %v", err)
	}
}

func TestValidatePayStubAmountsRejectsNetOutsideIntegerRange(t *testing.T) {
	t.Parallel()

	amounts := ledger.PayStubAmounts{PreTax: math.MaxInt64, Fed: math.MaxInt64, Net: 2}
	if err := ledger.ValidatePayStubAmounts(
		amounts,
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("overflowing net accepted: %v", err)
	}
}
