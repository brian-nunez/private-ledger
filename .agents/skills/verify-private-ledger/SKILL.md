---
name: verify-private-ledger
description: Verify the packaged UI against real SQLite vaults after changes to imports, reporting, editing, recovery or Docker.
---

Run from the repository root with Docker Compose v2 and Node 24.

```sh
cd tests/e2e
npm ci
npx playwright install chromium --only-shell
npm test
```

On a fresh Linux runner add `--with-deps` to the install command.
Use only synthetic inputs. Each case builds the image in a unique Compose
project, publishes an ephemeral loopback port and removes its own volume
and image in teardown. Never point these tests at an existing vault.

| Workflow in workflows.spec.js | Evidence |
| --- | --- |
| Empty vault | Invalid input and duplicates cannot commit. A mapped CSV survives container replacement and privacy stays enabled. |
| Income | Snapshot balance, paycheck and independently compounded projection match fixture amounts. |
| Edits | Saved values, override reset, integrity, replay, backup digest, cancelled and forced rollback are checked through the UI. |

Inspect the Playwright report and screenshots under `test-results/` before
rerunning. Unexpected browser errors fail the suite. After an interrupted
run, identify the exact `ledger-browser-<uuid>` in its log and confirm it
with `docker compose ls -a`. From the repository root, remove only that
test project with `docker compose -p ledger-browser-<uuid> down --volumes --rmi local`.
