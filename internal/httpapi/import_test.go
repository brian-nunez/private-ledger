package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"

	"github.com/brian-nunez/private-ledger/internal/httpapi"
)

func TestHTTPStagesCommitsAndRollsBackStatement(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(server.Close)

	raw, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	body, err := json.Marshal(
		map[string]string{"filename": "statement.json", "contents": string(raw)},
	)
	if err != nil {
		t.Fatal(err)
	}

	base := server.URL + "/api/v1/"
	client := server.Client()

	preview := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/diff",
		string(body),
		http.StatusOK,
	)
	if !bytes.Contains(preview, []byte(`"ToAdd":2`)) {
		t.Fatalf("unexpected diff: %s", preview)
	}

	staged := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/stage",
		string(body),
		http.StatusCreated,
	)
	id := httpBatchID(t, staged)

	requestHTTP(t, client, http.MethodPost, base+"batches/"+id+"/commit", "", http.StatusOK)
	requestHTTP(t, client, http.MethodPost, base+"import", string(body), http.StatusConflict)
	requestHTTP(t, client, http.MethodPost, base+"batches/"+id+"/rollback", "{}", http.StatusOK)

	out := requestHTTP(t, client, http.MethodGet, base+"transactions", "", http.StatusOK)
	if !bytes.Contains(out, []byte(`"data":[]`)) {
		t.Fatalf("rollback retained transactions: %s", out)
	}
}

func httpBatchID(t *testing.T, staged []byte) string {
	t.Helper()

	var response struct {
		Data struct {
			Batch struct {
				ID string `json:"ID"`
			} `json:"Batch"`
		} `json:"data"`
	}

	if err := json.Unmarshal(staged, &response); err != nil || response.Data.Batch.ID == "" {
		t.Fatalf("staged batch ID: %v, body=%s", err, staged)
	}

	return response.Data.Batch.ID
}

func TestHTTPValidatesBodiesAndLimitsImports(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(server.Close)

	base := server.URL + "/api/v1/"

	for _, body := range []string{"{", "{} {}", "null", `{"unrecognized":true}`} {
		requestHTTP(
			t,
			server.Client(),
			http.MethodPatch,
			base+"accounts/missing",
			body,
			http.StatusBadRequest,
		)
	}

	requestHTTP(
		t,
		server.Client(),
		http.MethodGet,
		base+"accounts/missing",
		"",
		http.StatusNotFound,
	)
	requestHTTP(
		t,
		server.Client(),
		http.MethodGet,
		base+"transactions?from=bad",
		"",
		http.StatusBadRequest,
	)
	requestHTTP(
		t,
		server.Client(),
		http.MethodPost,
		base+"import/stage",
		`{"filename":"test","contents":"`+
			strings.Repeat("a", 16<<20)+`"}`,
		http.StatusRequestEntityTooLarge,
	)
	requestHTTP(t, server.Client(), http.MethodPatch, base+"accounts/missing", `{"value":"`+
		strings.Repeat("a", 1<<20)+`"}`, http.StatusRequestEntityTooLarge)
}

func TestHTTPCSVProfilesAndBatchRejection(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)
	path := filepath.Join(t.TempDir(), "csv-vault.db")
	server := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{
		OpenCSV: func(ctx context.Context, raw []byte) (*controller.Controller, error) {
			dec, err := controller.NewCSVDecoderFromJSON(raw)
			if err != nil {
				return nil, err
			}

			return controller.NewBuilder().WithVaultPath(path).WithDecoder(dec).Build(ctx)
		},
	}))
	t.Cleanup(server.Close)

	base, client := server.URL+apiBaseForTests, server.Client()
	requestHTTP(t, client, http.MethodPost, base+"import/diff", "{}", http.StatusBadRequest)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/diff",
		`{"filename":"x","contents":"y","format":"bad"}`,
		http.StatusBadRequest,
	)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/diff",
		`{"filename":"x","contents":"y","format":"csv","profile":{}}`,
		http.StatusBadRequest,
	)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/diff",
		`{"filename":"x.csv","contents":"Date,Desc,Amt\n2026-01-01,Pay,1.00","format":"csv","profile":{"account":{"institution":"Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"Date","description":"Desc","amount":"Amt"}}}`,
		http.StatusOK,
	)

	raw, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	body, err := json.Marshal(
		map[string]string{"filename": "statement.json", "contents": string(raw)},
	)
	if err != nil {
		t.Fatal(err)
	}

	staged := requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"import/stage",
		string(body),
		http.StatusCreated,
	)
	id := httpBatchID(t, staged)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"batches/"+id+"/reject",
		`{"reason":"test"}`,
		http.StatusOK,
	)
	requestHTTP(
		t,
		client,
		http.MethodPost,
		base+"batches/missing/reject",
		"{}",
		http.StatusNotFound,
	)
}

func TestInvalidImportReturnsOneProblem(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(server.Close)

	for _, body := range []string{
		`{"filename":"bad.json","contents_base64":"!!"}`,
		`{"filename":"empty.json"}`,
		`{"filename":"ambiguous.json","contents":"a","contents_base64":"YQ=="}`,
		`{"contents":"a"}`,
	} {
		out := requestHTTP(
			t,
			server.Client(),
			http.MethodPost,
			server.URL+"/api/v1/imports/stage",
			body,
			http.StatusBadRequest,
		)

		var problem struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}

		if err := json.Unmarshal(
			out,
			&problem,
		); err != nil || problem.Error.Code != "invalid_import" ||
			problem.Error.Message == "" {
			t.Fatalf("expected one invalid_import error for %s, got %s (%v)", body, out, err)
		}
	}
}
