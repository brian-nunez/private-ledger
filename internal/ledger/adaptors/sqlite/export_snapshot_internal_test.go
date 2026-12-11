package sqlite

import "testing"

func TestReadVaultSnapshotErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Closed DB fails ReadVaultSnapshot.
	vClosed, rClosed := openInternalSnapshotRepo(t)
	_ = vClosed.Close()

	if _, err := rClosed.ReadVaultSnapshot(ctx, false); err == nil {
		t.Fatal("expected error on closed DB")
	}

	// Open DB with includeRawArtifacts=false succeeds and skips raw_artifacts.
	vScan, rScan := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = vScan.Close() })

	if snap, err := rScan.ReadVaultSnapshot(ctx, false); err != nil || len(snap.RawArtifacts) != 0 {
		t.Fatalf("ReadVaultSnapshot(false) = (%+v, %v)", snap, err)
	}

	if _, err := vScan.DB().ExecContext(
		ctx,
		`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
		 VALUES ('sha-1', 'json_v1', 1, 'a.json', X'7B7D', '2026-11-30T00:00:00Z')`,
	); err != nil {
		t.Fatalf("insert raw_artifact: %v", err)
	}

	if snap, err := rScan.ReadVaultSnapshot(ctx, true); err != nil || len(snap.RawArtifacts) != 1 {
		t.Fatalf("ReadVaultSnapshot(true) = (%+v, %v)", snap, err)
	}

	if _, err := scanRawArtifact(vScan.DB().QueryRowContext(ctx, `SELECT 1`)); err == nil {
		t.Fatal("expected scan error on scanRawArtifact")
	}
}

func TestReadVaultSnapshotDroppedTables(t *testing.T) {
	t.Parallel()

	// Dropping each table individually covers every error return in ReadVaultSnapshot.
	tables := []string{
		"accounts",
		"account_rate_schedules",
		"statements",
		"transactions",
		"pay_stubs",
		"income_baselines",
		"monthly_income_periods",
		"flow_types",
		"buckets",
		"merchant_groups",
		"categorization_rules",
		"import_batches",
		"audit_events",
		"raw_artifacts",
	}

	for _, tbl := range tables {
		t.Run("drop_"+tbl, func(t *testing.T) {
			t.Parallel()

			subCtx := t.Context()
			v, r := openInternalSnapshotRepo(t)
			t.Cleanup(func() { _ = v.Close() })

			if _, err := v.DB().ExecContext(subCtx, `PRAGMA foreign_keys = OFF`); err != nil {
				t.Fatalf("pragma fk off: %v", err)
			}

			if _, err := v.DB().ExecContext(subCtx, `DROP TABLE `+tbl); err != nil {
				t.Fatalf("drop %s: %v", tbl, err)
			}

			if _, err := r.ReadVaultSnapshot(subCtx, true); err == nil {
				t.Fatalf("expected error after dropping %s", tbl)
			}
		})
	}
}
