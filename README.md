# PrivateLedger

PrivateLedger is a local-first personal finance application centered around financial visibility, historical analysis, and data ownership. Instead of connecting directly to financial institutions, you manually import monthly financial statements and pay stubs to build a complete record of your finances over time.

## Run with Docker

See the [operations guide](docs/operations.md) for staged imports, agent commands, verified backups, offline restore and upgrades.

From the repository root, run the following command with Docker Compose.

```sh
docker compose up --build -d --wait
```

Open [PrivateLedger](http://127.0.0.1:8420). The image builds the Go CLI and the templ, templUI and Tailwind interface. Docker is the only host prerequisite. To publish a different port, run `LEDGER_PORT=9000 docker compose up -d --wait` and open [port 9000](http://127.0.0.1:9000).

Compose stores the SQLite vault and its sidecars in the named `vault` volume at `/data`. Use `docker compose down` to stop and remove the container while keeping the data. **Adding `--volumes` deletes the vault.** Keep the Compose project name stable so subsequent starts use the same volume.

For a standalone image without Compose, use the following commands. This example uses a separate named volume and starts with an empty vault on first use.

```sh
docker build -t private-ledger:local .
docker network create private-ledger-local  # once per Docker host
docker run --rm --name private-ledger --read-only --cap-drop ALL \
  --network private-ledger-local -p 127.0.0.1:8420:8420 \
  -v private-ledger-vault:/data private-ledger:local
```

The listener inside the image uses `--addr 0.0.0.0:8420`. Keep the published address on host loopback and the bridge private. Local mode has no login. Other containers on the same network can reach the listener. Never expose this port to a LAN or the internet. See [listener options](web/README.md) for authenticated remote API access.

## Product Philosophy

- **Ownership:** You retain full control of your financial records locally.
- **Independence:** No mandatory bank connections, AI providers, or cloud services. Optional converter skills can be used with your own AI tools to transform statements into PrivateLedger's standardized import format.
- **Understanding:** Charts, period comparisons, and drill-downs focused on understanding where money goes and how net worth evolves — not strict budgeting.

## Prototype & Captured Direction

See [docs/product-overview.md](docs/product-overview.md) for the full product overview and UX/domain decisions captured during the initial prototype spike.

The interactive throwaway UX prototype is preserved on the `spike/ux-prototype` branch (`prototype/index.html`) as a visual reference while keeping `main` clean for production architecture.

## Restore a vault offline

Stop all clients, including the web server, before restoring. Use the same paths for every client. Keep both directories writable and keep the sibling `.lock` files in place. PrivateLedger locks both paths until replacement finishes. A remaining lock file is normal after shutdown. Older clients, external SQLite tools and alternate hard links do not participate in this protocol.

```sh
ledger restore --from /backups/monthly.db --vault /data/ledger.db
ledger check --vault /data/ledger.db
```

If restore refuses a lock or SQLite sidecar, leave the files intact. Close the owning client cleanly before retrying. Keep the pre-restore safety copy until you have checked the restored data.

## Export compatibility

Version 1 JSON bundles now include `account_snapshot_changes` so reconstruction can preserve historical balances and rollback state. Update strict readers before loading new bundles. Older bundles remain readable, but missing history cannot be recovered from them. Re-export from the original vault to include it.

Use `--include-raw` with a bundle export to include source bytes. The decoder verifies each included artifact against its recorded SHA-256. This detects changed bytes, without authenticating the entire bundle. Use the SQLite backup and restore commands for operational recovery.
