package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type integrityErrConnector struct {
	driver.Connector

	rows driver.Rows
}

func (c integrityErrConnector) Connect(context.Context) (driver.Conn, error) {
	return integrityErrConn{rows: c.rows}, nil
}

type integrityErrConn struct {
	driver.Conn

	rows driver.Rows
}

func (c integrityErrConn) Close() error {
	return nil
}

func (c integrityErrConn) Begin() (driver.Tx, error) {
	return noopDriverTx{}, nil
}

type noopDriverTx struct{}

func (noopDriverTx) Commit() error   { return nil }
func (noopDriverTx) Rollback() error { return nil }

func (c integrityErrConn) QueryContext(
	context.Context,
	string,
	[]driver.NamedValue,
) (driver.Rows, error) {
	return c.rows, nil
}

type integrityErrRows struct {
	cols   []string
	data   [][]driver.Value
	idx    int
	endErr error
}

func (r *integrityErrRows) Columns() []string {
	return r.cols
}

func (r *integrityErrRows) Close() error {
	return nil
}

func (r *integrityErrRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return r.endErr
	}

	copy(dest, r.data[r.idx])
	r.idx++

	return nil
}

func TestIntegrityScanAndRowsErrBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("rows failed")

	// rows.Err() error branch.
	errDB := sql.OpenDB(integrityErrConnector{
		rows: &integrityErrRows{
			cols:   []string{"col"},
			endErr: boom,
		},
	})

	t.Cleanup(func() { _ = errDB.Close() })

	if err := scanIntegrityRows(ctx, errDB, "test", "SELECT 1", nil, func(rowScanner) error {
		return nil
	}); !errors.Is(err, boom) {
		t.Fatalf("expected rows.Err %v, got %v", boom, err)
	}

	// Scan error branches in each integrity checker using mismatched column types.
	badScanCases := []struct {
		name string
		cols []string
		row  []driver.Value
		fn   func(*sql.DB) error
	}{
		{
			name: "raw_artifacts",
			cols: []string{"sha256", "raw_bytes"},
			row:  []driver.Value{nil, nil},
			fn: func(db *sql.DB) error {
				return checkRawArtifactChecksums(ctx, db, &ledger.VaultIntegrityReport{})
			},
		},
		{
			name: "overrides",
			cols: []string{"id", "overridden_fields_json"},
			row:  []driver.Value{nil, nil},
			fn: func(db *sql.DB) error {
				return checkEntityOverrides(
					ctx,
					db,
					"SELECT 1",
					entityTransaction,
					ledger.ValidateEditableField,
					&ledger.VaultIntegrityReport{},
				)
			},
		},
		{
			name: "batches",
			cols: []string{"id", "state", "committed_at", "rolled_back_at", "child_rows"},
			row:  []driver.Value{nil, nil, nil, nil, "bad-int"},
			fn: func(db *sql.DB) error {
				return checkBatchLifecycleInvariants(ctx, db, &ledger.VaultIntegrityReport{})
			},
		},
		{
			name: "statements",
			cols: []string{"id", "opening", "closing", "tx_sum"},
			row:  []driver.Value{nil, "bad-int", "bad-int", "bad-int"},
			fn: func(db *sql.DB) error {
				return checkStatementPostImportDrift(ctx, db, &ledger.VaultIntegrityReport{})
			},
		},
	}

	for _, tc := range badScanCases {
		db := sql.OpenDB(integrityErrConnector{
			rows: &integrityErrRows{
				cols:   tc.cols,
				data:   [][]driver.Value{tc.row},
				endErr: boom,
			},
		})

		t.Cleanup(func() { _ = db.Close() })

		if err := tc.fn(db); err == nil {
			t.Errorf("%s: expected scan error, got nil", tc.name)
		}
	}
}
