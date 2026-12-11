package sqlite_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openTestRepo(t *testing.T) *sqlite.Repository {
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

	return repo
}

func mustDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("parse date %q: %v", raw, err)
	}

	return d
}

func stageBatchHelper(t *testing.T, repo *sqlite.Repository, batchID, sha string) {
	t.Helper()

	artifact := domain.RawArtifact{
		SHA256:           sha,
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: batchID + ".json",
		RawBytes:         []byte(`{"schema_version":1}`),
	}
	batch := domain.ImportBatch{
		ID:             batchID,
		State:          domain.BatchStateStaged,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: sha,
		SummaryJSON:    "{}",
	}

	if err := repo.StageBatch(t.Context(), artifact, batch); err != nil {
		t.Fatalf("stage batch %s: %v", batchID, err)
	}
}

func stageAndVerifyBatchHelper(t *testing.T, repo *sqlite.Repository, batchID, sha string) {
	t.Helper()

	stageBatchHelper(t, repo, batchID, sha)

	if err := repo.UpdateBatchState(
		t.Context(),
		batchID,
		domain.BatchStateVerified,
		`{"to_add":1}`,
	); err != nil {
		t.Fatalf("UpdateBatchState(%s): %v", batchID, err)
	}
}

func commitSampleStatement(t *testing.T, repo *sqlite.Repository, batchID, sha string) string {
	t.Helper()

	ctx := t.Context()
	stageBatchHelper(t, repo, batchID, sha)

	if err := repo.UpdateBatchState(
		ctx,
		batchID,
		domain.BatchStateVerified,
		`{"to_add":1}`,
	); err != nil {
		t.Fatalf("UpdateBatchState: %v", err)
	}

	acct := domain.Account{
		Institution:  "Amex",
		Name:         "Checking",
		MaskLast4:    "7710",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}
	stmt := domain.Statement{
		PeriodStart:    mustDate(t, "2026-11-01"),
		PeriodEnd:      mustDate(t, "2026-11-30"),
		OpeningBalance: new(domain.Money(100000)),
		ClosingBalance: new(domain.Money(81540)),
		Reconciled:     true,
	}
	txs := []domain.Transaction{
		{
			PostedDate:         mustDate(t, "2026-11-26"),
			RawDescription:     "WHOLE FOODS MKT #10421",
			DisplayDescription: "WHOLE FOODS MKT #10421",
			Amount:             -18460,
			FlowTypeID:         "Expense",
			BucketID:           "Food",
			MerchantGroupID:    "Whole Foods",
		},
	}

	inserted, _, err := repo.CommitStatement(ctx, batchID, acct, stmt, txs)
	if err != nil || inserted != 1 {
		t.Fatalf("CommitStatement = (%d, %v), want (1, nil)", inserted, err)
	}

	listTxs, err := repo.ListTransactions(ctx, ledger.TransactionFilter{BatchID: batchID})
	if err != nil || len(listTxs) != 1 {
		t.Fatalf("ListTransactions = (%d, %v), want 1", len(listTxs), err)
	}

	return listTxs[0].ID
}

func mustEditField(
	t *testing.T,
	repo *sqlite.Repository,
	txID, field, val, reason string,
) {
	t.Helper()

	if _, err := repo.EditTransactionField(t.Context(), txID, field, val, reason); err != nil {
		t.Fatalf("EditTransactionField(%s): %v", field, err)
	}
}

func TestNewRepositoryNilVault(t *testing.T) {
	t.Parallel()

	if _, err := sqlite.NewRepository(nil); !errors.Is(err, ledger.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for nil vault, got %v", err)
	}
}

