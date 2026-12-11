package ledger_test

import (
	"context"
	"errors"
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
