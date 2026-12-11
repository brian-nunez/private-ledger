package sqlite_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestListCommittedBatchesWithArtifactsOrderAndFilter(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)

	// Insert two committed batches, one rejected, and one rolled_back.
	for _, item := range []struct {
		id, sha, state, committedAt string
	}{
		{"b-2", "sha-2", "committed", "2026-11-02T00:00:00Z"},
		{"b-1", "sha-1", "committed", "2026-11-01T00:00:00Z"},
		{"b-rej", "sha-3", "rejected", ""},
		{"b-rb", "sha-4", "rolled_back", "2026-11-03T00:00:00Z"},
	} {
		if err := repo.StageBatch(ctx, domain.RawArtifact{
			SHA256:           item.sha,
			SourceFormat:     "json_v1",
			SchemaVersion:    1,
			OriginalFilename: item.id + ".json",
			RawBytes:         []byte(`{}`),
			CreatedAt:        "2026-11-01T00:00:00Z",
		}, domain.ImportBatch{
			ID:             item.id,
			State:          domain.BatchStateName(item.state),
			SourceFormat:   "json_v1",
			SchemaVersion:  1,
			ArtifactSHA256: item.sha,
			CreatedAt:      "2026-11-01T00:00:00Z",
		}); err != nil {
			t.Fatalf("StageBatch %s: %v", item.id, err)
		}

		if item.committedAt != "" {
			if _, err := v.DB().ExecContext(
				ctx,
				`UPDATE import_batches SET committed_at = ? WHERE id = ?`,
				item.committedAt,
				item.id,
			); err != nil {
				t.Fatalf("set committed_at %s: %v", item.id, err)
			}
		}
	}

	got, err := repo.ListCommittedBatchesWithArtifacts(ctx)
	if err != nil {
		t.Fatalf("ListCommittedBatchesWithArtifacts: %v", err)
	}

	if len(got) != 2 || got[0].Batch.ID != "b-1" || got[1].Batch.ID != "b-2" {
		t.Fatalf("expected [b-1, b-2] in committed_at ASC order, got %+v", got)
	}

	// Closed vault returns error.
	_ = v.Close()

	if _, closeErr := repo.ListCommittedBatchesWithArtifacts(ctx); closeErr == nil {
		t.Fatal("expected error on closed vault")
	}
}
