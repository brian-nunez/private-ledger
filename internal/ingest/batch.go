// Package ingest orchestrates the format-agnostic ingestion pipeline
// (Decode -> Upcast -> Verify -> Stage -> Commit/Reject/Rollback) using
// explicit State, Observer, and Builder patterns.
package ingest

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// BatchState models one lifecycle state of an import batch using the State
// pattern. Illegal transitions return domain.ErrInvalidTransition.
type BatchState interface {
	Name() domain.BatchStateName
	Verify(batch *Batch) error
	Commit(batch *Batch) error
	Reject(batch *Batch) error
	Rollback(batch *Batch) error
}

// BatchEvent describes a validated batch lifecycle state transition emitted to
// subscribed BatchObservers.
type BatchEvent struct {
	BatchID   string
	FromState domain.BatchStateName
	ToState   domain.BatchStateName
	Timestamp string
}

// BatchObserver receives notifications whenever a Batch transitions state.
type BatchObserver interface {
	OnBatchTransition(event BatchEvent)
}

// Batch is the stateful aggregate managing an import batch's lifecycle and
// observer subscriptions.
type Batch struct {
	record       domain.ImportBatch
	state        BatchState
	mu           sync.RWMutex
	observers    []BatchObserver
	pendingEvent *BatchEvent
}

// StagedState represents a newly persisted batch awaiting verification.
type StagedState struct{}

// VerifiedState represents a batch that passed verification with zero blocking errors.
type VerifiedState struct{}

// CommittedState represents a batch atomically applied to the canonical ledger.
type CommittedState struct{}

// RejectedState represents a terminal batch that failed verification or was rejected.
type RejectedState struct{}

// RolledBackState represents a terminal batch whose committed records were reversed.
type RolledBackState struct{}

// NewBatchState constructs the typed BatchState corresponding to name.
func NewBatchState(name domain.BatchStateName) (BatchState, error) {
	switch name {
	case domain.BatchStateStaged:
		return StagedState{}, nil
	case domain.BatchStateVerified:
		return VerifiedState{}, nil
	case domain.BatchStateCommitted:
		return CommittedState{}, nil
	case domain.BatchStateRejected:
		return RejectedState{}, nil
	case domain.BatchStateRolledBack:
		return RolledBackState{}, nil
	default:
		return nil, fmt.Errorf("batch state %q: %w", name, domain.ErrInvalidState)
	}
}

// NewBatch constructs a Batch aggregate initialized to record.State.
func NewBatch(record domain.ImportBatch) (*Batch, error) {
	state, err := NewBatchState(record.State)
	if err != nil {
		return nil, err
	}

	return &Batch{
		record:       record,
		state:        state,
		mu:           sync.RWMutex{},
		observers:    nil,
		pendingEvent: nil,
	}, nil
}

// ID returns the batch identifier.
func (b *Batch) ID() string {
	b.mu.RLock()
	defer b.mu.RUnlock()

	return b.record.ID
}

// StateName returns the current lifecycle state name.
func (b *Batch) StateName() domain.BatchStateName {
	b.mu.RLock()
	defer b.mu.RUnlock()

	return b.state.Name()
}

// Record returns a snapshot of the underlying ImportBatch record.
func (b *Batch) Record() domain.ImportBatch {
	b.mu.RLock()
	defer b.mu.RUnlock()

	rec := b.record
	rec.State = b.state.Name()

	return rec
}

// Subscribe registers an observer to receive transition events.
func (b *Batch) Subscribe(observer BatchObserver) {
	if observer == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if !slices.Contains(b.observers, observer) {
		b.observers = append(b.observers, observer)
	}
}

// Unsubscribe removes a previously registered observer.
func (b *Batch) Unsubscribe(observer BatchObserver) {
	if observer == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.observers = slices.DeleteFunc(b.observers, func(o BatchObserver) bool {
		return o == observer
	})
}

// Verify attempts to transition the batch to Verified.
func (b *Batch) Verify() error {
	return b.applyTransition("verify", func(state BatchState) error {
		return state.Verify(b)
	})
}

// Commit attempts to transition the batch to Committed.
func (b *Batch) Commit() error {
	return b.applyTransition("commit", func(state BatchState) error {
		return state.Commit(b)
	})
}

// Reject attempts to transition the batch to Rejected.
func (b *Batch) Reject() error {
	return b.applyTransition("reject", func(state BatchState) error {
		return state.Reject(b)
	})
}

// Rollback attempts to transition the batch to RolledBack.
func (b *Batch) Rollback() error {
	return b.applyTransition("rollback", func(state BatchState) error {
		return state.Rollback(b)
	})
}

