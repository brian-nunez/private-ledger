package verify

import (
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func evaluateAccountSnapshot(payload *schema.AccountSnapshotPayload, report *Report) {
	if payload == nil || len(payload.Accounts) == 0 {
		report.addError(
			CodeInvalidPayload,
			"accounts",
			"account_snapshot payload must contain at least one account",
			domain.ErrEmptyField,
		)

		return
	}

	if payload.AsOfDate.IsZero() {
		report.addError(
			CodeEmptyField,
			"as_of_date",
			"as_of_date is required",
			domain.ErrEmptyField,
		)
	}

	for i, acct := range payload.Accounts {
		prefix := fmt.Sprintf("accounts[%d]", i)
		validateSnapshotAccount(acct, prefix, report)

		report.ToAdd = append(report.ToAdd, RecordSummary{
			Kind:        kindAccount,
			Fingerprint: domain.AccountKey(acct.Institution, acct.Name, acct.MaskLast4),
			Description: acct.Institution + " " + acct.Name,
		})
	}
}

func validateSnapshotAccount(
	acct schema.AccountSnapshotEntry,
	prefix string,
	report *Report,
) {
	if strings.TrimSpace(acct.Institution) == "" {
		report.addError(
			CodeEmptyField,
			prefix+".institution",
			"account institution is required",
			domain.ErrEmptyField,
		)
	}

	if strings.TrimSpace(acct.Name) == "" {
		report.addError(
			CodeEmptyField,
			prefix+".name",
			"account name is required",
			domain.ErrEmptyField,
		)
	}

	if !isValidMaskLast4(acct.MaskLast4) {
		report.addError(
			CodeInvalidMask,
			prefix+".mask_last4",
			fmt.Sprintf("mask_last4 %q must be empty or 4 digits", acct.MaskLast4),
			domain.ErrVerificationFailed,
		)
	}

	if !acct.AccountGroup.Valid() {
		report.addError(
			CodeInvalidEnum,
			prefix+".account_group",
			fmt.Sprintf("invalid account_group %q", acct.AccountGroup),
			domain.ErrInvalidEnum,
		)
	}

	if !acct.TaxBucket.Valid() {
		report.addError(
			CodeInvalidEnum,
			prefix+".tax_bucket",
			fmt.Sprintf("invalid tax_bucket %q", acct.TaxBucket),
			domain.ErrInvalidEnum,
		)
	}

	if !acct.RateType.Valid() {
		report.addError(
			CodeInvalidEnum,
			prefix+".rate_type",
			fmt.Sprintf("invalid rate_type %q", acct.RateType),
			domain.ErrInvalidEnum,
		)
	}
}
