package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// StageBatch atomically persists the immutable raw artifact (ignoring if the
// exact SHA-256 already exists) and inserts a new import_batches row.
func (r *Repository) StageBatch(
	ctx context.Context,
	artifact domain.RawArtifact,
	batch domain.ImportBatch,
) error {
	now := nowUTC()
	if artifact.CreatedAt == "" {
		artifact.CreatedAt = now
	}

	if batch.CreatedAt == "" {
		batch.CreatedAt = now
	}

	if strings.TrimSpace(batch.SummaryJSON) == "" {
		batch.SummaryJSON = defaultSummaryJSON
	}

	return r.withTx(ctx, "stage batch", func(txCtx context.Context, tx *sql.Tx) error {
		if err := persistRawArtifact(txCtx, tx, artifact); err != nil {
			return err
		}

		const insertBatch = `
INSERT INTO import_batches (
	id, state, source_format, schema_version, artifact_sha256, summary_json, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?)`

		if _, err := tx.ExecContext(
			txCtx,
			insertBatch,
			batch.ID,
			string(batch.State),
			batch.SourceFormat,
			batch.SchemaVersion,
			batch.ArtifactSHA256,
			batch.SummaryJSON,
			batch.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert import batch: %w", err)
		}

		return nil
	})
}

func persistRawArtifact(ctx context.Context, tx *sql.Tx, artifact domain.RawArtifact) error {
	const insertArtifact = `
INSERT OR IGNORE INTO raw_artifacts (
	sha256, source_format, schema_version, original_filename, raw_bytes, created_at, profile_json
) VALUES (?, ?, ?, ?, ?, ?, ?)`

	if _, err := tx.ExecContext(
		ctx,
		insertArtifact,
		artifact.SHA256,
		artifact.SourceFormat,
		artifact.SchemaVersion,
		artifact.OriginalFilename,
		artifact.RawBytes,
		artifact.CreatedAt,
		artifact.ProfileJSON,
	); err != nil {
		return fmt.Errorf("insert raw artifact: %w", err)
	}

	var profile string

	err := tx.QueryRowContext(ctx, "SELECT profile_json FROM raw_artifacts WHERE sha256 = ?", artifact.SHA256).
		Scan(&profile)
	if err != nil {
		return fmt.Errorf("load raw artifact profile: %w", err)
	}

	if profile != artifact.ProfileJSON {
		return fmt.Errorf(
			"artifact %q already has a different mapping profile: %w",
			artifact.SHA256,
			domain.ErrConflict,
		)
	}

	return nil
}

// UpdateBatchState updates a batch's lifecycle state and summary JSON.
func (r *Repository) UpdateBatchState(
	ctx context.Context,
	batchID string,
	state domain.BatchStateName,
	summaryJSON string,
) error {
	db, err := r.db()
	if err != nil {
		return err
	}

	if strings.TrimSpace(summaryJSON) == "" {
		summaryJSON = defaultSummaryJSON
	}

	const query = `
UPDATE import_batches
SET state = ?, summary_json = ?
WHERE id = ?
RETURNING id`

	var updatedID string

	err = db.QueryRowContext(ctx, query, string(state), summaryJSON, batchID).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("batch %q: %w", batchID, domain.ErrNotFound)
	}

	if err != nil {
		return fmt.Errorf("update batch state: %w", err)
	}

	return nil
}

// RejectBatch atomically transitions a Staged or Verified import batch to
// Rejected, records a manual audit event, and preserves raw_artifacts.
func (r *Repository) RejectBatch(
	ctx context.Context,
	batchID string,
	reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "reject batch", func(ctx context.Context, tx *sql.Tx) error {
		batch, loadErr := getBatch(ctx, tx, batchID)
		if loadErr != nil {
			return loadErr
		}

		if batch.State != domain.BatchStateStaged && batch.State != domain.BatchStateVerified {
			return fmt.Errorf(
				"cannot reject batch %q in state %q: %w",
				batchID,
				batch.State,
				domain.ErrInvalidTransition,
			)
		}

		const stmt = `UPDATE import_batches SET state = ? WHERE id = ?`
		if _, execErr := tx.ExecContext(
			ctx,
			stmt,
			string(domain.BatchStateRejected),
			batchID,
		); execErr != nil {
			return fmt.Errorf("update rejected batch %q: %w", batchID, execErr)
		}

		ev, auditErr := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: "import_batch",
			EntityID:   batchID,
			FieldName:  "state",
			OldValue:   string(batch.State),
			NewValue:   string(domain.BatchStateRejected),
			Reason:     reason,
			Source:     domain.AuditSourceManual,
			BatchID:    batchID,
			CreatedAt:  nowUTC(),
		})
		if auditErr != nil {
			return auditErr
		}

		event = ev

		return nil
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

