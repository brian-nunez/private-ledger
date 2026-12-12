package sqlite_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openWriteRepo(t *testing.T) (*sqlite.Repository, *sqlitevault.Vault) {
	t.Helper()

	return openWriteRepoAt(t, ":memory:")
}

func openWriteRepoAt(tb testing.TB, path string) (*sqlite.Repository, *sqlitevault.Vault) {
	tb.Helper()

	vault, err := sqlitevault.NewVaultBuilder().WithPath(path).Build()
	if err != nil {
		tb.Fatalf("build vault: %v", err)
	}

	if err = vault.Open(tb.Context()); err != nil {
		tb.Fatalf("open vault: %v", err)
	}

	tb.Cleanup(func() {
		if closeErr := vault.Close(); closeErr != nil {
			tb.Errorf("close vault: %v", closeErr)
		}
	})

	repo, err := sqlite.NewRepository(vault)
	if err != nil {
		tb.Fatalf("create repository: %v", err)
	}

	return repo, vault
}

func execWriteFixture(tb testing.TB, vault *sqlitevault.Vault, query string) {
	tb.Helper()

	if _, err := vault.DB().ExecContext(tb.Context(), query); err != nil {
		tb.Fatalf("set up SQLite fixture: %v", err)
	}
}

func requireWriteError(t *testing.T, err error, message string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("error = %v, want %q", err, message)
	}
}

func requireBatchState(
	t *testing.T, repo *sqlite.Repository, id string, state domain.BatchStateName,
) {
	t.Helper()

	batch, err := repo.GetBatch(t.Context(), id)
	if err != nil || batch.State != state {
		t.Fatalf("batch %q state = %q, %v, want %q", id, batch.State, err, state)
	}
}

func TestStageBatchPreservesOriginalArtifact(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	ctx := t.Context()
	original := domain.RawArtifact{
		SHA256:           "sha",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "original.json",
		RawBytes:         []byte("{}"),
		CreatedAt:        "2026-12-01T00:00:00Z",
	}
	batch := domain.ImportBatch{
		ID: "first", State: domain.BatchStateStaged, SourceFormat: "json_v1", SchemaVersion: 1,
		ArtifactSHA256: original.SHA256, SummaryJSON: " ", CreatedAt: "2026-12-02T00:00:00Z",
	}

	if err := repo.StageBatch(ctx, original, batch); err != nil {
		t.Fatalf("stage original: %v", err)
	}

	newArtifact := original
	newArtifact.OriginalFilename = "replacement.json"
	newArtifact.RawBytes = []byte("{\"replacement\":true}")

	newBatch := batch
	newBatch.ID = "second"

	newBatch.SummaryJSON = `{"to_add":1}`
	if err := repo.StageBatch(ctx, newArtifact, newBatch); err != nil {
		t.Fatalf("stage same artifact: %v", err)
	}

	gotBatch, gotArtifact, err := repo.GetBatchWithArtifact(ctx, "first")
	if err != nil || gotBatch.SummaryJSON != "{}" || gotBatch.CreatedAt != batch.CreatedAt {
		t.Fatalf("first batch = %+v, %v", gotBatch, err)
	}

	if gotArtifact.OriginalFilename != original.OriginalFilename ||
		gotArtifact.CreatedAt != original.CreatedAt ||
		string(gotArtifact.RawBytes) != string(original.RawBytes) {
		t.Fatalf("artifact changed: %+v", gotArtifact)
	}

	if err = repo.UpdateBatchState(ctx, "second", domain.BatchStateVerified, " "); err != nil {
		t.Fatalf("verify second batch: %v", err)
	}

	gotBatch, err = repo.GetBatch(ctx, "second")
	if err != nil || gotBatch.SummaryJSON != "{}" || gotBatch.State != domain.BatchStateVerified {
		t.Fatalf("second batch = %+v, %v", gotBatch, err)
	}
}

