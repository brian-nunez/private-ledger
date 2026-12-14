package export_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/export"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type failingWriter struct {
	err error
}

func (f failingWriter) Write(_ []byte) (int, error) {
	return 0, f.err
}

func TestEncodeEmptySnapshotUsesEmptyArraysAndDefaultTimestamp(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if err := export.EncodeBundleV1(
		&buf,
		ledger.VaultSnapshot{},
		export.Options{},
	); err != nil {
		t.Fatalf("EncodeBundleV1: %v", err)
	}

	raw := buf.String()
	if strings.Contains(raw, ": null") {
		t.Fatalf("empty slices must serialize as [] never null:\n%s", raw)
	}

	bundle, snap, err := export.DecodeBundleV1(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("DecodeBundleV1: %v", err)
	}

	if bundle.SchemaVersion != export.BundleSchemaVersionV1 || bundle.ExportedAt == "" ||
		len(snap.Accounts) != 0 {
		t.Fatalf("unexpected decoded empty bundle: %+v", bundle)
	}
}

func TestEncodeAndDecodeErrors(t *testing.T) {
	t.Parallel()

	if err := export.EncodeBundleV1(
		nil,
		ledger.VaultSnapshot{},
		export.Options{},
	); !errors.Is(
		err,
		export.ErrInvalidBundle,
	) {
		t.Fatalf("nil writer err = %v, want ErrInvalidBundle", err)
	}

	ioErr := errors.New("disk full")
	if err := export.EncodeBundleV1(
		failingWriter{err: ioErr},
		ledger.VaultSnapshot{},
		export.Options{ExportedAt: "2026-12-01T00:00:00Z"},
	); !errors.Is(err, ioErr) {
		t.Fatalf("failing writer err = %v, want ioErr", err)
	}

	if _, _, err := export.DecodeBundleV1(nil); !errors.Is(err, export.ErrInvalidBundle) {
		t.Fatalf("nil reader err = %v, want ErrInvalidBundle", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"bad json", `{bad`},
		{"unknown field", `{"schema_version":1,"extra":true}`},
		{"trailing data", `{"schema_version":1}{}`},
		{"unsupported version", `{"schema_version":99}`},
		{
			"float money",
			`{"schema_version":1,"accounts":[{"id":"a1","account_group":"cash","tax_bucket":"taxable","rate_type":"apy","annual_rate_pct":"1.00","fee_pct":"0.00","monthly_contrib":"0.00","current_balance":123.45}]}`,
		},
		{
			"bad money string",
			`{"schema_version":1,"accounts":[{"id":"a1","account_group":"cash","tax_bucket":"taxable","rate_type":"apy","annual_rate_pct":"1.00","fee_pct":"0.00","monthly_contrib":"0.00","current_balance":"12.345"}]}`,
		},
		{
			"bad rate string",
			`{"schema_version":1,"accounts":[{"id":"a1","account_group":"cash","tax_bucket":"taxable","rate_type":"apy","annual_rate_pct":"bad","fee_pct":"0.00","monthly_contrib":"0.00","current_balance":"0.00"}]}`,
		},
		{
			"bad opt money",
			`{"schema_version":1,"statements":[{"id":"s1","period_start":"2026-11-01","period_end":"2026-11-30","opening_balance":"bad"}]}`,
		},
		{
			"bad date",
			`{"schema_version":1,"statements":[{"id":"s1","period_start":"not-a-date","period_end":"2026-11-30"}]}`,
		},
		{"bad enum", `{"schema_version":1,"flow_types":[{"id":"f1","name":"X","behavior":"bad"}]}`},
		{
			"multiple bad fields short-circuit",
			`{"schema_version":1,"statements":[{"id":"s1","period_start":"bad","period_end":"bad","opening_balance":"bad","closing_balance":"bad"}],"accounts":[{"id":"a1","account_group":"bad","tax_bucket":"bad","rate_type":"bad","annual_rate_pct":"bad","fee_pct":"bad","monthly_contrib":"bad","current_balance":"bad"}]}`,
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, _, err := export.DecodeBundleV1(strings.NewReader(tc.raw)); !errors.Is(
				err,
				export.ErrInvalidBundle,
			) {
				t.Fatalf("DecodeBundleV1(%s) err = %v, want ErrInvalidBundle", tc.name, err)
			}
		})
	}
}

func TestEncodeDeterministicByteForByte(t *testing.T) {
	t.Parallel()

	snap := ledger.VaultSnapshot{
		Accounts: []domain.Account{
			{
				ID:             "a-1",
				Institution:    "Chase",
				Name:           "Checking",
				AccountGroup:   domain.AccountGroupCash,
				TaxBucket:      domain.TaxBucketTaxable,
				RateType:       domain.RateTypeAPY,
				AnnualRate:     42_500,
				CurrentBalance: 123_456,
			},
		},
		Statements: []domain.Statement{
			{
				ID:             "st-1",
				AccountID:      "a-1",
				OpeningBalance: nil,
				ClosingBalance: nil,
			},
		},
	}
	opts := export.Options{
		IncludeRawArtifacts: false,
		ExportedAt:          "2026-12-01T12:00:00Z",
	}

	var b1, b2 bytes.Buffer
	if err := export.EncodeBundleV1(&b1, snap, opts); err != nil {
		t.Fatalf("Encode 1: %v", err)
	}

	if err := export.EncodeBundleV1(&b2, snap, opts); err != nil {
		t.Fatalf("Encode 2: %v", err)
	}

	if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
		t.Fatal("consecutive exports were not byte-for-byte identical")
	}
}

func TestDecodeRejectsChangedRawBytes(t *testing.T) {
	t.Parallel()

	const altered = `{"schema_version":1,"raw_artifacts":[{"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","raw_bytes":"YQ=="}]}`
	if _, _, err := export.DecodeBundleV1(
		strings.NewReader(altered),
	); !errors.Is(
		err,
		export.ErrInvalidBundle,
	) {
		t.Fatalf("changed raw bytes: %v", err)
	}
}

func TestOlderBundleWithoutSnapshotChanges(t *testing.T) {
	t.Parallel()

	const legacy = `{"schema_version":1,"accounts":[],"raw_artifacts":[{"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","raw_bytes":""}]}`

	_, snap, err := export.DecodeBundleV1(strings.NewReader(legacy))
	if err != nil || len(snap.AccountSnapshotChanges) != 0 || len(snap.RawArtifacts) != 1 {
		t.Fatalf("legacy decode: %+v, %v", snap, err)
	}
}

func TestInvalidSnapshotHistory(t *testing.T) {
	t.Parallel()

	for _, row := range []string{
		`{"action":"unknown","new_balance":"1.00"}`,
		`{"action":"updated","new_balance":"1.00","prev_fee_pct":"invalid"}`,
		`{"action":"created","new_balance":1.00}`,
	} {
		raw := `{"schema_version":1,"account_snapshot_changes":[` + row + `]}`
		if _, _, err := export.DecodeBundleV1(
			strings.NewReader(raw),
		); !errors.Is(
			err,
			export.ErrInvalidBundle,
		) {
			t.Fatalf("invalid history %s: %v", row, err)
		}
	}
}