// GetBatchWithArtifact loads an import batch alongside its immutable raw artifact.
func (r *Repository) GetBatchWithArtifact(
	ctx context.Context,
	batchID string,
) (domain.ImportBatch, domain.RawArtifact, error) {
	db, err := r.db()
	if err != nil {
		return domain.ImportBatch{}, domain.RawArtifact{}, err
	}

	batch, err := getBatch(ctx, db, batchID)
	if err != nil {
		return domain.ImportBatch{}, domain.RawArtifact{}, err
	}

	const query = `
SELECT sha256, source_format, schema_version, original_filename, raw_bytes, created_at, profile_json
FROM raw_artifacts
WHERE sha256 = ?`

	var artifact domain.RawArtifact

	err = db.QueryRowContext(ctx, query, batch.ArtifactSHA256).Scan(
		&artifact.SHA256,
		&artifact.SourceFormat,
		&artifact.SchemaVersion,
		&artifact.OriginalFilename,
		&artifact.RawBytes,
		&artifact.CreatedAt,
		&artifact.ProfileJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ImportBatch{}, domain.RawArtifact{}, fmt.Errorf(
			"artifact %q: %w",
			batch.ArtifactSHA256,
			domain.ErrNotFound,
		)
	}

	if err != nil {
		return domain.ImportBatch{}, domain.RawArtifact{}, fmt.Errorf(
			"query raw artifact: %w",
			err,
		)
	}

	return batch, artifact, nil
}

// CommitStatement atomically upserts the statement's account, inserts the
// statement and non-duplicate transactions, applies categorization rules, and
// transitions the batch to committed.
func (r *Repository) CommitStatement(
	ctx context.Context,
	batchID string,
	account domain.Account,
	stmt domain.Statement,
	txs []domain.Transaction,
) (int, []domain.AuditEvent, error) {
	inserted := 0

	var ruleEvents []domain.AuditEvent

	err := r.withTx(ctx, "commit statement", func(txCtx context.Context, tx *sql.Tx) error {
		if err := ensureBatchVerifiedTx(txCtx, tx, batchID); err != nil {
			return err
		}

		now := nowUTC()

		acctID, err := r.upsertAccountTx(
			txCtx,
			tx,
			account,
			stmt.ClosingBalance,
			stmt.PeriodEnd,
			now,
		)
		if err != nil {
			return err
		}

		stmtID, err := r.insertStatementTx(txCtx, tx, acctID, batchID, stmt, now)
		if err != nil {
			return err
		}

		count, err := r.insertStatementTransactionsTx(txCtx, tx, acctID, stmtID, batchID, txs, now)
		if err != nil {
			return err
		}

		inserted = count

		ruleRes, err := r.applyRulesTx(txCtx, tx, batchID, now)
		if err != nil {
			return err
		}

		ruleEvents = ruleRes.Events

		return markBatchCommittedTx(txCtx, tx, batchID, now)
	})
	if err != nil {
		return 0, nil, err
	}

	return inserted, ruleEvents, nil
}

// CommitPayStubs atomically inserts non-duplicate pay stubs and transitions the
// batch to committed.
func (r *Repository) CommitPayStubs(
	ctx context.Context,
	batchID string,
	stubs []domain.PayStub,
) (int, error) {
	inserted := 0

	err := r.withTx(ctx, "commit pay stubs", func(txCtx context.Context, tx *sql.Tx) error {
		if err := ensureBatchVerifiedTx(txCtx, tx, batchID); err != nil {
			return err
		}

		now := nowUTC()

		for _, stub := range stubs {
			const fingerprintQuery = `SELECT EXISTS(
				SELECT 1 FROM pay_stubs WHERE dedupe_fingerprint = ?
			)`

			exists, err := existsByFingerprintTx(
				txCtx,
				tx,
				fingerprintQuery,
				stub.DedupeFingerprint,
			)
			if err != nil {
				return fmt.Errorf("check fingerprint in pay_stubs: %w", err)
			}

			if exists {
				continue
			}

			if err = r.insertPayStubTx(txCtx, tx, batchID, stub, now); err != nil {
				return err
			}

			inserted++
		}

		return r.finishPayrollImportTx(txCtx, tx, batchID, now)
	})
	if err != nil {
		return 0, err
	}

	return inserted, nil
}