func TestStageBatchRollsBackArtifactOnInvalidBatch(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	ctx := t.Context()
	artifact := domain.RawArtifact{
		SHA256: "sha", SourceFormat: "json_v1", SchemaVersion: 1,
		OriginalFilename: "statement.json", RawBytes: []byte("{}"),
	}
	batch := domain.ImportBatch{
		ID: "failed", State: "invalid", SourceFormat: "json_v1", SchemaVersion: 1,
		ArtifactSHA256: artifact.SHA256,
	}

	requireWriteError(t, repo.StageBatch(ctx, artifact, batch), "insert import batch")

	var count int

	err := vault.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM raw_artifacts").Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("raw artifact count after failure = %d, %v, want 0", count, err)
	}

	missingBytes := artifact
	missingBytes.RawBytes = nil
	batch.State = domain.BatchStateStaged
	requireWriteError(t, repo.StageBatch(ctx, missingBytes, batch), "load raw artifact profile")

	execWriteFixture(t, vault, `CREATE TRIGGER reject_artifact BEFORE INSERT ON raw_artifacts
		BEGIN SELECT RAISE(ABORT, 'raw artifact write rejected'); END`)

	batch.State = domain.BatchStateStaged
	requireWriteError(t, repo.StageBatch(ctx, artifact, batch), "insert raw artifact")
}

func TestUpdateBatchStateRejectsInvalidAndMissingBatch(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	stageBatchHelper(t, repo, "staged", "sha")
	requireWriteError(
		t, repo.UpdateBatchState(t.Context(), "staged", "invalid", "{}"), "update batch state",
	)
	requireBatchState(t, repo, "staged", domain.BatchStateStaged)

	err := repo.UpdateBatchState(t.Context(), "missing", domain.BatchStateVerified, "{}")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("update missing batch = %v, want ErrNotFound", err)
	}

	if err = vault.Close(); err != nil {
		t.Fatalf("close vault: %v", err)
	}

	err = repo.UpdateBatchState(t.Context(), "staged", domain.BatchStateVerified, "{}")
	if !errors.Is(err, sqlitevault.ErrVaultNotOpen) {
		t.Fatalf("update in closed vault = %v, want ErrVaultNotOpen", err)
	}
}

func TestGetBatchWithArtifactDetectsMissingArtifact(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	stageBatchHelper(t, repo, "staged", "sha")

	_, _, err := repo.GetBatchWithArtifact(t.Context(), "missing")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("load missing batch = %v, want ErrNotFound", err)
	}

	execWriteFixture(t, vault, `PRAGMA foreign_keys = OFF; DELETE FROM raw_artifacts`)

	_, _, err = repo.GetBatchWithArtifact(t.Context(), "staged")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("load missing artifact = %v, want ErrNotFound", err)
	}

	execWriteFixture(t, vault, `DROP TABLE raw_artifacts`)
	_, _, err = repo.GetBatchWithArtifact(t.Context(), "staged")
	requireWriteError(t, err, "query raw artifact")
}

func writeAccount() domain.Account {
	return domain.Account{
		Institution: "Acme", Name: "Checking", MaskLast4: "2718",
		AccountGroup: domain.AccountGroupCash, TaxBucket: domain.TaxBucketTaxable,
	}
}

func writeStatement(t *testing.T) (domain.Statement, []domain.Transaction) {
	t.Helper()

	date := mustDate(t, "2026-12-01")

	return domain.Statement{
		PeriodStart: date, PeriodEnd: date, ClosingBalance: new(domain.Money(5000)),
	}, []domain.Transaction{
		{PostedDate: date, RawDescription: "Example", Amount: 5000},
	}
}

func TestCommitStatementRollsBackOnWriteFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want string
	}{
		{"account", `CREATE TRIGGER fail_write BEFORE INSERT ON accounts
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "insert account"},
		{"statement", `CREATE TRIGGER fail_write BEFORE INSERT ON statements
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "insert statement"},
		{"transaction", `CREATE TRIGGER fail_write BEFORE INSERT ON transactions
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "insert transaction"},
		{"commit state", `CREATE TRIGGER fail_write BEFORE UPDATE ON import_batches
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "mark batch committed"},
		{"commit ignored", `CREATE TRIGGER fail_write BEFORE UPDATE ON import_batches
			BEGIN SELECT RAISE(IGNORE); END`, "not in verified state"},
		{
			"rule load", `ALTER TABLE categorization_rules RENAME TO unavailable_rules`,
			"query categorization rules",
		},
		{
			"flow type lookup", `ALTER TABLE flow_types RENAME TO unavailable_flow_types`,
			"resolve flow type",
		},
		{
			"bucket lookup", `ALTER TABLE buckets RENAME TO unavailable_buckets`,
			"resolve bucket",
		},
		{
			"merchant group lookup", `ALTER TABLE merchant_groups RENAME TO unavailable_groups`,
			"resolve merchant group",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			commitStatementRejectsFault(t, repo, vault, tc.sql, tc.want)
		})
	}
}

func commitStatementRejectsFault(
	t *testing.T, repo *sqlite.Repository, vault *sqlitevault.Vault, faultSQL, want string,
) {
	t.Helper()

	stageAndVerifyBatchHelper(t, repo, "verified", "sha")
	execWriteFixture(t, vault, faultSQL)
	stmt, txs := writeStatement(t)
	acct := writeAccount()
	txs[0].FlowTypeID = "Expense"
	txs[0].BucketID = "Food"
	txs[0].MerchantGroupID = "Grocer"

	count, events, err := repo.CommitStatement(t.Context(), "verified", acct, stmt, txs)
	requireWriteError(t, err, want)

	if count != 0 || len(events) != 0 {
		t.Fatalf("failed commit returned %d transactions and %+v audit events", count, events)
	}

	requireBatchState(t, repo, "verified", domain.BatchStateVerified)

	_, exists, err := repo.FindAccountByKey(
		t.Context(),
		acct.Institution,
		acct.Name,
		acct.MaskLast4,
	)
	if err != nil || exists {
		t.Fatalf("account persisted after failed commit: %v, %v", exists, err)
	}
}

func TestCommitStatementDeduplicatesOccurrencesAcrossBatches(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	stmt, txs := writeStatement(t)
	acct := writeAccount()
	input := []domain.Transaction{txs[0], txs[0]}
	input[1].RawDescription = " example "

	stageAndVerifyBatchHelper(t, repo, "first", "sha-first")

	n, _, err := repo.CommitStatement(t.Context(), "first", acct, stmt, input)
	if err != nil || n != 2 {
		t.Fatalf("commit repeated entries = %d, %v, want 2", n, err)
	}

	stageAndVerifyBatchHelper(t, repo, "second", "sha-second")

	n, _, err = repo.CommitStatement(t.Context(), "second", acct, domain.Statement{}, input)
	if err != nil || n != 0 {
		t.Fatalf("commit existing entries = %d, %v, want 0", n, err)
	}

	records, err := repo.ListTransactions(t.Context(), ledger.TransactionFilter{BatchID: "first"})
	if err != nil || len(records) != 2 {
		t.Fatalf("list stored transactions = %d, %v, want 2", len(records), err)
	}

	for _, record := range records {
		if record.DisplayDescription != record.RawDescription {
			t.Fatalf("default display description = %q, want %q",
				record.DisplayDescription, record.RawDescription)
		}
	}

	got, ok, err := repo.FindAccountByKey(t.Context(), acct.Institution, acct.Name, acct.MaskLast4)
	if err != nil || !ok || got.CurrentBalance != 5000 || got.RateType != domain.RateTypeAPY {
		t.Fatalf("account after statement with no balances = %+v, %v, %v", got, ok, err)
	}

	fp := domain.TransactionFingerprint(
		got.ID, txs[0].PostedDate, txs[0].Amount, txs[0].RawDescription, 1,
	)

	_, ok, err = repo.FindTransactionByFingerprint(t.Context(), fp)
	if err != nil || !ok {
		t.Fatalf("second occurrence fingerprint exists = %v, %v", ok, err)
	}
}