func TestCommitStatementAndReadQueries(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	txID := commitSampleStatement(t, repo, "batch-1", "sha-1")

	committed, err := repo.HasCommittedArtifact(ctx, "sha-1")
	if err != nil || !committed {
		t.Fatalf("HasCommittedArtifact = (%v, %v), want (true, nil)", committed, err)
	}

	foundAcct, ok, err := repo.FindAccountByKey(ctx, "amex", "checking", "7710")
	if err != nil || !ok || foundAcct.CurrentBalance != 81540 {
		t.Fatalf("FindAccountByKey = (%+v, %v, %v)", foundAcct, ok, err)
	}

	latestStmt, ok, err := repo.LatestStatementForAccount(ctx, foundAcct.ID)
	if err != nil || !ok || latestStmt.ClosingBalance == nil ||
		*latestStmt.ClosingBalance != 81540 {
		t.Fatalf("LatestStatementForAccount = (%+v, %v, %v)", latestStmt, ok, err)
	}

	tx, err := repo.GetTransaction(ctx, txID)
	if err != nil {
		t.Fatalf("GetTransaction: %v", err)
	}

	byFP, ok, err := repo.FindTransactionByFingerprint(ctx, tx.DedupeFingerprint)
	if err != nil || !ok || byFP.ID != txID {
		t.Fatalf("FindTransactionByFingerprint = (%+v, %v, %v)", byFP, ok, err)
	}
}

func TestManualEditOverrideProtectionAndReset(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	txID := commitSampleStatement(t, repo, "batch-edit", "sha-edit")

	mustEditField(t, repo, txID, ledger.FieldBucketName, "Travel", "business trip")
	mustEditField(t, repo, txID, ledger.FieldDisplayDescription, "Whole Foods (Trip)", "clarify")
	mustEditField(t, repo, txID, ledger.FieldAmountCents, "-18500", "tip adjustment")
	mustEditField(t, repo, txID, ledger.FieldFlowTypeName, "Transfer", "reclassify")
	mustEditField(t, repo, txID, ledger.FieldMerchantGroupName, "Corporate Grocer", "group")

	if err := repo.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID:       "mg_wf",
		BucketID: "bkt_shopping",
		Name:     "WF Rule Group",
	}); err != nil {
		t.Fatalf("SaveMerchantGroup: %v", err)
	}

	if err := repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:              "rule-1",
		Priority:        10,
		Pattern:         "whole foods",
		MatchMode:       domain.MatchModeContains,
		FlowTypeID:      "ft_expense",
		MerchantGroupID: "mg_wf",
		BucketID:        "bkt_shopping",
		Enabled:         true,
	}); err != nil {
		t.Fatalf("SaveCategorizationRule: %v", err)
	}

	ruleRes, err := repo.ApplyRules(ctx)
	if err != nil || ruleRes.UpdatedCount != 0 {
		t.Fatalf("ApplyRules while pinned = (%+v, %v), want 0 updates", ruleRes, err)
	}

	editedTx, err := repo.GetTransaction(ctx, txID)
	if err != nil || editedTx.BucketID != "bkt_travel" ||
		!slices.Contains(editedTx.OverriddenFields, ledger.FieldBucketName) {
		t.Fatalf("expected pinned bkt_travel, got %+v (err=%v)", editedTx, err)
	}

	if _, err = repo.ResetTransactionOverride(
		ctx,
		txID,
		ledger.FieldBucketName,
		"let rules manage",
	); err != nil {
		t.Fatalf("ResetTransactionOverride: %v", err)
	}

	ruleRes, err = repo.ApplyRules(ctx)
	if err != nil || ruleRes.UpdatedCount != 1 {
		t.Fatalf("ApplyRules after reset = (%+v, %v), want 1 update", ruleRes, err)
	}

	afterRuleTx, err := repo.GetTransaction(ctx, txID)
	if err != nil || afterRuleTx.BucketID != "bkt_shopping" {
		t.Fatalf(
			"expected bkt_shopping after reset+rule, got %q (err=%v)",
			afterRuleTx.BucketID,
			err,
		)
	}

	events, err := repo.ListAuditEvents(ctx, "transaction", txID)
	if err != nil || len(events) != 7 {
		t.Fatalf("expected 7 audit events, got %d (err=%v)", len(events), err)
	}
}

func TestRollbackUneditedBatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	_ = commitSampleStatement(t, repo, "batch-clean", "sha-clean")

	if _, err := repo.RollbackBatch(ctx, "batch-clean", false); err != nil {
		t.Fatalf("RollbackBatch clean: %v", err)
	}

	cleanBatch, err := repo.GetBatch(ctx, "batch-clean")
	if err != nil || cleanBatch.State != domain.BatchStateRolledBack {
		t.Fatalf("clean batch state = %q (err=%v), want rolled_back", cleanBatch.State, err)
	}

	cleanTxs, err := repo.ListTransactions(ctx, ledger.TransactionFilter{BatchID: "batch-clean"})
	if err != nil || len(cleanTxs) != 0 {
		t.Fatalf("expected 0 transactions after rollback, got %d (err=%v)", len(cleanTxs), err)
	}
}

