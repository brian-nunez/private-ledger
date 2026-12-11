package ingest_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func TestPipelineDiffGetBatchDetailAndRejectBatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	store := &fakeBatchStore{
		loadedBatch: domain.ImportBatch{
			ID:             "b-1",
			State:          domain.BatchStateVerified,
			SourceFormat:   "json_v1",
			SchemaVersion:  1,
			ArtifactSHA256: "sha-1",
		},
		loadedArtifact: domain.RawArtifact{
			SHA256:           "sha-1",
			SourceFormat:     "json_v1",
			OriginalFilename: "test.json",
		},
		rejectEvent: domain.AuditEvent{
			ID:         "aud-rej-1",
			EntityType: "import_batch",
			EntityID:   "b-1",
		},
	}

	obs := &spyBatchObserver{}
	dec := &fakeDecoder{
		format: "json_v1",
		payload: &schema.ImportPayload{
			PayloadType: domain.PayloadTypePayStubs,
			PayStubs: &schema.PayStubsPayload{
				Records: []schema.PayStubRecord{
					{
						PayDate:  mustIngestDate(t, "2026-11-15"),
						Source:   "Acme",
						StubType: domain.StubTypePaycheck,
						Status:   domain.StubStatusActual,
						Gross:    100_000,
						Net:      100_000,
					},
				},
			},
		},
	}

	pipe, err := ingest.NewPipelineBuilder().
		WithDecoder(dec).
		WithStore(store).
		WithReader(&fakeReader{}).
		WithObserver(obs).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	// Diff succeeds.
	diff, err := pipe.Diff(ctx, "json_v1", []byte(`{}`), "test.json")
	if err != nil || !diff.CanCommit {
		t.Fatalf("Diff = (%+v, %v)", diff, err)
	}

	// GetBatchDetail succeeds.
	detail, err := pipe.GetBatchDetail(ctx, "b-1")
	if err != nil || detail.Batch.ID != "b-1" || detail.Artifact.SHA256 != "sha-1" {
		t.Fatalf("GetBatchDetail = (%+v, %v)", detail, err)
	}

	// RejectBatch succeeds and notifies observers.
	batch, ev, err := pipe.RejectBatch(ctx, "b-1", "duplicate export")
	if err != nil || batch.State != domain.BatchStateRejected || ev.ID != "aud-rej-1" {
		t.Fatalf("RejectBatch = (%+v, %+v, %v)", batch, ev, err)
	}

	if len(obs.events) != 1 || obs.events[0].ToState != domain.BatchStateRejected {
		t.Fatalf("expected 1 reject transition event, got %+v", obs.events)
	}
}

func TestPipelineDiffDetailAndRejectBatchErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")

	// Diff decode error & verify error.
	pipeErrReader, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{
			format: "json_v1",
			payload: &schema.ImportPayload{
				ArtifactSHA256: "sha-x",
				PayloadType:    domain.PayloadTypePayStubs,
			},
		}).
		WithStore(&fakeBatchStore{getBatchErr: boom}).
		WithReader(&fakeReader{err: boom}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, diffErr := pipeErrReader.Diff(ctx, "unknown", []byte(`{}`), "x.json"); !errors.Is(
		diffErr,
		ingest.ErrUnsupportedFormat,
	) {
		t.Fatalf("expected ErrUnsupportedFormat, got %v", diffErr)
	}

	if _, diffErr := pipeErrReader.Diff(
		ctx,
		"json_v1",
		[]byte(`{}`),
		"x.json",
	); !errors.Is(
		diffErr,
		boom,
	) {
		t.Fatalf("expected reader boom error, got %v", diffErr)
	}

	if _, detErr := pipeErrReader.GetBatchDetail(ctx, "b-1"); !errors.Is(detErr, boom) {
		t.Fatalf("expected GetBatchDetail boom error, got %v", detErr)
	}

	if _, _, rejErr := pipeErrReader.RejectBatch(ctx, "b-1", "r"); !errors.Is(rejErr, boom) {
		t.Fatalf("expected RejectBatch load boom error, got %v", rejErr)
	}

	// Invalid stored batch state in RejectBatch.
	pipeBadState := mustBuildRejectTestPipeline(t, &fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b-bad", State: domain.BatchStateName("bogus")},
	})

	if _, _, rejErr := pipeBadState.RejectBatch(
		ctx,
		"b-bad",
		"r",
	); !errors.Is(
		rejErr,
		domain.ErrInvalidState,
	) {
		t.Fatalf("expected ErrInvalidState, got %v", rejErr)
	}

	// Committed batch cannot be rejected.
	pipeCommitted := mustBuildRejectTestPipeline(t, &fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b-com", State: domain.BatchStateCommitted},
	})

	if _, _, rejErr := pipeCommitted.RejectBatch(
		ctx,
		"b-com",
		"r",
	); !errors.Is(
		rejErr,
		domain.ErrInvalidTransition,
	) {
		t.Fatalf("expected ErrInvalidTransition, got %v", rejErr)
	}

	// Store RejectBatch error propagates.
	pipeFailRej := mustBuildRejectTestPipeline(t, &fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b-v", State: domain.BatchStateVerified},
		rejectErr:   boom,
	})

	if _, _, rejErr := pipeFailRej.RejectBatch(ctx, "b-v", "r"); !errors.Is(rejErr, boom) {
		t.Fatalf("expected store reject error, got %v", rejErr)
	}
}

func mustBuildRejectTestPipeline(t *testing.T, store *fakeBatchStore) *ingest.Pipeline {
	t.Helper()

	pipe, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "json_v1"}).
		WithStore(store).
		WithReader(&fakeReader{}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	return pipe
}

func mustIngestDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", raw, err)
	}

	return d
}
