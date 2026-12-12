package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type failCommitBatchStore struct {
	*sqlite.Repository

	err error
}

func (f *failCommitBatchStore) CommitAccountSnapshot(
	_ context.Context,
	_ string,
	_ []domain.Account,
) (int, error) {
	return 0, f.err
}

type failingReplayReadRepo struct {
	txErr       error
	stubErr     error
	accountErr  error
	flowTypeErr error
	bucketErr   error
	groupErr    error
	auditErr    error
}

func (f *failingReplayReadRepo) ListFlowTypes(_ context.Context) ([]domain.FlowType, error) {
	return nil, f.flowTypeErr
}

func (f *failingReplayReadRepo) SaveFlowType(
	_ context.Context,
	_ domain.FlowType,
	_ string,
) (domain.FlowType, domain.AuditEvent, error) {
	return domain.FlowType{}, domain.AuditEvent{}, nil
}

func (f *failingReplayReadRepo) DeleteFlowType(
	_ context.Context,
	_, _ string,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (f *failingReplayReadRepo) ListBuckets(_ context.Context) ([]domain.Bucket, error) {
	return nil, f.bucketErr
}

func (f *failingReplayReadRepo) SaveBucket(
	_ context.Context,
	_ domain.Bucket,
	_ string,
) (domain.Bucket, domain.AuditEvent, error) {
	return domain.Bucket{}, domain.AuditEvent{}, nil
}

func (f *failingReplayReadRepo) DeleteBucket(
	_ context.Context,
	_, _ string,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (f *failingReplayReadRepo) ListMerchantGroups(
	_ context.Context,
) ([]domain.MerchantGroup, error) {
	return nil, f.groupErr
}

func (f *failingReplayReadRepo) DeleteMerchantGroup(
	_ context.Context,
	_, _ string,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (f *failingReplayReadRepo) ListAccounts(_ context.Context) ([]domain.Account, error) {
	return nil, f.accountErr
}

func (f *failingReplayReadRepo) ListTransactions(
	_ context.Context,
	_ ledger.TransactionFilter,
) ([]domain.Transaction, error) {
	return nil, f.txErr
}

func (f *failingReplayReadRepo) GetTransaction(
	_ context.Context,
	_ string,
) (domain.Transaction, error) {
	return domain.Transaction{}, nil
}

func (f *failingReplayReadRepo) ListPayStubs(_ context.Context) ([]domain.PayStub, error) {
	return nil, f.stubErr
}

func (f *failingReplayReadRepo) ListBatches(_ context.Context) ([]domain.ImportBatch, error) {
	return nil, nil
}

func (f *failingReplayReadRepo) GetBatch(_ context.Context, _ string) (domain.ImportBatch, error) {
	return domain.ImportBatch{}, nil
}

func (f *failingReplayReadRepo) ListAuditEvents(
	_ context.Context,
	_, _ string,
) ([]domain.AuditEvent, error) {
	return nil, f.auditErr
}

func (f *failingReplayReadRepo) CheckIntegrity(
	_ context.Context,
) (ledger.VaultIntegrityReport, error) {
	return ledger.VaultIntegrityReport{}, nil
}

type noopMutationRepo struct{}

func (noopMutationRepo) EditTransactionField(
	_ context.Context,
	_, _, _, _ string,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (noopMutationRepo) ResetTransactionOverride(
	_ context.Context,
	_, _, _ string,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (noopMutationRepo) ApplyRules(_ context.Context) (ledger.RuleApplyResult, error) {
	return ledger.RuleApplyResult{}, nil
}

func (noopMutationRepo) RollbackBatch(
	_ context.Context,
	_ string,
	_ bool,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{}, nil
}

func (noopMutationRepo) SaveCategorizationRule(
	_ context.Context,
	_ domain.CategorizationRule,
) error {
	return nil
}

func (noopMutationRepo) SaveMerchantGroup(_ context.Context, _ domain.MerchantGroup) error {
	return nil
}

func TestReplayVerifyWithInternalErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")

	ctrl, err := NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	// Ephemeral open error.
	if _, repErr := ctrl.replayVerifyWith(
		ctx,
		func(context.Context) (*Controller, error) { return nil, boom },
		loadReplaySnapshot,
	); !errors.Is(repErr, boom) {
		t.Fatalf("expected openEphemeral boom, got %v", repErr)
	}

	// Live snapshot load error.
	if _, repErr := ctrl.replayVerifyWith(
		ctx,
		ctrl.openEphemeralVault,
		func(context.Context, *ledger.Service) (ingest.ReplaySnapshot, error) {
			return ingest.ReplaySnapshot{}, boom
		},
	); !errors.Is(repErr, boom) {
		t.Fatalf("expected live loadSnap boom, got %v", repErr)
	}

	// Replayed snapshot load error (succeed on 1st call, fail on 2nd).
	calls := 0

	if _, repErr := ctrl.replayVerifyWith(
		ctx,
		ctrl.openEphemeralVault,
		func(ctx context.Context, svc *ledger.Service) (ingest.ReplaySnapshot, error) {
			calls++
			if calls == 2 {
				return ingest.ReplaySnapshot{}, boom
			}

			return loadReplaySnapshot(ctx, svc)
		},
	); !errors.Is(repErr, boom) {
		t.Fatalf("expected replayed loadSnap boom, got %v", repErr)
	}
}

func TestReplaySingleBatchVerifyAndCommitFailures(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ephemeral, err := NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	t.Cleanup(func() { _ = ephemeral.Close() })

	// Verification blocking error on replay (balance mismatch).
	badStmt := []byte(`{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "manual",
		"exported_at": "2026-12-01T00:00:00Z",
		"payload": {
			"account": {
				"institution": "Chase",
				"name": "Checking",
				"mask_last4": "1234",
				"account_group": "cash",
				"tax_bucket": "taxable"
			},
			"period": {"start_date": "2026-11-01", "end_date": "2026-11-30"},
			"opening_balance": "100.00",
			"closing_balance": "999.00",
			"transactions": [{"posted_date": "2026-11-10", "description": "A", "amount": "-1.00"}]
		}
	}`)

	if repErr := replaySingleBatch(ctx, ephemeral, ledger.CommittedBatchArtifact{
		Batch: domain.ImportBatch{ID: "b-verify-fail"},
		Artifact: domain.RawArtifact{
			SourceFormat:     jsonv1.FormatName,
			OriginalFilename: "bad.json",
			RawBytes:         badStmt,
			SHA256:           domain.SHA256Hex(badStmt),
		},
	}); repErr == nil {
		t.Fatal("expected verify error on replaySingleBatch")
	}

	// Commit error on replay: inject a pipeline whose Commit fails (using closed vault).
	closedCtrl, err := NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("Build closedCtrl: %v", err)
	}

	validSnap := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "manual",
		"exported_at": "2026-12-01T00:00:00Z",
		"payload": {
			"as_of_date": "2026-12-01",
			"accounts": [{
				"institution": "Ally",
				"name": "HYSA",
				"mask_last4": "1111",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"annual_rate_pct": "3.00",
				"fee_pct": "0.00",
				"monthly_contrib": "0.00",
				"balance": "100.00"
			}]
		}
	}`)

	// Commit same artifact twice to trigger commit-blocked or stage error on second replay.
	if _, impErr := closedCtrl.Import(ctx, validSnap, "s.json"); impErr != nil {
		t.Fatalf("Import: %v", impErr)
	}

	_ = closedCtrl.Close()

	if repErr := replaySingleBatch(ctx, closedCtrl, ledger.CommittedBatchArtifact{
		Batch: domain.ImportBatch{ID: "b-closed"},
		Artifact: domain.RawArtifact{
			SourceFormat:     jsonv1.FormatName,
			OriginalFilename: "s.json",
			RawBytes:         validSnap,
			SHA256:           domain.SHA256Hex(validSnap),
		},
	}); repErr == nil {
		t.Fatal("expected error on closed ephemeral controller")
	}

	// Commit failure after StageAndVerify succeeds.
	v, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatalf("Build vault: %v", err)
	}

	if err = v.Open(ctx); err != nil {
		t.Fatalf("Open vault: %v", err)
	}

	t.Cleanup(func() { _ = v.Close() })

	repo, err := sqlite.NewRepository(v)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}

	dec, err := jsonv1.NewDecoderBuilder().WithStrict(true).Build()
	if err != nil {
		t.Fatalf("Build decoder: %v", err)
	}

	boom := errors.New("commit snap failed")

	pipe, err := ingest.NewPipelineBuilder().
		WithDecoder(dec).
		WithStore(&failCommitBatchStore{Repository: repo, err: boom}).
		WithReader(repo).
		Build()
	if err != nil {
		t.Fatalf("Build pipeline: %v", err)
	}

	failCtrl := &Controller{pipeline: pipe}
	if repErr := replaySingleBatch(ctx, failCtrl, ledger.CommittedBatchArtifact{
		Batch: domain.ImportBatch{ID: "b-commit-fail"},
		Artifact: domain.RawArtifact{
			SourceFormat:     jsonv1.FormatName,
			OriginalFilename: "s.json",
			RawBytes:         validSnap,
			SHA256:           domain.SHA256Hex(validSnap),
		},
	}); !errors.Is(repErr, boom) {
		t.Fatalf("expected commit boom error, got %v", repErr)
	}
}

func TestLoadReplaySnapshotErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("snap boom")

	cases := []struct {
		name string
		repo *failingReplayReadRepo
	}{
		{name: "tx", repo: &failingReplayReadRepo{txErr: boom}},
		{name: "stub", repo: &failingReplayReadRepo{stubErr: boom}},
		{name: "account", repo: &failingReplayReadRepo{accountErr: boom}},
		{name: "flowType", repo: &failingReplayReadRepo{flowTypeErr: boom}},
		{name: "bucket", repo: &failingReplayReadRepo{bucketErr: boom}},
		{name: "group", repo: &failingReplayReadRepo{groupErr: boom}},
		{name: "audit", repo: &failingReplayReadRepo{auditErr: boom}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			svc, err := ledger.NewServiceBuilder().
				WithReader(tc.repo).
				WithWriter(noopMutationRepo{}).
				WithTaxonomy(tc.repo).
				Build()
			if err != nil {
				t.Fatalf("Build: %v", err)
			}

			if _, snapErr := loadReplaySnapshot(ctx, svc); !errors.Is(snapErr, boom) {
				t.Fatalf("expected boom, got %v", snapErr)
			}
		})
	}
}