func TestRollbackEditedBatchProtectionAndForce(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	txID := commitSampleStatement(t, repo, "batch-edited", "sha-edited")

	mustEditField(t, repo, txID, ledger.FieldBucketName, "Entertainment", "manual")

	if _, err := repo.RollbackBatch(
		ctx,
		"batch-edited",
		false,
	); !errors.Is(
		err,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf("expected ErrManualOverrideConflict, got %v", err)
	}

	stillThere, err := repo.ListTransactions(ctx, ledger.TransactionFilter{BatchID: "batch-edited"})
	if err != nil || len(stillThere) != 1 {
		t.Fatalf("expected transaction to remain after blocked rollback, got %d", len(stillThere))
	}

	if _, err = repo.RollbackBatch(ctx, "batch-edited", true); err != nil {
		t.Fatalf("forced RollbackBatch failed: %v", err)
	}

	afterForce, err := repo.ListTransactions(ctx, ledger.TransactionFilter{BatchID: "batch-edited"})
	if err != nil || len(afterForce) != 0 {
		t.Fatalf("expected 0 transactions after forced rollback, got %d", len(afterForce))
	}
}

func TestCommitPayStubsAndSnapshot(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)

	stageAndVerifyBatchHelper(t, repo, "batch-stub", "sha-stub")

	payDate := mustDate(t, "2026-11-28")
	fp := domain.PayStubFingerprint(
		payDate,
		"Acme Corp",
		domain.StubTypePaycheck,
		500000,
		350000,
		"ext-1",
	)

	inserted, err := repo.CommitPayStubs(ctx, "batch-stub", []domain.PayStub{
		{
			PayDate:           payDate,
			Source:            "Acme Corp",
			StubType:          domain.StubTypePaycheck,
			Status:            domain.StubStatusActual,
			Gross:             500000,
			PreTax:            50000,
			Fed:               70000,
			State:             20000,
			SS:                5000,
			Med:               5000,
			Net:               350000,
			DedupeFingerprint: fp,
		},
	})
	if err != nil || inserted != 1 {
		t.Fatalf("CommitPayStubs = (%d, %v), want (1, nil)", inserted, err)
	}

	stubs, err := repo.ListPayStubs(ctx)
	if err != nil || len(stubs) != 1 {
		t.Fatalf("ListPayStubs = (%d, %v), want 1", len(stubs), err)
	}

	foundStub, ok, err := repo.FindPayStubByFingerprint(ctx, fp)
	if err != nil || !ok || foundStub.Net != 350000 {
		t.Fatalf("FindPayStubByFingerprint = (%+v, %v, %v)", foundStub, ok, err)
	}

	stageAndVerifyBatchHelper(t, repo, "batch-snap", "sha-snap")

	upserted, err := repo.CommitAccountSnapshot(ctx, "batch-snap", []domain.Account{
		{
			Institution:    "Amex",
			Name:           "HYSA",
			MaskLast4:      "2270",
			AccountGroup:   domain.AccountGroupCash,
			TaxBucket:      domain.TaxBucketTaxable,
			RateType:       domain.RateTypeAPY,
			AnnualRate:     34000,
			CurrentBalance: 5840000,
		},
	})
	if err != nil || upserted != 1 {
		t.Fatalf("CommitAccountSnapshot = (%d, %v), want (1, nil)", upserted, err)
	}

	batches, err := repo.ListBatches(ctx)
	if err != nil || len(batches) != 2 {
		t.Fatalf("ListBatches = (%d, %v), want 2", len(batches), err)
	}

	batchRec, artifact, err := repo.GetBatchWithArtifact(ctx, "batch-snap")
	if err != nil || batchRec.ID != "batch-snap" || artifact.SHA256 != "sha-snap" {
		t.Fatalf("GetBatchWithArtifact = (%+v, %+v, %v)", batchRec, artifact, err)
	}
}

