package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type rowScanner interface {
	Scan(dest ...any) error
}

// HasCommittedArtifact reports whether any committed import batch references sha256.
func (r *Repository) HasCommittedArtifact(ctx context.Context, sha256 string) (bool, error) {
	db, err := r.db()
	if err != nil {
		return false, err
	}

	const query = `
SELECT COUNT(1)
FROM import_batches
WHERE artifact_sha256 = ? AND state = ?`

	var count int
	if err = db.QueryRowContext(
		ctx,
		query,
		sha256,
		string(domain.BatchStateCommitted),
	).Scan(&count); err != nil {
		return false, fmt.Errorf("query committed artifact: %w", err)
	}

	return count > 0, nil
}

// FindAccountByKey looks up an account matching institution, name, and mask_last4
// using normalized domain.AccountKey comparison.
func (r *Repository) FindAccountByKey(
	ctx context.Context,
	institution, name, maskLast4 string,
) (domain.Account, bool, error) {
	accounts, err := r.ListAccounts(ctx)
	if err != nil {
		return domain.Account{}, false, err
	}

	targetKey := domain.AccountKey(institution, name, maskLast4)
	for _, acct := range accounts {
		if domain.AccountKey(acct.Institution, acct.Name, acct.MaskLast4) == targetKey {
			return acct, true, nil
		}
	}

	var zero domain.Account

	return zero, false, nil
}

