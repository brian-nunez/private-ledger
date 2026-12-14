// Package httpapi exposes controller operations over local HTTP.
package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

// Options sets the API's authentication and optional static handler.
type Options struct {
	RemoteToken string
	Static      http.Handler
	OpenCSV     func(context.Context, []byte) (*controller.Controller, error)
}

type server struct {
	controller *controller.Controller
	remote     bool
	tokenHash  [sha256.Size]byte
	openCSV    func(context.Context, []byte) (*controller.Controller, error)
}

// New constructs an HTTP handler. Without a token it accepts only loopback hosts.
func New(ctrl *controller.Controller, options Options) http.Handler {
	s := server{
		controller: ctrl,
		remote:     options.RemoteToken != "",
		tokenHash:  sha256.Sum256([]byte(options.RemoteToken)),
		openCSV:    options.OpenCSV,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	s.registerReads(mux)
	s.registerMutations(mux)

	if options.Static != nil {
		mux.Handle("GET /", options.Static)
	}

	return s.protect(mux)
}

func (s server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if s.remote {
			if !s.authorized(r) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeProblem(
					w,
					http.StatusUnauthorized,
					"unauthorized",
					"valid bearer token required",
				)

				return
			}
		} else if !loopbackHost(r.Host) {
			writeProblem(w, http.StatusForbidden, "forbidden_host", "loopback host required")

			return
		}

		if mutates(r.Method) && !sameOrigin(r) {
			writeProblem(
				w,
				http.StatusForbidden,
				"forbidden_origin",
				"mutation origin differs from the server",
			)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s server) authorized(r *http.Request) bool {
	if r.TLS == nil {
		return false
	}

	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	hash := sha256.Sum256([]byte(token))

	return ok && subtle.ConstantTimeCompare(hash[:], s.tokenHash[:]) == 1
}

func loopbackHost(authority string) bool {
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = strings.Trim(authority, "[]")
	}

	if strings.EqualFold(host, "localhost") {
		return true
	}

	addr, err := netip.ParseAddr(host)

	return err == nil && addr.Unmap().IsLoopback()
}

func mutates(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func sameOrigin(r *http.Request) bool {
	raw := r.Header.Get("Origin")
	if raw == "" {
		return r.Header.Get("Sec-Fetch-Site") != "cross-site"
	}

	origin, err := url.Parse(raw)
	if err != nil || origin.User != nil || origin.Path != "" || origin.RawQuery != "" ||
		origin.Fragment != "" {
		return false
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}

	return origin.Scheme == scheme && strings.EqualFold(origin.Host, r.Host)
}