func TestCommitPayStubsDeduplicatesAndProtectsOverrides(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	stub := writePayStub(t)
	stageAndVerifyBatchHelper(t, repo, "payroll", "sha")

	n, err := repo.CommitPayStubs(t.Context(), "payroll", []domain.PayStub{stub, stub})
	if err != nil || n != 1 {
		t.Fatalf("commit duplicate pay stubs = %d, %v, want 1", n, err)
	}

	execWriteFixture(t, vault, `UPDATE pay_stubs SET overridden_fields_json = '["net_cents"]'`)

	_, err = repo.RollbackBatch(t.Context(), "payroll", false)
	if !errors.Is(err, domain.ErrManualOverrideConflict) {
		t.Fatalf("rollback pay stub override = %v, want ErrManualOverrideConflict", err)
	}

	requireBatchState(t, repo, "payroll", domain.BatchStateCommitted)

	event, err := repo.RollbackBatch(t.Context(), "payroll", true)
	if err != nil || event.Source != domain.AuditSourceRollback ||
		event.Reason != "forced batch rollback" {
		t.Fatalf("forced rollback pay stubs = %+v, %v", event, err)
	}

	_, ok, err := repo.FindPayStubByFingerprint(t.Context(), stub.DedupeFingerprint)
	if err != nil || ok {
		t.Fatalf("pay stub persisted after rollback: %v, %v", ok, err)
	}
}

func writePayStub(t *testing.T) domain.PayStub {
	t.Helper()

	return domain.PayStub{
		PayDate: mustDate(t, "2026-12-01"), Source: "Acme",
		StubType: domain.StubTypePaycheck, Status: domain.StubStatusActual,
		Gross: 5000, Net: 4000, DedupeFingerprint: "paystub",
	}
}

func TestCommitPayStubsRollsBackOnInvalidLaterRecord(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	valid := writePayStub(t)
	invalid := valid
	invalid.DedupeFingerprint = "invalid"
	invalid.Status = "invalid"

	_, err := repo.CommitPayStubs(t.Context(), "missing", []domain.PayStub{valid})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("commit pay stubs without batch = %v, want ErrNotFound", err)
	}

	stageAndVerifyBatchHelper(t, repo, "payroll", "sha")

	n, err := repo.CommitPayStubs(t.Context(), "payroll", []domain.PayStub{valid, invalid})
	requireWriteError(t, err, "insert pay stub")

	if n != 0 {
		t.Fatalf("partial commit count = %d, want 0", n)
	}

	requireBatchState(t, repo, "payroll", domain.BatchStateVerified)

	_, ok, err := repo.FindPayStubByFingerprint(t.Context(), valid.DedupeFingerprint)
	if err != nil || ok {
		t.Fatalf("valid pay stub persisted after failure: %v, %v", ok, err)
	}

	execWriteFixture(t, vault, `ALTER TABLE pay_stubs RENAME TO unavailable_pay_stubs`)
	_, err = repo.CommitPayStubs(t.Context(), "payroll", []domain.PayStub{valid})
	requireWriteError(t, err, "check fingerprint in pay_stubs")
}

