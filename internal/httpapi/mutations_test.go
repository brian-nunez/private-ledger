package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/httpapi"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestHTTPAccountTaxonomyIncomeAndRuleMutations(t *testing.T) {
	t.Parallel()

	s := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(s.Close)

	base, client := s.URL+"/api/v1/", s.Client()
	account := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"accounts",
		`{"value":{"Institution":"Bank","Name":"Savings","AccountGroup":"cash","TaxBucket":"taxable","RateType":"apy"},"reason":"test"}`,
		http.StatusCreated,
	)
	accountID := dataID(t, account)

	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPatch, "accounts/" + accountID, `{"field":"name","value":"Renamed","reason":"test"}`},
		{http.MethodPut, "accounts/" + accountID + "/archived", `{"archived":true,"reason":"test"}`},
		{http.MethodPut, "taxonomy/flow-types", `{"value":{"ID":"flow-test","Name":"Test Flow","Behavior":"neutral"}}`},
		{http.MethodDelete, "taxonomy/flow-types/flow-test", `{"reason":"test"}`},
		{http.MethodPut, "taxonomy/buckets", `{"value":{"ID":"bucket-test","Name":"Test Bucket"}}`},
		{http.MethodPut, "taxonomy/merchant-groups", `{"value":{"ID":"group-test","Name":"Test Group","BucketID":"bucket-test"}}`},
		{http.MethodDelete, "taxonomy/merchant-groups/group-test", `{"reason":"test"}`},
		{http.MethodDelete, "taxonomy/buckets/bucket-test", `{"reason":"test"}`},
		{http.MethodPut, "rules", `{"value":{"ID":"rule-test","Priority":10,"Pattern":"Market","MatchMode":"contains","FlowTypeID":"ft_expense","Enabled":true}}`},
		{http.MethodDelete, "rules/rule-test", `{"reason":"test"}`},
		{http.MethodPut, "income/baselines", `{"value":{"Year":2026,"BaseSalary":400000,"BonusMonth":12,"PaychecksPerYear":12}}`},
		{http.MethodPut, "income/contribution-caps", `{"value":{"Year":2026,"Label":"HSA","AccountID":"` + accountID + `","AnnualCap":450000}}`},
	} {
		requestHTTP(t, client, tc.method, base+tc.path, tc.body, http.StatusOK)
	}

	requestHTTP(
		t,
		client,
		http.MethodPatch,
		base+"income/periods",
		`{"year":2026,"month":1,"field":"pay_cents","value":"10000"}`,
		http.StatusNotFound,
	)
	requestHTTP(
		t,
		client,
		http.MethodPut,
		base+"income/periods/status",
		`{"year":2026,"month":1,"value":"actual"}`,
		http.StatusNotFound,
	)
	requestHTTP(t, client, http.MethodPost, base+"vault/backup",
		`{"destination":"`+t.TempDir()+`/backup.db"}`, http.StatusCreated)
}

func dataID(t *testing.T, payload []byte) string {
	t.Helper()

	var env struct {
		Data struct {
			ID string `json:"ID"`
		} `json:"data"`
	}

	if err := json.Unmarshal(payload, &env); err != nil || env.Data.ID == "" {
		t.Fatalf("missing entity ID: %v %s", err, payload)
	}

	return env.Data.ID
}

func TestHTTPTransactionAndPayStubOverrides(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)

	for _, name := range []string{"statement.json", "pay_stubs.json"} {
		raw, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/" + name)
		if err != nil {
			t.Fatal(err)
		}

		if _, err = ctrl.Import(t.Context(), raw, name); err != nil {
			t.Fatal(err)
		}
	}

	tx, err := ctrl.ListTransactions(t.Context())
	if err != nil || len(tx) == 0 {
		t.Fatalf("transactions=%+v, %v", tx, err)
	}

	pay, err := ctrl.ListPayStubs(t.Context(), ledger.PayStubFilter{})
	if err != nil || len(pay) == 0 {
		t.Fatalf("pay stubs=%+v, %v", pay, err)
	}

	s := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{}))
	t.Cleanup(s.Close)

	base, client := s.URL+"/api/v1/", s.Client()
	for _, tc := range []struct{ path, field, value string }{
		{"transactions/" + tx[0].ID, "display_description", "Pinned"},
		{"pay-stubs/" + pay[0].ID, "source", "Updated employer"},
	} {
		requestHTTP(
			t,
			client,
			http.MethodPatch,
			base+tc.path,
			`{"field":"`+tc.field+`","value":"`+tc.value+`"}`,
			http.StatusOK,
		)
		requestHTTP(
			t,
			client,
			http.MethodPost,
			base+tc.path+"/reset-override",
			`{"field":"`+tc.field+`"}`,
			http.StatusOK,
		)
	}
}
