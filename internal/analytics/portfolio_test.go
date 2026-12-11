package analytics_test

import (
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestCurrentPortfolioExactSharesAndCashYield(t *testing.T) {
	t.Parallel()

	accounts := []domain.Account{
		{
			AccountGroup:   domain.AccountGroupCash,
			TaxBucket:      domain.TaxBucketTaxable,
			CurrentBalance: 300_000,
			AnnualRate:     40_000,
		},
		{
			AccountGroup:   domain.AccountGroupCash,
			TaxBucket:      domain.TaxBucketTaxable,
			CurrentBalance: 100_000,
			AnnualRate:     20_000,
		},
		{
			AccountGroup:   domain.AccountGroupRetirement,
			TaxBucket:      domain.TaxBucketTaxDeferred,
			CurrentBalance: 600_000,
		},
		{
			AccountGroup:   domain.AccountGroupBrokerage,
			TaxBucket:      domain.TaxBucketTaxable,
			CurrentBalance: 800_000,
			Archived:       true,
		},
	}

	got, err := analytics.CurrentPortfolio(accounts, 100_000)
	if err != nil {
		t.Fatal(err)
	}

	wantCash := analytics.CashYield{
		Balance:         400_000,
		WeightedAPY:     35_000,
		MonthlyInterest: 1166,
		RunwayTenths:    40,
	}
	if got.Total != 1_000_000 || got.Cash != wantCash {
		t.Fatalf("portfolio total=%d cash=%+v", got.Total, got.Cash)
	}

	if len(got.AssetMix) != 2 || got.AssetMix[0].Share != 400_000 ||
		got.AssetMix[1].Share != 600_000 {
		t.Fatalf("asset mix=%+v", got.AssetMix)
	}

	if len(got.TaxBuckets) != 2 ||
		got.TaxBuckets[0].Balance+got.TaxBuckets[1].Balance != got.Total {
		t.Fatalf("tax buckets=%+v", got.TaxBuckets)
	}
}

func TestCurrentPortfolioEmptyAndOverflow(t *testing.T) {
	t.Parallel()

	got, err := analytics.CurrentPortfolio(nil, 0)
	if err != nil || got.Cash != (analytics.CashYield{}) || len(got.AssetMix) != 0 ||
		len(got.TaxBuckets) != 0 {
		t.Fatalf("empty portfolio=%+v, %v", got, err)
	}

	accounts := []domain.Account{
		{AccountGroup: domain.AccountGroupCash, CurrentBalance: math.MaxInt64},
		{AccountGroup: domain.AccountGroupCash, CurrentBalance: 1},
	}
	if _, err = analytics.CurrentPortfolio(accounts, 0); !errors.Is(err, domain.ErrInvalidMoney) {
		t.Fatalf("overflow error=%v", err)
	}
}

func TestCurrentPortfolioDetectsCategoryAndYieldOverflow(t *testing.T) {
	t.Parallel()

	tests := [][]domain.Account{
		{
			{
				AccountGroup:   domain.AccountGroupBrokerage,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: math.MaxInt64,
			},
			{
				AccountGroup:   domain.AccountGroupBrokerage,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: 1,
			},
			{
				AccountGroup:   domain.AccountGroupCash,
				TaxBucket:      domain.TaxBucketTaxFree,
				CurrentBalance: -1,
			},
		},
		{
			{
				AccountGroup:   domain.AccountGroupBrokerage,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: math.MaxInt64,
			},
			{
				AccountGroup:   domain.AccountGroupRetirement,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: 1,
			},
			{
				AccountGroup:   domain.AccountGroupCash,
				TaxBucket:      domain.TaxBucketTaxFree,
				CurrentBalance: -1,
			},
		},
		{
			{
				AccountGroup:   domain.AccountGroupCash,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: math.MaxInt64,
				AnnualRate:     math.MaxInt64,
			},
		},
	}

	for _, accounts := range tests {
		if _, err := analytics.CurrentPortfolio(
			accounts,
			0,
		); !errors.Is(
			err,
			domain.ErrInvalidMoney,
		) {
			t.Fatalf("portfolio overflow returned %v", err)
		}
	}
}