func TestCommitAccountSnapshotUpdatesExistingAccountAtomically(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	acct := writeAccount()
	acct.RateType = domain.RateTypeAPY
	acct.CurrentBalance = 5000

	_, err := repo.CommitAccountSnapshot(t.Context(), "missing", []domain.Account{acct})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("commit snapshot without batch = %v, want ErrNotFound", err)
	}

	stageAndVerifyBatchHelper(t, repo, "snapshot", "sha-first")

	n, err := repo.CommitAccountSnapshot(t.Context(), "snapshot", []domain.Account{acct})
	if err != nil || n != 1 {
		t.Fatalf("commit snapshot = %d, %v, want 1", n, err)
	}

	stageAndVerifyBatchHelper(t, repo, "next", "sha-next")

	acct.CurrentBalance = 6000
	bad := acct
	bad.RateType = "invalid"

	n, err = repo.CommitAccountSnapshot(t.Context(), "next", []domain.Account{acct, bad})
	requireWriteError(t, err, "update snapshot account")

	if n != 0 {
		t.Fatalf("updated %d accounts after failure, want 0", n)
	}

	requireBatchState(t, repo, "next", domain.BatchStateVerified)

	got, ok, err := repo.FindAccountByKey(t.Context(), acct.Institution, acct.Name, acct.MaskLast4)
	if err != nil || !ok || got.CurrentBalance != 5000 {
		t.Fatalf("account after failed snapshot = %+v, %v, %v", got, ok, err)
	}

	n, err = repo.CommitAccountSnapshot(t.Context(), "next", []domain.Account{acct})
	if err != nil || n != 1 {
		t.Fatalf("retry snapshot = %d, %v, want 1", n, err)
	}

	got, ok, err = repo.FindAccountByKey(t.Context(), acct.Institution, acct.Name, acct.MaskLast4)
	if err != nil || !ok || got.CurrentBalance != acct.CurrentBalance {
		t.Fatalf("account after snapshot retry = %+v, %v, %v", got, ok, err)
	}
}

func TestRollbackBatchPreservesRecordsOnFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		table string
		op    string
		want  string
	}{
		{"transactions", "transactions", "DELETE", "delete batch transactions"},
		{"statements", "statements", "DELETE", "delete batch statements"},
		{"pay stubs", "pay_stubs", "DELETE", "delete batch pay stubs"},
		{"balance", "accounts", "UPDATE", "recompute account balance"},
		{"batch state", "import_batches", "UPDATE", "mark batch rolled back"},
		{"audit event", "audit_events", "INSERT", "insert audit event"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			id := commitSampleStatement(t, repo, "batch", "sha")
			seedBatchPayStub(t, repo, vault)
			execWriteFixture(t, vault,
				"CREATE TRIGGER reject_rollback BEFORE "+tc.op+" ON "+tc.table+
					" BEGIN SELECT RAISE(ABORT, 'rejected'); END",
			)

			event, err := repo.RollbackBatch(t.Context(), "batch", false)
			requireWriteError(t, err, tc.want)
			assertRollbackPreservedStatement(t, repo, event, id)
		})
	}
}

func seedBatchPayStub(t *testing.T, repo *sqlite.Repository, vault *sqlitevault.Vault) {
	t.Helper()

	stageAndVerifyBatchHelper(t, repo, "payroll", "sha-payroll")

	n, err := repo.CommitPayStubs(t.Context(), "payroll", []domain.PayStub{writePayStub(t)})
	if err != nil || n != 1 {
		t.Fatalf("commit pay stub fixture = %d, %v, want 1", n, err)
	}

	execWriteFixture(t, vault, `UPDATE pay_stubs SET batch_id = 'batch'`)
}

func assertRollbackPreservedStatement(
	t *testing.T, repo *sqlite.Repository, event domain.AuditEvent, txID string,
) {
	t.Helper()

	if event.ID != "" {
		t.Fatalf("failed rollback returned event: %+v", event)
	}

	requireBatchState(t, repo, "batch", domain.BatchStateCommitted)

	_, err := repo.GetTransaction(t.Context(), txID)
	if err != nil {
		t.Fatalf("transaction not preserved: %v", err)
	}

	got, ok, err := repo.FindAccountByKey(t.Context(), "Amex", "Checking", "7710")
	if err != nil || !ok || got.CurrentBalance != 81540 {
		t.Fatalf("account after rollback = %+v, %v, %v", got, ok, err)
	}
}