// CommitAccountSnapshot atomically upserts all accounts in a snapshot and
// transitions the batch to committed.
func (r *Repository) CommitAccountSnapshot(
	ctx context.Context,
	batchID string,
	accounts []domain.Account,
) (int, error) {
	upserted := 0

	err := r.withTx(ctx, "commit account snapshot", func(txCtx context.Context, tx *sql.Tx) error {
		if err := ensureBatchVerifiedTx(txCtx, tx, batchID); err != nil {
			return err
		}

		now := nowUTC()

		for _, acct := range accounts {
			if err := r.upsertSnapshotAccountTx(txCtx, tx, batchID, acct, now); err != nil {
				return err
			}

			upserted++
		}

		return markBatchCommittedTx(txCtx, tx, batchID, now)
	})
	if err != nil {
		return 0, err
	}

	return upserted, nil
}

// RollbackBatch atomically removes records created by batchID and marks the
// batch rolled_back. When force is false, any manually overridden record in
// batchID aborts the rollback with domain.ErrManualOverrideConflict.
func (r *Repository) RollbackBatch(
	ctx context.Context,
	batchID string,
	force bool,
) (domain.AuditEvent, error) {
	var auditEvent domain.AuditEvent

	err := r.withTx(ctx, "rollback batch", func(txCtx context.Context, tx *sql.Tx) error {
		ev, rbErr := r.rollbackBatchTx(txCtx, tx, batchID, force)
		if rbErr != nil {
			return rbErr
		}

		auditEvent = ev

		return nil
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return auditEvent, nil
}

func (r *Repository) rollbackBatchTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	force bool,
) (domain.AuditEvent, error) {
	state, _, err := queryBatchStateTx(ctx, tx, batchID)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if state != domain.BatchStateCommitted {
		return domain.AuditEvent{}, fmt.Errorf(
			"cannot rollback batch %q in state %q: %w",
			batchID,
			state,
			domain.ErrInvalidTransition,
		)
	}

	isSnapshot, err := isAccountSnapshotBatchTx(ctx, tx, batchID)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if isSnapshot {
		return r.rollbackAccountSnapshotTx(ctx, tx, batchID, force)
	}

	if !force {
		if err = ensureNoBatchOverridesTx(ctx, tx, batchID); err != nil {
			return domain.AuditEvent{}, err
		}
	}

	affectedAccountIDs, err := listBatchStatementAccountIDsTx(ctx, tx, batchID)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if err = r.deleteBatchAndSyncPayrollTx(ctx, tx, batchID); err != nil {
		return domain.AuditEvent{}, err
	}

	now := nowUTC()
	for _, accountID := range affectedAccountIDs {
		if err = recomputeAccountBalanceTx(ctx, tx, accountID, now); err != nil {
			return domain.AuditEvent{}, err
		}
	}

	return r.finalizeBatchRollbackTx(ctx, tx, batchID, force, now)
}

func (r *Repository) finalizeBatchRollbackTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	force bool,
	now string,
) (domain.AuditEvent, error) {
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE import_batches SET state = ?, rolled_back_at = ? WHERE id = ?`,
		string(domain.BatchStateRolledBack),
		now,
		batchID,
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("mark batch rolled back: %w", err)
	}

	reason := "batch rollback"
	if force {
		reason = "forced batch rollback"
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityImportBatch,
		EntityID:   batchID,
		FieldName:  "state",
		OldValue:   string(domain.BatchStateCommitted),
		NewValue:   string(domain.BatchStateRolledBack),
		Reason:     reason,
		Source:     domain.AuditSourceRollback,
		BatchID:    batchID,
		CreatedAt:  now,
	})
}

func (r *Repository) upsertAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	acct domain.Account,
	closingBalance *domain.Money,
	periodEnd domain.Date,
	now string,
) (string, error) {
	existingID, found, err := findAccountIDByKeyTx(
		ctx,
		tx,
		acct.Institution,
		acct.Name,
		acct.MaskLast4,
	)
	if err != nil {
		return "", err
	}

	if !found {
		return r.insertAccountTx(ctx, tx, acct, closingBalance, now)
	}

	if closingBalance == nil {
		return existingID, nil
	}

	shouldUpdate, err := shouldUpdateAccountBalanceTx(ctx, tx, existingID, periodEnd)
	if err != nil {
		return "", err
	}

	if shouldUpdate {
		if _, err = tx.ExecContext(
			ctx,
			`UPDATE accounts SET current_balance_cents = ?, updated_at = ? WHERE id = ?`,
			int64(*closingBalance),
			now,
			existingID,
		); err != nil {
			return "", fmt.Errorf("update account closing balance: %w", err)
		}
	}

	return existingID, nil
}

func shouldUpdateAccountBalanceTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
	periodEnd domain.Date,
) (bool, error) {
	if periodEnd.IsZero() {
		return true, nil
	}

	var newerCount int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(1) FROM statements WHERE account_id = ? AND period_end > ?`,
		accountID,
		periodEnd.String(),
	).Scan(&newerCount); err != nil {
		return false, fmt.Errorf("check newer statements for account: %w", err)
	}

	return newerCount == 0, nil
}

