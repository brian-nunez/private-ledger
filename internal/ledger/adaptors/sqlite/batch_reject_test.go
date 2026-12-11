package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestRepositoryRejectBatchTransitionsAndPreservesArtifact(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)

	// Missing batch returns ErrNotFound.
	if _, err := repo.RejectBatch(ctx, "missing", "nope"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Stage a batch in verified state and reject it.
	if err := repo.StageBatch(ctx, domain.RawArtifact{
		SHA256:           "sha-reject-1",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "stmt.json",
		RawBytes:         []byte(`{"hello":"world"}`),
		CreatedAt:        "2026-11-30T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-rej-1",
		State:          domain.BatchStateVerified,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: "sha-reject-1",
		CreatedAt:      "2026-11-30T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	ev, err := repo.RejectBatch(ctx, "b-rej-1", "wrong month")
	if err != nil {
		t.Fatalf("RejectBatch: %v", err)
	}

	if ev.EntityType != "import_batch" || ev.EntityID != "b-rej-1" ||
		ev.OldValue != "verified" || ev.NewValue != "rejected" || ev.Reason != "wrong month" {
		t.Fatalf("unexpected audit event: %+v", ev)
	}

	// Linked raw_artifact is preserved and batch state is rejected.
	batch, artifact, err := repo.GetBatchWithArtifact(ctx, "b-rej-1")
	if err != nil || batch.State != domain.BatchStateRejected ||
		string(artifact.RawBytes) != `{"hello":"world"}` {
		t.Fatalf("GetBatchWithArtifact = (%+v, %+v, %v)", batch, artifact, err)
	}

	// Rejecting an already-rejected batch returns ErrInvalidTransition.
	if _, dupErr := repo.RejectBatch(
		ctx,
		"b-rej-1",
		"again",
	); !errors.Is(
		dupErr,
		domain.ErrInvalidTransition,
	) {
		t.Fatalf("expected ErrInvalidTransition, got %v", dupErr)
	}
}