func TestRollbackBatchVerifiesStateAndRelatedRecords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fault string
		want  string
		force bool
	}{
		{
			"payload", "ALTER TABLE raw_artifacts RENAME TO unavailable_artifacts",
			"query batch artifact payload type", false,
		},
		{
			"transaction overrides", "ALTER TABLE transactions RENAME TO unavailable_transactions",
			"check transaction overrides for batch", false,
		},
		{
			"pay stub overrides", "ALTER TABLE pay_stubs RENAME TO unavailable_pay_stubs",
			"check pay stub overrides for batch", false,
		},
		{
			"statement accounts", "ALTER TABLE statements RENAME TO unavailable_statements",
			"query batch statement accounts", true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			commitSampleStatement(t, repo, "committed", "sha")
			execWriteFixture(t, vault, tc.fault)

			_, err := repo.RollbackBatch(t.Context(), "committed", tc.force)
			requireWriteError(t, err, tc.want)
			requireBatchState(t, repo, "committed", domain.BatchStateCommitted)
		})
	}
}

func TestRollbackBatchRejectsMissingBatch(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)

	_, err := repo.RollbackBatch(t.Context(), "missing", false)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rollback absent batch = %v, want ErrNotFound", err)
	}
}

func TestCommitDoesNotPersistPartialBatchWhenIDAllocationFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		successful int
		apply      func(*testing.T, *sqlite.Repository) error
	}{
		{"account", 0, commitWriteStatement},
		{"statement", 1, commitWriteStatement},
		{"transaction", 2, commitWriteStatement},
		{"pay stub", 0, func(t *testing.T, repo *sqlite.Repository) error {
			t.Helper()

			stubs := []domain.PayStub{writePayStub(t)}
			_, err := repo.CommitPayStubs(t.Context(), "batch", stubs)

			return err
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, _ := openWriteRepo(t)
			stageAndVerifyBatchHelper(t, repo, "batch", "sha")
			failReadEntropy(repo, tc.successful)

			if err := tc.apply(t, repo); !errors.Is(err, errReadEntropy) {
				t.Fatalf("commit after ID allocation failure = %v, want entropy error", err)
			}

			requireBatchState(t, repo, "batch", domain.BatchStateVerified)

			acct := writeAccount()

			_, ok, err := repo.FindAccountByKey(
				t.Context(),
				acct.Institution,
				acct.Name,
				acct.MaskLast4,
			)
			if err != nil || ok {
				t.Fatalf("account persisted after failed commit: %v, %v", ok, err)
			}
		})
	}
}

func commitWriteStatement(t *testing.T, repo *sqlite.Repository) error {
	t.Helper()

	stmt, txs := writeStatement(t)
	_, _, err := repo.CommitStatement(t.Context(), "batch", writeAccount(), stmt, txs)

	return err
}

func TestGetBatchWithArtifactRejectsClosedVault(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)

	if err := vault.Close(); err != nil {
		t.Fatalf("close vault: %v", err)
	}

	_, _, err := repo.GetBatchWithArtifact(t.Context(), "batch")
	if !errors.Is(err, sqlitevault.ErrVaultNotOpen) {
		t.Fatalf("fetch batch in closed vault = %v, want ErrVaultNotOpen", err)
	}
}

func TestRollbackRejectsUncommittedBatch(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "verified", "sha")

	_, err := repo.RollbackBatch(t.Context(), "verified", false)
	if !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("rollback verified batch = %v, want ErrInvalidTransition", err)
	}

	requireBatchState(t, repo, "verified", domain.BatchStateVerified)
}