func (r *Repository) insertAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	acct domain.Account,
	closingBalance *domain.Money,
	now string,
) (string, error) {
	id, err := r.newID()
	if err != nil {
		return "", fmt.Errorf("generate account id: %w", err)
	}

	rateType := acct.RateType
	if !rateType.Valid() {
		rateType = domain.RateTypeAPY
	}

	balance := acct.CurrentBalance
	if closingBalance != nil {
		balance = *closingBalance
	}

	const query = `
INSERT INTO accounts (
	id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
	annual_rate_micro_pct, fee_micro_pct, monthly_contrib_cents,
	current_balance_cents, archived, created_at, updated_at, management
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		query,
		id,
		acct.Institution,
		acct.Name,
		acct.MaskLast4,
		string(acct.AccountGroup),
		string(acct.TaxBucket),
		string(rateType),
		int64(acct.AnnualRate),
		int64(acct.Fee),
		int64(acct.MonthlyContrib),
		int64(balance),
		boolToSQLInt(acct.Archived),
		now,
		now,
		string(acct.Management),
	); err != nil {
		return "", fmt.Errorf("insert account: %w", err)
	}

	return id, nil
}

func (r *Repository) upsertSnapshotAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	acct domain.Account,
	now string,
) error {
	existingID, found, err := findAccountIDByKeyTx(
		ctx,
		tx,
		acct.Institution,
		acct.Name,
		acct.MaskLast4,
	)
	if err != nil {
		return err
	}

	if !found {
		createdID, insertErr := r.insertAccountTx(ctx, tx, acct, nil, now)
		if insertErr != nil {
			return insertErr
		}

		return r.recordSnapshotCreatedTx(ctx, tx, batchID, createdID, acct.CurrentBalance, now)
	}

	if err = r.recordSnapshotUpdatedTx(
		ctx,
		tx,
		batchID,
		existingID,
		acct.CurrentBalance,
		now,
	); err != nil {
		return err
	}

	return updateSnapshotAccountRowTx(ctx, tx, existingID, acct, now)
}

func updateSnapshotAccountRowTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
	acct domain.Account,
	now string,
) error {
	const query = `
UPDATE accounts
SET account_group = ?, tax_bucket = ?, rate_type = ?,
    annual_rate_micro_pct = ?, fee_micro_pct = ?,
    monthly_contrib_cents = ?, current_balance_cents = ?, updated_at = ?
WHERE id = ?`

	if _, err := tx.ExecContext(
		ctx,
		query,
		string(acct.AccountGroup),
		string(acct.TaxBucket),
		string(acct.RateType),
		int64(acct.AnnualRate),
		int64(acct.Fee),
		int64(acct.MonthlyContrib),
		int64(acct.CurrentBalance),
		now,
		accountID,
	); err != nil {
		return fmt.Errorf("update snapshot account: %w", err)
	}

	return nil
}

func findAccountIDByKeyTx(
	ctx context.Context,
	tx *sql.Tx,
	institution, name, maskLast4 string,
) (string, bool, error) {
	const query = `SELECT id, institution, name, mask_last4 FROM accounts`

	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return "", false, fmt.Errorf("query accounts in tx: %w", err)
	}

	defer func() { _ = rows.Close() }()

	target := domain.AccountKey(institution, name, maskLast4)

	for rows.Next() {
		var id, inst, acctName, mask string
		if scanErr := rows.Scan(&id, &inst, &acctName, &mask); scanErr != nil {
			return "", false, fmt.Errorf("scan account key: %w", scanErr)
		}

		if domain.AccountKey(inst, acctName, mask) == target {
			return id, true, nil
		}
	}

	if err = rows.Err(); err != nil {
		return "", false, fmt.Errorf("iterate account keys: %w", err)
	}

	return "", false, nil
}

func (r *Repository) insertStatementTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID, batchID string,
	stmt domain.Statement,
	now string,
) (string, error) {
	id, err := r.newID()
	if err != nil {
		return "", fmt.Errorf("generate statement id: %w", err)
	}

	const query = `
INSERT INTO statements (
	id, account_id, batch_id, period_start, period_end,
	opening_balance_cents, closing_balance_cents, reconciled, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		query,
		id,
		accountID,
		batchID,
		stmt.PeriodStart.String(),
		stmt.PeriodEnd.String(),
		nullableMoney(stmt.OpeningBalance),
		nullableMoney(stmt.ClosingBalance),
		boolToSQLInt(stmt.Reconciled),
		now,
	); err != nil {
		return "", fmt.Errorf("insert statement: %w", err)
	}

	return id, nil
}

