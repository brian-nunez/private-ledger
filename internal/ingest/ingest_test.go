package ingest_test

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type spyBatchObserver struct {
	mu     sync.Mutex
	events []ingest.BatchEvent
}

func (s *spyBatchObserver) OnBatchTransition(event ingest.BatchEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.events = append(s.events, event)
}

func (s *spyBatchObserver) snapshot() []ingest.BatchEvent {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]ingest.BatchEvent, len(s.events))
	copy(out, s.events)

	return out
}

func setupEndToEnd(t *testing.T) (*ingest.Pipeline, *ledger.Service, *spyBatchObserver) {
	t.Helper()

	vaultPath := filepath.Join(t.TempDir(), "vault.db")

	vault, err := sqlitevault.NewVaultBuilder().WithPath(vaultPath).Build()
	if err != nil {
		t.Fatalf("build vault: %v", err)
	}

	if err = vault.Open(t.Context()); err != nil {
		t.Fatalf("open vault: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := vault.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	repo, err := sqlite.NewRepository(vault)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}

	decoder, err := jsonv1.NewDecoderBuilder().Build()
	if err != nil {
		t.Fatalf("build jsonv1 decoder: %v", err)
	}

	obs := &spyBatchObserver{}

	pipeline, err := ingest.NewPipelineBuilder().
		WithDecoder(decoder).
		WithStore(repo).
		WithReader(repo).
		WithObserver(obs).
		Build()
	if err != nil {
		t.Fatalf("build pipeline: %v", err)
	}

	svc, err := ledger.NewServiceBuilder().
		WithReader(repo).
		WithWriter(repo).
		Build()
	if err != nil {
		t.Fatalf("build ledger service: %v", err)
	}

	return pipeline, svc, obs
}

func assertInvalidTransition(t *testing.T, label string, err error) {
	t.Helper()

	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Errorf("%s: got %v, want ErrInvalidTransition", label, err)
	}
}

func sampleValidStatementJSON() []byte {
	return []byte(`{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "amex-converter",
		"payload": {
			"account": {
				"institution": "Amex",
				"name": "Checking",
				"mask_last4": "7710",
				"account_group": "cash",
				"tax_bucket": "taxable"
			},
			"period": {"start_date": "2026-11-01", "end_date": "2026-11-30"},
			"opening_balance": "1000.00",
			"closing_balance": "950.00",
			"transactions": [
				{"posted_date": "2026-11-10", "description": "WHOLE FOODS", "amount": "-50.00"}
			]
		}
	}`)
}

func sampleMismatchStatementJSON() []byte {
	return []byte(`{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "amex-converter",
		"payload": {
			"account": {
				"institution": "Amex",
				"name": "Checking",
				"mask_last4": "7710",
				"account_group": "cash",
				"tax_bucket": "taxable"
			},
			"period": {"start_date": "2026-11-01", "end_date": "2026-11-30"},
			"opening_balance": "1000.00",
			"closing_balance": "900.00",
			"transactions": [
				{"posted_date": "2026-11-10", "description": "WHOLE FOODS", "amount": "-50.00"}
			]
		}
	}`)
}

func TestBatchStateInvalidNames(t *testing.T) {
	t.Parallel()

	if _, err := ingest.NewBatchState("bogus"); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState, got %v", err)
	}

	if _, err := ingest.NewBatch(
		domain.ImportBatch{ID: "b", State: "bogus"},
	); !errors.Is(
		err,
		domain.ErrInvalidState,
	) {
		t.Fatalf("expected ErrInvalidState from NewBatch, got %v", err)
	}
}