// LatestStatementForAccount returns the most recent statement for accountID by
// period_end descending.
func (r *Repository) LatestStatementForAccount(
	ctx context.Context,
	accountID string,
) (domain.Statement, bool, error) {
	db, err := r.db()
	if err != nil {
		var zero domain.Statement

		return zero, false, err
	}

	const query = `
SELECT id, account_id, batch_id, period_start, period_end,
       opening_balance_cents, closing_balance_cents, reconciled, created_at
FROM statements
WHERE account_id = ?
ORDER BY period_end DESC, created_at DESC
LIMIT 1`

	stmt, err := scanStatement(db.QueryRowContext(ctx, query, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		var zero domain.Statement

		return zero, false, nil
	}

	if err != nil {
		var zero domain.Statement

		return zero, false, fmt.Errorf("query latest statement: %w", err)
	}

	return stmt, true, nil
}

func scanStatement(s rowScanner) (domain.Statement, error) {
	var (
		stmt       domain.Statement
		startRaw   string
		endRaw     string
		openNull   sql.NullInt64
		closeNull  sql.NullInt64
		reconciled int
	)

	if err := s.Scan(
		&stmt.ID,
		&stmt.AccountID,
		&stmt.BatchID,
		&startRaw,
		&endRaw,
		&openNull,
		&closeNull,
		&reconciled,
		&stmt.CreatedAt,
	); err != nil {
		return domain.Statement{}, fmt.Errorf("scan statement: %w", err)
	}

	var err error

	stmt.PeriodStart, err = domain.ParseDate(startRaw)
	if err != nil {
		return domain.Statement{}, fmt.Errorf("parse statement period_start: %w", err)
	}

	stmt.PeriodEnd, err = domain.ParseDate(endRaw)
	if err != nil {
		return domain.Statement{}, fmt.Errorf("parse statement period_end: %w", err)
	}

	stmt.OpeningBalance = moneyPtrFromNull(openNull)
	stmt.ClosingBalance = moneyPtrFromNull(closeNull)
	stmt.Reconciled = reconciled == sqlBoolTrue

	return stmt, nil
}

// FindTransactionByFingerprint looks up a transaction by its dedupe_fingerprint.
func (r *Repository) FindTransactionByFingerprint(
	ctx context.Context,
	fingerprint string,
) (domain.Transaction, bool, error) {
	db, err := r.db()
	if err != nil {
		return domain.Transaction{}, false, err
	}

	const query = `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions
WHERE dedupe_fingerprint = ?`

	tx, err := scanTransaction(db.QueryRowContext(ctx, query, fingerprint))
	if errors.Is(err, sql.ErrNoRows) {
		var zero domain.Transaction

		return zero, false, nil
	}

	if err != nil {
		return domain.Transaction{}, false, fmt.Errorf("query transaction by fingerprint: %w", err)
	}

	return tx, true, nil
}

// FindPayStubByFingerprint looks up a pay stub by its dedupe_fingerprint.
func (r *Repository) FindPayStubByFingerprint(
	ctx context.Context,
	fingerprint string,
) (domain.PayStub, bool, error) {
	db, err := r.db()
	if err != nil {
		return domain.PayStub{}, false, err
	}

	const query = `
SELECT id, batch_id, pay_date, source, stub_type, status,
       gross_cents, pre_tax_cents, fed_cents, state_cents,
       ss_cents, med_cents, net_cents, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM pay_stubs
WHERE dedupe_fingerprint = ?`

	ps, err := scanPayStub(db.QueryRowContext(ctx, query, fingerprint))
	if errors.Is(err, sql.ErrNoRows) {
		var zero domain.PayStub

		return zero, false, nil
	}

	if err != nil {
		return domain.PayStub{}, false, fmt.Errorf("query pay stub by fingerprint: %w", err)
	}

	return ps, true, nil
}

// ListAccounts returns all accounts ordered by institution and name.
func (r *Repository) ListAccounts(ctx context.Context) ([]domain.Account, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT id, institution, name, mask_last4, account_group, tax_bucket,
       rate_type, annual_rate_micro_pct, fee_micro_pct,
       monthly_contrib_cents, current_balance_cents, archived,
       created_at, updated_at, management
FROM accounts
ORDER BY institution ASC, name ASC, mask_last4 ASC`

	return readRows(ctx, db, "accounts", query, scanAccount)
}

// ListTransactions returns transactions matching filter ordered by posted_date DESC.
func (r *Repository) ListTransactions(
	ctx context.Context,
	filter ledger.TransactionFilter,
) ([]domain.Transaction, error) {
	if err := ledger.ValidateTransactionFilter(filter); err != nil {
		return nil, fmt.Errorf("validate transaction filter: %w", err)
	}

	db, err := r.db()
	if err != nil {
		return nil, err
	}

	query, args := buildListTransactionsQuery(filter)

	return readRows(ctx, db, "transactions", query, scanTransaction, args...)
}

// GetTransaction returns a single transaction by ID or domain.ErrNotFound.
func (r *Repository) GetTransaction(
	ctx context.Context,
	id string,
) (domain.Transaction, error) {
	db, err := r.db()
	if err != nil {
		return domain.Transaction{}, err
	}

	const query = `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions
WHERE id = ?`

	tx, err := scanTransaction(db.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, fmt.Errorf("transaction %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get transaction %q: %w", id, err)
	}

	return tx, nil
}

// ListPayStubs returns all pay stubs ordered by pay_date DESC.
func (r *Repository) ListPayStubs(ctx context.Context) ([]domain.PayStub, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT id, batch_id, pay_date, source, stub_type, status,
       gross_cents, pre_tax_cents, fed_cents, state_cents,
       ss_cents, med_cents, net_cents, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM pay_stubs
ORDER BY pay_date DESC, id ASC`

	return readRows(ctx, db, "pay stubs", query, scanPayStub)
}

// ListBatches returns all import batches ordered by created_at DESC.
func (r *Repository) ListBatches(ctx context.Context) ([]domain.ImportBatch, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT id, state, source_format, schema_version, artifact_sha256,
       summary_json, created_at, committed_at, rolled_back_at
FROM import_batches
ORDER BY created_at DESC, id ASC`

	return readRows(ctx, db, "batches", query, scanBatch)
}

// GetBatch returns a single import batch by ID or domain.ErrNotFound.
func (r *Repository) GetBatch(ctx context.Context, id string) (domain.ImportBatch, error) {
	db, err := r.db()
	if err != nil {
		return domain.ImportBatch{}, err
	}

	return getBatch(ctx, db, id)
}

func getBatch(ctx context.Context, db rowQuerier, id string) (domain.ImportBatch, error) {
	const query = `
SELECT id, state, source_format, schema_version, artifact_sha256,
       summary_json, created_at, committed_at, rolled_back_at
FROM import_batches
WHERE id = ?`

	batch, err := scanBatch(db.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ImportBatch{}, fmt.Errorf("batch %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.ImportBatch{}, fmt.Errorf("get batch %q: %w", id, err)
	}

	return batch, nil
}

// ListAuditEvents returns audit events filtered by optional entityType and entityID.
func (r *Repository) ListAuditEvents(
	ctx context.Context,
	entityType, entityID string,
) ([]domain.AuditEvent, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	query, args := buildListAuditEventsQuery(entityType, entityID)

	return readRows(ctx, db, "audit events", query, scanAuditEvent, args...)
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readRows[T any](
	ctx context.Context,
	db rowsQuerier,
	entity, query string,
	scan func(rowScanner) (T, error),
	args ...any,
) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query %s: %w", entity, err)
	}

	defer func() { _ = rows.Close() }()

	var out []T

	for rows.Next() {
		value, scanErr := scan(rows)
		if scanErr != nil {
			return nil, scanErr
		}

		out = append(out, value)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s: %w", entity, err)
	}

	return out, nil
}

func buildListTransactionsQuery(filter ledger.TransactionFilter) (string, []any) {
	clauses, args := buildTransactionFilterClauses(filter)

	base := `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions`

	if len(clauses) > 0 {
		base += " WHERE " + strings.Join(clauses, " AND ")
	}

	base += " ORDER BY posted_date DESC, id ASC"

	return base, args
}

func buildTransactionFilterClauses(filter ledger.TransactionFilter) ([]string, []any) {
	var (
		clauses []string
		args    []any
	)

	addEq := func(col, val string) {
		if strings.TrimSpace(val) != "" {
			clauses = append(clauses, col+" = ?")
			args = append(args, val)
		}
	}

	addEq("account_id", filter.AccountID)
	addEq("batch_id", filter.BatchID)
	addEq("bucket_id", filter.BucketID)
	addEq("flow_type_id", filter.FlowTypeID)
	addEq("merchant_group_id", filter.MerchantGroupID)

	if !filter.DateFrom.IsZero() {
		clauses = append(clauses, "posted_date >= ?")
		args = append(args, filter.DateFrom.String())
	}

	if !filter.DateTo.IsZero() {
		clauses = append(clauses, "posted_date <= ?")
		args = append(args, filter.DateTo.String())
	}

	if filter.OnlyOverridden {
		clauses = append(clauses, "overridden_fields_json != '[]' AND overridden_fields_json != ''")
	}

	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + escapeLikeLiteral(strings.ToLower(search)) + "%"

		clauses = append(
			clauses,
			`(LOWER(display_description) LIKE ? ESCAPE '\' OR LOWER(raw_description) LIKE ? ESCAPE '\')`,
		)
		args = append(args, pattern, pattern)
	}

	return clauses, args
}

