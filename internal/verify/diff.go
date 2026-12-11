package verify

import (
	"context"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

// AccountBalanceDiff describes the read-only pre-commit balance impact of an
// import payload on a single account.
type AccountBalanceDiff struct {
	AccountID     string
	Institution   string
	Name          string
	MaskLast4     string
	IsNew         bool
	BeforeBalance *domain.Money
	AfterBalance  *domain.Money
	Delta         *domain.Money
}

// DiffSummary describes the complete read-only pre-commit impact of an import
// payload without mutating storage.
type DiffSummary struct {
	PayloadType domain.PayloadType
	CanCommit   bool
	Errors      int
	Warnings    int
	ToAdd       int
	Duplicates  int
	Conflicts   int
	Accounts    []AccountBalanceDiff
	Report      *Report
}

// Diff evaluates payload against existing canonical ledger state and computes
// account balance deltas without writing to storage.
func Diff(
	ctx context.Context,
	payload *schema.ImportPayload,
	reader ExistingDataReader,
) (*DiffSummary, error) {
	report, err := Evaluate(ctx, payload, reader)
	if err != nil {
		return nil, err
	}

	accounts, err := computeAccountDiffs(ctx, payload, reader)
	if err != nil {
		return nil, err
	}

	return &DiffSummary{
		PayloadType: payload.PayloadType,
		CanCommit:   !report.HasErrors(),
		Errors:      len(report.Errors),
		Warnings:    len(report.Warnings),
		ToAdd:       len(report.ToAdd),
		Duplicates:  len(report.Duplicates),
		Conflicts:   len(report.Conflicts),
		Accounts:    accounts,
		Report:      report,
	}, nil
}

func computeAccountDiffs(
	ctx context.Context,
	payload *schema.ImportPayload,
	reader ExistingDataReader,
) ([]AccountBalanceDiff, error) {
	switch payload.PayloadType {
	case domain.PayloadTypeStatement:
		if payload.Statement == nil {
			return nil, nil
		}

		diff, err := diffStatementAccount(ctx, payload.Statement, reader)
		if err != nil {
			return nil, err
		}

		return []AccountBalanceDiff{diff}, nil
	case domain.PayloadTypeAccountSnapshot:
		if payload.AccountSnapshot == nil {
			return nil, nil
		}

		return diffSnapshotAccounts(ctx, payload.AccountSnapshot, reader)
	case domain.PayloadTypePayStubs:
		return nil, nil
	default:
		return nil, nil
	}
}

func diffStatementAccount(
	ctx context.Context,
	stmt *schema.StatementPayload,
	reader ExistingDataReader,
) (AccountBalanceDiff, error) {
	ref := stmt.Account

	existing, found, err := reader.FindAccountByKey(ctx, ref.Institution, ref.Name, ref.MaskLast4)
	if err != nil {
		return AccountBalanceDiff{}, fmt.Errorf("lookup statement account for diff: %w", err)
	}

	after := statementAfterBalance(stmt, existing, found)

	return buildAccountBalanceDiff(
		ref.Institution,
		ref.Name,
		ref.MaskLast4,
		existing,
		found,
		after,
	), nil
}

func statementAfterBalance(
	stmt *schema.StatementPayload,
	existing domain.Account,
	found bool,
) domain.Money {
	if stmt.ClosingBalance != nil {
		return *stmt.ClosingBalance
	}

	var txSum domain.Money
	for _, tx := range stmt.Transactions {
		txSum += tx.Amount
	}

	if stmt.OpeningBalance != nil {
		return *stmt.OpeningBalance + txSum
	}

	if found {
		return existing.CurrentBalance + txSum
	}

	return txSum
}

func diffSnapshotAccounts(
	ctx context.Context,
	snap *schema.AccountSnapshotPayload,
	reader ExistingDataReader,
) ([]AccountBalanceDiff, error) {
	diffs := make([]AccountBalanceDiff, 0, len(snap.Accounts))

	for _, rec := range snap.Accounts {
		existing, found, err := reader.FindAccountByKey(
			ctx,
			rec.Institution,
			rec.Name,
			rec.MaskLast4,
		)
		if err != nil {
			return nil, fmt.Errorf("lookup snapshot account for diff: %w", err)
		}

		diffs = append(diffs, buildAccountBalanceDiff(
			rec.Institution,
			rec.Name,
			rec.MaskLast4,
			existing,
			found,
			rec.Balance,
		))
	}

	return diffs, nil
}

func buildAccountBalanceDiff(
	institution, name, maskLast4 string,
	existing domain.Account,
	found bool,
	after domain.Money,
) AccountBalanceDiff {
	afterCopy := after

	if !found {
		deltaCopy := after

		return AccountBalanceDiff{
			AccountID:     "",
			Institution:   institution,
			Name:          name,
			MaskLast4:     maskLast4,
			IsNew:         true,
			BeforeBalance: nil,
			AfterBalance:  &afterCopy,
			Delta:         &deltaCopy,
		}
	}

	beforeCopy := existing.CurrentBalance
	deltaCopy := after - existing.CurrentBalance

	return AccountBalanceDiff{
		AccountID:     existing.ID,
		Institution:   institution,
		Name:          name,
		MaskLast4:     maskLast4,
		IsNew:         false,
		BeforeBalance: &beforeCopy,
		AfterBalance:  &afterCopy,
		Delta:         &deltaCopy,
	}
}
