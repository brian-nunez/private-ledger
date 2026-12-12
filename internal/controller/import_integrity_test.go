package controller_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
)

func integrityController(t *testing.T, path string) *controller.Controller {
	t.Helper()

	ctrl, err := controller.NewBuilder().WithVaultPath(path).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	return ctrl
}

func assertNoCanonicalWrites(t *testing.T, ctrl *controller.Controller) {
	t.Helper()

	ctx := t.Context()
	if rows, err := ctrl.ListAccounts(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("accounts: %v, %v", rows, err)
	}

	if rows, err := ctrl.ListTransactions(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("transactions: %v, %v", rows, err)
	}

	if rows, err := ctrl.ListAuditEvents(ctx, "", ""); err != nil || len(rows) != 0 {
		t.Fatalf("audit: %v, %v", rows, err)
	}
}

func TestCommitRefusesValidButAlteredArtifact(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "ledger.db")
	ctrl := integrityController(t, path)
	raw := readGoldenFixture(t, "statement.json")

	staged, err := ctrl.Stage(t.Context(), jsonv1.FormatName, raw, "statement.json")
	if err != nil {
		t.Fatal(err)
	}

	altered := bytes.Replace(raw, []byte("DUNKIN"), []byte("ALTERED"), 1)
	execTamperSQL(t, path, "UPDATE raw_artifacts SET raw_bytes = ?", altered)

	if _, err = ctrl.CommitBatch(
		t.Context(),
		staged.Batch.ID,
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("altered commit: %v", err)
	}

	assertNoCanonicalWrites(t, ctrl)

	detail, err := ctrl.GetBatch(t.Context(), staged.Batch.ID)
	if err != nil || detail.Batch.State != domain.BatchStateVerified ||
		!bytes.Equal(detail.Artifact.RawBytes, altered) {
		t.Fatalf("unexpected batch after refusal: %v, %v", detail.Batch, err)
	}
}

func TestInterruptedImportCanResumeExactlyOnce(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger.db")

	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()

	ctrl, err := controller.NewBuilder().
		WithVaultPath(path).
		WithBatchObserver(&cancelOnVerifiedObserver{cancel: cancel}).
		Build(ctx)
	if err != nil {
		t.Fatal(err)
	}

	raw := readGoldenFixture(t, "statement.json")

	_, importErr := ctrl.Import(interrupted, raw, "statement.json")
	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	if !errors.Is(importErr, context.Canceled) {
		t.Fatalf("interrupted import: %v", importErr)
	}

	reopened := integrityController(t, path)
	assertNoCanonicalWrites(t, reopened)

	batches, err := reopened.ListBatches(ctx)
	if err != nil || len(batches) != 1 || batches[0].State != domain.BatchStateVerified {
		t.Fatalf("batches: %v, %v", batches, err)
	}

	id := batches[0].ID

	detail, err := reopened.GetBatch(ctx, id)
	if err != nil || !bytes.Equal(detail.Artifact.RawBytes, raw) {
		t.Fatalf("interrupted artifact: %v", err)
	}

	result, err := reopened.CommitBatch(ctx, id)
	if err != nil || result.RecordsApplied != 2 {
		t.Fatalf("resume: %v, %v", result, err)
	}

	if _, err = reopened.CommitBatch(ctx, id); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("retry: %v", err)
	}

	if _, err = reopened.Import(
		ctx,
		raw,
		"renamed.json",
	); !errors.Is(
		err,
		domain.ErrDuplicateArtifact,
	) {
		t.Fatalf("duplicate: %v", err)
	}

	if rows, listErr := reopened.ListTransactions(ctx); listErr != nil || len(rows) != 2 {
		t.Fatalf("transactions: %v, %v", rows, listErr)
	}
}