func TestBatchStateLifecycleAndObserver(t *testing.T) {
	t.Parallel()

	b, err := ingest.NewBatch(domain.ImportBatch{ID: "b1", State: domain.BatchStateStaged})
	if err != nil {
		t.Fatalf("NewBatch: %v", err)
	}

	obs := &spyBatchObserver{}
	b.Subscribe(obs)

	assertInvalidTransition(t, "Staged->Commit", b.Commit())
	assertInvalidTransition(t, "Staged->Rollback", b.Rollback())

	if err = b.Verify(); err != nil {
		t.Fatalf("Staged->Verified: %v", err)
	}

	assertInvalidTransition(t, "Verified->Verify", b.Verify())
	assertInvalidTransition(t, "Verified->Rollback", b.Rollback())

	if err = b.Commit(); err != nil {
		t.Fatalf("Verified->Committed: %v", err)
	}

	assertInvalidTransition(t, "Committed->Verify", b.Verify())
	assertInvalidTransition(t, "Committed->Commit", b.Commit())
	assertInvalidTransition(t, "Committed->Reject", b.Reject())

	b.Unsubscribe(obs)

	if err = b.Rollback(); err != nil {
		t.Fatalf("Committed->RolledBack: %v", err)
	}

	if len(obs.snapshot()) != 2 {
		t.Fatalf("expected 2 observer events before unsubscribe, got %d", len(obs.snapshot()))
	}
}

func TestBatchTerminalStatesRejectAllTransitions(t *testing.T) {
	t.Parallel()

	for _, state := range []domain.BatchStateName{
		domain.BatchStateRejected,
		domain.BatchStateRolledBack,
	} {
		b, err := ingest.NewBatch(domain.ImportBatch{ID: "term", State: state})
		if err != nil {
			t.Fatalf("NewBatch(%s): %v", state, err)
		}

		assertInvalidTransition(t, string(state)+"->Verify", b.Verify())
		assertInvalidTransition(t, string(state)+"->Commit", b.Commit())
		assertInvalidTransition(t, string(state)+"->Reject", b.Reject())
		assertInvalidTransition(t, string(state)+"->Rollback", b.Rollback())
	}
}

func TestStagedAndVerifiedBatchesCanBeRejected(t *testing.T) {
	t.Parallel()

	for _, initial := range []domain.BatchStateName{domain.BatchStateStaged, domain.BatchStateVerified} {
		t.Run(string(initial), func(t *testing.T) {
			t.Parallel()

			batch, err := ingest.NewBatch(domain.ImportBatch{ID: "b1", State: initial})
			if err != nil {
				t.Fatal(err)
			}

			if rejectErr := batch.Reject(); rejectErr != nil {
				t.Fatal(rejectErr)
			}

			if state := batch.StateName(); state != domain.BatchStateRejected {
				t.Fatalf("state = %q, want rejected", state)
			}
		})
	}
}

func TestBatchConcurrentCommitExactlyOneSucceeds(t *testing.T) {
	t.Parallel()

	b, err := ingest.NewBatch(domain.ImportBatch{ID: "race-b1", State: domain.BatchStateVerified})
	if err != nil {
		t.Fatalf("NewBatch: %v", err)
	}

	obs := &spyBatchObserver{}
	b.Subscribe(obs)

	const workers = 10

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
		invalid   int
		otherErr  error
	)

	start := make(chan struct{})

	for range workers {
		wg.Go(func() {
			<-start

			commitErr := b.Commit()

			mu.Lock()
			defer mu.Unlock()

			switch {
			case commitErr == nil:
				succeeded++
			case errors.Is(commitErr, domain.ErrInvalidTransition):
				invalid++
			default:
				otherErr = commitErr
			}
		})
	}

	close(start)
	wg.Wait()

	if otherErr != nil {
		t.Fatalf("unexpected error: %v", otherErr)
	}

	if succeeded != 1 || invalid != workers-1 {
		t.Fatalf(
			"expected 1 success and %d ErrInvalidTransition, got succeeded=%d invalid=%d",
			workers-1,
			succeeded,
			invalid,
		)
	}

	if b.StateName() != domain.BatchStateCommitted {
		t.Fatalf("expected final state committed, got %q", b.StateName())
	}

	events := obs.snapshot()
	if len(events) != 1 || events[0].FromState != domain.BatchStateVerified ||
		events[0].ToState != domain.BatchStateCommitted {
		t.Fatalf("expected exactly 1 Verified->Committed event, got %+v", events)
	}
}

