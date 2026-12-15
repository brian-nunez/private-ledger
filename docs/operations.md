# Operate PrivateLedger

## Start the vault

Install Docker with Compose v2. From the checkout root, pick a stable project
name and use it in every shell that manages this vault. For an existing
installation use its current name from `docker compose ls -a`. Changing the
name selects a different volume.

```sh
export COMPOSE_PROJECT_NAME=private-ledger
export LEDGER_PORT=8420
docker compose up --build -d --wait
docker compose port ledger 8420
```

Open [the local UI](http://127.0.0.1:8420) on the published port. Keep the
loopback binding and the Compose network private. Other containers on that
network can reach the unauthenticated listener. If a populated vault looks
empty, stop writes and verify the Docker context, project and mounted volume
before importing anything.

## Import once

In **Import**, choose a [v1 JSON file](schemas/import-v1.md) or a CSV and its mapping
profile. Preview the account, dates, amounts, duplicates and conflicts.
Confirm only the expected changes. Save the batch ID and compare the resulting
transactions with the source. If preview says “vault operation failed”, check
the JSON syntax and schema first. Never retry a timed-out commit blindly.

### Agent CLI

The image includes the CLI. Define this helper in a POSIX shell for the
running service. Paths passed to the CLI are inside the container.

```sh
ledger_cli() {
  command_name=$1
  shift
  docker compose exec -T ledger ledger --format json "$command_name" --vault /data/ledger.db "$@"
}
ledger_cli check
ledger_cli batches
```

Copy a statement using an unused filename. Restrict access to source files
and CLI output. The copy remains in the volume. Keep the input unchanged
between preview and staging.

```sh
docker compose exec -T ledger sh -c 'umask 077; set -C; cat > /data/input.json' < ./statement.json
ledger_cli diff /data/input.json
```

Require exit 0, `ok: true`, `data.can_commit: true` and the expected changes.
For CSV, copy both files and pass
`--input-format csv --profile /data/profile.json /data/input.csv` to both
`diff` and `stage` in place of the JSON path.

```sh
ledger_cli stage /data/input.json
```

Staging persists the artifact. Require `data.batch.state` to be `verified`,
compare `data.batch.artifact_sha256` with the source digest and review
`data.report`. Use the exact `data.batch.id` from this response.

```sh
batch='replace-with-reviewed-id'
ledger_cli commit --batch "$batch"
ledger_cli transactions --batch "$batch"
ledger_cli check
ledger_cli replay-verify
```

On failure, stop and inspect `batches` and the command error. Exit codes are
0 success, 1 operation error, 2 usage, 3 verification, 4 conflict and 5
missing record. Reject an unwanted staged batch with
`ledger_cli reject --batch "$batch" --reason "wrong statement"`. Before
reversing a committed import, back up and review the affected rows.
`ledger_cli rollback --batch "$batch"` stops on protected edits. Never
automate `--force`, which can remove manual overrides.

## Back up and verify

Use a fresh destination for every run. The following example uses
`safe.db` once. Choose a new name everywhere on subsequent runs.
Keep the host directory outside the checkout and on encrypted storage.

```sh
umask 077
mkdir -p "$HOME/ledger-backups"
ledger_cli backup --out /data/safe.db
docker compose cp ledger:/data/safe.db "$HOME/ledger-backups/safe.db"
shasum -a 256 "$HOME/ledger-backups/safe.db"
```

Compare the host digest to `data.sha256` from the backup response before
opening the copy. On Linux you can use `sha256sum`. Record the digest,
schema version, date and application revision separately. Keep a verified
copy off the Docker host. A volume-local backup cannot survive volume loss.
Never copy a live database file by itself or remove its WAL.

For an interchange file, use
`ledger_cli export --kind bundle --include-raw --out /data/export.json`.
Copy it out with `docker compose cp` and protect it like the original
statements. Omitting `--include-raw` excludes the original bytes. Restore
requires a SQLite backup. A JSON bundle cannot replace one.

## Restore offline

Restore replaces the target. First rehearse with a fresh Compose project
and an unused port. Start it as above and verify the project name. For a
real recovery, pause imports and preserve the current vault separately
before proceeding. Confirm the backup digest against your saved record.

With the service running, transfer a copy as the service user. The shell
refuses to overwrite an existing recovery file.

```sh
docker compose exec -T ledger sh -c 'umask 077; set -C; cat > /data/recovery.db' < "$HOME/ledger-backups/safe.db"
docker compose exec -T ledger sha256sum /data/recovery.db
```

Stop if the hashes differ. Close all CLI sessions and external SQLite tools
using either file. Stop the service and run each command only after the
previous one succeeds.

```sh
docker compose stop ledger
docker compose run --rm --no-deps ledger restore --vault /data/ledger.db --from /data/recovery.db
docker compose run --rm --no-deps ledger check --vault /data/ledger.db
```

Record the reported pre-restore safety backup path when replacing an existing
vault. Both parent directories must be writable for sibling locks. External
SQLite clients do not honor these locks. If restore reports a busy vault or
sidecars, keep it offline, identify open clients and preserve all files.
Never delete locks or sidecars to bypass a refusal.

```sh
docker compose up -d --wait
ledger_cli check
ledger_cli replay-verify
ledger_cli batches
```

Require `data.Healthy` and `data.Clean` to be true. Inspect warnings and
expected drift from manual edits. Compare batch IDs, transactions and
balances to your records before resuming imports. On discrepancies, stop
the service and retain both copies for investigation.

## Upgrade or recover a previous version

1. Pause writes. Record `git rev-parse HEAD`, the project name and port.
   Run the checks above and keep a verified off-volume backup.
2. Stop the service with `docker compose stop ledger`. Select the reviewed
   release in a clean checkout and keep the same Compose project name.
3. Run `docker compose up --build -d --wait`. Opening the vault can apply
   forward migrations. Repeat the post-restore checks before accepting writes.
4. If the upgrade fails, stop the service and retain the upgraded volume.
   Build the previous revision under a fresh project name and restore the
   pre-upgrade backup there. Never run older code against a migrated vault.
   Reconcile any writes made after the backup before switching projects.

`docker compose down` retains the volume. **Never use `down --volumes` on a
vault you need.**