func TestImportFailsClosedBeforeAndDuringCommit(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "ledger.db")
	ctrl := integrityController(t, path)
	raw := readGoldenFixture(t, "statement.json")

	for _, bad := range [][]byte{raw[:len(raw)/2], append(bytes.Clone(raw), []byte("{}")...)} {
		if _, err := ctrl.Import(t.Context(), bad, "bad.json"); err == nil {
			t.Fatal("accepted malformed input")
		}
	}

	if batches, err := ctrl.ListBatches(t.Context()); err != nil || len(batches) != 0 {
		t.Fatalf("malformed staging: %v, %v", batches, err)
	}

	execTamperSQL(t, path, `CREATE TRIGGER interrupt_commit BEFORE UPDATE OF state ON import_batches
 WHEN NEW.state = 'committed' BEGIN SELECT RAISE(ABORT, 'interrupted'); END`)

	if _, err := ctrl.Import(t.Context(), raw, "statement.json"); err == nil {
		t.Fatal("commit should fail")
	}

	assertNoCanonicalWrites(t, ctrl)

	batches, err := ctrl.ListBatches(t.Context())
	if err != nil || len(batches) != 1 || batches[0].State != domain.BatchStateVerified {
		t.Fatalf("aborted batches: %v, %v", batches, err)
	}

	execTamperSQL(t, path, "DROP TRIGGER interrupt_commit")

	result, err := ctrl.CommitBatch(t.Context(), batches[0].ID)
	if err != nil || result.RecordsApplied != 2 {
		t.Fatalf("retry: %v, %v", result, err)
	}
}

func TestConcurrentCommitsApplyOneArtifactOnce(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger.db")
	raw := readGoldenFixture(t, "statement.json")
	first := integrityController(t, path)
	second := integrityController(t, path)
	start := make(chan struct{})
	results := make(chan error, 2)

	for _, client := range []*controller.Controller{first, second} {
		staged, err := client.Stage(ctx, jsonv1.FormatName, raw, "statement.json")
		if err != nil {
			t.Fatal(err)
		}

		go func() {
			<-start

			_, commitErr := client.CommitBatch(ctx, staged.Batch.ID)
			results <- commitErr
		}()
	}

	close(start)

	left, right := <-results, <-results
	if (left == nil) == (right == nil) {
		t.Fatalf("expected one successful commit, got %v and %v", left, right)
	}

	batches, err := first.ListBatches(ctx)
	if err != nil || len(batches) != 2 {
		t.Fatalf("batches: %v, %v", batches, err)
	}

	states := make(map[domain.BatchStateName]int)
	for _, batch := range batches {
		states[batch.State]++
	}

	if states[domain.BatchStateCommitted] != 1 || states[domain.BatchStateVerified] != 1 {
		t.Fatalf("states: %v", states)
	}

	if rows, listErr := first.ListTransactions(ctx); listErr != nil || len(rows) != 2 {
		t.Fatalf("transactions: %v, %v", rows, listErr)
	}
}

func TestInvalidLaterCSVRowLeavesNoBatch(t *testing.T) {
	t.Parallel()

	decoder, err := controller.NewCSVDecoderFromJSON([]byte(`{
 "account":{"institution":"Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
 "date_layout":"YYYY-MM-DD",
 "columns":{"date":"Date","description":"Desc","amount":"Amt"}
 }`))
	if err != nil {
		t.Fatal(err)
	}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(t.TempDir(), "ledger.db")).
		WithDecoder(decoder).
		Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	raw := []byte("Date,Desc,Amt\n2026-11-01,Deposit,100.00\n2026-11-02,Cafe,(-$45.20)\n")
	if _, err = ctrl.ImportFormat(t.Context(), "csv", raw, "bad.csv"); err == nil {
		t.Fatal("accepted ambiguous amount")
	}

	if batches, listErr := ctrl.ListBatches(t.Context()); listErr != nil || len(batches) != 0 {
		t.Fatalf("batches: %v, %v", batches, listErr)
	}

	assertNoCanonicalWrites(t, ctrl)
}
