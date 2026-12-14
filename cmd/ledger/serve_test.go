package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testRemoteToken(_ string) (string, bool) { return "synthetic-bearer-token", true }

func TestServeConfiguration(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")

	got, err := parseServeConfig([]string{"--vault", vault}, testRemoteToken)
	if err != nil || got.address != defaultServeAddress || got.token != "" {
		t.Fatalf("default server config: %+v, %v", got, err)
	}

	remote := []string{
		"--vault",
		vault,
		"--addr",
		"0.0.0.0:8420",
		"--allow-remote",
		"--tls-cert",
		"cert",
		"--tls-key",
		"key",
	}

	got, err = parseServeConfig(remote, testRemoteToken)
	if err != nil || got.token == "" || got.tlsCert != "cert" {
		t.Fatalf("remote server config: %+v, %v", got, err)
	}

	got, err = parseServeConfig(
		[]string{"--vault", vault, "--addr", "localhost:0"},
		testRemoteToken,
	)
	if err != nil || got.address != "127.0.0.1:0" {
		t.Fatalf("localhost server config: %+v, %v", got, err)
	}
}

func TestServeConfigurationRejectsUnsafeOptions(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		nil,
		{"--unknown"},
		{"--vault", "vault.db", "--addr", "no-port"},
		{"--vault", "vault.db", "--addr", "127.0.0.1:bad"},
		{"--vault", "vault.db", "--addr", ":8420"},
		{"--vault", "vault.db", "--addr", "0.0.0.0:8420", "--allow-remote"},
		{"--vault", "vault.db", "--tls-cert", "cert.pem"},
	} {
		if _, err := parseServeConfig(args, testRemoteToken); err == nil {
			t.Fatalf("accepted invalid configuration %v", args)
		}
	}
}

func TestOpenServeHandlerUsesStaticRootAndCSVProfiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")

	static := filepath.Join(dir, "static")
	if err := os.Mkdir(static, 0o700); err != nil {
		t.Fatal(err)
	}

	writeCLIWorkflowFile(t, filepath.Join(static, "index.html"), "<h1>PrivateLedger</h1>")

	h, closeHandler, err := openServeHandler(
		t.Context(),
		serveConfig{vault: vault, staticDir: static},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(closeHandler)

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://localhost/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK || w.Body.String() != "<h1>PrivateLedger</h1>" {
		t.Fatalf("static shell=%d %q", w.Code, w.Body)
	}

	if _, _, err = openServeHandler(
		t.Context(),
		serveConfig{vault: vault, staticDir: filepath.Join(dir, "missing")},
	); err == nil {
		t.Fatal("missing static root was accepted")
	}

	if _, _, err = openServeHandler(
		t.Context(),
		serveConfig{vault: static + "/index.html/vault.db"},
	); err == nil {
		t.Fatal("invalid vault path was accepted")
	}
}

func TestServeHTTPStopsAndReportsTLSSetupError(t *testing.T) {
	t.Parallel()

	var config net.ListenConfig

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	listener, err := config.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	stopped := make(chan error, 1)
	go func() { stopped <- serveHTTP(ctx, serveConfig{}, listener, http.NotFoundHandler()) }()

	cancel()

	select {
	case err = <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP server did not stop")
	}

	listener, err = config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}

	if err = serveHTTP(
		t.Context(),
		serveConfig{tlsCert: "missing", tlsKey: "missing"},
		listener,
		http.NotFoundHandler(),
	); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("TLS setup error=%v", err)
	}
}

