package controller_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type accountAuditSpy struct {
	events []domain.AuditEvent
}

func (s *accountAuditSpy) OnAuditEvent(ev domain.AuditEvent) {
	s.events = append(s.events, ev)
}

func TestControllerAccountsLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	auditObs := &accountAuditSpy{}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(":memory:").
		WithAuditObserver(auditObs).
		Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	acct, _, err := ctrl.CreateAccount(ctx, domain.Account{
		Institution:    "Amex",
		Name:           "HYSA",
		MaskLast4:      "2270",
		AccountGroup:   domain.AccountGroupCash,
		TaxBucket:      domain.TaxBucketTaxable,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     34000,
		MonthlyContrib: 80000,
		CurrentBalance: 5840000,
	}, "create hysa")
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	accounts, err := ctrl.ListAccounts(ctx)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("ListAccounts = (%d, %v), want 1", len(accounts), err)
	}

	got, err := ctrl.GetAccount(ctx, acct.ID)
	if err != nil || got.Name != "HYSA" {
		t.Fatalf("GetAccount = (%+v, %v)", got, err)
	}

	if _, err = ctrl.EditAccountField(
		ctx,
		acct.ID,
		ledger.AccountFieldName,
		"HYSA Primary",
		"rename",
	); err != nil {
		t.Fatalf("EditAccountField: %v", err)
	}

	if _, err = ctrl.SetAccountArchived(ctx, acct.ID, true, "archive"); err != nil {
		t.Fatalf("SetAccountArchived: %v", err)
	}

	if len(auditObs.events) != 3 {
		t.Fatalf("audit events = %d, want 3", len(auditObs.events))
	}

	if err = ctrl.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	assertClosedAccountErrors(t, ctrl, acct.ID)
}

func TestControllerAccountRateSchedules(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Errorf("close: %v", closeErr)
		}
	})

	acct, _, err := ctrl.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	if _, err = ctrl.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 1, Rate: 42500, MonthlyContrib: 80000,
	}, "jan"); err != nil {
		t.Fatalf("UpsertAccountRateSchedule: %v", err)
	}

	if _, err = ctrl.FillForwardAccountRate(ctx, acct.ID, 2026, 6, 38000, 90000, "h2"); err != nil {
		t.Fatalf("FillForwardAccountRate: %v", err)
	}

	scheds, err := ctrl.ListAccountRateSchedules(ctx, acct.ID, 2026)
	if err != nil || len(scheds) != 8 {
		t.Fatalf("ListAccountRateSchedules = (%d, %v), want 8", len(scheds), err)
	}

	if _, err = ctrl.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 1, "del"); err != nil {
		t.Fatalf("DeleteAccountRateSchedule: %v", err)
	}
}

func assertClosedAccountErrors(t *testing.T, ctrl *controller.Controller, acctID string) {
	t.Helper()

	ctx := t.Context()

	if _, err := ctrl.ListAccounts(ctx); err == nil {
		t.Error("expected ListAccounts error on closed vault")
	}

	if _, err := ctrl.GetAccount(ctx, acctID); err == nil {
		t.Error("expected GetAccount error on closed vault")
	}

	if _, _, err := ctrl.CreateAccount(ctx, domain.Account{
		Institution: "A", Name: "B", AccountGroup: domain.AccountGroupCash,
		TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY,
	}, "r"); err == nil {
		t.Error("expected CreateAccount error on closed vault")
	}

	if _, err := ctrl.EditAccountField(ctx, acctID, ledger.AccountFieldName, "X", "r"); err == nil {
		t.Error("expected EditAccountField error on closed vault")
	}

	if _, err := ctrl.SetAccountArchived(ctx, acctID, false, "r"); err == nil {
		t.Error("expected SetAccountArchived error on closed vault")
	}

	if _, err := ctrl.ListAccountRateSchedules(ctx, acctID, 2026); err == nil {
		t.Error("expected ListAccountRateSchedules error on closed vault")
	}

	if _, err := ctrl.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acctID, Year: 2026, Month: 1,
	}, "r"); err == nil {
		t.Error("expected UpsertAccountRateSchedule error on closed vault")
	}

	if _, err := ctrl.FillForwardAccountRate(ctx, acctID, 2026, 6, 0, 0, "r"); err == nil {
		t.Error("expected FillForwardAccountRate error on closed vault")
	}

	if _, err := ctrl.DeleteAccountRateSchedule(ctx, acctID, 2026, 1, "r"); err == nil {
		t.Error("expected DeleteAccountRateSchedule error on closed vault")
	}
}
