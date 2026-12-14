package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// ReadOverviewSnapshot reads analytic inputs in one SQLite transaction.
func (r *Repository) ReadOverviewSnapshot(ctx context.Context) (ledger.OverviewSnapshot, error) {
	var out ledger.OverviewSnapshot

	err := r.withTx(ctx, "read overview snapshot", func(ctx context.Context, tx *sql.Tx) error {
		if err := readVaultSnapshotTx(ctx, tx, false, &out.VaultSnapshot); err != nil {
			return err
		}

		balances, err := readRows(ctx, tx, "snapshot balances", `
SELECT sc.account_id, sc.batch_id, sc.new_balance_cents, ra.raw_bytes
FROM account_snapshot_changes sc
JOIN import_batches b ON b.id = sc.batch_id
JOIN raw_artifacts ra ON ra.sha256 = b.artifact_sha256
WHERE b.state = 'committed'
ORDER BY b.committed_at, b.id, sc.account_id, sc.id`, scanSnapshotBalance)
		if err != nil {
			return err
		}

		out.SnapshotBalances = balances

		return nil
	})
	if err != nil {
		return ledger.OverviewSnapshot{}, err
	}

	return out, nil
}

func scanSnapshotBalance(row rowScanner) (ledger.SnapshotBalance, error) {
	var out ledger.SnapshotBalance

	if err := row.Scan(&out.AccountID, &out.BatchID, &out.Balance, &out.Raw); err != nil {
		return ledger.SnapshotBalance{}, fmt.Errorf("scan snapshot balance: %w", err)
	}

	return out, nil
}
