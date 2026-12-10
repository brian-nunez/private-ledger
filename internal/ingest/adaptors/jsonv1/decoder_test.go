package jsonv1_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", "v1", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}

func newStrictDecoder(t *testing.T) *jsonv1.Decoder {
	t.Helper()

	dec, err := jsonv1.NewDecoderBuilder().WithStrict(true).Build()
	if err != nil {
		t.Fatalf("Build strict decoder: %v", err)
	}

	return dec
}

func TestDecoderFormat(t *testing.T) {
	t.Parallel()

	var iface adaptors.Decoder = newStrictDecoder(t)
	if iface.Format() != jsonv1.FormatName {
		t.Fatalf("Format() = %q, want %q", iface.Format(), jsonv1.FormatName)
	}
}

func TestDecodeStatementFixture(t *testing.T) {
	t.Parallel()

	raw := readFixture(t, "statement.json")

	payload, err := newStrictDecoder(t).Decode(raw, "statement.json")
	if err != nil {
		t.Fatalf("Decode statement failed: %v", err)
	}

	if payload.PayloadType != domain.PayloadTypeStatement || payload.Statement == nil {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	if payload.ArtifactSHA256 != domain.SHA256Hex(raw) {
		t.Fatal("SHA256 mismatch")
	}

	stmt := payload.Statement
	if stmt.Account.Institution != "Amex" || stmt.Account.MaskLast4 != "7710" {
		t.Fatalf("unexpected account: %+v", stmt.Account)
	}

	if stmt.OpeningBalance == nil || *stmt.OpeningBalance != 1578460 {
		t.Fatalf("unexpected opening balance: %v", stmt.OpeningBalance)
	}

	if stmt.ClosingBalance == nil || *stmt.ClosingBalance != 1559433 {
		t.Fatalf("unexpected closing balance: %v", stmt.ClosingBalance)
	}

	if stmt.APYPct == nil || *stmt.APYPct != 10000 {
		t.Fatalf("unexpected apy_pct: %v", stmt.APYPct)
	}

	if len(stmt.Transactions) != 2 || stmt.Transactions[0].Amount != -18460 {
		t.Fatalf("unexpected transactions: %+v", stmt.Transactions)
	}
}

func TestDecodePayStubsFixture(t *testing.T) {
	t.Parallel()

	payload, err := newStrictDecoder(t).Decode(readFixture(t, "pay_stubs.json"), "pay_stubs.json")
	if err != nil {
		t.Fatalf("Decode pay_stubs failed: %v", err)
	}

	if payload.PayloadType != domain.PayloadTypePayStubs || payload.PayStubs == nil {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	if len(payload.PayStubs.Records) != 1 {
		t.Fatalf("records count = %d, want 1", len(payload.PayStubs.Records))
	}

	rec := payload.PayStubs.Records[0]
	if rec.Gross != 634615 || rec.Net != 396190 || rec.StubType != domain.StubTypePaycheck {
		t.Fatalf("unexpected pay stub record: %+v", rec)
	}
}

func TestDecodeAccountSnapshotFixture(t *testing.T) {
	t.Parallel()

	payload, err := newStrictDecoder(t).Decode(
		readFixture(t, "account_snapshot.json"),
		"account_snapshot.json",
	)
	if err != nil {
		t.Fatalf("Decode account_snapshot failed: %v", err)
	}

	if payload.PayloadType != domain.PayloadTypeAccountSnapshot || payload.AccountSnapshot == nil {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	if len(payload.AccountSnapshot.Accounts) != 1 {
		t.Fatalf("accounts count = %d, want 1", len(payload.AccountSnapshot.Accounts))
	}

	acc := payload.AccountSnapshot.Accounts[0]
	if acc.Balance != 5840000 || acc.AnnualRate != 34000 || acc.MonthlyContrib != 80000 {
		t.Fatalf("unexpected account snapshot entry: %+v", acc)
	}
}

func TestDecodeRejectsJSONFloatMoney(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "test",
		"payload": {
			"as_of_date": "2026-11-30",
			"accounts": [{
				"institution": "Amex",
				"name": "HYSA",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"balance": 58400.00
			}]
		}
	}`)

	if _, err := newStrictDecoder(
		t,
	).Decode(raw, "float.json"); !errors.Is(
		err,
		domain.ErrInvalidMoney,
	) {
		t.Fatalf("float money err = %v, want ErrInvalidMoney", err)
	}
}

func TestDecodeStrictVsPermissiveUnknownField(t *testing.T) {
	t.Parallel()

	permissiveDec, err := jsonv1.NewDecoderBuilder().WithStrict(false).Build()
	if err != nil {
		t.Fatalf("Build permissive failed: %v", err)
	}

	raw := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "test",
		"typo_field": true,
		"payload": {
			"as_of_date": "2026-11-30",
			"accounts": [{
				"institution": "Amex",
				"name": "HYSA",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"balance": "100.00"
			}]
		}
	}`)

	if _, strictErr := newStrictDecoder(t).Decode(raw, "unknown.json"); !errors.Is(
		strictErr,
		jsonv1.ErrInvalidJSON,
	) {
		t.Fatalf("strict unknown field err = %v, want ErrInvalidJSON", strictErr)
	}

	if _, permErr := permissiveDec.Decode(raw, "unknown.json"); permErr != nil {
		t.Fatalf("permissive mode should allow unknown field, got: %v", permErr)
	}
}

func TestDecodeRejectsUnsupportedSchemaVersion(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"schema_version": 99,
		"payload_type": "account_snapshot",
		"source": "test",
		"payload": {}
	}`)

	if _, err := newStrictDecoder(t).Decode(raw, "v99.json"); !errors.Is(
		err,
		domain.ErrUnsupportedSchemaVersion,
	) {
		t.Fatalf("v99 err = %v, want ErrUnsupportedSchemaVersion", err)
	}
}

func TestDecodeRunsMultiHopUpcaster(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(3)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion(3) failed: %v", err)
	}

	if regErr := reg.Register(1, func(raw map[string]any) (map[string]any, error) {
		out := maps.Clone(raw)
		out["source"] = "upcasted-from-v1"

		return out, nil
	}); regErr != nil {
		t.Fatalf("Register(1) failed: %v", regErr)
	}

	if regErr := reg.Register(2, func(raw map[string]any) (map[string]any, error) {
		out := maps.Clone(raw)
		out["source"] = "upcasted-to-v3"

		return out, nil
	}); regErr != nil {
		t.Fatalf("Register(2) failed: %v", regErr)
	}

	dec, decErr := jsonv1.NewDecoderBuilder().
		WithStrict(true).
		WithUpcasters(reg).
		Build()
	if decErr != nil {
		t.Fatalf("Build failed: %v", decErr)
	}

	payload, decodeErr := dec.Decode(readFixture(t, "account_snapshot.json"), "legacy-v1.json")
	if decodeErr != nil {
		t.Fatalf("Decode with upcasters failed: %v", decodeErr)
	}

	if payload.SchemaVersion != 3 || payload.Source != "upcasted-to-v3" {
		t.Fatalf(
			"unexpected upcasted payload: version=%d source=%q",
			payload.SchemaVersion,
			payload.Source,
		)
	}
}

func TestDecodeRejectsNullAndTrailingJSON(t *testing.T) {
	t.Parallel()

	dec := newStrictDecoder(t)

	if _, err := dec.Decode([]byte(`null`), "null.json"); !errors.Is(err, jsonv1.ErrInvalidJSON) {
		t.Fatalf("null json err = %v, want ErrInvalidJSON", err)
	}

	trailing := append(readFixture(t, "account_snapshot.json"), []byte(` {"extra": true}`)...)
	if _, err := dec.Decode(trailing, "trailing.json"); !errors.Is(err, jsonv1.ErrInvalidJSON) {
		t.Fatalf("trailing json err = %v, want ErrInvalidJSON", err)
	}
}

func TestDecodeEnvelopeValidationErrors(t *testing.T) {
	t.Parallel()

	dec, err := jsonv1.NewDecoderBuilder().WithUpcasters(nil).Build()
	if err != nil {
		t.Fatalf("Build with nil upcasters: %v", err)
	}

	cases := []struct {
		name    string
		raw     string
		wantErr error
	}{
		{
			name:    "empty input",
			raw:     "   \n\t ",
			wantErr: jsonv1.ErrInvalidJSON,
		},
		{name: "malformed JSON", raw: `{"schema_version":`, wantErr: jsonv1.ErrInvalidJSON},
		{name: "missing schema_version", raw: `{}`, wantErr: domain.ErrUnsupportedSchemaVersion},
		{
			name:    "schema_version non-integer type",
			raw:     `{"schema_version":"1","payload_type":"statement","source":"s","payload":{}}`,
			wantErr: domain.ErrUnsupportedSchemaVersion,
		},
		{
			name:    "schema_version float",
			raw:     `{"schema_version":1.5,"payload_type":"statement","source":"s","payload":{}}`,
			wantErr: domain.ErrUnsupportedSchemaVersion,
		},
		{
			name:    "schema_version zero",
			raw:     `{"schema_version":0,"payload_type":"statement","source":"s","payload":{}}`,
			wantErr: domain.ErrUnsupportedSchemaVersion,
		},
		{
			name:    "empty source",
			raw:     `{"schema_version":1,"payload_type":"statement","source":"  ","payload":{}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid exported_at",
			raw:     `{"schema_version":1,"payload_type":"statement","source":"s","exported_at":"not-rfc3339","payload":{}}`,
			wantErr: jsonv1.ErrInvalidJSON,
		},
		{
			name:    "missing payload",
			raw:     `{"schema_version":1,"payload_type":"statement","source":"s"}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid payload_type",
			raw:     `{"schema_version":1,"payload_type":"unknown","source":"s","payload":{}}`,
			wantErr: domain.ErrInvalidPayloadType,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, decErr := dec.Decode([]byte(tc.raw), tc.name+".json"); !errors.Is(
				decErr,
				tc.wantErr,
			) {
				t.Fatalf("Decode(%s) err = %v, want %v", tc.name, decErr, tc.wantErr)
			}
		})
	}
}

func TestDecodeUpcasterReturnsError(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(2)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion: %v", err)
	}

	boom := errors.New("upcast failed")

	if regErr := reg.Register(1, func(_ map[string]any) (map[string]any, error) {
		return nil, boom
	}); regErr != nil {
		t.Fatalf("Register: %v", regErr)
	}

	dec, buildErr := jsonv1.NewDecoderBuilder().WithUpcasters(reg).Build()
	if buildErr != nil {
		t.Fatalf("Build: %v", buildErr)
	}

	if _, decErr := dec.Decode(
		readFixture(t, "account_snapshot.json"),
		"legacy.json",
	); !errors.Is(decErr, boom) {
		t.Fatalf("expected %v, got %v", boom, decErr)
	}
}

func TestDecodeUpcasterReturnsUnmarshalableMap(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(2)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion: %v", err)
	}

	if regErr := reg.Register(1, func(raw map[string]any) (map[string]any, error) {
		out := maps.Clone(raw)
		out["bad"] = make(chan int)

		return out, nil
	}); regErr != nil {
		t.Fatalf("Register: %v", regErr)
	}

	dec, buildErr := jsonv1.NewDecoderBuilder().WithUpcasters(reg).Build()
	if buildErr != nil {
		t.Fatalf("Build: %v", buildErr)
	}

	if _, decErr := dec.Decode(
		readFixture(t, "account_snapshot.json"),
		"legacy.json",
	); decErr == nil {
		t.Fatal("expected marshal error for unmarshalable upcaster output")
	}
}

func TestDecodeStatementErrorsAndOptionalFields(t *testing.T) {
	t.Parallel()

	dec := newStrictDecoder(t)

	validNoAPY := `{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "test",
		"payload": {
			"account": {"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
			"period": {"start_date":"2026-11-01","end_date":"2026-11-30"},
			"transactions": []
		}
	}`

	got, err := dec.Decode([]byte(validNoAPY), "no-apy.json")
	if err != nil {
		t.Fatalf("Decode valid statement without apy_pct: %v", err)
	}

	if got.Statement.APYPct != nil {
		t.Fatalf("expected nil APYPct, got %v", *got.Statement.APYPct)
	}

	cases := []struct {
		name    string
		body    string
		wantErr error
	}{
		{
			name:    "invalid statement json",
			body:    `{"unknown_field": true}`,
			wantErr: jsonv1.ErrInvalidJSON,
		},
		{
			name:    "missing account",
			body:    `{"period":{"start_date":"2026-11-01","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "empty institution",
			body:    `{"account":{"institution":" ","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "empty name",
			body:    `{"account":{"institution":"Amex","name":" ","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid account_group",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"bad","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "invalid tax_bucket",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"bad"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "missing period",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing period start_date",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"end_date":"2026-11-30"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing period end_date",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01"}}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "tx missing posted_date",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"transactions":[{"description":"x","amount":"-1.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "tx empty description",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"transactions":[{"posted_date":"2026-11-10","description":" ","amount":"-1.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "tx missing amount",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"transactions":[{"posted_date":"2026-11-10","description":"x"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid money string",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"opening_balance":"not-money"}`,
			wantErr: domain.ErrInvalidMoney,
		},
		{
			name:    "non-string rate",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"apy_pct":4.25}`,
			wantErr: domain.ErrInvalidRate,
		},
		{
			name:    "invalid rate string",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-11-01","end_date":"2026-11-30"},"apy_pct":"bad"}`,
			wantErr: domain.ErrInvalidRate,
		},
		{
			name:    "non-string date",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":20261101,"end_date":"2026-11-30"}}`,
			wantErr: domain.ErrInvalidDate,
		},
		{
			name:    "invalid date string",
			body:    `{"account":{"institution":"Amex","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"period":{"start_date":"2026-99-99","end_date":"2026-11-30"}}`,
			wantErr: domain.ErrInvalidDate,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := `{"schema_version":1,"payload_type":"statement","source":"test","payload":` + tc.body + `}`
			if _, decErr := dec.Decode([]byte(raw), tc.name+".json"); !errors.Is(
				decErr,
				tc.wantErr,
			) {
				t.Fatalf("Decode(%s) err = %v, want %v", tc.name, decErr, tc.wantErr)
			}
		})
	}
}

func TestDecodePayStubsErrors(t *testing.T) {
	t.Parallel()

	dec := newStrictDecoder(t)

	cases := []struct {
		name    string
		body    string
		wantErr error
	}{
		{
			name:    "invalid json",
			body:    `{"unknown_field": true}`,
			wantErr: jsonv1.ErrInvalidJSON,
		},
		{
			name:    "missing pay_date",
			body:    `{"records":[{"source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "empty source",
			body:    `{"records":[{"pay_date":"2026-11-28","source":" ","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid stub_type",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"bad","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "invalid status",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"bad","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "missing gross",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing pre_tax",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing federal_tax",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","state_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing state_tax",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","social_security":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing social_security",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","medicare":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing medicare",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","net":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "missing net",
			body:    `{"records":[{"pay_date":"2026-11-28","source":"Acme","stub_type":"paycheck","status":"actual","gross":"10.00","pre_tax":"0","federal_tax":"0","state_tax":"0","social_security":"0","medicare":"0"}]}`,
			wantErr: domain.ErrEmptyField,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := `{"schema_version":1,"payload_type":"pay_stubs","source":"test","payload":` + tc.body + `}`
			if _, decErr := dec.Decode([]byte(raw), tc.name+".json"); !errors.Is(
				decErr,
				tc.wantErr,
			) {
				t.Fatalf("Decode(%s) err = %v, want %v", tc.name, decErr, tc.wantErr)
			}
		})
	}
}

func TestDecodeAccountSnapshotErrors(t *testing.T) {
	t.Parallel()

	dec := newStrictDecoder(t)

	cases := []struct {
		name    string
		body    string
		wantErr error
	}{
		{
			name:    "missing as_of_date",
			body:    `{"accounts":[]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "empty institution",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":" ","name":"HYSA","account_group":"cash","tax_bucket":"taxable","rate_type":"apy","balance":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "empty name",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":"Amex","name":" ","account_group":"cash","tax_bucket":"taxable","rate_type":"apy","balance":"10.00"}]}`,
			wantErr: domain.ErrEmptyField,
		},
		{
			name:    "invalid account_group",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":"Amex","name":"HYSA","account_group":"bad","tax_bucket":"taxable","rate_type":"apy","balance":"10.00"}]}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "invalid tax_bucket",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":"Amex","name":"HYSA","account_group":"cash","tax_bucket":"bad","rate_type":"apy","balance":"10.00"}]}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "invalid rate_type",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":"Amex","name":"HYSA","account_group":"cash","tax_bucket":"taxable","rate_type":"bad","balance":"10.00"}]}`,
			wantErr: domain.ErrInvalidEnum,
		},
		{
			name:    "missing balance",
			body:    `{"as_of_date":"2026-11-30","accounts":[{"institution":"Amex","name":"HYSA","account_group":"cash","tax_bucket":"taxable","rate_type":"apy"}]}`,
			wantErr: domain.ErrEmptyField,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := `{"schema_version":1,"payload_type":"account_snapshot","source":"test","payload":` + tc.body + `}`
			if _, decErr := dec.Decode([]byte(raw), tc.name+".json"); !errors.Is(
				decErr,
				tc.wantErr,
			) {
				t.Fatalf("Decode(%s) err = %v, want %v", tc.name, decErr, tc.wantErr)
			}
		})
	}
}
