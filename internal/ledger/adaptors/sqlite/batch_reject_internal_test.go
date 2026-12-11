package sqlite

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestRejectBatchSQLFailureBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Blocked UPDATE on import_batches.
	v1, r1 := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = v1.Close() })

	if err := r1.StageBatch(ctx, domain.RawArtifact{
		SHA256:           "sha-rej-fail-1",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "a.json",
		RawBytes:         []byte(`{}`),
		CreatedAt:        "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-rej-fail-1",
		State:          domain.BatchStateStaged,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: "sha-rej-fail-1",
		CreatedAt:      "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	if _, err := v1.DB().ExecContext(ctx, `
CREATE TRIGGER block_ib_upd BEFORE UPDATE ON import_batches
BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	if _, err := r1.RejectBatch(ctx, "b-rej-fail-1", "r"); err == nil {
		t.Fatal("expected blocked update error")
	}

	// Blocked INSERT on audit_events.
	v2, r2 := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = v2.Close() })

	if err := r2.StageBatch(ctx, domain.RawArtifact{
		SHA256:           "sha-rej-fail-2",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "b.json",
		RawBytes:         []byte(`{}`),
		CreatedAt:        "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-rej-fail-2",
		State:          domain.BatchStateStaged,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: "sha-rej-fail-2",
		CreatedAt:      "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	if _, err := v2.DB().ExecContext(ctx, `
CREATE TRIGGER block_ae_ins BEFORE INSERT ON audit_events
BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatalf("create audit trigger: %v", err)
	}

	if _, err := r2.RejectBatch(ctx, "b-rej-fail-2", "r"); err == nil {
		t.Fatal("expected blocked audit insert error")
	}
}

func TestScanCommittedBatchArtifactError(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, _ := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = v.Close() })

	if _, err := scanCommittedBatchArtifact(v.DB().QueryRowContext(ctx, `SELECT 1`)); err == nil {
		t.Fatal("expected scan error on column mismatch")
	}
}
