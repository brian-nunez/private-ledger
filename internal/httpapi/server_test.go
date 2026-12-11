package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/httpapi"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

func testHTTPController(t *testing.T) *controller.Controller {
	t.Helper()

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(t.TempDir(), "vault.db")).
		Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	return ctrl
}

func TestHTTPReadsAndExactMoney(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)

	statement, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.Import(t.Context(), statement, "statement.json"); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{}))
	t.Cleanup(server.Close)

	for _, route := range []string{
		"health", "vault/integrity", "vault/replay", "accounts", "transactions", "pay-stubs",
		"batches", "audit", "export", "taxonomy/flow-types", "taxonomy/buckets", "taxonomy/merchant-groups",
		"rules", "analytics/overview", "analytics/cashflow", "analytics/income", "analytics/projections", "income/periods",
	} {
		body := requestHTTP(
			t,
			server.Client(),
			http.MethodGet,
			server.URL+"/api/v1/"+route,
			"",
			http.StatusOK,
		)
		if !json.Valid(body) {
			t.Fatalf("%s returned invalid JSON: %s", route, body)
		}

		if route == "transactions" && (!bytes.Contains(body, []byte(`"cents":-567`)) ||
			!bytes.Contains(body, []byte(`"decimal":"-5.67"`)) ||
			!bytes.Contains(body, []byte(`"PostedDate":"2026-11-27"`))) {
			t.Fatalf("transaction values not encoded exactly: %s", body)
		}
	}
}

func TestHTTPRejectsWrongHostAndOrigin(t *testing.T) {
	t.Parallel()

	handler := httpapi.New(testHTTPController(t), httpapi.Options{})

	for _, tc := range []struct {
		host   string
		origin string
		url    string
		want   int
	}{
		{"external.example", "", "/api/v1/health", http.StatusForbidden},
		{"127.0.0.1:80", "http://evil.example", "/api/v1/rules/apply", http.StatusForbidden},
		{"127.0.0.1:80", "http://127.0.0.1:80", "/api/v1/rules/apply", http.StatusOK},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.url, nil)
		r.Host = tc.host
		r.Header.Set("Origin", tc.origin)

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)

		if w.Code != tc.want {
			t.Fatalf("host %q and origin %q: status=%d body=%s", tc.host, tc.origin, w.Code, w.Body)
		}
	}
}

func TestRemoteHTTPRequiresTLSAndToken(t *testing.T) {
	t.Parallel()

	handler := httpapi.New(
		testHTTPController(t),
		httpapi.Options{RemoteToken: "synthetic-test-token"},
	)
	plain := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/"+"health", nil)
	plain.Header.Set("Authorization", "Bearer synthetic-test-token")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, plain)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote authorization accepted plain HTTP: %d", rec.Code)
	}

	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)

	requestHTTP(
		t,
		server.Client(),
		http.MethodGet,
		server.URL+"/api/v1/"+"health",
		"",
		http.StatusUnauthorized,
	)

	r, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+"/api/v1/"+"health",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	r.Header.Set("Authorization", "Bearer synthetic-test-token")
	readHTTP(t, server.Client(), r, http.StatusOK)
}

func requestHTTP(
	t *testing.T,
	client *http.Client,
	method, target, body string,
	status int,
) []byte {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Content-Type", "application/json")

	return readHTTP(t, client, req, status)
}

func readHTTP(t *testing.T, client *http.Client, r *http.Request, status int) []byte {
	t.Helper()

	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = res.Body.Close() }()

	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf(
			"%s %s: status=%d want=%d body=%s err=%v",
			r.Method,
			r.URL,
			res.StatusCode,
			status,
			raw,
			err,
		)
	}

	return raw
}

const apiBaseForTests = "/api/v1/"

func TestHTTPQueryParsingAndStaticFallback(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)
	static := http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	)
	s := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{Static: static}))
	t.Cleanup(s.Close)

	requestHTTP(t, s.Client(), http.MethodGet, s.URL+"/", "", http.StatusNoContent)

	for _, route := range []string{
		"analytics/income?year=bad", "transactions?to=bad", "pay-stubs?year=no", "pay-stubs?month=no",
		"analytics/projections?year=no", "analytics/projections?month=no", "analytics/projections?years=no",
	} {
		requestHTTP(
			t,
			s.Client(),
			http.MethodGet,
			s.URL+apiBaseForTests+route,
			"",
			http.StatusBadRequest,
		)
	}

	requestHTTP(
		t,
		s.Client(),
		http.MethodGet,
		s.URL+apiBaseForTests+"transactions?from=2026-01-01&to=2026-12-31",
		"",
		http.StatusOK,
	)
	requestHTTP(t, s.Client(), http.MethodGet, s.URL+apiBaseForTests+"pay-stubs?year=2026&month=1",
		"", http.StatusOK)

	if err := ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	requestHTTP(
		t,
		s.Client(),
		http.MethodGet,
		s.URL+apiBaseForTests+"export",
		"",
		http.StatusInternalServerError,
	)
}

func TestHTTPOriginChecksCanonicalHTTPSAndRejectsMalformedOrigin(t *testing.T) {
	t.Parallel()

	handler := httpapi.New(testHTTPController(t), httpapi.Options{})
	for _, tc := range []struct {
		origin string
		status int
	}{
		{"https://localhost", http.StatusOK},
		{"https://localhost/bad", http.StatusForbidden},
		{"://", http.StatusForbidden},
	} {
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			"https://localhost/api/v1/rules/apply",
			nil,
		)
		req.Header.Set("Origin", tc.origin)

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != tc.status {
			t.Fatalf("origin %q: got %d want %d", tc.origin, w.Code, tc.status)
		}
	}
}

func TestHTTPExportIncludesOriginalBytesOnlyOnRequest(t *testing.T) {
	t.Parallel()

	ctrl := testHTTPController(t)

	statement, err := os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.Import(t.Context(), statement, "statement.json"); err != nil {
		t.Fatal(err)
	}

	s := httptest.NewServer(httpapi.New(ctrl, httpapi.Options{}))
	t.Cleanup(s.Close)

	encoded := []byte(base64.StdEncoding.EncodeToString(statement))

	for _, tc := range []struct {
		query string
		raw   bool
	}{
		{"", false},
		{"?include_raw=true", true},
	} {
		body := requestHTTP(
			t,
			s.Client(),
			http.MethodGet,
			s.URL+apiBaseForTests+"export"+tc.query,
			"",
			http.StatusOK,
		)
		if bytes.Contains(body, encoded) != tc.raw {
			t.Fatalf("unexpected raw bytes inclusion for query %q", tc.query)
		}
	}
}

func TestHTTPReadReturnsExpectedDataShape(t *testing.T) {
	t.Parallel()

	s := httptest.NewServer(httpapi.New(testHTTPController(t), httpapi.Options{}))
	t.Cleanup(s.Close)

	for _, tc := range []struct {
		route  string
		length int
	}{
		{"income/periods?year=2025", 0},
		{"analytics/projections?year=2026&month=1&years=2", 2},
	} {
		body := requestHTTP(
			t,
			s.Client(),
			http.MethodGet,
			s.URL+apiBaseForTests+tc.route,
			"",
			http.StatusOK,
		)

		var response struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(
			body,
			&response,
		); err != nil || response.Data == nil ||
			len(response.Data) != tc.length {
			t.Fatalf("unexpected response for %s: %s (%v)", tc.route, body, err)
		}
	}
}
