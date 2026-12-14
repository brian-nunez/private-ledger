// Package export implements lossless, versioned canonical vault export
// (export-v1) and strict round-trip decoding with exact string-encoded money
// and percentage rates.
package export

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// BundleSchemaVersionV1 is the current version of the canonical vault export bundle.
const BundleSchemaVersionV1 = 1

// ErrInvalidBundle indicates malformed export JSON, unknown fields, unsupported
// schema version, or invalid financial values during bundle decoding.
var ErrInvalidBundle = errors.New("invalid export bundle")

// Options configures lossless vault bundle serialization.
type Options struct {
	IncludeRawArtifacts bool
	ExportedAt          string
}

// BundleV1 is the versioned, lossless JSON representation of a PrivateLedger vault.
type BundleV1 struct {
	SchemaVersion          int                        `json:"schema_version"`
	ExportedAt             string                     `json:"exported_at"`
	Accounts               []AccountDTO               `json:"accounts"`
	AccountSnapshotChanges []AccountSnapshotChangeDTO `json:"account_snapshot_changes"`
	ContributionCaps       []ContributionCapDTO       `json:"contribution_caps,omitempty"`
	AccountRateSchedules   []AccountRateScheduleDTO   `json:"account_rate_schedules"`
	Statements             []StatementDTO             `json:"statements"`
	Transactions           []TransactionDTO           `json:"transactions"`
	PayStubs               []PayStubDTO               `json:"pay_stubs"`
	IncomeBaselines        []IncomeBaselineDTO        `json:"income_baselines"`
	MonthlyIncomePeriods   []MonthlyIncomePeriodDTO   `json:"monthly_income_periods"`
	FlowTypes              []FlowTypeDTO              `json:"flow_types"`
	Buckets                []BucketDTO                `json:"buckets"`
	MerchantGroups         []MerchantGroupDTO         `json:"merchant_groups"`
	CategorizationRules    []CategorizationRuleDTO    `json:"categorization_rules"`
	ImportBatches          []ImportBatchDTO           `json:"import_batches"`
	AuditEvents            []AuditEventDTO            `json:"audit_events"`
	RawArtifacts           []RawArtifactDTO           `json:"raw_artifacts"`
}

// ContributionCapDTO preserves the annual cap as exact decimal money.
type ContributionCapDTO struct {
	Year      int    `json:"year"`
	Label     string `json:"label"`
	AccountID string `json:"account_id"`
	AnnualCap string `json:"annual_cap"`
}

// AccountDTO serializes domain.Account with exact decimal money and percent strings.
type AccountDTO struct {
	ID             string `json:"id"`
	Institution    string `json:"institution"`
	Name           string `json:"name"`
	MaskLast4      string `json:"mask_last4"`
	AccountGroup   string `json:"account_group"`
	Management     string `json:"management,omitempty"`
	TaxBucket      string `json:"tax_bucket"`
	RateType       string `json:"rate_type"`
	AnnualRatePct  string `json:"annual_rate_pct"`
	FeePct         string `json:"fee_pct"`
	MonthlyContrib string `json:"monthly_contrib"`
	CurrentBalance string `json:"current_balance"`
	Archived       bool   `json:"archived"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// AccountRateScheduleDTO serializes domain.AccountRateSchedule.
type AccountRateScheduleDTO struct {
	AccountID      string `json:"account_id"`
	Year           int    `json:"year"`
	Month          int    `json:"month"`
	RatePct        string `json:"rate_pct"`
	MonthlyContrib string `json:"monthly_contrib"`
}

// StatementDTO serializes domain.Statement.
type StatementDTO struct {
	ID             string  `json:"id"`
	AccountID      string  `json:"account_id"`
	BatchID        string  `json:"batch_id"`
	PeriodStart    string  `json:"period_start"`
	PeriodEnd      string  `json:"period_end"`
	OpeningBalance *string `json:"opening_balance"`
	ClosingBalance *string `json:"closing_balance"`
	Reconciled     bool    `json:"reconciled"`
	CreatedAt      string  `json:"created_at"`
}

// TransactionDTO serializes domain.Transaction.
type TransactionDTO struct {
	ID                 string   `json:"id"`
	AccountID          string   `json:"account_id"`
	StatementID        string   `json:"statement_id"`
	BatchID            string   `json:"batch_id"`
	PostedDate         string   `json:"posted_date"`
	RawDescription     string   `json:"raw_description"`
	DisplayDescription string   `json:"display_description"`
	Amount             string   `json:"amount"`
	RunningBalance     *string  `json:"running_balance"`
	FlowTypeID         string   `json:"flow_type_id"`
	MerchantGroupID    string   `json:"merchant_group_id"`
	BucketID           string   `json:"bucket_id"`
	DedupeFingerprint  string   `json:"dedupe_fingerprint"`
	OverriddenFields   []string `json:"overridden_fields"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}

