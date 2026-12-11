package analytics_test

import (
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func cashFlowFixture(t *testing.T) ledger.VaultSnapshot {
	t.Helper()

	jan, feb := analyticsDate(t, "2026-01-01"), analyticsDate(t, "2026-02-01")

	return ledger.VaultSnapshot{
		FlowTypes: []domain.FlowType{
			{ID: "salary", Behavior: domain.FlowBehaviorIncome},
			{ID: "spend", Behavior: domain.FlowBehaviorSpending},
			{ID: "invest", Behavior: domain.FlowBehaviorInvested},
			{ID: "transfer", Behavior: domain.FlowBehaviorNeutral},
		},
		Transactions: []domain.Transaction{
			{
				PostedDate:      jan,
				FlowTypeID:      "spend",
				Amount:          -200,
				BucketID:        "food",
				MerchantGroupID: "grocery",
			},
			{PostedDate: feb, FlowTypeID: "salary", Amount: 2000},
			{
				PostedDate:      feb,
				FlowTypeID:      "spend",
				Amount:          -350,
				BucketID:        "food",
				MerchantGroupID: "grocery",
			},
			{
				PostedDate:      feb,
				FlowTypeID:      "spend",
				Amount:          -50,
				BucketID:        "food",
				MerchantGroupID: "restaurant",
			},
			{
				PostedDate:      feb,
				FlowTypeID:      "spend",
				Amount:          -100,
				BucketID:        "health",
				MerchantGroupID: "doctor",
			},
			{PostedDate: feb, FlowTypeID: "invest", Amount: 1000, AccountID: "hsa"},
			{PostedDate: feb, FlowTypeID: "transfer", Amount: -1000},
			{PostedDate: feb, Amount: -30},
		},
		ContributionCaps: []domain.ContributionCap{
			{Year: 2026, Label: "HSA", AccountID: "hsa", AnnualCap: 4000},
			{Year: 2026, Label: "Roth", AccountID: "roth", AnnualCap: 0},
		},
	}
}

func TestCashFlowGroupsByBehaviorAndTracksCaps(t *testing.T) {
	t.Parallel()

	got, err := analytics.BuildCashFlow(cashFlowFixture(t), 3)
	if err != nil || len(got.Months) != 3 || len(got.ContributionCapProgress) != 2 {
		t.Fatalf("cash flow=%+v, %v", got, err)
	}

	month := got.Months[2]
	if got.Months[1].SavingsRate != 0 || month.Spending != 500 || month.Income != 2000 ||
		month.NetSavings != 1500 || month.SavingsRate != 750000 ||
		month.UncategorizedCount != 1 || month.UncategorizedTotal != -30 {
		t.Fatalf("unexpected February cash flow: %+v", month)
	}

	assertCashFlowBreakdown(t, got.Months[2], got.ContributionCapProgress)
}

func assertCashFlowBreakdown(
	t *testing.T,
	month analytics.CashFlow,
	progress []analytics.ContributionProgress,
) {
	t.Helper()

	food := month.SpendingTrends[0]
	if food.BucketID != "food" || food.Amount != 400 || food.Share != 800000 ||
		food.Drift != 1000000 || len(food.MerchantGroups) != 2 || food.MerchantGroups[0].Amount != 350 {
		t.Fatalf("food breakdown=%+v", food)
	}

	hsa, roth := progress[0], progress[1]
	if hsa.YTD != 1000 || hsa.Remaining != 3000 || hsa.PctUsed != 250000 || roth.PctUsed != 0 {
		t.Fatalf("cap progress=%+v", progress)
	}
}

func TestCashFlowErrorsAndEmptyVault(t *testing.T) {
	t.Parallel()

	if _, err := analytics.BuildCashFlow(
		ledger.VaultSnapshot{},
		-1,
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("invalid window error=%v", err)
	}

	empty, err := analytics.BuildCashFlow(ledger.VaultSnapshot{}, 0)
	if err != nil || len(empty.Months) != 0 || len(empty.ContributionCapProgress) != 0 {
		t.Fatalf("empty cash flow=%+v, %v", empty, err)
	}

	for _, tc := range []struct {
		name string
		flow string
	}{
		{"income", "salary"},
		{"cap", "invest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			snap := cashFlowFixture(t)
			tx := domain.Transaction{
				PostedDate: analyticsDate(t, "2026-02-01"), FlowTypeID: tc.flow,
				AccountID: "hsa", Amount: math.MaxInt64,
			}
			snap.Transactions = append(snap.Transactions, tx, tx)

			if _, overflowErr := analytics.BuildCashFlow(
				snap,
				0,
			); !errors.Is(
				overflowErr,
				domain.ErrInvalidMoney,
			) {
				t.Fatalf("overflow error=%v", overflowErr)
			}
		})
	}
}

func TestCashFlowDetectsBucketAndMerchantOverflowDespiteOffset(t *testing.T) {
	t.Parallel()

	for _, offsetBucket := range []string{"food", "other"} {
		t.Run(offsetBucket, func(t *testing.T) {
			t.Parallel()

			snap := cashFlowFixture(t)
			date := analyticsDate(t, "2026-02-01")
			snap.Transactions = []domain.Transaction{
				{
					PostedDate:      date,
					FlowTypeID:      "spend",
					BucketID:        "food",
					MerchantGroupID: "oversized",
					Amount:          math.MinInt64,
				},
				{
					PostedDate:      date,
					FlowTypeID:      "spend",
					BucketID:        offsetBucket,
					MerchantGroupID: "offset",
					Amount:          math.MaxInt64,
				},
			}

			if _, overflowErr := analytics.BuildCashFlow(
				snap,
				0,
			); !errors.Is(
				overflowErr,
				domain.ErrInvalidMoney,
			) {
				t.Fatalf("overflow error=%v", overflowErr)
			}
		})
	}
}
