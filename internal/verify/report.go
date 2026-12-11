// Package verify implements pure reconciliation, deduplication, and
// manual-override conflict evaluation over canonical import payloads.
package verify

import (
	"context"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// ExistingDataReader provides read-only lookups against the canonical ledger
// so verification can detect duplicates, balance continuity gaps, and manual
// override conflicts without mutating storage.
type ExistingDataReader interface {
	HasCommittedArtifact(ctx context.Context, sha256 string) (bool, error)
	FindAccountByKey(
		ctx context.Context,
		institution, name, maskLast4 string,
	) (domain.Account, bool, error)
	LatestStatementForAccount(
		ctx context.Context,
		accountID string,
	) (domain.Statement, bool, error)
	FindTransactionByFingerprint(
		ctx context.Context,
		fingerprint string,
	) (domain.Transaction, bool, error)
	FindPayStubByFingerprint(
		ctx context.Context,
		fingerprint string,
	) (domain.PayStub, bool, error)
	GetIncomeBaseline(
		ctx context.Context,
		year int,
	) (domain.IncomeBaseline, bool, error)
	YTDActualPayStubGross(
		ctx context.Context,
		year int,
	) (domain.Money, error)
}

// Issue describes a single blocking error or non-blocking warning produced
// during payload verification.
type Issue struct {
	Code    string
	Field   string
	Message string
	Err     error
}

// RecordSummary identifies an incoming record classified as new or duplicate.
type RecordSummary struct {
	Kind        string
	Fingerprint string
	Description string
}

// Conflict describes an incoming record that matches an existing ledger record
// with pinned manual overrides.
type Conflict struct {
	Kind             string
	EntityID         string
	Fingerprint      string
	OverriddenFields []string
	Message          string
}

// Report captures the complete outcome of Evaluate.
type Report struct {
	Errors     []Issue
	Warnings   []Issue
	ToAdd      []RecordSummary
	Duplicates []RecordSummary
	Conflicts  []Conflict
}

const (
	// CodeDuplicateArtifact indicates the file SHA-256 was already committed.
	CodeDuplicateArtifact = "duplicate_artifact"
	// CodeInvalidPayload indicates a missing or unsupported payload body.
	CodeInvalidPayload = "invalid_payload"
	// CodeEmptyField indicates a required field is blank or zero.
	CodeEmptyField = "empty_field"
	// CodeInvalidEnum indicates an unrecognized domain enum value.
	CodeInvalidEnum = "invalid_enum"
	// CodeInvalidMask indicates mask_last4 is neither empty nor 4 ASCII digits.
	CodeInvalidMask = "invalid_mask_last4"
	// CodeInvalidPeriod indicates statement start_date is after end_date.
	CodeInvalidPeriod = "invalid_period"
	// CodeBalanceMismatch indicates statement balances do not reconcile.
	CodeBalanceMismatch = "balance_mismatch"
	// CodeOutOfPeriodDate indicates a transaction date falls outside the statement period.
	CodeOutOfPeriodDate = "out_of_period_date"
	// CodeContinuityMismatch indicates opening balance differs from prior closing balance.
	CodeContinuityMismatch = "opening_balance_continuity"
	// CodeOverlappingPeriod indicates a statement period overlaps a prior statement.
	CodeOverlappingPeriod = "overlapping_period"
	// CodeStatementGap indicates a date gap between a prior statement and the incoming statement.
	CodeStatementGap = "statement_gap"
	// CodePayStubMathMismatch indicates gross minus withholdings does not equal net.
	CodePayStubMathMismatch = "pay_stub_math_mismatch"
	// CodeNegativeWithholding indicates a negative pay stub withholding amount.
	CodeNegativeWithholding = "negative_withholding"
	// CodeOASDIWageCapExceeded indicates Social Security withholding on a pay stub
	// after cumulative YTD wages have already reached the annual OASDI wage cap.
	CodeOASDIWageCapExceeded = "oasdi_wage_cap_exceeded"

	kindTransaction = "transaction"
	kindPayStub     = "pay_stub"
	kindAccount     = "account"
	maskLast4Len    = 4
)

// HasErrors reports whether the verification report contains any blocking errors.
func (r *Report) HasErrors() bool {
	if r == nil {
		return false
	}

	return len(r.Errors) > 0
}

// BlockingError returns a sentinel-wrapped error when the report contains
// blocking errors, preferring domain.ErrDuplicateArtifact when present.
func (r *Report) BlockingError() error {
	if !r.HasErrors() {
		return nil
	}

	for _, issue := range r.Errors {
		if issue.Err != nil {
			return fmt.Errorf("%s: %w", issue.Message, issue.Err)
		}
	}

	return fmt.Errorf(
		"%d blocking verification error(s): %w",
		len(r.Errors),
		domain.ErrVerificationFailed,
	)
}

func (r *Report) addError(code, field, message string, sentinel error) {
	r.Errors = append(r.Errors, Issue{
		Code:    code,
		Field:   field,
		Message: message,
		Err:     sentinel,
	})
}

func (r *Report) addWarning(code, field, message string) {
	r.Warnings = append(r.Warnings, Issue{
		Code:    code,
		Field:   field,
		Message: message,
		Err:     nil,
	})
}
