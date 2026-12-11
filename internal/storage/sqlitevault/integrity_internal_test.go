package sqlitevault

import (
	"database/sql/driver"
	"errors"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestVaultCheckIntegrityHealthy(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "vault.db")

	unopened, err := NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = unopened.CheckIntegrity(ctx); !errors.Is(err, ErrVaultNotOpen) {
		t.Fatalf("unopened CheckIntegrity = %v, want ErrVaultNotOpen", err)
	}

	v, err := NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(ctx); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := v.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	report, err := v.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("healthy CheckIntegrity: %v", err)
	}

	if len(report.Errors) != 0 || len(report.ChecksRun) != 3 {
		t.Fatalf("unexpected healthy report: %+v", report)
	}
}

func TestVaultCheckIntegrityCorrupted(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "vault.db")

	v, err := NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(ctx); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := v.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	if _, err = v.DB().ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}

	if _, err = v.DB().ExecContext(
		ctx,
		`INSERT INTO merchant_groups (id, bucket_id, name) VALUES ('mg_bad', 'no_bucket', 'Bad')`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = v.DB().ExecContext(
		ctx,
		`UPDATE schema_migrations SET checksum = 'tampered' WHERE version = 1`,
	); err != nil {
		t.Fatal(err)
	}

	badReport, err := v.CheckIntegrity(ctx)
	if err != nil {
		t.Fatalf("corrupted CheckIntegrity: %v", err)
	}

	var sawFK, sawMig bool

	for _, issue := range badReport.Errors {
		if issue.Code == CodeForeignKeyViolation {
			sawFK = true
		}

		if issue.Code == CodeMigrationChecksumMismatch {
			sawMig = true
		}
	}

	if !sawFK || !sawMig {
		t.Fatalf("expected FK and migration checksum issues, got %+v", badReport.Errors)
	}
}

func TestVaultCheckIntegrityErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	makeVault := func(conn *backupQueryConn) *Vault {
		return &Vault{
			path:          ":memory:",
			migrationsFS:  embeddedMigrations,
			migrationsDir: defaultMigrationsDir,
			db:            openMockBackupDB(t, conn),
		}
	}

	// integrity_check query error.
	if _, err := makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "PRAGMA integrity_check",
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected integrity_check query error")
	}

	// integrity_check scan error.
	if _, err := makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{nil}},
			},
		},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected integrity_check scan error")
	}

	// integrity_check rows.Err error.
	if _, err := makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols:   []string{"integrity_check"},
				endErr: errVaultDriver,
			},
		},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected integrity_check rows.Err error")
	}

	// integrity_check non-ok message recorded in report.Errors.
	okFKAndMig := map[string]driver.Rows{
		"PRAGMA integrity_check": &staticRows{
			cols: []string{"integrity_check"},
			data: [][]driver.Value{{"corrupt page 7"}},
		},
		"PRAGMA foreign_key_check": &staticRows{cols: []string{"table", "rowid", "parent", "fkid"}},
		"SELECT version, checksum FROM schema_migrations ORDER BY version": &staticRows{
			cols: []string{"version", "checksum"},
		},
	}

	rep, err := makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL:     okFKAndMig,
	}).CheckIntegrity(ctx)
	if err != nil || len(rep.Errors) != 1 || rep.Errors[0].Code != CodeSQLiteIntegrity {
		t.Fatalf("expected CodeSQLiteIntegrity issue, got report=%+v err=%v", rep, err)
	}

	// foreign_key_check query, scan, and rows.Err errors.
	okIntegrity := &staticRows{
		cols: []string{"integrity_check"},
		data: [][]driver.Value{{"ok"}},
	}

	if _, err = makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "PRAGMA foreign_key_check",
		rowsBySQL:     map[string]driver.Rows{"PRAGMA integrity_check": okIntegrity},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected foreign_key_check query error")
	}

	if _, err = makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{"ok"}},
			},
			"PRAGMA foreign_key_check": &staticRows{
				cols: []string{"table", "rowid", "parent", "fkid"},
				data: [][]driver.Value{{nil, nil, nil, "bad-int"}},
			},
		},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected foreign_key_check scan error")
	}

	if _, err = makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{"ok"}},
			},
			"PRAGMA foreign_key_check": &staticRows{
				cols:   []string{"table", "rowid", "parent", "fkid"},
				endErr: errVaultDriver,
			},
		},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected foreign_key_check rows.Err error")
	}

	// migration load error & applied checksum query error.
	badMigVault := &Vault{
		path:          ":memory:",
		migrationsFS:  fstest.MapFS{},
		migrationsDir: "missing",
		db: openMockBackupDB(t, &backupQueryConn{
			vaultTestConn: &vaultTestConn{},
			rowsBySQL: map[string]driver.Rows{
				"PRAGMA integrity_check": &staticRows{
					cols: []string{"integrity_check"},
					data: [][]driver.Value{{"ok"}},
				},
				"PRAGMA foreign_key_check": &staticRows{
					cols: []string{"table", "rowid", "parent", "fkid"},
				},
			},
		}),
	}
	if _, err = badMigVault.CheckIntegrity(ctx); err == nil {
		t.Fatal("expected loadMigrations error")
	}

	if _, err = makeVault(&backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "SELECT version, checksum FROM schema_migrations ORDER BY version",
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{"ok"}},
			},
			"PRAGMA foreign_key_check": &staticRows{
				cols: []string{"table", "rowid", "parent", "fkid"},
			},
		},
	}).CheckIntegrity(ctx); err == nil {
		t.Fatal("expected loadAppliedChecksums error")
	}
}
