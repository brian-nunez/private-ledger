package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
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

	after, err := ctrl.GetPayStub(t.Context(), s.ID)
	if err != nil || after.Net != s.Net || after.Gross != s.Gross {
		t.Fatalf("invalid edit changed pay stub: %+v, %v", after, err)
	}
}
