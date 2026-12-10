package ingest_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
)

func applyFuzzBatchOp(batch *ingest.Batch, op byte) error {
	switch op % 4 {
	case 0:
		return batch.Verify()
	case 1:
		return batch.Commit()
	case 2:
		return batch.Reject()
	default:
		return batch.Rollback()
	}
}

func assertFuzzBatchStep(t *testing.T, batch *ingest.Batch, op byte) bool {
	t.Helper()

	before := batch.StateName()
	opErr := applyFuzzBatchOp(batch, op)
	after := batch.StateName()

	if opErr != nil {
		if !errors.Is(opErr, domain.ErrInvalidTransition) {
			t.Fatalf("unexpected error type: %v", opErr)
		}

		if after != before {
			t.Fatalf("state mutated on failed transition: %s -> %s", before, after)
		}

		return false
	}

	if before == domain.BatchStateRejected || before == domain.BatchStateRolledBack {
		t.Fatalf("terminal state %s allowed transition to %s", before, after)
	}

	if batch.Record().State != after {
		t.Fatalf("Record().State = %s, want %s", batch.Record().State, after)
	}

	return true
}

func FuzzBatchStateMachine(f *testing.F) {
	f.Add(uint8(0), []byte{0, 1, 3})
	f.Add(uint8(0), []byte{2, 0, 1, 2, 3})
	f.Add(uint8(0), []byte{1, 3})
	f.Add(uint8(1), []byte{0, 3, 2})
	f.Add(uint8(2), []byte{0, 1, 2, 3})
	f.Add(uint8(3), []byte{0, 1, 2, 3})
	f.Add(uint8(4), []byte{0, 1, 2, 3})

	states := []domain.BatchStateName{
		domain.BatchStateStaged,
		domain.BatchStateVerified,
		domain.BatchStateCommitted,
		domain.BatchStateRejected,
		domain.BatchStateRolledBack,
	}

	f.Fuzz(func(t *testing.T, startIdx uint8, ops []byte) {
		initial := states[int(startIdx)%len(states)]

		batch, err := ingest.NewBatch(domain.ImportBatch{ID: "fuzz-b", State: initial})
		if err != nil {
			t.Fatalf("NewBatch(%q): %v", initial, err)
		}

		obs := &spyBatchObserver{}
		batch.Subscribe(obs)

		expectedTransitions := 0

		for _, op := range ops {
			if assertFuzzBatchStep(t, batch, op) {
				expectedTransitions++
			}
		}

		if len(obs.snapshot()) != expectedTransitions {
			t.Fatalf(
				"observer received %d events, want %d",
				len(obs.snapshot()),
				expectedTransitions,
			)
		}
	})
}
