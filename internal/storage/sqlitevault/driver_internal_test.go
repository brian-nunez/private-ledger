package sqlitevault

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type vaultTestConnector struct {
	driver.Connector

	conn driver.Conn
}

func (c vaultTestConnector) Connect(context.Context) (driver.Conn, error) {
	return c.conn, nil
}

type vaultTestConn struct {
	driver.Conn

	closed   bool
	closeErr error
}

func (c *vaultTestConn) Close() error {
	c.closed = true

	return c.closeErr
}

type vaultTestExecConn struct {
	*vaultTestConn

	queries   []string
	failQuery string
}

func (c *vaultTestExecConn) ExecContext(
	_ context.Context,
	query string,
	_ []driver.NamedValue,
) (driver.Result, error) {
	c.queries = append(c.queries, query)
	if query == c.failQuery {
		return nil, errVaultDriver
	}

	return driver.RowsAffected(0), nil
}

func (c *vaultTestExecConn) QueryContext(
	context.Context,
	string,
	[]driver.NamedValue,
) (driver.Rows, error) {
	return vaultTestRows{}, nil
}

type vaultTestRows struct{}

func (vaultTestRows) Columns() []string {
	return []string{"version", "checksum"}
}

func (vaultTestRows) Close() error {
	return nil
}

func (vaultTestRows) Next([]driver.Value) error {
	return errVaultDriver
}

var errVaultDriver = errors.New("vault test driver error")

func FuzzParseMigrationVersion(f *testing.F) {
	f.Add(1, "initial", true)
	f.Add(0, "zero", true)
	f.Add(-1, "negative", true)
	f.Add(1, "", false)

	f.Fuzz(func(t *testing.T, version int, suffix string, separator bool) {
		filename := strconv.Itoa(version)
		if separator {
			filename += "_" + suffix
		}

		got, err := parseMigrationVersion(filename)
		if !separator || version <= 0 {
			if got != 0 || !errors.Is(err, ErrInvalidMigration) {
				t.Fatalf(
					"parseMigrationVersion(%q) = (%d, %v), want invalid version",
					filename,
					got,
					err,
				)
			}

			return
		}

		if got != version || err != nil {
			t.Fatalf(
				"parseMigrationVersion(%q) = (%d, %v), want (%d, nil)",
				filename,
				got,
				err,
				version,
			)
		}
	})
}

func TestPragmaConnectorClosesConnectionWithoutExecer(t *testing.T) {
	t.Parallel()

	conn := &vaultTestConn{}
	connector := &pragmaConnector{base: vaultTestConnector{conn: conn}}
	got, err := connector.Connect(t.Context())

	if got != nil || !errors.Is(err, ErrInvalidConfig) || !conn.closed {
		t.Fatalf("Connect = (%v, %v), closed = %t", got, err, conn.closed)
	}
}

func TestPragmaConnectorClosesAfterPragmaFailure(t *testing.T) {
	t.Parallel()

	const (
		foreignKeys = "PRAGMA foreign_keys = ON"
		busyTimeout = "PRAGMA busy_timeout = 42"
	)

	cases := []struct {
		name      string
		statement string
		queries   []string
	}{
		{"foreign keys", foreignKeys, []string{foreignKeys}},
		{"busy timeout", busyTimeout, []string{foreignKeys, busyTimeout}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			conn := &vaultTestExecConn{vaultTestConn: &vaultTestConn{}, failQuery: tc.statement}
			connector := &pragmaConnector{
				base:          vaultTestConnector{conn: conn},
				busyTimeoutMs: 42,
			}
			got, err := connector.Connect(t.Context())

			if got != nil || !errors.Is(err, errVaultDriver) || !conn.closed {
				t.Fatalf("Connect = (%v, %v), closed = %t", got, err, conn.closed)
			}

			if !slices.Equal(conn.queries, tc.queries) {
				t.Fatalf("executed %v, want %v", conn.queries, tc.queries)
			}
		})
	}
}

func TestVaultCloseReturnsDriverErrorAndClearsHandle(t *testing.T) {
	t.Parallel()

	conn := &vaultTestConn{closeErr: errVaultDriver}
	vault := &Vault{db: sql.OpenDB(vaultTestConnector{conn: conn})}

	if err := vault.DB().PingContext(t.Context()); err != nil {
		t.Fatalf("ping vault driver: %v", err)
	}

	if err := vault.Close(); !errors.Is(err, errVaultDriver) {
		t.Fatalf("Close = %v, want driver error", err)
	}

	if vault.DB() != nil || !conn.closed {
		t.Fatalf("Close left handle %v and driver closed = %t", vault.DB(), conn.closed)
	}
}

func TestVaultRequiresWALForFileBackedDatabase(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "vault.db")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatalf("create database: %v", err)
	}

	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatalf("open read-only database: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Errorf("close read-only database: %v", closeErr)
		}
	})

	vault := &Vault{path: dbPath}
	err = vault.configureDatabasePragmas(t.Context(), db)

	if err == nil || !strings.Contains(err.Error(), "enable WAL") {
		t.Fatalf("configureDatabasePragmas = %v, want WAL configuration error", err)
	}
}

func TestMigrationFailuresAtDatabaseBoundary(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		run  func(*Vault, context.Context, *sql.DB) error
		want string
	}{
		{"ensure", (*Vault).applyMigrations, "ensure schema_migrations table"},
		{
			"checkpoint",
			func(v *Vault, ctx context.Context, db *sql.DB) error {
				return v.createPreMigrationBackup(ctx, db, 1)
			},
			"checkpoint WAL before backup",
		},
		{
			"begin",
			func(_ *Vault, ctx context.Context, db *sql.DB) error {
				return applySingleMigration(ctx, db, migration{version: 1})
			},
			"begin migration 1 tx",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			db := openVaultTestDB(t, &vaultTestConn{})
			err := tc.run(&Vault{}, ctx, db)

			if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("migration error = %v, want %q wrapping cancellation", err, tc.want)
			}
		})
	}
}

func TestMigrationBackupFailsWhenOutputFileIsMissing(t *testing.T) {
	t.Parallel()

	backupDir := t.TempDir()
	vault := &Vault{path: filepath.Join(backupDir, "vault.db")}
	conn := &vaultTestExecConn{vaultTestConn: &vaultTestConn{}}
	db := openVaultTestDB(t, conn)
	err := vault.createPreMigrationBackup(t.Context(), db, 1)

	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "chmod vault backup") {
		t.Fatalf("backup error = %v, want missing output file error", err)
	}
}

func TestAppliedChecksumsReportsRowIterationFailure(t *testing.T) {
	t.Parallel()

	conn := &vaultTestExecConn{vaultTestConn: &vaultTestConn{}}
	db := openVaultTestDB(t, conn)
	got, err := loadAppliedChecksums(t.Context(), db)

	if got != nil || !errors.Is(err, errVaultDriver) {
		t.Fatalf("loadAppliedChecksums = (%v, %v), want nil and driver error", got, err)
	}
}

func openVaultTestDB(t *testing.T, conn driver.Conn) *sql.DB {
	t.Helper()

	db := sql.OpenDB(vaultTestConnector{conn: conn})

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	return db
}
