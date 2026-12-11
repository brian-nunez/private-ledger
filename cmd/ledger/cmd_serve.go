package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/httpapi"
)

const (
	defaultServeAddress = "127.0.0.1:8420"
	serveHeaderSeconds  = 5
	serveReadSeconds    = 30

	remoteTokenEnv = "LEDGER_REMOTE_TOKEN"
)

type serveConfig struct {
	address   string
	vault     string
	staticDir string
	token     string
	tlsCert   string
	tlsKey    string
}

func runServe(ctx context.Context, _ string, args []string, _ io.Writer) error {
	cfg, err := parseServeConfig(args, os.LookupEnv)
	if err != nil {
		return err
	}

	handler, closeHandler, err := openServeHandler(ctx, cfg)
	if err != nil {
		return err
	}

	defer closeHandler()

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	var listenConfig net.ListenConfig

	listener, err := listenConfig.Listen(ctx, "tcp", cfg.address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.address, err)
	}

	defer func() { _ = listener.Close() }()

	return serveHTTP(ctx, cfg, listener, handler)
}

func parseServeConfig(args []string, lookupEnv func(string) (string, bool)) (serveConfig, error) {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault:    true,
			"addr":       true,
			"static-dir": true,
			"tls-cert":   true,
			"tls-key":    true,
		},
		map[string]bool{"allow-remote": true},
	)
	if err != nil {
		return serveConfig{}, err
	}

	vault, err := requireVaultOnly(parsed)
	if err != nil {
		return serveConfig{}, err
	}

	address := cmp.Or(parsed.optionalValue("addr"), defaultServeAddress)

	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return serveConfig{}, fmt.Errorf("invalid --addr %q: %w", address, errUsage)
	}

	if _, err = strconv.ParseUint(port, 10, 16); err != nil {
		return serveConfig{}, fmt.Errorf("invalid --addr port: %w", errUsage)
	}

	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
		address = net.JoinHostPort(host, port)
	}

	ip, err := netip.ParseAddr(host)
	if err != nil {
		return serveConfig{}, fmt.Errorf("--addr requires a literal IP or localhost: %w", errUsage)
	}

	return authorizeServeConfig(parsed, address, vault, ip.Unmap().IsLoopback(), lookupEnv)
}

func authorizeServeConfig(
	parsed *parsedArgs, address, vault string, loopback bool, lookupEnv func(string) (string, bool),
) (serveConfig, error) {
	cfg := serveConfig{
		address:   address,
		vault:     vault,
		staticDir: parsed.optionalValue("static-dir"),
		token:     "",
		tlsCert:   parsed.optionalValue("tls-cert"),
		tlsKey:    parsed.optionalValue("tls-key"),
	}
	if loopback && !parsed.flagBool("allow-remote") {
		if (cfg.tlsCert == "") != (cfg.tlsKey == "") {
			return serveConfig{}, fmt.Errorf(
				"--tls-cert and --tls-key must be set together: %w",
				errUsage,
			)
		}

		return cfg, nil
	}

	if !parsed.flagBool("allow-remote") {
		return serveConfig{}, fmt.Errorf(
			"non-loopback --addr requires --allow-remote: %w",
			errUsage,
		)
	}

	token, ok := lookupEnv(remoteTokenEnv)
	if !ok || strings.TrimSpace(token) == "" || cfg.tlsCert == "" || cfg.tlsKey == "" {
		return serveConfig{}, fmt.Errorf(
			"--allow-remote requires %s, --tls-cert, and --tls-key: %w",
			remoteTokenEnv,
			errUsage,
		)
	}

	cfg.token = token

	return cfg, nil
}

func openServeHandler(ctx context.Context, cfg serveConfig) (http.Handler, func(), error) {
	ctrl, err := openController(ctx, cfg.vault)
	if err != nil {
		return nil, nil, err
	}

	static, closeStatic, err := openStaticHandler(cfg.staticDir)
	if err != nil {
		_ = ctrl.Close()

		return nil, nil, err
	}

	handler := httpapi.New(ctrl, httpapi.Options{
		RemoteToken: cfg.token,
		Static:      static,
		OpenCSV: func(ctx context.Context, raw []byte) (*controller.Controller, error) {
			return openCSVController(ctx, cfg.vault, raw)
		},
	})

	return handler, func() { closeStatic(); _ = ctrl.Close() }, nil
}

func openCSVController(
	ctx context.Context,
	path string,
	raw []byte,
) (*controller.Controller, error) {
	decoder, err := controller.NewCSVDecoderFromJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("prepare CSV import: %w", err)
	}

	ctrl, err := controller.NewBuilder().WithVaultPath(path).WithDecoder(decoder).Build(ctx)
	if err != nil {
		return nil, fmt.Errorf("open CSV vault: %w", err)
	}

	return ctrl, nil
}

func openStaticHandler(dir string) (http.Handler, func(), error) {
	if dir == "" {
		return nil, func() {}, nil
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("open static directory: %w", err)
	}

	return http.FileServer(http.FS(root.FS())), func() { _ = root.Close() }, nil
}

func serveHTTP(
	ctx context.Context,
	cfg serveConfig,
	listener net.Listener,
	handler http.Handler,
) error {
	server := newServeHTTPServer(handler)

	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()

	var err error
	if cfg.tlsCert != "" {
		err = server.ServeTLS(listener, cfg.tlsCert, cfg.tlsKey)
	} else {
		err = server.Serve(listener)
	}

	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve HTTP: %w", err)
	}

	return nil
}

func newServeHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: serveHeaderSeconds * time.Second,
		IdleTimeout:       time.Minute,
		ReadTimeout:       serveReadSeconds * time.Second,
		WriteTimeout:      time.Minute,
	}
}
