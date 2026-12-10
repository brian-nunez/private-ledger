package verify

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func evaluateStatement(
	ctx context.Context,
	stmt *schema.StatementPayload,
	reader ExistingDataReader,
	report *Report,
) error {
	if stmt == nil {
		report.addError(
			CodeInvalidPayload,
			"payload",
			"statement payload is missing",
			domain.ErrEmptyField,
		)

		return nil
	}

	validateAccountRef(stmt.Account, report)
	validateStatementPeriod(stmt.Period, report)
	validateStatementBalance(stmt, report)

	acct, found, err := reader.FindAccountByKey(
		ctx,
		stmt.Account.Institution,
		stmt.Account.Name,
		stmt.Account.MaskLast4,
	)
	if err != nil {
		return fmt.Errorf("lookup account by key: %w", err)
	}

	if found {
		if err = checkStatementContinuity(ctx, acct.ID, stmt, reader, report); err != nil {
			return err
		}
	}

	return evaluateStatementTransactions(ctx, acct.ID, found, stmt, reader, report)
}

func validateAccountRef(ref schema.AccountRef, report *Report) {
	if strings.TrimSpace(ref.Institution) == "" {
		report.addError(
			CodeEmptyField,
			"account.institution",
			"account institution is required",
			domain.ErrEmptyField,
		)
	}

	if strings.TrimSpace(ref.Name) == "" {
		report.addError(
			CodeEmptyField,
			"account.name",
			"account name is required",
			domain.ErrEmptyField,
		)
	}

	if !isValidMaskLast4(ref.MaskLast4) {
		report.addError(
			CodeInvalidMask,
			"account.mask_last4",
			fmt.Sprintf("mask_last4 %q must be empty or 4 digits", ref.MaskLast4),
			domain.ErrVerificationFailed,
		)
	}

	if !ref.AccountGroup.Valid() {
		report.addError(
			CodeInvalidEnum,
			"account.account_group",
			fmt.Sprintf("invalid account_group %q", ref.AccountGroup),
			domain.ErrInvalidEnum,
		)
	}

	if !ref.TaxBucket.Valid() {
		report.addError(
			CodeInvalidEnum,
			"account.tax_bucket",
			fmt.Sprintf("invalid tax_bucket %q", ref.TaxBucket),
			domain.ErrInvalidEnum,
		)
	}
}

func validateStatementPeriod(period schema.PeriodRange, report *Report) {
	if period.StartDate.IsZero() {
		report.addError(
			CodeEmptyField,
			"period.start_date",
			"period start_date is required",
			domain.ErrEmptyField,
		)
	}

	if period.EndDate.IsZero() {
		report.addError(
			CodeEmptyField,
			"period.end_date",
			"period end_date is required",
			domain.ErrEmptyField,
		)
	}

	if !period.StartDate.IsZero() && !period.EndDate.IsZero() &&
		period.StartDate.After(period.EndDate) {
		report.addError(
			CodeInvalidPeriod,
			"period",
			fmt.Sprintf(
				"period start_date %s is after end_date %s",
				period.StartDate.String(),
				period.EndDate.String(),
			),
			domain.ErrVerificationFailed,
		)
	}
}

func validateStatementBalance(stmt *schema.StatementPayload, report *Report) {
	if stmt.OpeningBalance == nil || stmt.ClosingBalance == nil {
		return
	}

	var txSum domain.Money
	for _, tx := range stmt.Transactions {
		txSum += tx.Amount
	}

	var marketChange domain.Money
	if stmt.MarketChangeAmount != nil {
		marketChange = *stmt.MarketChangeAmount
	}

	expected := *stmt.OpeningBalance + txSum + marketChange
	if expected != *stmt.ClosingBalance {
		report.addError(
			CodeBalanceMismatch,
			"closing_balance",
			fmt.Sprintf(
				"statement balance mismatch: opening(%s) + tx(%s) + market(%s) = %s != closing(%s)",
				stmt.OpeningBalance.Format(),
				txSum.Format(),
				marketChange.Format(),
				expected.Format(),
				stmt.ClosingBalance.Format(),
			),
			domain.ErrVerificationFailed,
		)
	}
}