func TestRollbackStatementRecomputesAccountBalance(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	acct := domain.Account{
		Institution:  "Amex",
		Name:         "Checking",
		MaskLast4:    "7710",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}

	stageAndVerifyBatchHelper(t, repo, "batch-oct", "sha-oct")

	if _, _, err := repo.CommitStatement(ctx, "batch-oct", acct, domain.Statement{
		PeriodStart:    mustDate(t, "2026-10-01"),
		PeriodEnd:      mustDate(t, "2026-10-31"),
		OpeningBalance: new(domain.Money(100000)),
		ClosingBalance: new(domain.Money(100000)),
		Reconciled:     true,
	}, nil); err != nil {
		t.Fatalf("CommitStatement oct: %v", err)
	}

	stageAndVerifyBatchHelper(t, repo, "batch-nov", "sha-nov")

	if _, _, err := repo.CommitStatement(ctx, "batch-nov", acct, domain.Statement{
		PeriodStart:    mustDate(t, "2026-11-01"),
		PeriodEnd:      mustDate(t, "2026-11-30"),
		OpeningBalance: new(domain.Money(100000)),
		ClosingBalance: new(domain.Money(120000)),
		Reconciled:     true,
	}, nil); err != nil {
		t.Fatalf("CommitStatement nov: %v", err)
	}

	if _, err := repo.RollbackBatch(ctx, "batch-nov", false); err != nil {
		t.Fatalf("RollbackBatch nov: %v", err)
	}

	foundAcct, ok, err := repo.FindAccountByKey(ctx, "Amex", "Checking", "7710")
	if err != nil || !ok || foundAcct.CurrentBalance != 100000 {
		t.Fatalf("balance after rolling back nov = (%+v, %v, %v), want 100000", foundAcct, ok, err)
	}

	if _, err = repo.RollbackBatch(ctx, "batch-oct", false); err != nil {
		t.Fatalf("RollbackBatch oct: %v", err)
	}

	foundAcct, ok, err = repo.FindAccountByKey(ctx, "Amex", "Checking", "7710")
	if err != nil || !ok || foundAcct.CurrentBalance != 0 {
		t.Fatalf("balance after rolling back oct = (%+v, %v, %v), want 0", foundAcct, ok, err)
	}
}

func TestRollbackAccountSnapshotRejectedWithoutMutation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)

	artifact := domain.RawArtifact{
		SHA256:           "sha-snap-rb",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "snap.json",
		RawBytes:         []byte(`{"schema_version":1,"payload_type":"account_snapshot"}`),
	}
	batch := domain.ImportBatch{
		ID:             "batch-snap-rb",
		State:          domain.BatchStateStaged,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: "sha-snap-rb",
		SummaryJSON:    "{}",
	}

	if err := repo.StageBatch(ctx, artifact, batch); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	if err := repo.UpdateBatchState(
		ctx,
		"batch-snap-rb",
		domain.BatchStateVerified,
		`{}`,
	); err != nil {
		t.Fatalf("UpdateBatchState: %v", err)
	}

	if _, err := repo.CommitAccountSnapshot(ctx, "batch-snap-rb", []domain.Account{
		{
			Institution:    "Amex",
			Name:           "HYSA",
			MaskLast4:      "2270",
			AccountGroup:   domain.AccountGroupCash,
			TaxBucket:      domain.TaxBucketTaxable,
			RateType:       domain.RateTypeAPY,
			CurrentBalance: 5840000,
		},
	}); err != nil {
		t.Fatalf("CommitAccountSnapshot: %v", err)
	}

	ev, err := repo.RollbackBatch(ctx, "batch-snap-rb", false)
	if err != nil {
		t.Fatalf("RollbackBatch snapshot err = %v", err)
	}

	if ev.Source != domain.AuditSourceRollback {
		t.Fatalf("rollback audit source = %q, want rollback", ev.Source)
	}

	gotBatch, err := repo.GetBatch(ctx, "batch-snap-rb")
	if err != nil || gotBatch.State != domain.BatchStateRolledBack {
		t.Fatalf(
			"batch state after snapshot rollback = %q (err=%v), want rolled_back",
			gotBatch.State,
			err,
		)
	}

	accounts, err := repo.ListAccounts(ctx)
	if err != nil || len(accounts) != 0 {
		t.Fatalf(
			"expected 0 accounts after created-account snapshot rollback, got %d (err=%v)",
			len(accounts),
			err,
		)
	}
}

