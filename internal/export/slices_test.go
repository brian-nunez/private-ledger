package export_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/export"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type failAfterNWriter struct {
	limit   int
	written int
	err     error
}

func (f *failAfterNWriter) Write(p []byte) (int, error) {
	if f.written >= f.limit {
		return 0, f.err
	}

	f.written += len(p)

	return len(p), nil
}

func TestValidateSliceRequestAndNilErrors(t *testing.T) {
	t.Parallel()

	d1 := mustExportDate(t, "2026-11-10")
	d2 := mustExportDate(t, "2026-11-01")

	if err := export.ValidateSliceRequest(export.SliceRequest{
		Kind:   export.SliceKind("bad"),
		Format: export.SliceFormatJSON,
	}); !errors.Is(err, export.ErrInvalidSliceRequest) {
		t.Fatalf("bad kind err = %v", err)
	}

	if err := export.ValidateSliceRequest(export.SliceRequest{
		Kind:   export.SliceKindTransactions,
		Format: export.SliceFormat("xml"),
	}); !errors.Is(err, export.ErrInvalidSliceRequest) {
		t.Fatalf("bad format err = %v", err)
	}

	if err := export.ValidateSliceRequest(export.SliceRequest{
		Kind:         export.SliceKindTransactions,
		Format:       export.SliceFormatJSON,
		Transactions: ledger.TransactionFilter{DateFrom: d1, DateTo: d2},
	}); !errors.Is(err, export.ErrInvalidSliceRequest) {
		t.Fatalf("dateFrom > dateTo err = %v", err)
	}

	if err := export.ValidateSliceRequest(export.SliceRequest{
		Kind:   export.SliceKindTransactions,
		Format: export.SliceFormatJSON,
	}); err != nil {
		t.Fatalf("valid request err = %v", err)
	}

	if err := export.EncodeSlice(
		nil,
		export.SliceFormatJSON,
		export.SliceData{Kind: export.SliceKindTransactions},
	); !errors.Is(
		err,
		export.ErrInvalidSliceRequest,
	) {
		t.Fatalf("nil writer err = %v", err)
	}

	var buf bytes.Buffer
	if err := export.EncodeSlice(
		&buf,
		export.SliceFormatJSON,
		export.SliceData{Kind: export.SliceKind("bad")},
	); !errors.Is(
		err,
		export.ErrInvalidSliceRequest,
	) {
		t.Fatalf("bad data kind err = %v", err)
	}

	if err := export.EncodeSlice(
		&buf,
		export.SliceFormat("xml"),
		export.SliceData{Kind: export.SliceKindTransactions},
	); !errors.Is(
		err,
		export.ErrInvalidSliceRequest,
	) {
		t.Fatalf("bad format err = %v", err)
	}
}

func TestEncodeSliceAllKindsAndFormats(t *testing.T) {
	t.Parallel()

	bal := domain.Money(500_000)
	sampleData := []export.SliceData{
		{
			Kind: export.SliceKindTransactions,
			Transactions: []domain.Transaction{
				{
					ID:                 "tx-1",
					AccountID:          "a-1",
					PostedDate:         mustExportDate(t, "2026-11-15"),
					RawDescription:     "COFFEE",
					DisplayDescription: "Coffee",
					Amount:             -450,
					RunningBalance:     &bal,
					OverriddenFields:   []string{"display_description"},
				},
			},
		},
		{
			Kind: export.SliceKindAccounts,
			Accounts: []domain.Account{{
				ID: "a-1", Institution: "Chase", Name: "Checking",
				AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable,
				RateType: domain.RateTypeAPY, AnnualRate: 42_500, CurrentBalance: 500_000,
			}},
		},
		{
			Kind: export.SliceKindPayStubs,
			PayStubs: []domain.PayStub{{
				ID: "ps-1", PayDate: mustExportDate(t, "2026-11-15"), Source: "Acme",
				StubType: domain.StubTypePaycheck, Status: domain.StubStatusActual,
				Gross: 500_000, Net: 400_000,
			}},
		},
		{
			Kind: export.SliceKindStatements,
			Statements: []domain.Statement{
				{
					ID:        "st-1",
					AccountID: "a-1",
					PeriodStart: mustExportDate(
						t,
						"2026-11-01",
					),
					PeriodEnd:      mustExportDate(t, "2026-11-30"),
					OpeningBalance: &bal,
					ClosingBalance: nil,
					Reconciled:     true,
				},
			},
		},
		{
			Kind: export.SliceKindBatches,
			Batches: []domain.ImportBatch{
				{
					ID:            "b-1",
					State:         domain.BatchStateCommitted,
					SourceFormat:  "json_v1",
					SchemaVersion: 1,
				},
			},
		},
		{
			Kind: export.SliceKindAuditEvents,
			AuditEvents: []domain.AuditEvent{{
				ID: "ae-1", EntityType: "transaction", EntityID: "tx-1",
				FieldName: "display_description", Source: domain.AuditSourceManual,
			}},
		},
	}

	for _, data := range sampleData {
		t.Run(string(data.Kind), func(t *testing.T) {
			t.Parallel()
			assertSliceEncodesAllFormats(t, data)
		})
	}
}