func checkStatementContinuity(
	ctx context.Context,
	accountID string,
	stmt *schema.StatementPayload,
	reader ExistingDataReader,
	report *Report,
) error {
	prev, found, err := reader.LatestStatementForAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("lookup latest statement: %w", err)
	}

	if !found {
		return nil
	}

	if !stmt.Period.EndDate.IsZero() && !prev.PeriodStart.IsZero() &&
		stmt.Period.EndDate.Before(prev.PeriodStart) {
		return nil
	}

	if prev.ClosingBalance != nil && stmt.OpeningBalance != nil &&
		*prev.ClosingBalance != *stmt.OpeningBalance {
		report.addWarning(
			CodeContinuityMismatch,
			"opening_balance",
			fmt.Sprintf(
				"opening balance %s differs from prior statement closing balance %s",
				stmt.OpeningBalance.Format(),
				prev.ClosingBalance.Format(),
			),
		)
	}

	if !stmt.Period.StartDate.IsZero() && !prev.PeriodEnd.IsZero() {
		if !stmt.Period.StartDate.After(prev.PeriodEnd) {
			report.addWarning(
				CodeOverlappingPeriod,
				"period.start_date",
				fmt.Sprintf(
					"statement start_date %s overlaps prior statement end_date %s",
					stmt.Period.StartDate.String(),
					prev.PeriodEnd.String(),
				),
			)
		} else if stmt.Period.StartDate.After(prev.PeriodEnd.NextDay()) {
			report.addWarning(
				CodeStatementGap,
				"period.start_date",
				fmt.Sprintf(
					"statement start_date %s has a gap after prior statement end_date %s",
					stmt.Period.StartDate.String(),
					prev.PeriodEnd.String(),
				),
			)
		}
	}

	return nil
}

func evaluateStatementTransactions(
	ctx context.Context,
	accountID string,
	accountFound bool,
	stmt *schema.StatementPayload,
	reader ExistingDataReader,
	report *Report,
) error {
	occurrences := make(map[string]int, len(stmt.Transactions))

	for i, tx := range stmt.Transactions {
		fieldPrefix := fmt.Sprintf("transactions[%d]", i)
		validateStatementTransaction(tx, stmt.Period, fieldPrefix, report)

		occKey := txOccurrenceKey(tx)
		occIdx := occurrences[occKey]
		occurrences[occKey] = occIdx + 1

		if !accountFound {
			report.ToAdd = append(report.ToAdd, RecordSummary{
				Kind:        kindTransaction,
				Fingerprint: "",
				Description: tx.Description,
			})

			continue
		}

		fp := domain.TransactionFingerprint(
			accountID,
			tx.PostedDate,
			tx.Amount,
			tx.Description,
			occIdx,
		)

		if err := classifyTransaction(ctx, fp, tx.Description, reader, report); err != nil {
			return err
		}
	}

	return nil
}

func validateStatementTransaction(
	tx schema.StatementTransaction,
	period schema.PeriodRange,
	fieldPrefix string,
	report *Report,
) {
	if tx.PostedDate.IsZero() {
		report.addError(
			CodeEmptyField,
			fieldPrefix+".posted_date",
			"transaction posted_date is required",
			domain.ErrEmptyField,
		)
	} else if !period.StartDate.IsZero() && !period.EndDate.IsZero() &&
		(tx.PostedDate.Before(period.StartDate) || tx.PostedDate.After(period.EndDate)) {
		report.addWarning(
			CodeOutOfPeriodDate,
			fieldPrefix+".posted_date",
			fmt.Sprintf(
				"transaction date %s is outside statement period [%s, %s]",
				tx.PostedDate.String(),
				period.StartDate.String(),
				period.EndDate.String(),
			),
		)
	}

	if strings.TrimSpace(tx.Description) == "" {
		report.addError(
			CodeEmptyField,
			fieldPrefix+".description",
			"transaction description is required",
			domain.ErrEmptyField,
		)
	}
}

func classifyTransaction(
	ctx context.Context,
	fp string,
	description string,
	reader ExistingDataReader,
	report *Report,
) error {
	existing, found, err := reader.FindTransactionByFingerprint(ctx, fp)
	if err != nil {
		return fmt.Errorf("lookup transaction by fingerprint: %w", err)
	}

	if !found {
		report.ToAdd = append(report.ToAdd, RecordSummary{
			Kind:        kindTransaction,
			Fingerprint: fp,
			Description: description,
		})

		return nil
	}

	if len(existing.OverriddenFields) > 0 {
		report.Conflicts = append(report.Conflicts, Conflict{
			Kind:             kindTransaction,
			EntityID:         existing.ID,
			Fingerprint:      fp,
			OverriddenFields: slices.Clone(existing.OverriddenFields),
			Message: fmt.Sprintf(
				"incoming transaction %q matches manually overridden transaction %s",
				description,
				existing.ID,
			),
		})

		return nil
	}

	report.Duplicates = append(report.Duplicates, RecordSummary{
		Kind:        kindTransaction,
		Fingerprint: fp,
		Description: description,
	})

	return nil
}

func txOccurrenceKey(tx schema.StatementTransaction) string {
	return strings.Join([]string{
		tx.PostedDate.String(),
		strconv.FormatInt(int64(tx.Amount), 10),
		domain.NormalizeText(tx.Description),
	}, "\x00")
}
