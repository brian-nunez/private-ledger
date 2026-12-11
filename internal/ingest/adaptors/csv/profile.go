// Package csv implements a strict, profile-driven CSV statement ingestion
// adapter with exact integer monetary and calendar-date parsing.
package csv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

const (
	// FormatName identifies the CSV source format in raw_artifacts and import_batches.
	FormatName = "csv"

	// DateLayoutISO parses dates formatted as YYYY-MM-DD.
	DateLayoutISO = "YYYY-MM-DD"
	// DateLayoutUS parses dates formatted as MM/DD/YYYY.
	DateLayoutUS = "MM/DD/YYYY"
	// DateLayoutSlash parses dates formatted as YYYY/MM/DD.
	DateLayoutSlash = "YYYY/MM/DD"
)

var (
	// ErrInvalidProfile indicates an invalid or incomplete CSV MappingProfile.
	ErrInvalidProfile = errors.New("invalid csv mapping profile")
	// ErrInvalidCSV indicates malformed CSV syntax, missing headers, or invalid row values.
	ErrInvalidCSV = errors.New("invalid csv payload")
)

// AccountConfig identifies the canonical account targeted by a CSV statement import.
type AccountConfig struct {
	Institution  string              `json:"institution"`
	Name         string              `json:"name"`
	MaskLast4    string              `json:"mask_last4"`
	AccountGroup domain.AccountGroup `json:"account_group"`
	TaxBucket    domain.TaxBucket    `json:"tax_bucket"`
}

// ColumnMapping maps required and optional CSV header names to canonical statement fields.
type ColumnMapping struct {
	Date           string `json:"date"`
	Description    string `json:"description"`
	Amount         string `json:"amount"`
	Debit          string `json:"debit"`
	Credit         string `json:"credit"`
	RunningBalance string `json:"running_balance"`
	ExternalID     string `json:"external_id"`
}

// MappingProfile declaratively defines how a bank or card CSV export maps to a
// canonical statement payload.
type MappingProfile struct {
	Account    AccountConfig `json:"account"`
	DateLayout string        `json:"date_layout"`
	InvertSign bool          `json:"invert_sign"`
	Columns    ColumnMapping `json:"columns"`
}

// ParseProfile strictly decodes and validates a MappingProfile JSON document,
// rejecting unknown fields and trailing data.
func ParseProfile(raw []byte) (MappingProfile, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return MappingProfile{}, fmt.Errorf("empty profile: %w", ErrInvalidProfile)
	}

	var profile MappingProfile

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&profile); err != nil {
		return MappingProfile{}, fmt.Errorf("decode profile json: %w: %w", ErrInvalidProfile, err)
	}

	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return MappingProfile{}, fmt.Errorf(
			"unexpected trailing profile data: %w",
			ErrInvalidProfile,
		)
	}

	if err := profile.Validate(); err != nil {
		return MappingProfile{}, err
	}

	return profile, nil
}

// Validate checks that all required account metadata, date layout, and column
// mappings on MappingProfile are valid and unambiguous.
func (p MappingProfile) Validate() error {
	if err := validateAccountConfig(p.Account); err != nil {
		return err
	}

	switch p.DateLayout {
	case DateLayoutISO, DateLayoutUS, DateLayoutSlash:
	default:
		return fmt.Errorf("unsupported date_layout %q: %w", p.DateLayout, ErrInvalidProfile)
	}

	return validateColumnMapping(p.Columns)
}

func validateAccountConfig(acct AccountConfig) error {
	if strings.TrimSpace(acct.Institution) == "" {
		return fmt.Errorf("account.institution is required: %w", ErrInvalidProfile)
	}

	if strings.TrimSpace(acct.Name) == "" {
		return fmt.Errorf("account.name is required: %w", ErrInvalidProfile)
	}

	if !acct.AccountGroup.Valid() {
		return fmt.Errorf("invalid account_group %q: %w", acct.AccountGroup, ErrInvalidProfile)
	}

	if !acct.TaxBucket.Valid() {
		return fmt.Errorf("invalid tax_bucket %q: %w", acct.TaxBucket, ErrInvalidProfile)
	}

	return nil
}

func validateColumnMapping(cols ColumnMapping) error {
	if strings.TrimSpace(cols.Date) == "" {
		return fmt.Errorf("columns.date is required: %w", ErrInvalidProfile)
	}

	if strings.TrimSpace(cols.Description) == "" {
		return fmt.Errorf("columns.description is required: %w", ErrInvalidProfile)
	}

	hasAmount := strings.TrimSpace(cols.Amount) != ""
	hasDebit := strings.TrimSpace(cols.Debit) != ""
	hasCredit := strings.TrimSpace(cols.Credit) != ""

	if hasAmount && (hasDebit || hasCredit) {
		return fmt.Errorf(
			"columns.amount cannot be combined with columns.debit/credit: %w",
			ErrInvalidProfile,
		)
	}

	if !hasAmount && (!hasDebit || !hasCredit) {
		return fmt.Errorf(
			"either columns.amount or both columns.debit and columns.credit are required: %w",
			ErrInvalidProfile,
		)
	}

	return nil
}

func (p MappingProfile) isSplitDebitCredit() bool {
	return strings.TrimSpace(p.Columns.Amount) == ""
}
