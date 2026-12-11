package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestWriteResultVerificationFailed(t *testing.T) {
	t.Parallel()

	w := httptest.NewRecorder()
	writeResult(w, http.StatusOK, nil, domain.ErrVerificationFailed)

	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", w.Code, w.Body)
	}
}

func TestResponseValueOmitsPrivateFields(t *testing.T) {
	t.Parallel()

	value := struct {
		Public  string
		private string
	}{Public: "visible", private: "hidden"}
	got := responseValue(value)

	fields, ok := got.(map[string]any)
	if !ok || len(fields) != 1 || fields["Public"] != "visible" {
		t.Fatalf("response=%v", got)
	}
}

type disconnectedWriter struct {
	*httptest.ResponseRecorder
}

func (w disconnectedWriter) Write(_ []byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestDisconnectedResponseWriter(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(t.TempDir(), "vault.db")).
		Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	handler := New(ctrl, Options{})

	for _, route := range []string{"/api/v1/health", "/api/v1/export"} {
		w := disconnectedWriter{ResponseRecorder: httptest.NewRecorder()}
		r := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"http://localhost"+route,
			nil,
		)
		handler.ServeHTTP(w, r)

		if w.Code != http.StatusOK || w.Body.Len() != 0 {
			t.Fatalf("%s status=%d body=%s", route, w.Code, w.Body)
		}
	}
}