// PayStubDTO serializes domain.PayStub.
type PayStubDTO struct {
	ID                string   `json:"id"`
	BatchID           string   `json:"batch_id"`
	PayDate           string   `json:"pay_date"`
	Source            string   `json:"source"`
	StubType          string   `json:"stub_type"`
	Status            string   `json:"status"`
	Gross             string   `json:"gross"`
	PreTax            string   `json:"pre_tax"`
	Fed               string   `json:"fed"`
	State             string   `json:"state"`
	SS                string   `json:"ss"`
	Med               string   `json:"med"`
	Net               string   `json:"net"`
	DedupeFingerprint string   `json:"dedupe_fingerprint"`
	OverriddenFields  []string `json:"overridden_fields"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
}

// IncomeBaselineDTO serializes domain.IncomeBaseline.
type IncomeBaselineDTO struct {
	Year             int    `json:"year"`
	BaseSalary       string `json:"base_salary"`
	AnnualBonus      string `json:"annual_bonus"`
	BonusMonth       int    `json:"bonus_month"`
	PaychecksPerYear int    `json:"paychecks_per_year"`
	FedRatePct       string `json:"fed_rate_pct"`
	StateRatePct     string `json:"state_rate_pct"`
	SSRatePct        string `json:"ss_rate_pct"`
	SSWageCap        string `json:"ss_wage_cap"`
	MedRatePct       string `json:"med_rate_pct"`
	PreTaxAnnual     string `json:"pre_tax_annual"`
}

// MonthlyIncomePeriodDTO serializes domain.MonthlyIncomePeriod.
type MonthlyIncomePeriodDTO struct {
	Year             int      `json:"year"`
	Month            int      `json:"month"`
	Status           string   `json:"status"`
	PaychecksCount   int      `json:"paychecks_count"`
	Pay              string   `json:"pay"`
	Bonus            string   `json:"bonus"`
	Passive          string   `json:"passive"`
	PreTax           string   `json:"pre_tax"`
	Fed              string   `json:"fed"`
	State            string   `json:"state"`
	SS               string   `json:"ss"`
	Med              string   `json:"med"`
	OverriddenFields []string `json:"overridden_fields"`
}

// FlowTypeDTO serializes domain.FlowType.
type FlowTypeDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Behavior string `json:"behavior"`
	IsPreset bool   `json:"is_preset"`
}

// BucketDTO serializes domain.Bucket.
type BucketDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsPreset bool   `json:"is_preset"`
}

// MerchantGroupDTO serializes domain.MerchantGroup.
type MerchantGroupDTO struct {
	ID       string `json:"id"`
	BucketID string `json:"bucket_id"`
	Name     string `json:"name"`
}

// CategorizationRuleDTO serializes domain.CategorizationRule.
type CategorizationRuleDTO struct {
	ID              string `json:"id"`
	Priority        int    `json:"priority"`
	Pattern         string `json:"pattern"`
	MatchMode       string `json:"match_mode"`
	FlowTypeID      string `json:"flow_type_id"`
	MerchantGroupID string `json:"merchant_group_id"`
	BucketID        string `json:"bucket_id"`
	Enabled         bool   `json:"enabled"`
}

// ImportBatchDTO serializes domain.ImportBatch.
type ImportBatchDTO struct {
	ID             string `json:"id"`
	State          string `json:"state"`
	SourceFormat   string `json:"source_format"`
	SchemaVersion  int    `json:"schema_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	SummaryJSON    string `json:"summary_json"`
	CreatedAt      string `json:"created_at"`
	CommittedAt    string `json:"committed_at"`
	RolledBackAt   string `json:"rolled_back_at"`
}

// AuditEventDTO serializes domain.AuditEvent.
type AuditEventDTO struct {
	ID         string `json:"id"`
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	FieldName  string `json:"field_name"`
	OldValue   string `json:"old_value"`
	NewValue   string `json:"new_value"`
	Reason     string `json:"reason"`
	Source     string `json:"source"`
	BatchID    string `json:"batch_id"`
	CreatedAt  string `json:"created_at"`
}

// RawArtifactDTO serializes domain.RawArtifact with base64-encoded raw_bytes.
type RawArtifactDTO struct {
	SHA256           string `json:"sha256"`
	SourceFormat     string `json:"source_format"`
	SchemaVersion    int    `json:"schema_version"`
	OriginalFilename string `json:"original_filename"`
	RawBytes         []byte `json:"raw_bytes"`
	ProfileJSON      string `json:"profile_json,omitempty"`
	CreatedAt        string `json:"created_at"`
}

// EncodeBundleV1 writes a deterministic, lossless export-v1 JSON bundle to w.
func EncodeBundleV1(w io.Writer, snap ledger.VaultSnapshot, opts Options) error {
	if w == nil {
		return fmt.Errorf("export writer is nil: %w", ErrInvalidBundle)
	}

	exportedAt := opts.ExportedAt
	if exportedAt == "" {
		exportedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}

	bundle := snapshotToBundleV1(snap, exportedAt, opts.IncludeRawArtifacts)

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	if err := enc.Encode(bundle); err != nil {
		return fmt.Errorf("encode export bundle: %w", err)
	}

	return nil
}

// DecodeBundleV1 strictly decodes an export-v1 JSON bundle from r, rejecting
// unknown fields, floating-point money values, invalid dates/enums, and
// trailing tokens, and returns both the DTO bundle and its domain VaultSnapshot.
func DecodeBundleV1(r io.Reader) (BundleV1, ledger.VaultSnapshot, error) {
	if r == nil {
		return BundleV1{}, ledger.VaultSnapshot{}, fmt.Errorf(
			"export reader is nil: %w",
			ErrInvalidBundle,
		)
	}

	var bundle BundleV1

	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()

	if err := dec.Decode(&bundle); err != nil {
		return BundleV1{}, ledger.VaultSnapshot{}, fmt.Errorf(
			"decode export bundle json: %w: %w",
			ErrInvalidBundle,
			err,
		)
	}

	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return BundleV1{}, ledger.VaultSnapshot{}, fmt.Errorf(
			"unexpected trailing data in export bundle: %w",
			ErrInvalidBundle,
		)
	}

	if bundle.SchemaVersion != BundleSchemaVersionV1 {
		return BundleV1{}, ledger.VaultSnapshot{}, fmt.Errorf(
			"unsupported export schema_version %d: %w",
			bundle.SchemaVersion,
			ErrInvalidBundle,
		)
	}

	snap, err := bundleV1ToSnapshot(bundle)
	if err != nil {
		return BundleV1{}, ledger.VaultSnapshot{}, err
	}

	return bundle, snap, nil
}
