package export

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// SliceKind identifies which canonical entity collection to export.
type SliceKind string

// SliceFormat identifies the output serialization format for a filtered slice.
type SliceFormat string

const (
	// SliceKindTransactions exports filtered transactions.
	SliceKindTransactions SliceKind = "transactions"
	// SliceKindAccounts exports accounts.
	SliceKindAccounts SliceKind = "accounts"
	// SliceKindPayStubs exports filtered pay stubs.
	SliceKindPayStubs SliceKind = "pay_stubs"
	// SliceKindStatements exports statements.
	SliceKindStatements SliceKind = "statements"
	// SliceKindBatches exports import batches.
	SliceKindBatches SliceKind = "batches"
	// SliceKindAuditEvents exports audit events.
	SliceKindAuditEvents SliceKind = "audit_events"

	// SliceFormatJSON writes a JSON array ([] when empty).
	SliceFormatJSON SliceFormat = "json"
	// SliceFormatNDJSON writes one JSON object per line (0 bytes when empty).
	SliceFormatNDJSON SliceFormat = "ndjson"
	// SliceFormatCSV writes RFC 4180 CSV with a deterministic header row.
	SliceFormatCSV SliceFormat = "csv"

	colBatchID   = "batch_id"
	colCreatedAt = "created_at"
	colUpdatedAt = "updated_at"
)

// ErrInvalidSliceRequest indicates an unsupported SliceKind, unsupported
// SliceFormat, or invalid filter in a SliceRequest.
var ErrInvalidSliceRequest = errors.New("invalid export slice request")

// Valid reports whether k is a supported SliceKind.
func (k SliceKind) Valid() bool {
	switch k {
	case SliceKindTransactions,
		SliceKindAccounts,
		SliceKindPayStubs,
		SliceKindStatements,
		SliceKindBatches,
		SliceKindAuditEvents:
		return true
	default:
		return false
	}
}

// Valid reports whether f is a supported SliceFormat.
func (f SliceFormat) Valid() bool {
	switch f {
	case SliceFormatJSON, SliceFormatNDJSON, SliceFormatCSV:
		return true
	default:
		return false
	}
}

// SliceRequest configures a filtered data-out slice export.
type SliceRequest struct {
	Kind         SliceKind
	Format       SliceFormat
	Transactions ledger.TransactionFilter
	PayStubs     ledger.PayStubFilter
	EntityType   string
	EntityID     string
}

// SliceData carries the pre-queried domain records for one SliceKind.
type SliceData struct {
	Kind         SliceKind
	Transactions []domain.Transaction
	Accounts     []domain.Account
	PayStubs     []domain.PayStub
	Statements   []domain.Statement
	Batches      []domain.ImportBatch
	AuditEvents  []domain.AuditEvent
}

// ValidateSliceRequest validates kind, format, and transaction date-range
// invariants before querying storage or writing bytes.
func ValidateSliceRequest(req SliceRequest) error {
	if !req.Kind.Valid() {
		return fmt.Errorf("unsupported slice kind %q: %w", req.Kind, ErrInvalidSliceRequest)
	}

	if !req.Format.Valid() {
		return fmt.Errorf("unsupported slice format %q: %w", req.Format, ErrInvalidSliceRequest)
	}

	if err := ledger.ValidateTransactionFilter(req.Transactions); err != nil {
		return fmt.Errorf("invalid transaction filter: %w: %w", ErrInvalidSliceRequest, err)
	}

	return nil
}

// EncodeSlice writes data in the requested format (json, ndjson, or csv) to w.
func EncodeSlice(w io.Writer, format SliceFormat, data SliceData) error {
	if w == nil {
		return fmt.Errorf("slice export writer is nil: %w", ErrInvalidSliceRequest)
	}

	if !format.Valid() {
		return fmt.Errorf("unsupported slice format %q: %w", format, ErrInvalidSliceRequest)
	}

	switch data.Kind {
	case SliceKindTransactions:
		return encodeTransactionsSlice(w, format, data.Transactions)
	case SliceKindAccounts:
		return encodeAccountsSlice(w, format, data.Accounts)
	case SliceKindPayStubs:
		return encodePayStubsSlice(w, format, data.PayStubs)
	case SliceKindStatements:
		return encodeStatementsSlice(w, format, data.Statements)
	case SliceKindBatches:
		return encodeBatchesSlice(w, format, data.Batches)
	case SliceKindAuditEvents:
		return encodeAuditEventsSlice(w, format, data.AuditEvents)
	default:
		return fmt.Errorf("unsupported slice kind %q: %w", data.Kind, ErrInvalidSliceRequest)
	}
}

func encodeSliceByFormat[T any](
	w io.Writer,
	format SliceFormat,
	items []T,
	csvHeader []string,
	csvRow func(T) []string,
) error {
	if format == SliceFormatJSON {
		return encodeSliceJSON(w, items)
	}

	if format == SliceFormatNDJSON {
		return encodeSliceNDJSON(w, items)
	}

	return encodeSliceCSV(w, csvHeader, items, csvRow)
}

func encodeSliceJSON[T any](w io.Writer, items []T) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")

	if err := enc.Encode(items); err != nil {
		return fmt.Errorf("encode json slice: %w", err)
	}

	return nil
}