func assertSliceEncodesAllFormats(t *testing.T, data export.SliceData) {
	t.Helper()

	var jBuf bytes.Buffer
	if err := export.EncodeSlice(&jBuf, export.SliceFormatJSON, data); err != nil {
		t.Fatalf("JSON %s: %v", data.Kind, err)
	}

	var arr []map[string]any
	if err := json.Unmarshal(jBuf.Bytes(), &arr); err != nil || len(arr) != 1 {
		t.Fatalf("parse JSON %s: (%d, %v)", data.Kind, len(arr), err)
	}

	var nBuf bytes.Buffer
	if err := export.EncodeSlice(&nBuf, export.SliceFormatNDJSON, data); err != nil {
		t.Fatalf("NDJSON %s: %v", data.Kind, err)
	}

	if lines := strings.Split(strings.TrimSpace(nBuf.String()), "\n"); len(lines) != 1 {
		t.Fatalf("NDJSON %s lines = %d, want 1", data.Kind, len(lines))
	}

	var cBuf bytes.Buffer
	if err := export.EncodeSlice(&cBuf, export.SliceFormatCSV, data); err != nil {
		t.Fatalf("CSV %s: %v", data.Kind, err)
	}

	rows, err := csv.NewReader(&cBuf).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("CSV %s rows = (%d, %v), want 2", data.Kind, len(rows), err)
	}
}

func TestEncodeSliceEmptyAndWriterErrors(t *testing.T) {
	t.Parallel()

	empty := export.SliceData{Kind: export.SliceKindTransactions}

	var jBuf, nBuf, cBuf bytes.Buffer
	if err := export.EncodeSlice(
		&jBuf,
		export.SliceFormatJSON,
		empty,
	); err != nil ||
		strings.TrimSpace(jBuf.String()) != "[]" {
		t.Fatalf("empty JSON = (%q, %v), want []", jBuf.String(), err)
	}

	if err := export.EncodeSlice(
		&nBuf,
		export.SliceFormatNDJSON,
		empty,
	); err != nil ||
		nBuf.Len() != 0 {
		t.Fatalf("empty NDJSON = (%d bytes, %v), want 0", nBuf.Len(), err)
	}

	if err := export.EncodeSlice(&cBuf, export.SliceFormatCSV, empty); err != nil {
		t.Fatalf("empty CSV: %v", err)
	}

	rows, err := csv.NewReader(&cBuf).ReadAll()
	if err != nil || len(rows) != 1 {
		t.Fatalf("empty CSV rows = (%d, %v), want 1 header row", len(rows), err)
	}

	// Writer errors across json, ndjson, csv.
	ioErr := errors.New("write broken")
	one := export.SliceData{
		Kind:    export.SliceKindBatches,
		Batches: []domain.ImportBatch{{ID: "b-1", State: domain.BatchStateCommitted}},
	}

	if err = export.EncodeSlice(
		failingWriter{err: ioErr},
		export.SliceFormatJSON,
		one,
	); !errors.Is(
		err,
		ioErr,
	) {
		t.Fatalf("JSON writer err = %v", err)
	}

	if err = export.EncodeSlice(
		failingWriter{err: ioErr},
		export.SliceFormatNDJSON,
		one,
	); !errors.Is(
		err,
		ioErr,
	) {
		t.Fatalf("NDJSON writer err = %v", err)
	}

	if err = export.EncodeSlice(
		failingWriter{err: ioErr},
		export.SliceFormatCSV,
		one,
	); !errors.Is(
		err,
		ioErr,
	) {
		t.Fatalf("CSV flush writer err = %v", err)
	}

	// Large batch triggers csv.Writer internal buffer flush mid-Write for row error branch.
	big := export.SliceData{
		Kind:    export.SliceKindBatches,
		Batches: make([]domain.ImportBatch, 200),
	}
	for i := range big.Batches {
		big.Batches[i] = domain.ImportBatch{ID: strings.Repeat("x", 50)}
	}

	if err = export.EncodeSlice(
		&failAfterNWriter{limit: 100, err: ioErr},
		export.SliceFormatCSV,
		big,
	); !errors.Is(
		err,
		ioErr,
	) {
		t.Fatalf("CSV mid-write err = %v", err)
	}
}
