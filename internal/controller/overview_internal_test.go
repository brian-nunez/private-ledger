package controller

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type overviewFixtureReader struct {
	data ledger.OverviewSnapshot
	err  error
}

func (r overviewFixtureReader) ReadOverviewSnapshot(
	_ context.Context,
) (ledger.OverviewSnapshot, error) {
	return r.data, r.err
}

func TestOverviewAnalyticsPropagatesInvalidInputs(t *testing.T) {
	t.Parallel()

	decoder, err := jsonv1.NewDecoderBuilder().Build()
	if err != nil {
		t.Fatal(err)
	}

	readErr := errors.New("read failed")
	controller := Controller{
		overviewReader:  overviewFixtureReader{err: readErr},
		snapshotDecoder: decoder,
	}

	if _, err = controller.GetOverviewAnalytics(t.Context(), 12); !errors.Is(err, readErr) {
		t.Fatalf("read error=%v", err)
	}

	controller.overviewReader = overviewFixtureReader{}

	if _, err = controller.GetOverviewAnalytics(
		t.Context(),
		11,
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("window error=%v", err)
	}

	for _, archive := range []domain.AuditEvent{
		{EntityType: "account", FieldName: "archived", CreatedAt: "bad-date"},
	} {
		controller.overviewReader = overviewFixtureReader{
			data: ledger.OverviewSnapshot{
				VaultSnapshot: ledger.VaultSnapshot{AuditEvents: []domain.AuditEvent{archive}},
			},
		}

		if _, err = controller.GetOverviewAnalytics(
			t.Context(),
			12,
		); !errors.Is(
			err,
			domain.ErrInvalidDate,
		) {
			t.Fatalf("archive error=%v", err)
		}
	}
}

func TestSnapshotObservationsRejectMissingSnapshotPayload(t *testing.T) {
	t.Parallel()

	decoder, err := jsonv1.NewDecoderBuilder().Build()
	if err != nil {
		t.Fatal(err)
	}

	bad := ledger.SnapshotBalance{BatchID: "bad", Raw: []byte("malformed")}
	if _, err = balanceObservations(
		ledger.OverviewSnapshot{SnapshotBalances: []ledger.SnapshotBalance{bad}},
		decoder,
	); err == nil {
		t.Fatal("malformed raw artifact was accepted")
	}

	bad.Raw, err = os.ReadFile("../ingest/adaptors/jsonv1/testdata/v1/statement.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = snapshotObservations(
		[]ledger.SnapshotBalance{bad},
		nil,
		decoder,
	); !errors.Is(
		err,
		domain.ErrInvalidPayloadType,
	) {
		t.Fatalf("non-snapshot artifact error=%v", err)
	}
}

func TestOverviewArchiveEventsFollowAuditChronology(t *testing.T) {
	t.Parallel()

	events := []domain.AuditEvent{
		{
			ID:         "a",
			EntityID:   "acct",
			EntityType: "account",
			FieldName:  "archived",
			NewValue:   "false",
			CreatedAt:  "2026-12-01T00:00:00.1Z",
		},
		{
			ID:         "b",
			EntityID:   "acct",
			EntityType: "account",
			FieldName:  "archived",
			NewValue:   "true",
			CreatedAt:  "2026-12-01T00:00:00Z",
		},
	}

	out, err := archiveObservations(events)
	if err != nil || len(out) != 2 || !out[0].Archived || out[1].Archived {
		t.Fatalf("archive history=%+v, %v", out, err)
	}
}