func encodeSliceNDJSON[T any](w io.Writer, items []T) error {
	if len(items) == 0 {
		return nil
	}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	for _, item := range items {
		if err := enc.Encode(item); err != nil {
			return fmt.Errorf("encode ndjson record: %w", err)
		}
	}

	return nil
}

func encodeSliceCSV[T any](
	w io.Writer,
	header []string,
	items []T,
	rowFn func(T) []string,
) error {
	rows := make([][]string, 0, len(items)+1)
	rows = append(rows, header)

	for _, item := range items {
		rows = append(rows, rowFn(item))
	}

	cw := csv.NewWriter(w)
	if err := cw.WriteAll(rows); err != nil {
		return fmt.Errorf("write csv slice: %w", err)
	}

	return nil
}

func optStringValue(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func encodeTransactionsSlice(w io.Writer, format SliceFormat, in []domain.Transaction) error {
	dtos := transactionsToDTO(in)
	header := []string{
		"id", "account_id", "statement_id", colBatchID, "posted_date",
		"raw_description", "display_description", "amount", "running_balance",
		"flow_type_id", "merchant_group_id", "bucket_id", "dedupe_fingerprint",
		"overridden_fields", colCreatedAt, colUpdatedAt,
	}

	return encodeSliceByFormat(w, format, dtos, header, func(t TransactionDTO) []string {
		return []string{
			t.ID, t.AccountID, t.StatementID, t.BatchID, t.PostedDate,
			t.RawDescription, t.DisplayDescription, t.Amount, optStringValue(t.RunningBalance),
			t.FlowTypeID, t.MerchantGroupID, t.BucketID, t.DedupeFingerprint,
			strings.Join(t.OverriddenFields, ","), t.CreatedAt, t.UpdatedAt,
		}
	})
}

func encodeAccountsSlice(w io.Writer, format SliceFormat, in []domain.Account) error {
	dtos := accountsToDTO(in)
	header := []string{
		"id", "institution", "name", "mask_last4", "account_group", "tax_bucket",
		"rate_type", "annual_rate_pct", "fee_pct", "monthly_contrib", "current_balance",
		"archived", colCreatedAt, colUpdatedAt,
	}

	return encodeSliceByFormat(w, format, dtos, header, func(a AccountDTO) []string {
		return []string{
			a.ID, a.Institution, a.Name, a.MaskLast4, a.AccountGroup, a.TaxBucket,
			a.RateType, a.AnnualRatePct, a.FeePct, a.MonthlyContrib, a.CurrentBalance,
			strconv.FormatBool(a.Archived), a.CreatedAt, a.UpdatedAt,
		}
	})
}

func encodePayStubsSlice(w io.Writer, format SliceFormat, in []domain.PayStub) error {
	dtos := payStubsToDTO(in)
	header := []string{
		"id", colBatchID, "pay_date", "source", "stub_type", "status",
		"gross", "pre_tax", "fed", "state", "ss", "med", "net",
		"dedupe_fingerprint", "overridden_fields", colCreatedAt, colUpdatedAt,
	}

	return encodeSliceByFormat(w, format, dtos, header, func(p PayStubDTO) []string {
		return []string{
			p.ID, p.BatchID, p.PayDate, p.Source, p.StubType, p.Status,
			p.Gross, p.PreTax, p.Fed, p.State, p.SS, p.Med, p.Net,
			p.DedupeFingerprint, strings.Join(p.OverriddenFields, ","), p.CreatedAt, p.UpdatedAt,
		}
	})
}

func encodeStatementsSlice(w io.Writer, format SliceFormat, in []domain.Statement) error {
	dtos := statementsToDTO(in)
	header := []string{
		"id", "account_id", colBatchID, "period_start", "period_end",
		"opening_balance", "closing_balance", "reconciled", colCreatedAt,
	}

	return encodeSliceByFormat(w, format, dtos, header, func(s StatementDTO) []string {
		return []string{
			s.ID, s.AccountID, s.BatchID, s.PeriodStart, s.PeriodEnd,
			optStringValue(s.OpeningBalance), optStringValue(s.ClosingBalance),
			strconv.FormatBool(s.Reconciled), s.CreatedAt,
		}
	})
}

func encodeBatchesSlice(w io.Writer, format SliceFormat, in []domain.ImportBatch) error {
	dtos := batchesToDTO(in)
	header := []string{
		"id", "state", "source_format", "schema_version", "artifact_sha256",
		"summary_json", colCreatedAt, "committed_at", "rolled_back_at",
	}

	return encodeSliceByFormat(w, format, dtos, header, func(b ImportBatchDTO) []string {
		return []string{
			b.ID, b.State, b.SourceFormat, strconv.Itoa(b.SchemaVersion), b.ArtifactSHA256,
			b.SummaryJSON, b.CreatedAt, b.CommittedAt, b.RolledBackAt,
		}
	})
}

func encodeAuditEventsSlice(w io.Writer, format SliceFormat, in []domain.AuditEvent) error {
	dtos := auditEventsToDTO(in)
	header := []string{
		"id", "entity_type", "entity_id", "field_name", "old_value",
		"new_value", "reason", "source", colBatchID, colCreatedAt,
	}

	return encodeSliceByFormat(w, format, dtos, header, func(e AuditEventDTO) []string {
		return []string{
			e.ID, e.EntityType, e.EntityID, e.FieldName, e.OldValue,
			e.NewValue, e.Reason, e.Source, e.BatchID, e.CreatedAt,
		}
	})
}
