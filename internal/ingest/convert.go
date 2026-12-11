package ingest

import (
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func convertStatement(
	payload *schema.StatementPayload,
) (domain.Account, domain.Statement, []domain.Transaction) {
	reconciled := payload.OpeningBalance != nil && payload.ClosingBalance != nil
	stmt := domain.Statement{
		ID:             "",
		AccountID:      "",
		BatchID:        "",
		PeriodStart:    payload.Period.StartDate,
		PeriodEnd:      payload.Period.EndDate,
		OpeningBalance: payload.OpeningBalance,
		ClosingBalance: payload.ClosingBalance,
		Reconciled:     reconciled,
		CreatedAt:      "",
	}

	txs := make([]domain.Transaction, 0, len(payload.Transactions))
	for _, item := range payload.Transactions {
		txs = append(txs, domain.Transaction{
			ID:                 "",
			AccountID:          "",
			StatementID:        "",
			BatchID:            "",
			PostedDate:         item.PostedDate,
			RawDescription:     item.Description,
			DisplayDescription: item.Description,
			Amount:             item.Amount,
			RunningBalance:     item.RunningBalance,
			FlowTypeID:         item.SuggestedFlowType,
			MerchantGroupID:    item.SuggestedGroup,
			BucketID:           item.SuggestedBucket,
			DedupeFingerprint:  "",
			OverriddenFields:   nil,
			CreatedAt:          "",
			UpdatedAt:          "",
		})
	}

	return statementAccount(payload), stmt, txs
}

func statementAccount(payload *schema.StatementPayload) domain.Account {
	var rate domain.MicroPct
	if payload.APYPct != nil {
		rate = *payload.APYPct
	}

	return domain.Account{
		ID:             "",
		Institution:    payload.Account.Institution,
		Name:           payload.Account.Name,
		MaskLast4:      payload.Account.MaskLast4,
		AccountGroup:   payload.Account.AccountGroup,
		Management:     domain.AccountManagementUnspecified,
		TaxBucket:      payload.Account.TaxBucket,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     rate,
		Fee:            0,
		MonthlyContrib: 0,
		CurrentBalance: 0,
		Archived:       false,
		CreatedAt:      "",
		UpdatedAt:      "",
	}
}

func convertPayStubs(payload *schema.PayStubsPayload) []domain.PayStub {
	stubs := make([]domain.PayStub, 0, len(payload.Records))
	for _, rec := range payload.Records {
		fp := domain.PayStubFingerprint(
			rec.PayDate,
			rec.Source,
			rec.StubType,
			rec.Gross,
			rec.Net,
			rec.ExternalID,
		)
		stubs = append(stubs, domain.PayStub{
			ID:                "",
			BatchID:           "",
			PayDate:           rec.PayDate,
			Source:            rec.Source,
			StubType:          rec.StubType,
			Status:            rec.Status,
			Gross:             rec.Gross,
			PreTax:            rec.PreTax,
			Fed:               rec.FederalTax,
			State:             rec.StateTax,
			SS:                rec.SocialSecurity,
			Med:               rec.Medicare,
			Net:               rec.Net,
			DedupeFingerprint: fp,
			OverriddenFields:  nil,
			CreatedAt:         "",
			UpdatedAt:         "",
		})
	}

	return stubs
}

func convertAccountSnapshot(payload *schema.AccountSnapshotPayload) []domain.Account {
	accounts := make([]domain.Account, 0, len(payload.Accounts))
	for _, entry := range payload.Accounts {
		accounts = append(accounts, domain.Account{
			ID:             "",
			Institution:    entry.Institution,
			Name:           entry.Name,
			MaskLast4:      entry.MaskLast4,
			AccountGroup:   entry.AccountGroup,
			Management:     domain.AccountManagementUnspecified,
			TaxBucket:      entry.TaxBucket,
			RateType:       entry.RateType,
			AnnualRate:     entry.AnnualRate,
			Fee:            entry.Fee,
			MonthlyContrib: entry.MonthlyContrib,
			CurrentBalance: entry.Balance,
			Archived:       false,
			CreatedAt:      "",
			UpdatedAt:      "",
		})
	}

	return accounts
}
