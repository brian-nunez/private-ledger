package analytics

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// IncomeTotals shows gross income, deductions, and taxes for a period.
type IncomeTotals struct {
	PaycheckGross    domain.Money
	BonusGross       domain.Money
	PassiveGross     domain.Money
	PreTax           domain.Money
	FederalTax       domain.Money
	StateTax         domain.Money
	SocialSecurity   domain.Money
	Medicare         domain.Money
	TotalFICA        domain.Money
	TotalTaxes       domain.Money
	Net              domain.Money
	EffectiveTaxRate domain.MicroPct
}

// OASDICapStatus describes progress toward the configured Social Security cap.
type OASDICapStatus struct {
	CapReached      bool
	CapHitMonth     int
	WageCap         domain.Money
	YTDTaxableWages domain.Money
	RemainingToCap  domain.Money
}

// IncomeSummary reports actual income and the full-year estimate.
type IncomeSummary struct {
	Year           int
	YTDActual      IncomeTotals
	EstFullYear    IncomeTotals
	OASDICapStatus OASDICapStatus
}

const (
	incomePay = iota
	incomeBonus
	incomePassive
	incomePreTax
	incomeFederal
	incomeState
	incomeSocialSecurity
	incomeMedicare
	incomeComponentCount
)

type incomeSum [incomeComponentCount]big.Int

// SummarizeIncome aggregates the requested year. Social Security cap progress
// uses actual paycheck and bonus gross wages in calendar order.
func SummarizeIncome(
	year int,
	periods []domain.MonthlyIncomePeriod,
	baseline domain.IncomeBaseline,
) (IncomeSummary, error) {
	if year < 1 || year > maxCalendarYear {
		return IncomeSummary{}, fmt.Errorf("income year %d: %w", year, domain.ErrInvalidDate)
	}

	var actual, estimate incomeSum

	wages := make([]domain.MonthlyIncomePeriod, 0, monthsPerYear)

	for _, month := range periods {
		if month.Year != year {
			continue
		}

		estimate.add(month)

		if month.Status == domain.IncomePeriodStatusActual {
			actual.add(month)
			wages = append(wages, month)
		}
	}

	a, err := actual.totals()
	if err != nil {
		return IncomeSummary{}, err
	}

	e, err := estimate.totals()
	if err != nil {
		return IncomeSummary{}, err
	}

	return IncomeSummary{
		Year:           year,
		YTDActual:      a,
		EstFullYear:    e,
		OASDICapStatus: calculateWageCap(wages, baseline.SSWageCap),
	}, nil
}

func (sum *incomeSum) add(month domain.MonthlyIncomePeriod) {
	for i, value := range [...]domain.Money{
		month.Pay, month.Bonus, month.Passive, month.PreTax, month.Fed, month.State, month.SS, month.Med,
	} {
		sum[i].Add(&sum[i], big.NewInt(int64(value)))
	}
}

func (sum *incomeSum) totals() (IncomeTotals, error) {
	gross := new(big.Int).Add(&sum[incomePay], &sum[incomeBonus])
	gross.Add(gross, &sum[incomePassive])
	fica := new(big.Int).Add(&sum[incomeSocialSecurity], &sum[incomeMedicare])
	taxes := new(big.Int).Add(&sum[incomeFederal], &sum[incomeState])
	taxes.Add(taxes, fica)

	net := new(big.Int).Sub(gross, &sum[incomePreTax])
	net.Sub(net, taxes)

	rate := new(big.Int)
	if gross.Sign() > 0 {
		rate = roundedQuotient(new(big.Int).Mul(taxes, big.NewInt(percentScale)), gross)
	}

	if !allIncomeValuesFit(sum, fica, taxes, net, rate) {
		return IncomeTotals{}, fmt.Errorf(
			"income totals exceed integer range: %w",
			domain.ErrInvalidMoney,
		)
	}

	return IncomeTotals{
		PaycheckGross:  domain.Money(sum[incomePay].Int64()),
		BonusGross:     domain.Money(sum[incomeBonus].Int64()),
		PassiveGross:   domain.Money(sum[incomePassive].Int64()),
		PreTax:         domain.Money(sum[incomePreTax].Int64()),
		FederalTax:     domain.Money(sum[incomeFederal].Int64()),
		StateTax:       domain.Money(sum[incomeState].Int64()),
		SocialSecurity: domain.Money(sum[incomeSocialSecurity].Int64()),
		Medicare:       domain.Money(sum[incomeMedicare].Int64()),
		TotalFICA:      domain.Money(fica.Int64()), TotalTaxes: domain.Money(taxes.Int64()),
		Net: domain.Money(net.Int64()), EffectiveTaxRate: domain.MicroPct(rate.Int64()),
	}, nil
}

func allIncomeValuesFit(sum *incomeSum, results ...*big.Int) bool {
	for i := range sum {
		if !sum[i].IsInt64() {
			return false
		}
	}

	for _, result := range results {
		if !result.IsInt64() {
			return false
		}
	}

	return true
}

func calculateWageCap(actual []domain.MonthlyIncomePeriod, capAmount domain.Money) OASDICapStatus {
	if capAmount <= 0 {
		var unavailable OASDICapStatus

		return unavailable
	}

	slices.SortFunc(
		actual,
		func(a, b domain.MonthlyIncomePeriod) int { return cmp.Compare(a.Month, b.Month) },
	)

	var hit int

	accumulated := new(big.Int)
	limit := big.NewInt(int64(capAmount))

	for _, month := range actual {
		accumulated.Add(accumulated, big.NewInt(int64(month.Pay)))
		accumulated.Add(accumulated, big.NewInt(int64(month.Bonus)))

		if accumulated.Cmp(limit) >= 0 {
			hit = month.Month

			break
		}
	}

	wages := capAmount
	if hit == 0 {
		wages = 0
		if accumulated.Sign() > 0 {
			wages = domain.Money(accumulated.Int64())
		}
	}

	return OASDICapStatus{
		CapReached: hit != 0, CapHitMonth: hit, WageCap: capAmount,
		YTDTaxableWages: wages, RemainingToCap: capAmount - wages,
	}
}
