# PrivateLedger web interface

Build and test the frontend with Go and Node installed.

```sh
cd web
npm ci
npm test
npm run build
cd ..
go run ./cmd/ledger serve --vault ./ledger.db --static-dir ./web/dist
```

Open `http://127.0.0.1:8420`. The build renders the templ shell, uses templUI for controls, and compiles Tailwind locally. It does not require a CSS CDN at runtime.

Remote API clients can use `--allow-remote` with a TLS certificate and key passed through `--tls-cert` and `--tls-key`. The server also requires `LEDGER_REMOTE_TOKEN` and checks the bearer token on each request. The browser interface is designed for the default loopback listener.
