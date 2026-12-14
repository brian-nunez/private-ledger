package export

import (
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// AccountSnapshotChangeDTO preserves nullable prior values for snapshot rollback.
type AccountSnapshotChangeDTO struct {
	ID                          string  `json:"id"`
	BatchID                     string  `json:"batch_id"`
	AccountID                   string  `json:"account_id"`
	Action                      string  `json:"action"`
	PreviousBalance             *string `json:"prev_balance"`
	PreviousAnnualRate          *string `json:"prev_annual_rate_pct"`
	PreviousFee                 *string `json:"prev_fee_pct"`
	PreviousMonthlyContribution *string `json:"prev_monthly_contrib"`
	PreviousRateType            *string `json:"prev_rate_type"`
	PreviousAccountGroup        *string `json:"prev_account_group"`
	PreviousTaxBucket           *string `json:"prev_tax_bucket"`
	NewBalance                  string  `json:"new_balance"`
	CreatedAt                   string  `json:"created_at"`
}

func optionalRate(rate *domain.MicroPct) *string {
	if rate == nil {
		return nil
	}

	return new(rate.Format())
}

func snapshotChangesToDTO(changes []ledger.AccountSnapshotChange) []AccountSnapshotChangeDTO {
	out := make([]AccountSnapshotChangeDTO, 0, len(changes))
	for _, c := range changes {
		out = append(out, AccountSnapshotChangeDTO{
			ID:                          c.ID,
			BatchID:                     c.BatchID,
			AccountID:                   c.AccountID,
			Action:                      c.Action,
			PreviousBalance:             formatMoneyPtr(c.PreviousBalance),
			PreviousAnnualRate:          optionalRate(c.PreviousAnnualRate),
			PreviousFee:                 optionalRate(c.PreviousFee),
			PreviousMonthlyContribution: formatMoneyPtr(c.PreviousMonthlyContribution),
			PreviousRateType:            c.PreviousRateType,
			PreviousAccountGroup:        c.PreviousAccountGroup,
			PreviousTaxBucket:           c.PreviousTaxBucket,
			NewBalance:                  c.NewBalance.Format(),
			CreatedAt:                   c.CreatedAt,
		})
	}

	return out
}

func (p *parseAcc) optRate(raw *string) *domain.MicroPct {
	if raw == nil {
		return nil
	}

	return new(p.rate(*raw))
}

func snapshotChangesFromDTO(
	changes []AccountSnapshotChangeDTO,
	p *parseAcc,
) []ledger.AccountSnapshotChange {
	out := make([]ledger.AccountSnapshotChange, 0, len(changes))
	for _, c := range changes {
		p.checkEnum(c.Action == "created" || c.Action == "updated", "snapshot action", c.Action)
		out = append(out, ledger.AccountSnapshotChange{
			ID:                          c.ID,
			BatchID:                     c.BatchID,
			AccountID:                   c.AccountID,
			Action:                      c.Action,
			PreviousBalance:             p.optMoney(c.PreviousBalance),
			PreviousAnnualRate:          p.optRate(c.PreviousAnnualRate),
			PreviousFee:                 p.optRate(c.PreviousFee),
			PreviousMonthlyContribution: p.optMoney(c.PreviousMonthlyContribution),
			PreviousRateType:            c.PreviousRateType,
			PreviousAccountGroup:        c.PreviousAccountGroup,
			PreviousTaxBucket:           c.PreviousTaxBucket,
			NewBalance:                  p.money(c.NewBalance),
			CreatedAt:                   c.CreatedAt,
		})
	}

	return out
}