func (b *Batch) applyTransition(op string, action func(state BatchState) error) error {
	b.mu.Lock()
	b.pendingEvent = nil

	if err := action(b.state); err != nil {
		id := b.record.ID
		b.mu.Unlock()

		return fmt.Errorf("%s batch %s: %w", op, id, err)
	}

	event := b.pendingEvent
	b.pendingEvent = nil
	observers := slices.Clone(b.observers)
	b.mu.Unlock()

	if event != nil {
		for _, observer := range observers {
			observer.OnBatchTransition(*event)
		}
	}

	return nil
}

func (b *Batch) transitionTo(next BatchState) {
	from := b.state.Name()
	b.state = next
	b.record.State = next.Name()
	b.pendingEvent = &BatchEvent{
		BatchID:   b.record.ID,
		FromState: from,
		ToState:   next.Name(),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
	}
}

func invalidTransitionErr(from, to domain.BatchStateName) error {
	return fmt.Errorf("transition %s -> %s: %w", from, to, domain.ErrInvalidTransition)
}

// Name returns BatchStateStaged.
func (StagedState) Name() domain.BatchStateName { return domain.BatchStateStaged }

// Verify transitions Staged -> Verified.
func (StagedState) Verify(batch *Batch) error {
	batch.transitionTo(VerifiedState{})

	return nil
}

// Commit is illegal from Staged.
func (StagedState) Commit(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateStaged, domain.BatchStateCommitted)
}

// Reject transitions Staged -> Rejected.
func (StagedState) Reject(batch *Batch) error {
	batch.transitionTo(RejectedState{})

	return nil
}

// Rollback is illegal from Staged.
func (StagedState) Rollback(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateStaged, domain.BatchStateRolledBack)
}

// Name returns BatchStateVerified.
func (VerifiedState) Name() domain.BatchStateName { return domain.BatchStateVerified }

// Verify is illegal from Verified.
func (VerifiedState) Verify(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateVerified, domain.BatchStateVerified)
}

// Commit transitions Verified -> Committed.
func (VerifiedState) Commit(batch *Batch) error {
	batch.transitionTo(CommittedState{})

	return nil
}

// Reject transitions Verified -> Rejected.
func (VerifiedState) Reject(batch *Batch) error {
	batch.transitionTo(RejectedState{})

	return nil
}

// Rollback is illegal from Verified.
func (VerifiedState) Rollback(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateVerified, domain.BatchStateRolledBack)
}

// Name returns BatchStateCommitted.
func (CommittedState) Name() domain.BatchStateName { return domain.BatchStateCommitted }

// Verify is illegal from Committed.
func (CommittedState) Verify(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateCommitted, domain.BatchStateVerified)
}

// Commit is illegal from Committed.
func (CommittedState) Commit(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateCommitted, domain.BatchStateCommitted)
}

// Reject is illegal from Committed.
func (CommittedState) Reject(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateCommitted, domain.BatchStateRejected)
}

// Rollback transitions Committed -> RolledBack.
func (CommittedState) Rollback(batch *Batch) error {
	batch.transitionTo(RolledBackState{})

	return nil
}

// Name returns BatchStateRejected.
func (RejectedState) Name() domain.BatchStateName { return domain.BatchStateRejected }

// Verify is illegal from Rejected.
func (RejectedState) Verify(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRejected, domain.BatchStateVerified)
}

// Commit is illegal from Rejected.
func (RejectedState) Commit(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRejected, domain.BatchStateCommitted)
}

// Reject is illegal from Rejected.
func (RejectedState) Reject(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRejected, domain.BatchStateRejected)
}

// Rollback is illegal from Rejected.
func (RejectedState) Rollback(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRejected, domain.BatchStateRolledBack)
}

// Name returns BatchStateRolledBack.
func (RolledBackState) Name() domain.BatchStateName { return domain.BatchStateRolledBack }

// Verify is illegal from RolledBack.
func (RolledBackState) Verify(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRolledBack, domain.BatchStateVerified)
}

// Commit is illegal from RolledBack.
func (RolledBackState) Commit(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRolledBack, domain.BatchStateCommitted)
}

// Reject is illegal from RolledBack.
func (RolledBackState) Reject(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRolledBack, domain.BatchStateRejected)
}

// Rollback is illegal from RolledBack.
func (RolledBackState) Rollback(_ *Batch) error {
	return invalidTransitionErr(domain.BatchStateRolledBack, domain.BatchStateRolledBack)
}
