package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type stubReplayReader struct {
	items []ledger.CommittedBatchArtifact
	err   error
}

func (s *stubReplayReader) ListCommittedBatchesWithArtifacts(
	_ context.Context,
) ([]ledger.CommittedBatchArtifact, error) {
	return s.items, s.err
}

func TestServiceListCommittedBatchesWithArtifacts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	baseRepo := &stubRepo{}
	rr := &stubReplayReader{
		items: []ledger.CommittedBatchArtifact{
			{
				Batch:    domain.ImportBatch{ID: "b-1", State: domain.BatchStateCommitted},
				Artifact: domain.RawArtifact{SHA256: "sha-1"},
			},
		},
	}

	svc, err := ledger.NewServiceBuilder().
		WithReader(baseRepo).
		WithWriter(baseRepo).
		WithReplayReader(rr).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	got, err := svc.ListCommittedBatchesWithArtifacts(ctx)
	if err != nil || len(got) != 1 || got[0].Batch.ID != "b-1" {
		t.Fatalf("ListCommittedBatchesWithArtifacts = (%+v, %v)", got, err)
	}

	boom := errors.New("replay read failed")
	rr.err = boom

	if _, err = svc.ListCommittedBatchesWithArtifacts(ctx); !errors.Is(err, boom) {
		t.Fatalf("expected boom error, got %v", err)
	}
}