func TestCommitStatementHistoricalBackfillPreservesLatestBalance(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	acct := domain.Account{
		Institution:  "Amex",
		Name:         "Checking",
		MaskLast4:    "7710",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}

	stageBatchHelper(t, repo, "batch-nov", "sha-nov")

	if err := repo.UpdateBatchState(ctx, "batch-nov", domain.BatchStateVerified, `{}`); err != nil {
		t.Fatalf("UpdateBatchState nov: %v", err)
	}

	if _, _, err := repo.CommitStatement(ctx, "batch-nov", acct, domain.Statement{
		PeriodStart:    mustDate(t, "2026-11-01"),
		PeriodEnd:      mustDate(t, "2026-11-30"),
		OpeningBalance: new(domain.Money(1559433)),
		ClosingBalance: new(domain.Money(1559433)),
		Reconciled:     true,
	}, nil); err != nil {
		t.Fatalf("CommitStatement nov: %v", err)
	}

	stageBatchHelper(t, repo, "batch-oct", "sha-oct")

	if err := repo.UpdateBatchState(ctx, "batch-oct", domain.BatchStateVerified, `{}`); err != nil {
		t.Fatalf("UpdateBatchState oct: %v", err)
	}

	if _, _, err := repo.CommitStatement(ctx, "batch-oct", acct, domain.Statement{
		PeriodStart:    mustDate(t, "2026-10-01"),
		PeriodEnd:      mustDate(t, "2026-10-31"),
		OpeningBalance: new(domain.Money(1660000)),
		ClosingBalance: new(domain.Money(1660000)),
		Reconciled:     true,
	}, nil); err != nil {
		t.Fatalf("CommitStatement oct: %v", err)
	}

	foundAcct, ok, err := repo.FindAccountByKey(ctx, "Amex", "Checking", "7710")
	if err != nil || !ok || foundAcct.CurrentBalance != 1559433 {
		t.Fatalf(
			"balance after historical backfill = %d (ok=%v err=%v), want 1559433",
			foundAcct.CurrentBalance,
			ok,
			err,
		)
	}
}

func TestCommitRequiresVerifiedStateAndRejectsDoubleCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	acct := domain.Account{
		Institution:  "Amex",
		Name:         "Checking",
		MaskLast4:    "7710",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}
	stmt := domain.Statement{
		PeriodStart:    mustDate(t, "2026-11-01"),
		PeriodEnd:      mustDate(t, "2026-11-30"),
		OpeningBalance: new(domain.Money(100000)),
		ClosingBalance: new(domain.Money(100000)),
		Reconciled:     true,
	}

	stageBatchHelper(t, repo, "batch-staged", "sha-staged")

	if _, _, err := repo.CommitStatement(
		ctx,
		"batch-staged",
		acct,
		stmt,
		nil,
	); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("CommitStatement on staged batch err = %v, want ErrInvalidTransition", err)
	}

	if err := repo.UpdateBatchState(
		ctx,
		"batch-staged",
		domain.BatchStateVerified,
		`{}`,
	); err != nil {
		t.Fatalf("UpdateBatchState: %v", err)
	}

	if _, _, err := repo.CommitStatement(ctx, "batch-staged", acct, stmt, nil); err != nil {
		t.Fatalf("first CommitStatement: %v", err)
	}

	if _, _, err := repo.CommitStatement(
		ctx,
		"batch-staged",
		acct,
		stmt,
		nil,
	); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("second CommitStatement err = %v, want ErrInvalidTransition", err)
	}
}

func TestResetUnpinnedOverrideIsNoOpWithoutAuditEvent(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	repo := openTestRepo(t)
	txID := commitSampleStatement(t, repo, "batch-noop-reset", "sha-noop-reset")

	ev, err := repo.ResetTransactionOverride(ctx, txID, ledger.FieldBucketName, "not pinned")
	if err != nil {
		t.Fatalf("ResetTransactionOverride: %v", err)
	}

	if ev.ID != "" {
		t.Fatalf("expected empty audit event on unpinned field reset, got %+v", ev)
	}

	events, err := repo.ListAuditEvents(ctx, "transaction", txID)
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}

	if len(events) != 0 {
		t.Fatalf("expected 0 audit events after no-op reset, got %d", len(events))
	}
}