func TestCommitStatementRejectsBrokenAccountReads(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fault string
		want  string
	}{
		{"query", "", "query accounts in tx"},
		{
			"scan", `CREATE VIEW accounts AS
			SELECT NULL AS id, 'Acme' AS institution, 'Checking' AS name, '2718' AS mask_last4`,
			"scan account key",
		},
		{
			"iteration", `CREATE VIEW accounts AS
			SELECT id, institution, name, mask_last4 FROM unavailable_accounts
			UNION ALL SELECT json('broken'), 'Acme', 'Checking', '2718'`,
			"iterate account keys",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)

			commitSampleStatement(t, repo, "original", "sha-original")
			stageAndVerifyBatchHelper(t, repo, "batch", "sha")
			execWriteFixture(t, vault, "ALTER TABLE accounts RENAME TO unavailable_accounts")

			if tc.fault != "" {
				execWriteFixture(t, vault, tc.fault)
			}

			err := commitWriteStatement(t, repo)
			requireWriteError(t, err, tc.want)
			requireBatchState(t, repo, "batch", domain.BatchStateVerified)
		})
	}
}

func TestCommitSnapshotRejectsBrokenAccountRead(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "batch", "sha")
	execWriteFixture(t, vault, "ALTER TABLE accounts RENAME TO unavailable_accounts")

	_, err := repo.CommitAccountSnapshot(t.Context(), "batch", []domain.Account{writeAccount()})
	requireWriteError(t, err, "query accounts in tx")
	requireBatchState(t, repo, "batch", domain.BatchStateVerified)
}

func TestCommitStatementPropagatesBalanceQueryAndWriteErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fault string
		want  string
	}{
		{
			"query", "ALTER TABLE statements RENAME TO unavailable_statements",
			"check newer statements for account",
		},
		{
			"write", `CREATE TRIGGER reject_balance BEFORE UPDATE ON accounts
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`,
			"update account closing balance",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			stageAndVerifyBatchHelper(t, repo, "batch", "sha")
			seedWriteAccount(t, repo)
			execWriteFixture(t, vault, tc.fault)

			err := commitWriteStatement(t, repo)
			requireWriteError(t, err, tc.want)
			requireBatchState(t, repo, "batch", domain.BatchStateVerified)
		})
	}
}

func seedWriteAccount(t *testing.T, repo *sqlite.Repository) {
	t.Helper()

	stageAndVerifyBatchHelper(t, repo, "snapshot", "sha-snapshot")

	count, err := repo.CommitAccountSnapshot(
		t.Context(),
		"snapshot",
		[]domain.Account{writeAccount()},
	)
	if err != nil || count != 1 {
		t.Fatalf("seed account snapshot = %d, %v, want 1", count, err)
	}
}

func TestCommitStatementWithoutPeriodEndUpdatesLatestBalance(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	seedWriteAccount(t, repo)
	stageAndVerifyBatchHelper(t, repo, "batch", "sha")

	acct := writeAccount()
	stmt := domain.Statement{ClosingBalance: new(domain.Money(6000))}

	_, _, err := repo.CommitStatement(t.Context(), "batch", acct, stmt, nil)
	if err != nil {
		t.Fatalf("commit statement without period end: %v", err)
	}

	got, exists, err := repo.FindAccountByKey(
		t.Context(),
		acct.Institution,
		acct.Name,
		acct.MaskLast4,
	)
	if err != nil || !exists || got.CurrentBalance != *stmt.ClosingBalance {
		t.Fatalf("account balance = %+v, %v, %v", got, exists, err)
	}
}

func TestCommitStatementRejectsUnavailableBatchAndFingerprintTables(t *testing.T) {
	t.Parallel()

	tests := []struct {
		table string
		sql   string
		want  string
	}{
		{
			"import batches", "ALTER TABLE import_batches RENAME TO unavailable_batches",
			"query batch state",
		},
		{
			"transactions", "ALTER TABLE transactions RENAME TO unavailable_transactions",
			"check fingerprint in transactions",
		},
	}

	for _, tc := range tests {
		t.Run(tc.table, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			stageAndVerifyBatchHelper(t, repo, "batch", "sha")
			execWriteFixture(t, vault, tc.sql)

			err := commitWriteStatement(t, repo)
			requireWriteError(t, err, tc.want)
		})
	}
}

