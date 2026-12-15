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

| Browser workflow | Evidence |
| --- | --- |
| Empty vault | Invalid input and duplicates cannot commit. A mapped CSV survives container replacement and privacy stays enabled. |
| Income | Check grouped currency, payroll totals and projections. A long paycheck label stays within the panel at desktop and mobile widths. |
| Large history | Verify 50-row pages, first and last records, account filters, privacy and bounded editor options with 8,257 purchases. |
| Market changes | Reconcile a statement with market movement and replay same-day purchases three times after a restart. |
| Edits | Saved values, override reset, integrity, replay, backup digest, cancelled and forced rollback are checked through the UI. |
| Account rates | Correct invalid input, fill November through December and replace December alone. Check both downloaded schedules. |
| Payroll | Correct a paycheck and apply a baseline. Check both years, monthly pay, bonus and browser history. |
| Long histories | Inspect 101 months, select a point and check privacy. Verify account identity and layout at desktop and mobile widths. |
| Income outlook | Compare projected, mixed and actual years. Verify the full actual year displays recorded totals once. |
| Data review | Page through batches and taxonomy, filter across pages, clear an empty search and verify integrity and replay summaries. |
| Categorization | Create a flow type, bucket, merchant group and prefix rule. Check matching and unrelated purchases. |

The editor cases in `editors.spec.js` reopen the vault in a fresh browser
session after container replacement. Run them alone with `npm test -- editors`.
The privacy case in `workflows.spec.js` keeps browser storage across restart.

Inspect the Playwright report and screenshots under `test-results/` before
rerunning. Unexpected browser errors fail the suite. After an interrupted
run, identify the exact `ledger-browser-<uuid>` in its log and confirm it
with `docker compose ls -a`. From the repository root, remove only that
test project with `docker compose -p ledger-browser-<uuid> down --volumes --rmi local`.
