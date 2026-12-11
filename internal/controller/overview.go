package controller

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// GetOverviewAnalytics reads and summarizes one consistent version of the vault.
func (c *Controller) GetOverviewAnalytics(
	ctx context.Context,
	rangeMonths int,
) (analytics.Overview, error) {
	snap, err := c.overviewReader.ReadOverviewSnapshot(ctx)
	if err != nil {
		return analytics.Overview{}, fmt.Errorf("read overview analytics: %w", err)
	}

	observations, err := balanceObservations(snap, c.snapshotDecoder)
	if err != nil {
		return analytics.Overview{}, err
	}

	out, err := analytics.BuildOverview(snap.VaultSnapshot, observations, rangeMonths)
	if err != nil {
		return analytics.Overview{}, fmt.Errorf("build overview analytics: %w", err)
	}

	return out, nil
}

func balanceObservations(
	snap ledger.OverviewSnapshot,
	decoder adaptors.Decoder,
) ([]analytics.BalanceObservation, error) {
	groups := make(map[string]domain.AccountGroup, len(snap.Accounts))
	for _, account := range snap.Accounts {
		groups[account.ID] = account.AccountGroup
	}

	points := make(
		[]analytics.BalanceObservation,
		0,
		len(snap.Statements)+len(snap.SnapshotBalances),
	)
	for _, stmt := range snap.Statements {
		if stmt.ClosingBalance != nil {
			points = append(points, analytics.BalanceObservation{
				AccountID: stmt.AccountID, Date: stmt.PeriodEnd, Group: groups[stmt.AccountID],
				Balance: *stmt.ClosingBalance, Archived: false, ArchiveChange: false,
			})
		}
	}

	snapshots, err := snapshotObservations(snap.SnapshotBalances, groups, decoder)
	if err != nil {
		return nil, err
	}

	archives, err := archiveObservations(snap.AuditEvents)
	if err != nil {
		return nil, err
	}

	return append(append(points, snapshots...), archives...), nil
}

func snapshotObservations(
	rows []ledger.SnapshotBalance, groups map[string]domain.AccountGroup, decoder adaptors.Decoder,
) ([]analytics.BalanceObservation, error) {
	dates := make(map[string]domain.Date)
	out := make([]analytics.BalanceObservation, 0, len(rows))

	for _, row := range rows {
		date, exists := dates[row.BatchID]
		if !exists {
			parsed, err := parseSnapshotDate(decoder, row)
			if err != nil {
				return nil, err
			}

			date = parsed
			dates[row.BatchID] = date
		}

		out = append(out, analytics.BalanceObservation{
			AccountID: row.AccountID, Date: date, Group: groups[row.AccountID],
			Balance: row.Balance, Archived: false, ArchiveChange: false,
		})
	}

	return out, nil
}

func parseSnapshotDate(decoder adaptors.Decoder, row ledger.SnapshotBalance) (domain.Date, error) {
	payload, err := decoder.Decode(row.Raw, "snapshot.json")
	if err != nil {
		return domain.Date{}, fmt.Errorf("decode snapshot batch %q: %w", row.BatchID, err)
	}

	if payload.AccountSnapshot == nil {
		return domain.Date{}, fmt.Errorf(
			"batch %q lacks a snapshot: %w",
			row.BatchID,
			domain.ErrInvalidPayloadType,
		)
	}

	return payload.AccountSnapshot.AsOfDate, nil
}

func archiveObservations(events []domain.AuditEvent) ([]analytics.BalanceObservation, error) {
	var out []analytics.BalanceObservation

	ordered := slices.Clone(events)
	slices.SortStableFunc(ordered, func(a, b domain.AuditEvent) int {
		return cmp.Compare(
			strings.TrimSuffix(a.CreatedAt, "Z"),
			strings.TrimSuffix(b.CreatedAt, "Z"),
		)
	})

	for _, event := range ordered {
		if event.EntityType != "account" || event.FieldName != "archived" {
			continue
		}

		day, _, _ := strings.Cut(event.CreatedAt, "T")

		date, err := domain.ParseDate(day)
		if err != nil {
			return nil, fmt.Errorf("decode account archive event %q: %w", event.ID, err)
		}

		out = append(out, analytics.BalanceObservation{
			AccountID: event.EntityID, Date: date, Group: "", Balance: 0,
			Archived: event.NewValue == "true", ArchiveChange: true,
		})
	}

	return out, nil
}