func (r *Repository) insertStatementTransactionsTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID, statementID, batchID string,
	txs []domain.Transaction,
	now string,
) (int, error) {
	occurrences := make(map[string]int, len(txs))
	inserted := 0

	for _, item := range txs {
		occKey := strings.Join([]string{
			item.PostedDate.String(),
			strconv.FormatInt(int64(item.Amount), decimalBase),
			domain.NormalizeText(item.RawDescription),
		}, txOccKeySeparator)

		occIdx := occurrences[occKey]
		occurrences[occKey] = occIdx + 1

		fp := domain.TransactionFingerprint(
			accountID,
			item.PostedDate,
			item.Amount,
			item.RawDescription,
			occIdx,
		)

		const fingerprintQuery = `SELECT EXISTS(
			SELECT 1 FROM transactions WHERE dedupe_fingerprint = ?
		)`

		exists, err := existsByFingerprintTx(ctx, tx, fingerprintQuery, fp)
		if err != nil {
			return 0, fmt.Errorf("check fingerprint in transactions: %w", err)
		}

		if exists {
			continue
		}

		if err = r.insertSingleTransactionTx(
			ctx,
			tx,
			accountID,
			statementID,
			batchID,
			fp,
			item,
			now,
		); err != nil {
			return 0, err
		}

		inserted++
	}

	return inserted, nil
}

