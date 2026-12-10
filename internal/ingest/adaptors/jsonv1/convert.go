package jsonv1

import (
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func decodeStatement(body []byte, strict bool) (*schema.StatementPayload, error) {
	var dto statementDTO
	if err := decodeJSON(body, &dto, strict); err != nil {
		return nil, err
	}

	accRef, err := convertAccountRef(dto.Account)
	if err != nil {
		return nil, err
	}

	period, err := convertPeriod(dto.Period)
	if err != nil {
		return nil, err
	}

	txs, err := convertStatementTransactions(dto.Transactions)
	if err != nil {
		return nil, err
	}

	return &schema.StatementPayload{
		Account:            accRef,
		Period:             period,
		OpeningBalance:     toMoneyPtr(dto.OpeningBalance),
		ClosingBalance:     toMoneyPtr(dto.ClosingBalance),
		MarketChangeAmount: toMoneyPtr(dto.MarketChangeAmount),
		APYPct:             toRatePtr(dto.APYPct),
		Transactions:       txs,
	}, nil
}

func convertAccountRef(dto *accountRefDTO) (schema.AccountRef, error) {
	if dto == nil {
		return schema.AccountRef{}, fmt.Errorf("statement account: %w", domain.ErrEmptyField)
	}

	if strings.TrimSpace(dto.Institution) == "" || strings.TrimSpace(dto.Name) == "" {
		return schema.AccountRef{}, fmt.Errorf("account institution/name: %w", domain.ErrEmptyField)
	}

	group := domain.AccountGroup(dto.AccountGroup)
	if !group.Valid() {
		return schema.AccountRef{}, fmt.Errorf(
			"account_group %q: %w",
			dto.AccountGroup,
			domain.ErrInvalidEnum,
		)
	}

	taxBucket := domain.TaxBucket(dto.TaxBucket)
	if !taxBucket.Valid() {
		return schema.AccountRef{}, fmt.Errorf(
			"tax_bucket %q: %w",
			dto.TaxBucket,
			domain.ErrInvalidEnum,
		)
	}

	return schema.AccountRef{
		Institution:  dto.Institution,
		Name:         dto.Name,
		MaskLast4:    dto.MaskLast4,
		AccountGroup: group,
		TaxBucket:    taxBucket,
	}, nil
}

func convertPeriod(dto *periodDTO) (schema.PeriodRange, error) {
	if dto == nil || dto.StartDate == nil || dto.EndDate == nil {
		return schema.PeriodRange{}, fmt.Errorf("statement period: %w", domain.ErrEmptyField)
	}

	return schema.PeriodRange{
		StartDate: domain.Date(*dto.StartDate),
		EndDate:   domain.Date(*dto.EndDate),
	}, nil
}

func convertStatementTransactions(dtos []statementTxDTO) ([]schema.StatementTransaction, error) {
	txs := make([]schema.StatementTransaction, 0, len(dtos))

	for idx, item := range dtos {
		if item.PostedDate == nil {
			return nil, fmt.Errorf("transactions[%d].posted_date: %w", idx, domain.ErrEmptyField)
		}

		if strings.TrimSpace(item.Description) == "" {
			return nil, fmt.Errorf("transactions[%d].description: %w", idx, domain.ErrEmptyField)
		}

		if item.Amount == nil {
			return nil, fmt.Errorf("transactions[%d].amount: %w", idx, domain.ErrEmptyField)
		}

		txs = append(txs, schema.StatementTransaction{
			PostedDate:        domain.Date(*item.PostedDate),
			Description:       item.Description,
			Amount:            domain.Money(*item.Amount),
			RunningBalance:    toMoneyPtr(item.RunningBalance),
			ExternalID:        item.ExternalID,
			SuggestedFlowType: item.SuggestedFlowType,
			SuggestedGroup:    item.SuggestedGroup,
			SuggestedBucket:   item.SuggestedBucket,
		})
	}

	return txs, nil
}

func decodePayStubs(body []byte, strict bool) (*schema.PayStubsPayload, error) {
	var dto payStubsDTO
	if err := decodeJSON(body, &dto, strict); err != nil {
		return nil, err
	}

	records := make([]schema.PayStubRecord, 0, len(dto.Records))
	for idx, item := range dto.Records {
		rec, err := convertPayStubRecord(idx, item)
		if err != nil {
			return nil, err
		}

		records = append(records, rec)
	}

	return &schema.PayStubsPayload{Records: records}, nil
}

func convertPayStubRecord(idx int, item payStubRecordDTO) (schema.PayStubRecord, error) {
	if item.PayDate == nil {
		return schema.PayStubRecord{}, fmt.Errorf(
			"records[%d].pay_date: %w",
			idx,
			domain.ErrEmptyField,
		)
	}

	if strings.TrimSpace(item.Source) == "" {
		return schema.PayStubRecord{}, fmt.Errorf(
			"records[%d].source: %w",
			idx,
			domain.ErrEmptyField,
		)
	}

	stubType := domain.StubType(item.StubType)
	if !stubType.Valid() {
		return schema.PayStubRecord{}, fmt.Errorf(
			"records[%d].stub_type %q: %w",
			idx,
			item.StubType,
			domain.ErrInvalidEnum,
		)
	}

	status := domain.StubStatus(item.Status)
	if !status.Valid() {
		return schema.PayStubRecord{}, fmt.Errorf(
			"records[%d].status %q: %w",
			idx,
			item.Status,
			domain.ErrInvalidEnum,
		)
	}

	if item.Gross == nil || item.PreTax == nil || item.FederalTax == nil ||
		item.StateTax == nil || item.SocialSecurity == nil || item.Medicare == nil || item.Net == nil {
		return schema.PayStubRecord{}, fmt.Errorf(
			"records[%d] missing monetary field: %w",
			idx,
			domain.ErrEmptyField,
		)
	}

	return schema.PayStubRecord{
		PayDate:        domain.Date(*item.PayDate),
		Source:         item.Source,
		StubType:       stubType,
		Status:         status,
		Gross:          domain.Money(*item.Gross),
		PreTax:         domain.Money(*item.PreTax),
		FederalTax:     domain.Money(*item.FederalTax),
		StateTax:       domain.Money(*item.StateTax),
		SocialSecurity: domain.Money(*item.SocialSecurity),
		Medicare:       domain.Money(*item.Medicare),
		Net:            domain.Money(*item.Net),
		ExternalID:     item.ExternalID,
	}, nil
}

func decodeAccountSnapshot(body []byte, strict bool) (*schema.AccountSnapshotPayload, error) {
	var dto accountSnapshotDTO
	if err := decodeJSON(body, &dto, strict); err != nil {
		return nil, err
	}

	if dto.AsOfDate == nil {
		return nil, fmt.Errorf("account_snapshot.as_of_date: %w", domain.ErrEmptyField)
	}

	accounts := make([]schema.AccountSnapshotEntry, 0, len(dto.Accounts))
	for idx, item := range dto.Accounts {
		entry, err := convertAccountSnapshotEntry(idx, item)
		if err != nil {
			return nil, err
		}

		accounts = append(accounts, entry)
	}

	return &schema.AccountSnapshotPayload{
		AsOfDate: domain.Date(*dto.AsOfDate),
		Accounts: accounts,
	}, nil
}

func convertAccountSnapshotEntry(
	idx int,
	item accountSnapshotEntryDTO,
) (schema.AccountSnapshotEntry, error) {
	if strings.TrimSpace(item.Institution) == "" || strings.TrimSpace(item.Name) == "" {
		return schema.AccountSnapshotEntry{}, fmt.Errorf(
			"accounts[%d] institution/name: %w",
			idx,
			domain.ErrEmptyField,
		)
	}

	group, taxBucket, rateType, err := validateSnapshotEnums(idx, item)
	if err != nil {
		return schema.AccountSnapshotEntry{}, err
	}

	if item.Balance == nil {
		return schema.AccountSnapshotEntry{}, fmt.Errorf(
			"accounts[%d].balance: %w",
			idx,
			domain.ErrEmptyField,
		)
	}

	return schema.AccountSnapshotEntry{
		Institution:    item.Institution,
		Name:           item.Name,
		MaskLast4:      item.MaskLast4,
		AccountGroup:   group,
		TaxBucket:      taxBucket,
		RateType:       rateType,
		AnnualRate:     derefRate(item.AnnualRatePct),
		Fee:            derefRate(item.FeePct),
		MonthlyContrib: derefMoney(item.MonthlyContrib),
		Balance:        domain.Money(*item.Balance),
	}, nil
}

func validateSnapshotEnums(
	idx int,
	item accountSnapshotEntryDTO,
) (domain.AccountGroup, domain.TaxBucket, domain.RateType, error) {
	group := domain.AccountGroup(item.AccountGroup)
	if !group.Valid() {
		return "", "", "", fmt.Errorf(
			"accounts[%d].account_group %q: %w",
			idx,
			item.AccountGroup,
			domain.ErrInvalidEnum,
		)
	}

	taxBucket := domain.TaxBucket(item.TaxBucket)
	if !taxBucket.Valid() {
		return "", "", "", fmt.Errorf(
			"accounts[%d].tax_bucket %q: %w",
			idx,
			item.TaxBucket,
			domain.ErrInvalidEnum,
		)
	}

	rateType := domain.RateType(item.RateType)
	if !rateType.Valid() {
		return "", "", "", fmt.Errorf(
			"accounts[%d].rate_type %q: %w",
			idx,
			item.RateType,
			domain.ErrInvalidEnum,
		)
	}

	return group, taxBucket, rateType, nil
}

func toMoneyPtr(v *moneyString) *domain.Money {
	if v == nil {
		return nil
	}

	m := domain.Money(*v)

	return &m
}

func toRatePtr(v *rateString) *domain.MicroPct {
	if v == nil {
		return nil
	}

	r := domain.MicroPct(*v)

	return &r
}

func derefMoney(v *moneyString) domain.Money {
	if v == nil {
		return 0
	}

	return domain.Money(*v)
}

func derefRate(v *rateString) domain.MicroPct {
	if v == nil {
		return 0
	}

	return domain.MicroPct(*v)
}
