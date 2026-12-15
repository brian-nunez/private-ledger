package ingest_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
)

func TestCompareReplaySnapshotsCleanAndExpectedDrift(t *testing.T) {
	t.Parallel()

	rep := ingest.ReplaySnapshot{
		Transactions: []domain.Transaction{
			{
				ID:                 "tx-r1",
				AccountID:          "acc-r1",
				DisplayDescription: "COFFEE SHOP",
				RawDescription:     "COFFEE SHOP",
				Amount:             -500,
				FlowTypeID:         "ft-spend",
				BucketID:           "b-food",
				DedupeFingerprint:  "fp-tx-1",
			},
		},
		PayStubs: []domain.PayStub{
			{
				ID:                "ps-r1",
				Source:            "Acme",
				StubType:          domain.StubTypePaycheck,
				Status:            domain.StubStatusActual,
				Gross:             100_000,
				Net:               80_000,
				DedupeFingerprint: "fp-ps-1",
			},
		},
		Accounts: []domain.Account{
			{
				ID:             "acc-r1",
				Institution:    "Chase",
				Name:           "Checking",
				MaskLast4:      "1234",
				CurrentBalance: 500_000,
			},
		},
		FlowTypes:      []domain.FlowType{{ID: "ft-spend", Name: "Spending"}},
		Buckets:        []domain.Bucket{{ID: "b-food", Name: "Food"}},
		MerchantGroups: []domain.MerchantGroup{{ID: "mg-1", Name: "Coffee"}},
	}

	// Exact match -> Clean == true, zero drift.
	clean := ingest.CompareReplaySnapshots(rep, rep)
	if !clean.Clean || len(clean.ExpectedDrift) != 0 || len(clean.Divergences) != 0 {
		t.Fatalf("expected clean replay, got %+v", clean)
	}

	// Manual override on tx description + rule audit on tx bucket + manual audit on account balance.
	live := ingest.ReplaySnapshot{
		Transactions: []domain.Transaction{
			{
				ID:                 "tx-l1",
				AccountID:          "acc-l1",
				DisplayDescription: "Blue Bottle",
				RawDescription:     "COFFEE SHOP",
				Amount:             -500,
				FlowTypeID:         "ft-spend",
				BucketID:           "b-dining",
				DedupeFingerprint:  "fp-tx-1",
				OverriddenFields:   []string{"display_description"},
			},
		},
		PayStubs: rep.PayStubs,
		Accounts: []domain.Account{
			{
				ID:             "acc-l1",
				Institution:    "Chase",
				Name:           "Checking",
				MaskLast4:      "1234",
				CurrentBalance: 510_000,
			},
		},
		FlowTypes: rep.FlowTypes,
		AuditEvents: []domain.AuditEvent{
			{
				EntityType: "transaction",
				EntityID:   "tx-l1",
				FieldName:  "bucket_name",
				Source:     domain.AuditSourceRule,
			},
			{
				EntityType: "account",
				EntityID:   "acc-l1",
				FieldName:  "current_balance_cents",
				Source:     domain.AuditSourceManual,
			},
			{
				EntityType: "transaction",
				EntityID:   "tx-l1",
				FieldName:  "amount_cents",
				Source:     domain.AuditSourceImport,
			},
		},
	}

	drifted := ingest.CompareReplaySnapshots(live, rep)
	if !drifted.Clean || len(drifted.ExpectedDrift) != 3 || len(drifted.Divergences) != 0 {
		t.Fatalf("expected clean with 3 ExpectedDrift, got %+v", drifted)
	}
}

func TestCompareReplaySnapshotsDivergencesAndMissingRecords(t *testing.T) {
	t.Parallel()

	rep := ingest.ReplaySnapshot{
		Transactions: []domain.Transaction{
			{ID: "tx-r1", Amount: -500, DedupeFingerprint: "fp-tx-1"},
			{ID: "tx-r2", Amount: -900, DedupeFingerprint: "fp-tx-missing"},
		},
		PayStubs: []domain.PayStub{
			{ID: "ps-r1", Gross: 100_000, Net: 80_000, DedupeFingerprint: "fp-ps-1"},
			{ID: "ps-r2", Gross: 50_000, Net: 40_000, DedupeFingerprint: "fp-ps-missing"},
		},
		Accounts: []domain.Account{
			{ID: "acc-r1", Institution: "Chase", Name: "Checking", CurrentBalance: 500_000},
		},
	}

	live := ingest.ReplaySnapshot{
		Transactions: []domain.Transaction{
			{ID: "tx-l1", Amount: -999, DedupeFingerprint: "fp-tx-1"},
			{ID: "tx-l3", Amount: -100, DedupeFingerprint: "fp-tx-extra"},
		},
		PayStubs: []domain.PayStub{
			{ID: "ps-l1", Gross: 100_000, Net: 77_777, DedupeFingerprint: "fp-ps-1"},
			{ID: "ps-l3", Gross: 10_000, Net: 10_000, DedupeFingerprint: "fp-ps-extra"},
		},
		Accounts: nil,
	}

	report := ingest.CompareReplaySnapshots(live, rep)
	if report.Clean {
		t.Fatalf("expected Clean=false on tampered/missing records, got %+v", report)
	}

	// 1 tx field div + 1 missing tx + 1 extra tx + 1 ps field div + 1 missing ps + 1 extra ps + 1 missing account = 7.
	if len(report.Divergences) != 7 {
		t.Fatalf("expected 7 divergences, got %d: %+v", len(report.Divergences), report.Divergences)
	}
}

func TestReplayPairsRepeatedDescriptionsAcrossRandomIDs(t *testing.T) {
	t.Parallel()

	snapshot := func(account string) ingest.ReplaySnapshot {
		result := ingest.ReplaySnapshot{Accounts: []domain.Account{{ID: account, Name: "Daily"}}}
		for i, amount := range []domain.Money{-100, -200, -100} {
			tx := domain.Transaction{
				ID:                 account + string(rune('a'+i)),
				AccountID:          account,
				RawDescription:     "Coffee",
				Amount:             amount,
				DisplayDescription: string(rune('A' + i)),
			}
			tx.DedupeFingerprint = domain.TransactionFingerprint(
				account,
				tx.PostedDate,
				amount,
				tx.RawDescription,
				i/2,
			)
			result.Transactions = append(result.Transactions, tx)
		}

		return result
	}
	live, rep := snapshot("live"), snapshot("replayed")

	rep.Transactions[0], rep.Transactions[1], rep.Transactions[2] = rep.Transactions[2], rep.Transactions[0], rep.Transactions[1]
	if report := ingest.CompareReplaySnapshots(
		live,
		rep,
	); len(report.Divergences) != 0 ||
		len(report.ExpectedDrift) != 0 {
		t.Fatalf("reordered rows differ: %+v", report)
	}

	rep.Transactions[2].Amount--
	if report := ingest.CompareReplaySnapshots(
		live,
		rep,
	); len(report.Divergences) != 1 ||
		report.Divergences[0].Field != "amount_cents" {
		t.Fatalf("real change lost: %+v", report)
	}
}
