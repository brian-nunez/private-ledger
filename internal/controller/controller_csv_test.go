package controller_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	csvadaptor "github.com/brian-nunez/private-ledger/internal/ingest/adaptors/csv"
)

func TestControllerCSVIngestionDiffImportReplayAndRollback(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	csvDec, err := csvadaptor.NewDecoderBuilder().WithProfile(csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "Chase",
			Name:         "CSV Checking",
			MaskLast4:    "5555",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutISO,
		Columns: csvadaptor.ColumnMapping{
			Date:        "Date",
			Description: "Description",
			Amount:      "Amount",
		},
	}).Build()
	if err != nil {
		t.Fatalf("Build csv decoder: %v", err)
	}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(":memory:").
		WithDecoder(csvDec).
		WithDecoder(nil).
		Build(ctx)
	if err != nil {
		t.Fatalf("Build controller: %v", err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	rawCSV := []byte(
		"Date,Description,Amount\n2026-11-01,Payroll,\"$2,000.00\"\n2026-11-05,Cafe,($12.50)\n",
	)

	if verifyRes, vErr := ctrl.VerifyFormat(
		ctx,
		csvadaptor.FormatName,
		rawCSV,
		"bank.csv",
	); vErr != nil ||
		verifyRes.Report.HasErrors() {
		t.Fatalf("VerifyFormat = (%+v, %v)", verifyRes, vErr)
	}

	diff, err := ctrl.Diff(ctx, csvadaptor.FormatName, rawCSV, "bank.csv")
	if err != nil || !diff.CanCommit || len(diff.Accounts) != 1 || !diff.Accounts[0].IsNew {
		t.Fatalf("Diff csv = (%+v, %v)", diff, err)
	}

	impRes, err := ctrl.ImportFormat(ctx, csvadaptor.FormatName, rawCSV, "bank.csv")
	if err != nil || impRes.RecordsApplied != 2 {
		t.Fatalf("ImportFormat = (%+v, %v)", impRes, err)
	}

	replay, err := ctrl.ReplayVerify(ctx)
	if err != nil || !replay.Clean || replay.BatchesReplayed != 1 {
		t.Fatalf("ReplayVerify csv = (%+v, %v)", replay, err)
	}

	if _, rbErr := ctrl.Rollback(ctx, impRes.Batch.ID, false); rbErr != nil {
		t.Fatalf("Rollback csv batch: %v", rbErr)
	}
}
