package ledger

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// ValidateTransactionFilter validates date-range invariants on a TransactionFilter.
func ValidateTransactionFilter(filter TransactionFilter) error {
	if !filter.DateFrom.IsZero() && !filter.DateTo.IsZero() &&
		filter.DateFrom.After(filter.DateTo) {
		return fmt.Errorf(
			"date_from %s is after date_to %s: %w",
			filter.DateFrom,
			filter.DateTo,
			domain.ErrInvalidDate,
		)
	}

	return nil
}

// ValidateEditableField checks whether field is a supported post-import
// editable transaction field.
func ValidateEditableField(field string) error {
	switch field {
	case FieldDisplayDescription,
		FieldFlowTypeName,
		FieldMerchantGroupName,
		FieldBucketName,
		FieldAmountCents:
		return nil
	default:
		return fmt.Errorf("field %q: %w", field, ErrInvalidField)
	}
}

// ValidatePayStubEditableField checks whether field is a supported post-import
// editable pay-stub field.
func ValidatePayStubEditableField(field string) error {
	switch field {
	case PayStubFieldSource,
		PayStubFieldStubType,
		PayStubFieldStatus,
		PayStubFieldGrossCents,
		PayStubFieldPreTaxCents,
		PayStubFieldFedCents,
		PayStubFieldStateCents,
		PayStubFieldSSCents,
		PayStubFieldMedCents,
		PayStubFieldNetCents:
		return nil
	default:
		return fmt.Errorf("pay stub field %q: %w", field, ErrInvalidField)
	}
}

// ValidatePayStubMetadataField checks whether field is a supported editable
// non-monetary pay-stub field.
func ValidatePayStubMetadataField(field string) error {
	switch field {
	case PayStubFieldSource, PayStubFieldStubType, PayStubFieldStatus:
		return nil
	default:
		return fmt.Errorf("pay stub metadata field %q: %w", field, ErrInvalidField)
	}
}

// ValidatePayStubAmounts checks that all withholdings are non-negative and
// gross - pre_tax - fed - state - ss - med == net.
func ValidatePayStubAmounts(a PayStubAmounts) error {
	if a.PreTax < 0 || a.Fed < 0 || a.State < 0 || a.SS < 0 || a.Med < 0 {
		return fmt.Errorf(
			"pay stub withholdings must be non-negative: %w",
			domain.ErrVerificationFailed,
		)
	}

	expectedNet, fits := domain.NetMoney(a.Gross, a.PreTax, a.Fed, a.State, a.SS, a.Med)
	if !fits {
		return fmt.Errorf("pay stub net exceeds integer range: %w", domain.ErrVerificationFailed)
	}

	if expectedNet != a.Net {
		return fmt.Errorf(
			"pay stub math mismatch: expected net %s != %s: %w",
			expectedNet.Format(),
			a.Net.Format(),
			domain.ErrVerificationFailed,
		)
	}

	return nil
}

// ValidateAccountEditableField checks whether field is a supported editable
// account field.
func ValidateAccountEditableField(field string) error {
	switch field {
	case AccountFieldInstitution,
		AccountFieldName,
		AccountFieldMaskLast4,
		AccountFieldAccountGroup,
		AccountFieldManagement,
		AccountFieldTaxBucket,
		AccountFieldRateType,
		AccountFieldAnnualRateMicroPct,
		AccountFieldFeeMicroPct,
		AccountFieldMonthlyContribCents,
		AccountFieldCurrentBalanceCents:
		return nil
	default:
		return fmt.Errorf("account field %q: %w", field, ErrInvalidField)
	}
}

// ValidateMaskLast4 checks that mask is either empty or exactly 4 ASCII digits.
func ValidateMaskLast4(mask string) error {
	if mask == "" {
		return nil
	}

	const maskLen = 4
	if len(mask) != maskLen {
		return fmt.Errorf("mask_last4 %q must be 4 digits: %w", mask, domain.ErrVerificationFailed)
	}

	for i := range len(mask) {
		if mask[i] < '0' || mask[i] > '9' {
			return fmt.Errorf(
				"mask_last4 %q must be digits: %w",
				mask,
				domain.ErrVerificationFailed,
			)
		}
	}

	return nil
}