func TestRollbackRejectsCorruptedStatementAccounts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		fault string
		want  string
	}{
		{
			"scan", `CREATE VIEW statements AS
			SELECT 'batch' AS batch_id, NULL AS account_id`,
			"scan batch statement account id",
		},
		{
			"iteration", `CREATE VIEW statements AS
			SELECT batch_id, account_id FROM unavailable_statements
			UNION ALL SELECT 'batch', json('broken')`,
			"iterate batch statement accounts",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			commitSampleStatement(t, repo, "batch", "sha")
			execWriteFixture(t, vault, "ALTER TABLE statements RENAME TO unavailable_statements")
			execWriteFixture(t, vault, tc.fault)

			_, err := repo.RollbackBatch(t.Context(), "batch", true)
			requireWriteError(t, err, tc.want)
			requireBatchState(t, repo, "batch", domain.BatchStateCommitted)
		})
	}
}

func TestRollbackRejectsCorruptedRemainingBalance(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "original", "sha-original")

	acct := writeAccount()
	stmt, _ := writeStatement(t)

	if _, _, err := repo.CommitStatement(t.Context(), "original", acct, stmt, nil); err != nil {
		t.Fatalf("commit original statement: %v", err)
	}

	stageAndVerifyBatchHelper(t, repo, "batch", "sha")

	stmt.PeriodEnd = mustDate(t, "2026-12-31")
	if _, _, err := repo.CommitStatement(t.Context(), "batch", acct, stmt, nil); err != nil {
		t.Fatalf("commit later statement: %v", err)
	}

	execWriteFixture(t, vault,
		"UPDATE statements SET closing_balance_cents = 'broken' WHERE batch_id = 'original'")

	_, err := repo.RollbackBatch(t.Context(), "batch", false)
	requireWriteError(t, err, "query latest remaining statement balance")
	requireBatchState(t, repo, "batch", domain.BatchStateCommitted)
}

func TestStageBatchRejectsDifferentProfileForSameArtifact(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	ctx := t.Context()
	raw := domain.RawArtifact{
		SHA256: "csv-sha", SourceFormat: "csv", SchemaVersion: 1,
		OriginalFilename: "statement.csv", RawBytes: []byte("data"),
		ProfileJSON: `{"invert_sign":true}`,
	}
	batch := domain.ImportBatch{
		ID: "first", State: domain.BatchStateStaged,
		SourceFormat: "csv", SchemaVersion: 1, ArtifactSHA256: raw.SHA256,
	}

	if err := repo.StageBatch(ctx, raw, batch); err != nil {
		t.Fatal(err)
	}

	raw.ProfileJSON = `{"invert_sign":false}`
	batch.ID = "second"

	if err := repo.StageBatch(ctx, raw, batch); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stage with changed profile: %v", err)
	}

	if _, err := repo.GetBatch(ctx, batch.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("conflicting batch was persisted: %v", err)
	}

	if _, stored, err := repo.GetBatchWithArtifact(
		ctx,
		"first",
	); err != nil ||
		stored.ProfileJSON != `{"invert_sign":true}` {
		t.Fatalf("original mapping changed: %q (%v)", stored.ProfileJSON, err)
	}
}

func TestVerifiedDuplicateCannotCommitAfterAnotherBatchWins(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "first", "shared")
	stageAndVerifyBatchHelper(t, repo, "second", "shared")

	if _, err := repo.CommitAccountSnapshot(t.Context(), "first", nil); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.CommitAccountSnapshot(
		t.Context(),
		"second",
		nil,
	); !errors.Is(
		err,
		domain.ErrDuplicateArtifact,
	) {
		t.Fatalf("duplicate commit: %v", err)
	}

	requireBatchState(t, repo, "first", domain.BatchStateCommitted)
	requireBatchState(t, repo, "second", domain.BatchStateVerified)
}
