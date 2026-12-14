package analytics

import (
	"cmp"
	"fmt"
	"math"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// CashFlow describes one month's categorized cash flow.
type CashFlow struct {
	Year               int
	Month              int
	Income             domain.Money
	Spending           domain.Money
	NetSavings         domain.Money
	SavingsRate        domain.MicroPct
	UncategorizedCount int
	UncategorizedTotal domain.Money
	SpendingTrends     []BucketSpending
}

// BucketSpending contains one bucket's spending and merchant breakdown.
type BucketSpending struct {
	BucketID       string
	Amount         domain.Money
	Share          domain.MicroPct
	Drift          domain.MicroPct
	MerchantGroups []MerchantSpending
}

// MerchantSpending contains one merchant group's subtotal.
type MerchantSpending struct {
	MerchantGroupID string
	Amount          domain.Money
}

// ContributionProgress reports net invested flows against a configured limitConfig.
type ContributionProgress struct {
	domain.ContributionCap

	YTD       domain.Money
	Remaining domain.Money
	PctUsed   domain.MicroPct
}

// CashFlowReport contains monthly cash flow and annual limitConfig progress.
type CashFlowReport struct {
	Months                  []CashFlow
	ContributionCapProgress []ContributionProgress
}

type flowMonth struct {
	income            big.Int
	spending          big.Int
	unclassified      big.Int
	unclassifiedCount int
	buckets           map[string]map[string]*big.Int
}

type annualAccount struct {
	accountID string
	year      int
}

// BuildCashFlow reads signed, canonical transactions and aggregates by behavior.
func BuildCashFlow(snap ledger.VaultSnapshot, rangeMonths int) (CashFlowReport, error) {
	if rangeMonths < 0 || rangeMonths > maxCashFlowMonths {
		return CashFlowReport{}, fmt.Errorf(
			"cash flow range %d: %w",
			rangeMonths,
			domain.ErrInvalidDate,
		)
	}

	months, invested := collectCashFlow(snap)

	summary, err := summarizeCashFlow(months, rangeMonths)
	if err != nil {
		return CashFlowReport{}, err
	}

	progress, err := summarizeCaps(snap.ContributionCaps, invested)
	if err != nil {
		return CashFlowReport{}, err
	}

	return CashFlowReport{Months: summary, ContributionCapProgress: progress}, nil
}

const maxCashFlowMonths = 1200

func collectCashFlow(snap ledger.VaultSnapshot) (map[int]*flowMonth, map[annualAccount]*big.Int) {
	behavior := make(map[string]domain.FlowBehavior, len(snap.FlowTypes))
	for _, flow := range snap.FlowTypes {
		behavior[flow.ID] = flow.Behavior
	}

	months := make(map[int]*flowMonth)
	invested := make(map[annualAccount]*big.Int)

	for _, tx := range snap.Transactions {
		month := monthNumber(tx.PostedDate)

		entry := months[month]
		if entry == nil {
			entry = newFlowMonth()
			months[month] = entry
		}

		amount := big.NewInt(int64(tx.Amount))
		switch behavior[tx.FlowTypeID] {
		case domain.FlowBehaviorIncome:
			entry.income.Add(&entry.income, amount)
		case domain.FlowBehaviorSpending:
			entry.addSpending(tx, amount.Neg(amount))
		case domain.FlowBehaviorInvested:
			addCategoryBalance(
				invested,
				annualAccount{accountID: tx.AccountID, year: tx.PostedDate.Year()},
				amount,
			)
		case domain.FlowBehaviorNeutral:
		default:
			entry.unclassifiedCount++
			entry.unclassified.Add(&entry.unclassified, amount)
		}
	}

	return months, invested
}

func newFlowMonth() *flowMonth {
	return &flowMonth{
		income: big.Int{}, spending: big.Int{}, unclassified: big.Int{}, unclassifiedCount: 0,
		buckets: make(map[string]map[string]*big.Int),
	}
}

func (m *flowMonth) addSpending(tx domain.Transaction, amount *big.Int) {
	m.spending.Add(&m.spending, amount)

	if m.buckets[tx.BucketID] == nil {
		m.buckets[tx.BucketID] = make(map[string]*big.Int)
	}

	addCategoryBalance(m.buckets[tx.BucketID], tx.MerchantGroupID, amount)
}

func summarizeCashFlow(months map[int]*flowMonth, rangeMonths int) ([]CashFlow, error) {
	if len(months) == 0 {
		return []CashFlow{}, nil
	}

	start, end := math.MaxInt, 0

	for month := range months {
		start = min(start, month)
		end = max(end, month)
	}

	if rangeMonths > 0 {
		start = max(0, end-rangeMonths+1)
	}

	out := make([]CashFlow, 0, end-start+1)
	for offset := range end - start + 1 {
		month := start + offset

		row, err := cashFlowRow(month, months[month], months[month-1])
		if err != nil {
			return nil, err
		}

		out = append(out, row)
	}

	return out, nil
}

func cashFlowRow(month int, current, previous *flowMonth) (CashFlow, error) {
	if current == nil {
		current = newFlowMonth()
	}

	if previous == nil {
		previous = newFlowMonth()
	}

	net := new(big.Int).Sub(&current.income, &current.spending)

	rate := scaledRatio(net, &current.income, percentScale)
	if !fitsInt64(&current.income, &current.spending, &current.unclassified, net, rate) {
		return CashFlow{}, fmt.Errorf(
			"month %d cash flow exceeds integer range: %w",
			month,
			domain.ErrInvalidMoney,
		)
	}

	trends, err := summarizeSpending(current, previous)
	if err != nil {
		return CashFlow{}, err
	}

	return CashFlow{
		Year:  month/monthsPerYear + 1,
		Month: month%monthsPerYear + 1,
		Income: domain.Money(
			current.income.Int64(),
		),
		Spending:           domain.Money(current.spending.Int64()),
		NetSavings:         domain.Money(net.Int64()),
		SavingsRate:        domain.MicroPct(rate.Int64()),
		UncategorizedCount: current.unclassifiedCount,
		UncategorizedTotal: domain.Money(current.unclassified.Int64()),
		SpendingTrends:     trends,
	}, nil
}

func summarizeSpending(current, previous *flowMonth) ([]BucketSpending, error) {
	keys := make(map[string]struct{})
	for id := range current.buckets {
		keys[id] = struct{}{}
	}

	for id := range previous.buckets {
		keys[id] = struct{}{}
	}

	rows := make([]BucketSpending, 0, len(keys))
	for id := range keys {
		row, err := spendingRow(id, current.buckets[id], previous.buckets[id], &current.spending)
		if err != nil {
			return nil, err
		}

		rows = append(rows, row)
	}

	slices.SortFunc(
		rows,
		func(a, b BucketSpending) int { return cmp.Compare(a.BucketID, b.BucketID) },
	)

	return rows, nil
}

func spendingRow(
	id string,
	current, previous map[string]*big.Int,
	total *big.Int,
) (BucketSpending, error) {
	sum, prior := sumSpending(current), sumSpending(previous)
	share := scaledRatio(sum, total, percentScale)

	drift := scaledRatio(new(big.Int).Sub(sum, prior), prior, percentScale)
	if !fitsInt64(sum, share, drift) {
		return BucketSpending{}, fmt.Errorf(
			"bucket %q exceeds integer range: %w",
			id,
			domain.ErrInvalidMoney,
		)
	}

	merchants, err := merchantRows(current)
	if err != nil {
		return BucketSpending{}, err
	}

	return BucketSpending{
		BucketID: id, Amount: domain.Money(sum.Int64()), Share: domain.MicroPct(share.Int64()),
		Drift: domain.MicroPct(drift.Int64()), MerchantGroups: merchants,
	}, nil
}

func sumSpending(groups map[string]*big.Int) *big.Int {
	sum := new(big.Int)
	for _, amount := range groups {
		sum.Add(sum, amount)
	}

	return sum
}

func merchantRows(groups map[string]*big.Int) ([]MerchantSpending, error) {
	rows := make([]MerchantSpending, 0, len(groups))
	for id, amount := range groups {
		if !amount.IsInt64() {
			return nil, fmt.Errorf(
				"merchant group %q exceeds integer range: %w",
				id,
				domain.ErrInvalidMoney,
			)
		}

		rows = append(
			rows,
			MerchantSpending{MerchantGroupID: id, Amount: domain.Money(amount.Int64())},
		)
	}

	slices.SortFunc(
		rows,
		func(a, b MerchantSpending) int { return cmp.Compare(a.MerchantGroupID, b.MerchantGroupID) },
	)

	return rows, nil
}

func summarizeCaps(
	caps []domain.ContributionCap,
	totals map[annualAccount]*big.Int,
) ([]ContributionProgress, error) {
	out := make([]ContributionProgress, 0, len(caps))

	for _, limitConfig := range caps {
		ytd := totals[annualAccount{accountID: limitConfig.AccountID, year: limitConfig.Year}]
		if ytd == nil {
			ytd = new(big.Int)
		}

		limit := big.NewInt(int64(limitConfig.AnnualCap))
		remaining := new(big.Int).Sub(limit, ytd)

		rate := scaledRatio(ytd, limit, percentScale)
		if !fitsInt64(ytd, remaining, rate) {
			return nil, fmt.Errorf(
				"cap %q exceeds integer range: %w",
				limitConfig.Label,
				domain.ErrInvalidMoney,
			)
		}

		out = append(out, ContributionProgress{
			ContributionCap: limitConfig,
			YTD:             domain.Money(ytd.Int64()),
			Remaining: domain.Money(
				max(0, remaining.Int64()),
			),
			PctUsed: domain.MicroPct(rate.Int64()),
		})
	}

	return out, nil
}

func fitsInt64(values ...*big.Int) bool {
	for _, value := range values {
		if !value.IsInt64() {
			return false
		}
	}

	return true
}