// ValidateAccount checks required fields, enums, mask, and fee constraints on
// an account before persistence.
func ValidateAccount(acct domain.Account) error {
	if strings.TrimSpace(acct.Institution) == "" {
		return fmt.Errorf("account institution: %w", domain.ErrEmptyField)
	}

	if strings.TrimSpace(acct.Name) == "" {
		return fmt.Errorf("account name: %w", domain.ErrEmptyField)
	}

	if err := ValidateMaskLast4(acct.MaskLast4); err != nil {
		return err
	}

	if !acct.Management.Valid() {
		return fmt.Errorf("management %q: %w", acct.Management, domain.ErrInvalidEnum)
	}

	if !acct.AccountGroup.Valid() {
		return fmt.Errorf("account_group %q: %w", acct.AccountGroup, domain.ErrInvalidEnum)
	}

	if !acct.TaxBucket.Valid() {
		return fmt.Errorf("tax_bucket %q: %w", acct.TaxBucket, domain.ErrInvalidEnum)
	}

	if !acct.RateType.Valid() {
		return fmt.Errorf("rate_type %q: %w", acct.RateType, domain.ErrInvalidEnum)
	}

	if acct.Fee < 0 {
		return fmt.Errorf("fee %d must be non-negative: %w", acct.Fee, domain.ErrInvalidRate)
	}

	return nil
}

// ValidateRateSchedulePeriod checks that year is in [1900, 9999] and month is in [1, 12].
func ValidateRateSchedulePeriod(year, month int) error {
	const (
		minYear  = 1900
		maxYear  = 9999
		minMonth = 1
		maxMonth = 12
	)

	if year < minYear || year > maxYear {
		return fmt.Errorf("year %d out of range: %w", year, domain.ErrInvalidDate)
	}

	if month < minMonth || month > maxMonth {
		return fmt.Errorf("month %d out of range: %w", month, domain.ErrInvalidDate)
	}

	return nil
}

// IsFieldOverridden reports whether field is currently pinned in overridden.
func IsFieldOverridden(overridden []string, field string) bool {
	return slices.Contains(overridden, field)
}

// PinField returns a sorted, deduplicated slice with field pinned.
func PinField(overridden []string, field string) []string {
	out := slices.Clone(overridden)
	if !slices.Contains(out, field) {
		out = append(out, field)
	}

	slices.Sort(out)

	return out
}

// UnpinField removes field from overridden and reports whether it was present.
func UnpinField(overridden []string, field string) ([]string, bool) {
	removed := false
	out := make([]string, 0, len(overridden))

	for _, f := range overridden {
		if f == field {
			removed = true

			continue
		}

		out = append(out, f)
	}

	return out, removed
}

// MatchRule reports whether text matches pattern under the specified MatchMode
// using case-insensitive normalized comparison.
func MatchRule(mode domain.MatchMode, pattern, text string) bool {
	normPattern := domain.NormalizeText(pattern)
	if normPattern == "" {
		return false
	}

	normText := domain.NormalizeText(text)

	switch mode {
	case domain.MatchModeContains:
		return strings.Contains(normText, normPattern)
	case domain.MatchModePrefix:
		return strings.HasPrefix(normText, normPattern)
	case domain.MatchModeExact:
		return normText == normPattern
	default:
		return false
	}
}

// ValidateIncomePeriodEditableField checks whether field is a supported editable
// monthly_income_periods field.
func ValidateIncomePeriodEditableField(field string) error {
	switch field {
	case IncomePeriodFieldPaychecksCount,
		IncomePeriodFieldPayCents,
		IncomePeriodFieldBonusCents,
		IncomePeriodFieldPassiveCents,
		IncomePeriodFieldPreTaxCents,
		IncomePeriodFieldFedCents,
		IncomePeriodFieldStateCents,
		IncomePeriodFieldSSCents,
		IncomePeriodFieldMedCents:
		return nil
	default:
		return fmt.Errorf("monthly income field %q: %w", field, ErrInvalidField)
	}
}