func escapeLikeLiteral(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

	return r.Replace(s)
}

func buildListAuditEventsQuery(entityType, entityID string) (string, []any) {
	var (
		clauses []string
		args    []any
	)

	if strings.TrimSpace(entityType) != "" {
		clauses = append(clauses, "entity_type = ?")
		args = append(args, entityType)
	}

	if strings.TrimSpace(entityID) != "" {
		clauses = append(clauses, "entity_id = ?")
		args = append(args, entityID)
	}

	base := `
SELECT id, entity_type, entity_id, field_name, old_value, new_value,
       reason, source, batch_id, created_at
FROM audit_events`

	if len(clauses) > 0 {
		base += " WHERE " + strings.Join(clauses, " AND ")
	}

	base += " ORDER BY created_at ASC, id ASC"

	return base, args
}

func scanAccount(s rowScanner) (domain.Account, error) {
	var (
		acct     domain.Account
		group    string
		taxBkt   string
		rateType string
		archived int
	)

	if err := s.Scan(
		&acct.ID,
		&acct.Institution,
		&acct.Name,
		&acct.MaskLast4,
		&group,
		&taxBkt,
		&rateType,
		&acct.AnnualRate,
		&acct.Fee,
		&acct.MonthlyContrib,
		&acct.CurrentBalance,
		&archived,
		&acct.CreatedAt,
		&acct.UpdatedAt,
		&acct.Management,
	); err != nil {
		return domain.Account{}, fmt.Errorf("scan account: %w", err)
	}

	acct.AccountGroup = domain.AccountGroup(group)
	acct.TaxBucket = domain.TaxBucket(taxBkt)
	acct.RateType = domain.RateType(rateType)
	acct.Archived = archived == sqlBoolTrue

	return acct, nil
}

func scanTransaction(s rowScanner) (domain.Transaction, error) {
	var (
		tx            domain.Transaction
		stmtID        sql.NullString
		postedRaw     string
		runningNull   sql.NullInt64
		flowID        sql.NullString
		groupID       sql.NullString
		bucketID      sql.NullString
		overriddenRaw string
	)

	if err := s.Scan(
		&tx.ID,
		&tx.AccountID,
		&stmtID,
		&tx.BatchID,
		&postedRaw,
		&tx.RawDescription,
		&tx.DisplayDescription,
		&tx.Amount,
		&runningNull,
		&flowID,
		&groupID,
		&bucketID,
		&tx.DedupeFingerprint,
		&overriddenRaw,
		&tx.CreatedAt,
		&tx.UpdatedAt,
	); err != nil {
		return domain.Transaction{}, fmt.Errorf("scan transaction: %w", err)
	}

	parsedDate, err := domain.ParseDate(postedRaw)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("parse transaction posted_date: %w", err)
	}

	overridden, err := decodeOverriddenFields(overriddenRaw)
	if err != nil {
		return domain.Transaction{}, err
	}

	tx.StatementID = stmtID.String
	tx.PostedDate = parsedDate
	tx.RunningBalance = moneyPtrFromNull(runningNull)
	tx.FlowTypeID = flowID.String
	tx.MerchantGroupID = groupID.String
	tx.BucketID = bucketID.String
	tx.OverriddenFields = overridden

	return tx, nil
}