func (r *Repository) insertSingleTransactionTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID, statementID, batchID, fp string,
	item domain.Transaction,
	now string,
) error {
	id, err := r.newID()
	if err != nil {
		return fmt.Errorf("generate transaction id: %w", err)
	}

	flowID, groupID, bucketID, err := r.resolveTransactionRefsTx(ctx, tx, item)
	if err != nil {
		return err
	}

	displayDesc := item.DisplayDescription
	if strings.TrimSpace(displayDesc) == "" {
		displayDesc = item.RawDescription
	}

	const query = `
INSERT INTO transactions (
	id, account_id, statement_id, batch_id, posted_date,
	raw_description, display_description, amount_cents, running_balance_cents,
	flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
	overridden_fields_json, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		query,
		id,
		accountID,
		nullableString(statementID),
		batchID,
		item.PostedDate.String(),
		item.RawDescription,
		displayDesc,
		int64(item.Amount),
		nullableMoney(item.RunningBalance),
		nullableString(flowID),
		nullableString(groupID),
		nullableString(bucketID),
		fp,
		emptyJSONList,
		now,
		now,
	); err != nil {
		return fmt.Errorf("insert transaction: %w", err)
	}

	return nil
}

func (r *Repository) resolveTransactionRefsTx(
	ctx context.Context,
	tx *sql.Tx,
	item domain.Transaction,
) (string, string, string, error) {
	flowID, err := resolveOptionalFlowTypeIDTx(ctx, tx, item.FlowTypeID)
	if err != nil {
		return "", "", "", err
	}

	bucketID, err := resolveOptionalBucketIDTx(ctx, tx, item.BucketID)
	if err != nil {
		return "", "", "", err
	}

	groupID, err := r.resolveOptionalMerchantGroupIDTx(ctx, tx, item.MerchantGroupID, bucketID)
	if err != nil {
		return "", "", "", err
	}

	return flowID, groupID, bucketID, nil
}

func (r *Repository) insertPayStubTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	stub domain.PayStub,
	now string,
) error {
	id, err := r.newID()
	if err != nil {
		return fmt.Errorf("generate pay stub id: %w", err)
	}

	const query = `
INSERT INTO pay_stubs (
	id, batch_id, pay_date, source, stub_type, status,
	gross_cents, pre_tax_cents, fed_cents, state_cents,
	ss_cents, med_cents, net_cents, dedupe_fingerprint,
	overridden_fields_json, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		query,
		id,
		batchID,
		stub.PayDate.String(),
		stub.Source,
		string(stub.StubType),
		string(stub.Status),
		int64(stub.Gross),
		int64(stub.PreTax),
		int64(stub.Fed),
		int64(stub.State),
		int64(stub.SS),
		int64(stub.Med),
		int64(stub.Net),
		stub.DedupeFingerprint,
		emptyJSONList,
		now,
		now,
	); err != nil {
		return fmt.Errorf("insert pay stub: %w", err)
	}

	return nil
}

func existsByFingerprintTx(
	ctx context.Context,
	tx *sql.Tx,
	query string,
	fingerprint string,
) (bool, error) {
	var exists bool
	if err := tx.QueryRowContext(ctx, query, fingerprint).Scan(&exists); err != nil {
		return false, fmt.Errorf("query fingerprint: %w", err)
	}

	return exists, nil
}

func ensureBatchVerifiedTx(ctx context.Context, tx *sql.Tx, batchID string) error {
	state, duplicate, err := queryBatchStateTx(ctx, tx, batchID)
	if err != nil {
		return err
	}

	if state != domain.BatchStateVerified {
		return fmt.Errorf(
			"cannot commit batch %q in state %q: %w",
			batchID,
			state,
			domain.ErrInvalidTransition,
		)
	}

	if duplicate {
		return fmt.Errorf("batch %q: %w", batchID, domain.ErrDuplicateArtifact)
	}

	return nil
}

func markBatchCommittedTx(ctx context.Context, tx *sql.Tx, batchID, now string) error {
	const query = `
UPDATE import_batches
SET state = ?, committed_at = ?
WHERE id = ? AND state = ?
RETURNING id`

	var updatedID string

	err := tx.QueryRowContext(
		ctx,
		query,
		string(domain.BatchStateCommitted),
		now,
		batchID,
		string(domain.BatchStateVerified),
	).Scan(&updatedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf(
			"batch %q not in verified state: %w",
			batchID,
			domain.ErrInvalidTransition,
		)
	}

	if err != nil {
		return fmt.Errorf("mark batch committed: %w", err)
	}

	return nil
}

func queryBatchStateTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
) (domain.BatchStateName, bool, error) {
	var (
		stateRaw  string
		duplicate bool
	)

	err := tx.QueryRowContext(
		ctx,
		`SELECT current_batch.state, EXISTS (
  SELECT 1 FROM import_batches prior
  WHERE prior.artifact_sha256 = current_batch.artifact_sha256
    AND prior.state = 'committed' AND prior.id <> current_batch.id
) FROM import_batches current_batch WHERE current_batch.id = ?`,
		batchID,
	).Scan(&stateRaw, &duplicate)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("batch %q: %w", batchID, domain.ErrNotFound)
	}

	if err != nil {
		return "", false, fmt.Errorf("query batch state: %w", err)
	}

	return domain.BatchStateName(stateRaw), duplicate, nil
}

