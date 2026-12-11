package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/httpapi"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestEditorImportsExactBytesAndRequiresExplicitRollbackOverride(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)
	server := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{}))
	t.Cleanup(server.Close)

	fixture, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	payload := makeEditorPayload(t, fixture)
	base, client := server.URL+"/api/v1/", server.Client()
	requestHTTP(t, client, http.MethodPost, base+"imports/diff", payload, http.StatusOK)
	staged := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"imports/stage",
		payload,
		http.StatusCreated,
	)
	id := httpBatchID(t, staged)
	requestHTTP(t, client, http.MethodPost, base+"imports/"+id+"/commit", "", http.StatusOK)

	transactions, err := ctrl.ListTransactions(t.Context())
	if err != nil || len(transactions) == 0 {
		t.Fatalf("transactions=%+v, %v", transactions, err)
	}

	requestHTTP(t, client, http.MethodPatch, base+"transactions/"+transactions[0].ID,
		`{"field":"display_description","value":"Pinned","reason":"test"}`, http.StatusOK)

	requestHTTP(
		t,
		client,
		http.MethodDelete,
		base+"transactions/"+transactions[0].ID+"/overrides/display_description",
		"",
		http.StatusOK,
	)
	requestHTTP(t, client, http.MethodPatch, base+"transactions/"+transactions[0].ID,
		`{"field":"display_description","value":"Pinned","reason":"test"}`, http.StatusOK)

	encoded := requestHTTP(
		t,
		client,
		http.MethodGet,
		base+"export?include_raw=true",
		"",
		http.StatusOK,
	)
	if !bytes.Contains(encoded, []byte(base64.StdEncoding.EncodeToString(fixture))) {
		t.Fatal("export omitted the original imported bytes")
	}

	rollback := base + "imports/" + id + "/rollback"

	conflict := requestHTTP(
		t,
		client,
		http.MethodPost,
		rollback,
		`{"force":false}`,
		http.StatusConflict,
	)
	if !bytes.Contains(conflict, []byte("manual_override_conflict")) {
		t.Fatalf("unexpected rollback response: %s", conflict)
	}

	requestHTTP(t, client, http.MethodPost, rollback, `{"force":true}`, http.StatusOK)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"imports/stage",
		`{"filename":"bad.json","contents_base64":"!!"}`,
		http.StatusBadRequest,
	)
}

func makeEditorPayload(t *testing.T, fixture []byte) string {
	t.Helper()

	payload, err := json.Marshal(map[string]string{
		"filename":        "statement.json",
		"contents_base64": base64.StdEncoding.EncodeToString(fixture),
	})
	if err != nil {
		t.Fatal(err)
	}

	return string(payload)
}

func TestEditorRejectedPaycheckEditLeavesPreviousAmounts(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)

	raw, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/pay_stubs.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.Import(t.Context(), raw, "pay.json"); err != nil {
		t.Fatal(err)
	}

	stubs, err := ctrl.ListPayStubs(t.Context(), ledger.PayStubFilter{})
	if err != nil || len(stubs) == 0 {
		t.Fatalf("pay stubs=%+v, %v", stubs, err)
	}

	s := stubs[0]
	server := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{}))
	t.Cleanup(server.Close)

	target := server.URL + "/api/v1/pay-stubs/" + s.ID
	payload := strings.Join([]string{
		`{"gross":"1","pre_tax":"0","federal":"0","state":"0",`,
		`"social_security":"0","medicare":"0","net":"0","reason":"bad edit"}`,
	}, "")
	requestHTTP(
		t,
		server.Client(),
		http.MethodPatch,
		target+"/amounts",
		payload,
		http.StatusUnprocessableEntity,
	)

	requestHTTP(
		t,
		server.Client(),
		http.MethodPatch,
		target+"/amounts",
		`{"gross":"bad"}`,
		http.StatusBadRequest,
	)

	after, err := ctrl.GetPayStub(t.Context(), s.ID)
	if err != nil || after.Net != s.Net || after.Gross != s.Gross {
		t.Fatalf("invalid edit changed pay stub: %+v, %v", after, err)
	}

	requestHTTP(
		t,
		server.Client(),
		http.MethodPatch,
		target+"/amounts",
		`{"gross":"100","pre_tax":"0","federal":"0","state":"0","social_security":"0","medicare":"0","net":"100"}`,
		http.StatusOK,
	)
	requestHTTP(
		t,
		server.Client(),
		http.MethodDelete,
		target+"/overrides/gross_cents",
		"",
		http.StatusOK,
	)
}

func TestEditorRateAndBaselineValidation(t *testing.T) {
	t.Parallel()

	s := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(s.Close)

	base, client := s.URL+"/api/v1/", s.Client()
	account := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"accounts",
		`{"value":{"Institution":"Bank","Name":"Savings","AccountGroup":"cash","TaxBucket":"taxable","RateType":"apy"}}`,
		http.StatusCreated,
	)
	id := dataID(t, account)

	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"accounts/" + id + "/rates", `{"year":2026,"month":1,"rate":"bad","contribution":"1.25"}`, http.StatusBadRequest},
		{"accounts/" + id + "/rates", `{"year":2026,"month":1,"rate":"4.1234","contribution":"bad"}`, http.StatusBadRequest},
		{"accounts/" + id + "/rates", `{"year":2026,"month":1,"rate":"4.1234","contribution":"1.25"}`, http.StatusOK},
		{"accounts/" + id + "/rates", `{"year":2026,"month":2,"rate":"4.2345","contribution":"2.34","fill_forward":true}`, http.StatusOK},
		{"accounts/missing/rates", `{"year":2026,"month":1,"rate":"4.1234","contribution":"1.25"}`, http.StatusNotFound},
		{"accounts/missing/rates", `{"year":2026,"month":1,"rate":"4.1234","contribution":"1.25","fill_forward":true}`, http.StatusNotFound},
		{"income/baselines/decimal", `{"salary":"bad"}`, http.StatusBadRequest},
		{"income/baselines/decimal", `{"salary":"100.00","bonus":"0","wage_cap":"0","pre_tax":"0"}`, http.StatusBadRequest},
		{"income/baselines/decimal", editorBaseline(0), http.StatusBadRequest},
		{"income/baselines/decimal", editorBaseline(12), http.StatusOK},
	} {
		requestHTTP(t, client, http.MethodPut, base+tc.path, tc.body, tc.status)
	}

	requestHTTP(t, client, http.MethodPost, base+"income/baselines/apply",
		`{"year":2026,"reason":"refresh projected income"}`, http.StatusOK)
}

func editorBaseline(paychecks int) string {
	return fmt.Sprintf(
		`{"year":2026,"salary":"40000.01","bonus":"0","bonus_month":12,"paychecks":%d,"federal":"9.8765","state":"1","social_security":"6.2","wage_cap":"170000","medicare":"1.45","pre_tax":"0"}`,
		paychecks,
	)
}
