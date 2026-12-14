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

	if _, err := scanSnapshotChange(vScan.DB().QueryRowContext(ctx, "SELECT 1")); err == nil {
		t.Fatal("accepted incomplete snapshot change")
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
		"account_snapshot_changes",
		"contribution_caps",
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

func TestReadOverviewSnapshotIncludesOnlyCommittedChanges(t *testing.T) {
	t.Parallel()

	v, repo := openInternalSnapshotRepo(t)

	ctx := t.Context()
	if _, err := v.DB().ExecContext(ctx, `
INSERT INTO accounts (id, institution, name, account_group, tax_bucket, rate_type, created_at, updated_at)
VALUES ('acct', 'Bank', 'Checking', 'cash', 'taxable', 'apy', '', '');
INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
VALUES ('source', 'json_v1', 1, 'in.json', X'7B7D', '');
INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, created_at)
VALUES ('live', 'committed', 'json_v1', 1, 'source', ''),
       ('rolled-back', 'rolled_back', 'json_v1', 1, 'source', '');
INSERT INTO account_snapshot_changes (id, batch_id, account_id, action, new_balance_cents, created_at)
VALUES ('change', 'live', 'acct', 'created', 13100, ''),
       ('discarded', 'rolled-back', 'acct', 'updated', 22300, '');
`); err != nil {
		t.Fatal(err)
	}

	snap, err := repo.ReadVaultSnapshot(ctx, false)
	if err != nil || len(snap.AccountSnapshotChanges) != 2 ||
		snap.AccountSnapshotChanges[0].ID != "change" ||
		snap.AccountSnapshotChanges[0].NewBalance != 13100 ||
		snap.AccountSnapshotChanges[0].PreviousBalance != nil {
		t.Fatalf("unexpected snapshot history: %+v, %v", snap.AccountSnapshotChanges, err)
	}

	out, err := repo.ReadOverviewSnapshot(ctx)
	if err != nil || len(out.SnapshotBalances) != 1 || out.SnapshotBalances[0].Balance != 13100 {
		t.Fatalf("overview changes=%+v, %v", out.SnapshotBalances, err)
	}

	if _, err = scanSnapshotBalance(v.DB().QueryRowContext(ctx, "SELECT 1")); err == nil {
		t.Fatal("short snapshot row was accepted")
	}

	assertOverviewReadFailure(t, repo, "DROP TABLE account_snapshot_changes")
	assertOverviewReadFailure(t, repo, "DROP TABLE accounts")
}

func assertOverviewReadFailure(t *testing.T, repo *Repository, fixture string) {
	t.Helper()

	db, err := repo.db()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = db.ExecContext(t.Context(), fixture); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.ReadOverviewSnapshot(t.Context()); err == nil {
		t.Fatalf("read succeeded after %s", fixture)
	}
}
