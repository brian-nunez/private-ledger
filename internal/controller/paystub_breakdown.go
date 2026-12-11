package controller

import (
	"context"
	"fmt"
	"math/big"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// PayStubBreakdown includes the backend-calculated FICA total for a pay stub.
type PayStubBreakdown struct {
	domain.PayStub

	TotalFICA domain.Money
}

// ListPayStubBreakdowns returns exact payroll totals using the ordinary pay stub filter.
func (c *Controller) ListPayStubBreakdowns(
	ctx context.Context,
	filter ledger.PayStubFilter,
) ([]PayStubBreakdown, error) {
	stubs, err := c.ListPayStubs(ctx, filter)
	if err != nil {
		return nil, err
	}

	out := make([]PayStubBreakdown, 0, len(stubs))
	for _, stub := range stubs {
		fica := new(big.Int).Add(big.NewInt(int64(stub.SS)), big.NewInt(int64(stub.Med)))
		if !fica.IsInt64() {
			return nil, fmt.Errorf(
				"pay stub %q FICA exceeds integer range: %w",
				stub.ID,
				domain.ErrInvalidMoney,
			)
		}

		out = append(out, PayStubBreakdown{PayStub: stub, TotalFICA: domain.Money(fica.Int64())})
	}

	return out, nil
}