func TestPipelineBuilderValidation(t *testing.T) {
	t.Parallel()

	decoder, err := jsonv1.NewDecoderBuilder().Build()
	if err != nil {
		t.Fatalf("build decoder: %v", err)
	}

	if _, err = ingest.NewPipelineBuilder().
		Build(); !errors.Is(
		err,
		ingest.ErrInvalidPipelineConfig,
	) {
		t.Fatalf("expected ErrInvalidPipelineConfig (no decoder), got %v", err)
	}

	if _, err = ingest.NewPipelineBuilder().
		WithDecoder(decoder).
		Build(); !errors.Is(
		err,
		ingest.ErrInvalidPipelineConfig,
	) {
		t.Fatalf("expected ErrInvalidPipelineConfig (no store), got %v", err)
	}
}

func TestStatementBalanceMismatchBlocksCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pipeline, _, _ := setupEndToEnd(t)

	badStage, err := pipeline.StageAndVerify(
		ctx,
		jsonv1.FormatName,
		sampleMismatchStatementJSON(),
		"bad.json",
	)
	if err != nil {
		t.Fatalf("StageAndVerify bad statement: %v", err)
	}

	if !badStage.Report.HasErrors() || badStage.Batch.State != domain.BatchStateRejected {
		t.Fatalf(
			"expected rejected bad statement, got state=%q errors=%d",
			badStage.Batch.State,
			len(badStage.Report.Errors),
		)
	}

	_, err = pipeline.Commit(ctx, badStage.Batch.ID)
	assertInvalidTransition(t, "Commit rejected batch", err)
}

func TestEndToEndStatementDryRunCommitAndDuplicate(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pipeline, svc, obs := setupEndToEnd(t)
	raw := sampleValidStatementJSON()

	dryRes, err := pipeline.DryRun(ctx, jsonv1.FormatName, raw, "valid.json")
	if err != nil || dryRes.Report.HasErrors() {
		t.Fatalf("DryRun failed: err=%v errors=%+v", err, dryRes.Report.Errors)
	}

	batches, err := svc.ListBatches(ctx)
	if err != nil || len(batches) != 0 {
		t.Fatalf("expected 0 batches after DryRun, got %d (err=%v)", len(batches), err)
	}

	stageRes, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, raw, "valid.json")
	if err != nil || stageRes.Report.HasErrors() ||
		stageRes.Batch.State != domain.BatchStateVerified {
		t.Fatalf("StageAndVerify valid: state=%q err=%v", stageRes.Batch.State, err)
	}

	commitRes, err := pipeline.Commit(ctx, stageRes.Batch.ID)
	if err != nil || commitRes.RecordsApplied != 1 {
		t.Fatalf("Commit valid: res=%+v err=%v", commitRes, err)
	}

	dupStage, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, raw, "valid.json")
	if err != nil || !errors.Is(dupStage.Report.BlockingError(), domain.ErrDuplicateArtifact) {
		t.Fatalf(
			"expected ErrDuplicateArtifact, got err=%v blocking=%v",
			err,
			dupStage.Report.BlockingError(),
		)
	}

	if len(obs.snapshot()) < 3 {
		t.Fatalf("expected >= 3 batch transition observer events, got %d", len(obs.snapshot()))
	}
}

func TestEndToEndStatementEditAndRollback(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pipeline, svc, _ := setupEndToEnd(t)
	raw := sampleValidStatementJSON()

	stageRes, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, raw, "valid.json")
	if err != nil || stageRes.Report.HasErrors() {
		t.Fatalf("StageAndVerify valid: err=%v", err)
	}

	if _, err = pipeline.Commit(ctx, stageRes.Batch.ID); err != nil {
		t.Fatalf("Commit valid: %v", err)
	}

	txs, err := svc.ListTransactions(ctx, ledger.TransactionFilter{BatchID: stageRes.Batch.ID})
	if err != nil || len(txs) != 1 {
		t.Fatalf("ListTransactions: len=%d err=%v", len(txs), err)
	}

	if _, err = svc.EditTransactionField(
		ctx,
		txs[0].ID,
		ledger.FieldBucketName,
		"Food",
		"manual",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	if _, _, err = pipeline.Rollback(ctx, stageRes.Batch.ID, false); !errors.Is(
		err,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf("expected ErrManualOverrideConflict, got %v", err)
	}

	rolledBack, rbAudit, err := pipeline.Rollback(ctx, stageRes.Batch.ID, true)
	if err != nil || rolledBack.State != domain.BatchStateRolledBack ||
		rbAudit.Source != domain.AuditSourceRollback {
		t.Fatalf("forced Rollback: batch=%+v audit=%+v err=%v", rolledBack, rbAudit, err)
	}
}

func TestEndToEndPayStubsValidationAndCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pipeline, svc, _ := setupEndToEnd(t)

	badPayStub := []byte(`{
		"schema_version": 1,
		"payload_type": "pay_stubs",
		"source": "adp",
		"payload": {
			"records": [{
				"pay_date": "2026-11-28",
				"source": "Acme Corp",
				"stub_type": "paycheck",
				"status": "actual",
				"gross": "1000.00",
				"pre_tax": "100.00",
				"federal_tax": "100.00",
				"state_tax": "50.00",
				"social_security": "50.00",
				"medicare": "10.00",
				"net": "700.00"
			}]
		}
	}`)

	badStage, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, badPayStub, "bad_stub.json")
	if err != nil || !badStage.Report.HasErrors() {
		t.Fatalf("expected pay stub math mismatch error, got err=%v", err)
	}

	validPayStub := []byte(`{
		"schema_version": 1,
		"payload_type": "pay_stubs",
		"source": "adp",
		"payload": {
			"records": [{
				"pay_date": "2026-11-28",
				"source": "Acme Corp",
				"stub_type": "paycheck",
				"status": "actual",
				"gross": "1000.00",
				"pre_tax": "100.00",
				"federal_tax": "100.00",
				"state_tax": "50.00",
				"social_security": "50.00",
				"medicare": "10.00",
				"net": "690.00"
			}]
		}
	}`)

	stubStage, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, validPayStub, "stub.json")
	if err != nil || stubStage.Report.HasErrors() {
		t.Fatalf("StageAndVerify valid pay stub: err=%v", err)
	}

	if _, err = pipeline.Commit(ctx, stubStage.Batch.ID); err != nil {
		t.Fatalf("Commit pay stub: %v", err)
	}

	stubs, err := svc.ListPayStubs(ctx)
	if err != nil || len(stubs) != 1 {
		t.Fatalf("ListPayStubs: len=%d err=%v", len(stubs), err)
	}
}

func TestEndToEndSnapshotRejectAndCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pipeline, svc, _ := setupEndToEnd(t)

	snapshotJSON := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "bootstrap",
		"payload": {
			"as_of_date": "2026-11-30",
			"accounts": [{
				"institution": "Amex",
				"name": "HYSA",
				"mask_last4": "2270",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"annual_rate_pct": "3.40",
				"fee_pct": "0.00",
				"monthly_contrib": "800.00",
				"balance": "58400.00"
			}]
		}
	}`)

	snapStage, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, snapshotJSON, "snap.json")
	if err != nil || snapStage.Report.HasErrors() {
		t.Fatalf("StageAndVerify snapshot: err=%v", err)
	}

	rejected, err := pipeline.Reject(ctx, snapStage.Batch.ID)
	if err != nil || rejected.State != domain.BatchStateRejected {
		t.Fatalf("Reject verified batch: batch=%+v err=%v", rejected, err)
	}

	snapStage2, err := pipeline.StageAndVerify(ctx, jsonv1.FormatName, snapshotJSON, "snap.json")
	if err != nil || snapStage2.Report.HasErrors() {
		t.Fatalf("StageAndVerify snapshot 2: err=%v", err)
	}

	if _, err = pipeline.Commit(ctx, snapStage2.Batch.ID); err != nil {
		t.Fatalf("Commit snapshot: %v", err)
	}

	accounts, err := svc.ListAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].CurrentBalance != 5840000 {
		t.Fatalf("ListAccounts after snapshot: %+v (err=%v)", accounts, err)
	}
}
