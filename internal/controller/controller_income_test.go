package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

func openIncomeTestController(t *testing.T) *controller.Controller {
	t.Helper()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	return ctrl
}

func seedIncomeBaseline(t *testing.T, ctrl *controller.Controller) {
	t.Helper()

	baseline := domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       24_000_000,
		AnnualBonus:      0,
		BonusMonth:       3,
		PaychecksPerYear: 24,
		FedRate:          200_000,
		StateRate:        50_000,
		SSRate:           62_000,
		SSWageCap:        17_610_000,
		MedRate:          14_500,
		PreTaxAnnual:     1_200_000,
	}

	if _, err := ctrl.UpsertIncomeBaseline(t.Context(), baseline, "2026 plan"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}
}

func TestControllerIncomeBaselineAndPeriodEdits(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)
	seedIncomeBaseline(t, ctrl)

	got, found, err := ctrl.GetIncomeBaseline(ctx, 2026)
	if err != nil || !found || got.SSWageCap != 17_610_000 {
		t.Fatalf("GetIncomeBaseline = (%+v, %v, %v)", got, found, err)
	}

	if _, applyErr := ctrl.ApplyBaselineToProjectedMonths(ctx, 2026, "seed"); applyErr != nil {
		t.Fatalf("ApplyBaselineToProjectedMonths: %v", applyErr)
	}

	periods, listErr := ctrl.ListMonthlyIncomePeriods(ctx, 2026)
	if listErr != nil || len(periods) != 12 {
		t.Fatalf("ListMonthlyIncomePeriods = (%d, %v)", len(periods), listErr)
	}

	if _, stErr := ctrl.SetMonthlyIncomeStatus(
		ctx, 2026, 1, domain.IncomePeriodStatusActual, "close jan",
	); stErr != nil {
		t.Fatalf("SetMonthlyIncomeStatus: %v", stErr)
	}

	if _, edErr := ctrl.EditMonthlyIncomeField(
		ctx, 2026, 2, ledger.IncomePeriodFieldFedCents, "12345", "adj",
	); edErr != nil {
		t.Fatalf("EditMonthlyIncomeField: %v", edErr)
	}

	if _, rstErr := ctrl.ResetMonthlyIncomeOverride(
		ctx, 2026, 2, ledger.IncomePeriodFieldFedCents, "unpin",
	); rstErr != nil {
		t.Fatalf("ResetMonthlyIncomeOverride: %v", rstErr)
	}
}

func TestControllerIncomeSyncAndOASDIVerify(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)
	seedIncomeBaseline(t, ctrl)

	stub1 := []byte(`{
		"schema_version": 1,
		"payload_type": "pay_stubs",
		"source": "test",
		"exported_at": "2026-10-31T00:00:00Z",
		"payload": {
			"records": [{
				"pay_date": "2026-10-31",
				"source": "Acme Payroll",
				"stub_type": "paycheck",
				"status": "actual",
				"gross": "176100.00",
				"pre_tax": "0.00",
				"federal_tax": "35220.00",
				"state_tax": "8805.00",
				"social_security": "10918.20",
				"medicare": "2553.45",
				"net": "118603.35"
			}]
		}
	}`)

	if _, err := ctrl.Import(ctx, stub1, "oct-stub.json"); err != nil {
		t.Fatalf("Import stub1: %v", err)
	}

	if _, err := ctrl.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 10, "sync oct"); err != nil {
		t.Fatalf("SyncMonthlyPeriodFromPayStubs: %v", err)
	}

	stub2 := []byte(`{
		"schema_version": 1,
		"payload_type": "pay_stubs",
		"source": "test",
		"exported_at": "2026-11-15T00:00:00Z",
		"payload": {
			"records": [{
				"pay_date": "2026-11-15",
				"source": "Acme Payroll",
				"stub_type": "paycheck",
				"status": "actual",
				"gross": "10000.00",
				"pre_tax": "0.00",
				"federal_tax": "2000.00",
				"state_tax": "500.00",
				"social_security": "620.00",
				"medicare": "145.00",
				"net": "6735.00"
			}]
		}
	}`)

	res, err := ctrl.Verify(ctx, stub2, "nov-stub.json")
	if err != nil {
		t.Fatalf("Verify stub2: %v", err)
	}

	if res.Report.HasErrors() {
		t.Fatalf("expected zero errors, got %+v", res.Report.Errors)
	}

	if len(res.Report.Warnings) != 1 ||
		res.Report.Warnings[0].Code != verify.CodeOASDIWageCapExceeded {
		t.Fatalf("expected CodeOASDIWageCapExceeded warning, got %+v", res.Report.Warnings)
	}
}

func TestControllerIncomeClosedVaultErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	_ = ctrl.Close()

	if _, _, gotErr := ctrl.GetIncomeBaseline(ctx, 2026); gotErr == nil {
		t.Fatal("expected error on GetIncomeBaseline")
	}

	if _, gotErr := ctrl.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BonusMonth: 3, PaychecksPerYear: 24,
	}, "r"); gotErr == nil {
		t.Fatal("expected error on UpsertIncomeBaseline")
	}

	if _, gotErr := ctrl.ListMonthlyIncomePeriods(ctx, 2026); gotErr == nil {
		t.Fatal("expected error on ListMonthlyIncomePeriods")
	}

	if _, gotErr := ctrl.SetMonthlyIncomeStatus(
		ctx, 2026, 1, domain.IncomePeriodStatusActual, "r",
	); gotErr == nil {
		t.Fatal("expected error on SetMonthlyIncomeStatus")
	}

	if _, gotErr := ctrl.EditMonthlyIncomeField(
		ctx, 2026, 1, ledger.IncomePeriodFieldPayCents, "1", "r",
	); gotErr == nil {
		t.Fatal("expected error on EditMonthlyIncomeField")
	}

	if _, gotErr := ctrl.ResetMonthlyIncomeOverride(
		ctx, 2026, 1, ledger.IncomePeriodFieldPayCents, "r",
	); gotErr == nil {
		t.Fatal("expected error on ResetMonthlyIncomeOverride")
	}

	if _, gotErr := ctrl.ApplyBaselineToProjectedMonths(ctx, 2026, "r"); gotErr == nil {
		t.Fatal("expected error on ApplyBaselineToProjectedMonths")
	}

	if _, gotErr := ctrl.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 1, "r"); !errors.Is(
		gotErr,
		sqlitevault.ErrVaultNotOpen,
	) {
		t.Fatalf("expected ErrVaultNotOpen, got %v", gotErr)
	}
}