func TestRunServeRejectsInvalidConfigAndAddressInUse(t *testing.T) {
	t.Parallel()

	if err := runServe(t.Context(), formatTable, nil, io.Discard); !errors.Is(err, errMissingFlag) {
		t.Fatalf("missing vault error=%v", err)
	}

	var config net.ListenConfig

	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = listener.Close() }()

	vault := filepath.Join(t.TempDir(), "vault.db")
	if err = runServe(t.Context(), formatTable, []string{
		"--vault", vault, "--addr", listener.Addr().String(),
		"--static-dir", filepath.Join(t.TempDir(), "missing"),
	}, io.Discard); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing static directory error=%v", err)
	}

	if err = runServe(
		t.Context(),
		formatTable,
		[]string{"--vault", vault, "--addr", listener.Addr().String()},
		io.Discard,
	); err == nil {
		t.Fatal("serve bound an occupied address")
	}
}

func TestRunServeRespondsAndShutsDown(t *testing.T) {
	t.Parallel()

	var config net.ListenConfig

	reservation, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	addr := reservation.Addr().String()
	if err = reservation.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	vault := filepath.Join(t.TempDir(), "vault.db")

	stopped := make(chan error, 1)
	go func() {
		stopped <- runServe(ctx, formatTable, []string{"--vault", vault, "--addr", addr}, io.Discard)
	}()

	waitForLedgerHealth(ctx, t, addr, stopped)
	cancel()

	if err = <-stopped; err != nil {
		t.Fatal(err)
	}
}

func waitForLedgerHealth(ctx context.Context, t *testing.T, addr string, stopped <-chan error) {
	t.Helper()

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		"http://"+addr+"/api/v1/health",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for ctx.Err() == nil {
		response, requestErr := http.DefaultClient.Do(request)
		if requestErr == nil {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}

			if response.StatusCode == http.StatusOK {
				return
			}
		}

		select {
		case serveErr := <-stopped:
			t.Fatalf("ledger stopped before becoming healthy: %v", serveErr)
		case <-ticker.C:
		}
	}

	t.Fatalf("ledger health unavailable: %v", ctx.Err())
}

func TestServeCSVControllerFactory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "vault.db")
	profile := []byte(`{
		"account":{"institution":"Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`)

	if _, err := openCSVController(t.Context(), path, []byte("invalid")); err == nil {
		t.Fatal("factory accepted an invalid profile")
	}

	blocked := filepath.Join(dir, "file")
	writeCLIWorkflowFile(t, blocked, "regular file")

	if _, err := openCSVController(
		t.Context(),
		filepath.Join(blocked, "vault.db"),
		profile,
	); err == nil {
		t.Fatal("factory accepted an invalid vault path")
	}

	h, cleanup, err := openServeHandler(t.Context(), serveConfig{vault: path})
	if err != nil {
		t.Fatal(err)
	}

	defer cleanup()

	body := fmt.Sprintf(
		`{"filename":"input.csv","format":"csv","contents":"Date,Desc,Amt\n2026-01-01,Pay,10.00\n","profile":%s}`,
		profile,
	)
	r := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"http://localhost/api/v1/import/diff",
		strings.NewReader(body),
	)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("CSV diff=%d %s", w.Code, w.Body)
	}
}

func TestServerTimeouts(t *testing.T) {
	t.Parallel()

	server := newServeHTTPServer(http.NotFoundHandler())
	if server.ReadHeaderTimeout != 5*time.Second || server.ReadTimeout != 30*time.Second ||
		server.IdleTimeout != time.Minute || server.WriteTimeout != time.Minute {
		t.Fatalf("unexpected server timeouts: header=%v read=%v idle=%v write=%v",
			server.ReadHeaderTimeout, server.ReadTimeout, server.IdleTimeout, server.WriteTimeout)
	}
}

func TestServeExplicitLocalAddresses(t *testing.T) {
	t.Parallel()

	for _, address := range []string{"0.0.0.0:8420", "example.test:8088", "[::1]:9443"} {
		cfg, err := parseServeConfig(
			[]string{"--vault", "vault.db", "--addr", address},
			testRemoteToken,
		)
		if err != nil || cfg.address != address || cfg.token != "" {
			t.Fatalf("local address %q: %+v, %v", address, cfg, err)
		}
	}
}