func scanPayStub(s rowScanner) (domain.PayStub, error) {
	var (
		ps            domain.PayStub
		payDateRaw    string
		stubType      string
		status        string
		overriddenRaw string
	)

	if err := s.Scan(
		&ps.ID,
		&ps.BatchID,
		&payDateRaw,
		&ps.Source,
		&stubType,
		&status,
		&ps.Gross,
		&ps.PreTax,
		&ps.Fed,
		&ps.State,
		&ps.SS,
		&ps.Med,
		&ps.Net,
		&ps.DedupeFingerprint,
		&overriddenRaw,
		&ps.CreatedAt,
		&ps.UpdatedAt,
	); err != nil {
		return domain.PayStub{}, fmt.Errorf("scan pay stub: %w", err)
	}

	parsedDate, err := domain.ParseDate(payDateRaw)
	if err != nil {
		return domain.PayStub{}, fmt.Errorf("parse pay_stub pay_date: %w", err)
	}

	overridden, err := decodeOverriddenFields(overriddenRaw)
	if err != nil {
		return domain.PayStub{}, err
	}

	ps.PayDate = parsedDate
	ps.StubType = domain.StubType(stubType)
	ps.Status = domain.StubStatus(status)
	ps.OverriddenFields = overridden

	return ps, nil
}

func scanBatch(s rowScanner) (domain.ImportBatch, error) {
	var (
		batch        domain.ImportBatch
		stateRaw     string
		committedAt  sql.NullString
		rolledBackAt sql.NullString
	)

	if err := s.Scan(
		&batch.ID,
		&stateRaw,
		&batch.SourceFormat,
		&batch.SchemaVersion,
		&batch.ArtifactSHA256,
		&batch.SummaryJSON,
		&batch.CreatedAt,
		&committedAt,
		&rolledBackAt,
	); err != nil {
		return domain.ImportBatch{}, fmt.Errorf("scan import batch: %w", err)
	}

	batch.State = domain.BatchStateName(stateRaw)
	batch.CommittedAt = committedAt.String
	batch.RolledBackAt = rolledBackAt.String

	return batch, nil
}

func scanAuditEvent(s rowScanner) (domain.AuditEvent, error) {
	var (
		ev        domain.AuditEvent
		sourceRaw string
		batchID   sql.NullString
	)

	if err := s.Scan(
		&ev.ID,
		&ev.EntityType,
		&ev.EntityID,
		&ev.FieldName,
		&ev.OldValue,
		&ev.NewValue,
		&ev.Reason,
		&sourceRaw,
		&batchID,
		&ev.CreatedAt,
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("scan audit event: %w", err)
	}

	ev.Source = domain.AuditSource(sourceRaw)
	ev.BatchID = batchID.String

	return ev, nil
}

// ListCommittedBatchesWithArtifacts returns all committed import batches paired
// with their immutable raw_artifacts in deterministic chronological replay
// order (committed_at ASC, id ASC).
func (r *Repository) ListCommittedBatchesWithArtifacts(
	ctx context.Context,
) ([]ledger.CommittedBatchArtifact, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT b.id, b.state, b.source_format, b.schema_version, b.artifact_sha256,
       b.summary_json, b.created_at, b.committed_at, b.rolled_back_at,
       a.sha256, a.source_format, a.schema_version, a.original_filename, a.raw_bytes, a.created_at, a.profile_json
FROM import_batches b
JOIN raw_artifacts a ON a.sha256 = b.artifact_sha256
WHERE b.state = 'committed'
ORDER BY b.committed_at ASC, b.id ASC`

	return readRows(
		ctx,
		db,
		"committed batches with artifacts",
		query,
		scanCommittedBatchArtifact,
	)
}

func scanCommittedBatchArtifact(s rowScanner) (ledger.CommittedBatchArtifact, error) {
	var (
		out          ledger.CommittedBatchArtifact
		stateRaw     string
		committedAt  sql.NullString
		rolledBackAt sql.NullString
	)

	if err := s.Scan(
		&out.Batch.ID,
		&stateRaw,
		&out.Batch.SourceFormat,
		&out.Batch.SchemaVersion,
		&out.Batch.ArtifactSHA256,
		&out.Batch.SummaryJSON,
		&out.Batch.CreatedAt,
		&committedAt,
		&rolledBackAt,
		&out.Artifact.SHA256,
		&out.Artifact.SourceFormat,
		&out.Artifact.SchemaVersion,
		&out.Artifact.OriginalFilename,
		&out.Artifact.RawBytes,
		&out.Artifact.CreatedAt,
		&out.Artifact.ProfileJSON,
	); err != nil {
		return ledger.CommittedBatchArtifact{}, fmt.Errorf("scan committed batch artifact: %w", err)
	}

	out.Batch.State = domain.BatchStateName(stateRaw)
	out.Batch.CommittedAt = committedAt.String
	out.Batch.RolledBackAt = rolledBackAt.String

	return out, nil
}
