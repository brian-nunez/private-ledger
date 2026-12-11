package ledger

import (
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// MonthlyIncomeState models one lifecycle state of a monthly income period
// using the State pattern. Illegal transitions (including same-state
// transitions) return domain.ErrInvalidTransition.
type MonthlyIncomeState interface {
	Name() domain.IncomePeriodStatus
	MarkActual(machine *MonthlyIncomeMachine) error
	MarkProjected(machine *MonthlyIncomeMachine) error
}

// ProjectedIncomeState represents a monthly income period driven by baseline
// assumptions and open to baseline recalculation.
type ProjectedIncomeState struct{}

// ActualIncomeState represents a finalized monthly income period protected
// from baseline projection overwrites.
type ActualIncomeState struct{}

// MonthlyIncomeMachine enforces valid Projected <-> Actual state transitions
// for a single monthly_income_periods record.
type MonthlyIncomeMachine struct {
	period domain.MonthlyIncomePeriod
	state  MonthlyIncomeState
}

// NewMonthlyIncomeState constructs the typed MonthlyIncomeState for status.
func NewMonthlyIncomeState(status domain.IncomePeriodStatus) (MonthlyIncomeState, error) {
	switch status {
	case domain.IncomePeriodStatusProjected:
		return ProjectedIncomeState{}, nil
	case domain.IncomePeriodStatusActual:
		return ActualIncomeState{}, nil
	default:
		return nil, fmt.Errorf("monthly income state %q: %w", status, domain.ErrInvalidState)
	}
}

// NewMonthlyIncomeMachine constructs a MonthlyIncomeMachine initialized to
// period.Status.
func NewMonthlyIncomeMachine(period domain.MonthlyIncomePeriod) (*MonthlyIncomeMachine, error) {
	state, err := NewMonthlyIncomeState(period.Status)
	if err != nil {
		return nil, err
	}

	return &MonthlyIncomeMachine{
		period: period,
		state:  state,
	}, nil
}

// Status returns the machine's current IncomePeriodStatus.
func (m *MonthlyIncomeMachine) Status() domain.IncomePeriodStatus {
	return m.state.Name()
}

// Period returns a snapshot of the underlying MonthlyIncomePeriod.
func (m *MonthlyIncomeMachine) Period() domain.MonthlyIncomePeriod {
	p := m.period
	p.Status = m.state.Name()

	return p
}

// MarkActual transitions Projected -> Actual.
func (m *MonthlyIncomeMachine) MarkActual() error {
	if err := m.state.MarkActual(m); err != nil {
		return fmt.Errorf("mark actual: %w", err)
	}

	return nil
}

// MarkProjected transitions Actual -> Projected.
func (m *MonthlyIncomeMachine) MarkProjected() error {
	if err := m.state.MarkProjected(m); err != nil {
		return fmt.Errorf("mark projected: %w", err)
	}

	return nil
}

// TransitionTo transitions the machine to target, rejecting unknown statuses
// with domain.ErrInvalidEnum and same-state transitions with
// domain.ErrInvalidTransition.
func (m *MonthlyIncomeMachine) TransitionTo(target domain.IncomePeriodStatus) error {
	switch target {
	case domain.IncomePeriodStatusActual:
		return m.MarkActual()
	case domain.IncomePeriodStatusProjected:
		return m.MarkProjected()
	default:
		return fmt.Errorf("monthly income status %q: %w", target, domain.ErrInvalidEnum)
	}
}

func (m *MonthlyIncomeMachine) setState(next MonthlyIncomeState) {
	m.state = next
	m.period.Status = next.Name()
}

func invalidIncomeTransitionErr(from, to domain.IncomePeriodStatus) error {
	return fmt.Errorf(
		"monthly income transition %s -> %s: %w",
		from,
		to,
		domain.ErrInvalidTransition,
	)
}

// Name returns IncomePeriodStatusProjected.
func (ProjectedIncomeState) Name() domain.IncomePeriodStatus {
	return domain.IncomePeriodStatusProjected
}

// MarkActual transitions Projected -> Actual.
func (ProjectedIncomeState) MarkActual(machine *MonthlyIncomeMachine) error {
	machine.setState(ActualIncomeState{})

	return nil
}

// MarkProjected is illegal when already in Projected state.
func (ProjectedIncomeState) MarkProjected(_ *MonthlyIncomeMachine) error {
	return invalidIncomeTransitionErr(
		domain.IncomePeriodStatusProjected,
		domain.IncomePeriodStatusProjected,
	)
}

// Name returns IncomePeriodStatusActual.
func (ActualIncomeState) Name() domain.IncomePeriodStatus {
	return domain.IncomePeriodStatusActual
}

// MarkActual is illegal when already in Actual state.
func (ActualIncomeState) MarkActual(_ *MonthlyIncomeMachine) error {
	return invalidIncomeTransitionErr(
		domain.IncomePeriodStatusActual,
		domain.IncomePeriodStatusActual,
	)
}

// MarkProjected transitions Actual -> Projected.
func (ActualIncomeState) MarkProjected(machine *MonthlyIncomeMachine) error {
	machine.setState(ProjectedIncomeState{})

	return nil
}
