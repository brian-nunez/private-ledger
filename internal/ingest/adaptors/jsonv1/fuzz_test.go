package jsonv1_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
)

func FuzzDecodeJSONV1(f *testing.F) {
	f.Add([]byte(" \t\n"))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"schema_version":1,"unexpected":true}`))
	f.Add(
		[]byte(
			`{"schema_version":1,"payload_type":"account_snapshot","source":"s","payload":{"as_of_date":"2026-11-30","accounts":[]}}`,
		),
	)
	f.Add(
		[]byte(
			`{"schema_version":1,"payload_type":"pay_stubs","source":"s","payload":{"records":[]}}`,
		),
	)
	f.Add([]byte(`not json`))

	dec, err := jsonv1.NewDecoderBuilder().WithStrict(true).Build()
	if err != nil {
		f.Fatalf("Build decoder: %v", err)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		payload, decErr := dec.Decode(data, "fuzz.json")
		if (decErr == nil) != (payload != nil) {
			t.Fatalf("Decode returned payload=%t, error=%v", payload != nil, decErr)
		}
	})
}
