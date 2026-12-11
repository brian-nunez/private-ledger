package httpapi

import (
	"context"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

type baselineInput struct {
	Year           int    `json:"year"`
	Salary         string `json:"salary"`
	Bonus          string `json:"bonus"`
	BonusMonth     int    `json:"bonus_month"`
	Paychecks      int    `json:"paychecks"`
	Federal        string `json:"federal"`
	State          string `json:"state"`
	SocialSecurity string `json:"social_security"`
	WageCap        string `json:"wage_cap"`
	Medicare       string `json:"medicare"`
	PreTax         string `json:"pre_tax"`
	Reason         string `json:"reason"`
}

func (s server) saveDecimalBaseline(
	ctx context.Context,
	_ string,
	input baselineInput,
) (domain.AuditEvent, error) {
	base, err := baselineValue(input)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.controller.UpsertIncomeBaseline(ctx, base, input.Reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("save baseline: %w", err)
	}

	return event, nil
}

func baselineValue(input baselineInput) (domain.IncomeBaseline, error) {
	var out domain.IncomeBaseline

	out.Year, out.BonusMonth, out.PaychecksPerYear = input.Year, input.BonusMonth, input.Paychecks
	for _, field := range []struct {
		raw  string
		dest *domain.Money
	}{
		{input.Salary, &out.BaseSalary},
		{input.Bonus, &out.AnnualBonus},
		{input.WageCap, &out.SSWageCap},
		{input.PreTax, &out.PreTaxAnnual},
	} {
		value, err := domain.ParseMoney(field.raw)
		if err != nil {
			return domain.IncomeBaseline{}, fmt.Errorf("baseline amount: %w", err)
		}

		*field.dest = value
	}

	for _, field := range []struct {
		raw  string
		dest *domain.MicroPct
	}{
		{input.Federal, &out.FedRate},
		{input.State, &out.StateRate},
		{input.SocialSecurity, &out.SSRate},
		{input.Medicare, &out.MedRate},
	} {
		value, err := domain.ParseMicroPct(field.raw)
		if err != nil {
			return domain.IncomeBaseline{}, fmt.Errorf("baseline rate: %w", err)
		}

		*field.dest = value
	}

	return out, nil
}