func ensureNoBatchOverridesTx(ctx context.Context, tx *sql.Tx, batchID string) error {
	var txOverrides int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(1) FROM transactions
		 WHERE batch_id = ? AND overridden_fields_json != '[]' AND overridden_fields_json != ''`,
		batchID,
	).Scan(&txOverrides); err != nil {
		return fmt.Errorf("check transaction overrides for batch: %w", err)
	}

	if txOverrides > 0 {
		return fmt.Errorf(
			"batch %q has %d manually overridden transaction(s): %w",
			batchID,
			txOverrides,
			domain.ErrManualOverrideConflict,
		)
	}

	var stubOverrides int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(1) FROM pay_stubs
		 WHERE batch_id = ? AND overridden_fields_json != '[]' AND overridden_fields_json != ''`,
		batchID,
	).Scan(&stubOverrides); err != nil {
		return fmt.Errorf("check pay stub overrides for batch: %w", err)
	}

	if stubOverrides > 0 {
		return fmt.Errorf(
			"batch %q has %d manually overridden pay stub(s): %w",
			batchID,
			stubOverrides,
			domain.ErrManualOverrideConflict,
		)
	}

	return nil
}

func deleteBatchRecordsTx(ctx context.Context, tx *sql.Tx, batchID string) error {
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM transactions WHERE batch_id = ?`,
		batchID,
	); err != nil {
		return fmt.Errorf("delete batch transactions: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM statements WHERE batch_id = ?`,
		batchID,
	); err != nil {
		return fmt.Errorf("delete batch statements: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM pay_stubs WHERE batch_id = ?`,
		batchID,
	); err != nil {
		return fmt.Errorf("delete batch pay stubs: %w", err)
	}

	return nil
}

func isAccountSnapshotBatchTx(ctx context.Context, tx *sql.Tx, batchID string) (bool, error) {
	var raw []byte

	err := tx.QueryRowContext(
		ctx,
		`SELECT ra.raw_bytes
		 FROM import_batches ib
		 JOIN raw_artifacts ra ON ra.sha256 = ib.artifact_sha256
		 WHERE ib.id = ?`,
		batchID,
	).Scan(&raw)
	if err != nil {
		return false, fmt.Errorf("query batch artifact payload type: %w", err)
	}

	var env struct {
		PayloadType string `json:"payload_type"`
	}
	if jsonErr := json.Unmarshal(raw, &env); jsonErr == nil &&
		domain.PayloadType(env.PayloadType) == domain.PayloadTypeAccountSnapshot {
		return true, nil
	}

	return false, nil
}

func listBatchStatementAccountIDsTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
) ([]string, error) {
	rows, err := tx.QueryContext(
		ctx,
		`SELECT DISTINCT account_id FROM statements WHERE batch_id = ?`,
		batchID,
	)
	if err != nil {
		return nil, fmt.Errorf("query batch statement accounts: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var accountIDs []string

	for rows.Next() {
		var accountID string
		if scanErr := rows.Scan(&accountID); scanErr != nil {
			return nil, fmt.Errorf("scan batch statement account id: %w", scanErr)
		}

		accountIDs = append(accountIDs, accountID)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate batch statement accounts: %w", err)
	}

	return accountIDs, nil
}

func recomputeAccountBalanceTx(ctx context.Context, tx *sql.Tx, accountID, now string) error {
	var closing sql.NullInt64

	err := tx.QueryRowContext(
		ctx,
		`SELECT closing_balance_cents
		 FROM statements
		 WHERE account_id = ? AND closing_balance_cents IS NOT NULL
		 ORDER BY period_end DESC, created_at DESC
		 LIMIT 1`,
		accountID,
	).Scan(&closing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("query latest remaining statement balance: %w", err)
	}

	var balance int64
	if closing.Valid {
		balance = closing.Int64
	}

	if _, err = tx.ExecContext(
		ctx,
		`UPDATE accounts SET current_balance_cents = ?, updated_at = ? WHERE id = ?`,
		balance,
		now,
		accountID,
	); err != nil {
		return fmt.Errorf("recompute account balance: %w", err)
	}

	return nil
}