// ValidateIncomeBaseline checks year, bonus month, paychecks_per_year, amounts,
// and rates on an annual IncomeBaseline.
func ValidateIncomeBaseline(b domain.IncomeBaseline) error {
	if err := ValidateRateSchedulePeriod(b.Year, b.BonusMonth); err != nil {
		return err
	}

	if b.PaychecksPerYear <= 0 {
		return fmt.Errorf(
			"paychecks_per_year %d must be positive: %w",
			b.PaychecksPerYear,
			domain.ErrInvalidMoney,
		)
	}

	if b.BaseSalary < 0 || b.AnnualBonus < 0 || b.SSWageCap < 0 || b.PreTaxAnnual < 0 {
		return fmt.Errorf(
			"income baseline amounts must be non-negative: %w",
			domain.ErrInvalidMoney,
		)
	}

	if b.FedRate < 0 || b.StateRate < 0 || b.SSRate < 0 || b.MedRate < 0 {
		return fmt.Errorf("income baseline rates must be non-negative: %w", domain.ErrInvalidRate)
	}

	return nil
}

// ApplyMicroPct computes round(amount * rate / 1_000_000) using exact integer
// math with half-up rounding for non-negative inputs.
func ApplyMicroPct(amount domain.Money, rate domain.MicroPct) domain.Money {
	const (
		microPctHundred = 1_000_000
		halfDivisor     = 2
	)

	if amount <= 0 || rate <= 0 {
		return 0
	}

	num := new(big.Int).Mul(big.NewInt(int64(amount)), big.NewInt(int64(rate)))
	den := big.NewInt(microPctHundred)
	half := big.NewInt(microPctHundred / halfDivisor)
	num.Add(num, half)
	num.Quo(num, den)

	return domain.Money(num.Int64())
}

// ProjectMonthlyIncomePeriod recalculates unpinned fields of a projected
// MonthlyIncomePeriod from baseline given cumulative prior YTD FICA wages.
func ProjectMonthlyIncomePeriod(
	existing domain.MonthlyIncomePeriod,
	baseline domain.IncomeBaseline,
	priorYTDWages domain.Money,
) domain.MonthlyIncomePeriod {
	out := existing

	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldPayCents) {
		out.Pay = projectPeriodicMoney(
			baseline.BaseSalary,
			existing.PaychecksCount,
			baseline.PaychecksPerYear,
		)
	}

	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldBonusCents) {
		if existing.Month == baseline.BonusMonth {
			out.Bonus = baseline.AnnualBonus
		} else {
			out.Bonus = 0
		}
	}

	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldPreTaxCents) {
		out.PreTax = projectPeriodicMoney(
			baseline.PreTaxAnnual,
			existing.PaychecksCount,
			baseline.PaychecksPerYear,
		)
	}

	taxable := max(out.Pay+out.Bonus+out.Passive-out.PreTax, 0)
	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldFedCents) {
		out.Fed = ApplyMicroPct(taxable, baseline.FedRate)
	}

	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldStateCents) {
		out.State = ApplyMicroPct(taxable, baseline.StateRate)
	}

	ficaWages := out.Pay + out.Bonus
	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldSSCents) {
		out.SS = ApplyMicroPct(
			cappedOASDIWages(ficaWages, priorYTDWages, baseline.SSWageCap),
			baseline.SSRate,
		)
	}

	if !IsFieldOverridden(existing.OverriddenFields, IncomePeriodFieldMedCents) {
		out.Med = ApplyMicroPct(ficaWages, baseline.MedRate)
	}

	return out
}

func projectPeriodicMoney(annual domain.Money, paychecksCount, paychecksPerYear int) domain.Money {
	const monthsPerYear = 12

	if paychecksCount > 0 {
		return roundDivNonNegative(int64(paychecksCount)*int64(annual), int64(paychecksPerYear))
	}

	return roundDivNonNegative(int64(annual), monthsPerYear)
}

func roundDivNonNegative(num, den int64) domain.Money {
	return domain.Money((num + den/2) / den)
}

func cappedOASDIWages(monthWages, priorYTD, capLimit domain.Money) domain.Money {
	if capLimit <= 0 {
		return monthWages
	}

	remaining := capLimit - priorYTD
	if remaining <= 0 {
		return 0
	}

	if monthWages > remaining {
		return remaining
	}

	return monthWages
}
