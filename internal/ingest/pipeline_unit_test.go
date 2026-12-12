package ingest_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	csvadaptor "github.com/brian-nunez/private-ledger/internal/ingest/adaptors/csv"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

type fakeDecoder struct {
	format  string
	payload *schema.ImportPayload
	err     error
}

func (d *fakeDecoder) Format() string { return d.format }

func (d *fakeDecoder) Decode(_ []byte, _ string) (*schema.ImportPayload, error) {
	if d.err != nil {
		return nil, d.err
	}

	return d.payload, nil
}

type fakeReader struct {
	err         error
	hasArtifact bool
}

func (r *fakeReader) HasCommittedArtifact(_ context.Context, _ string) (bool, error) {
	return r.hasArtifact, r.err
}

func (r *fakeReader) FindAccountByKey(
	_ context.Context,
	_, _, _ string,
) (domain.Account, bool, error) {
	return domain.Account{}, false, r.err
}

func (r *fakeReader) LatestStatementForAccount(
	_ context.Context,
	_ string,
) (domain.Statement, bool, error) {
	return domain.Statement{}, false, r.err
}

func (r *fakeReader) FindTransactionByFingerprint(
	_ context.Context,
	_ string,
) (domain.Transaction, bool, error) {
	return domain.Transaction{}, false, r.err
}

func (r *fakeReader) FindPayStubByFingerprint(
	_ context.Context,
	_ string,
) (domain.PayStub, bool, error) {
	return domain.PayStub{}, false, r.err
}

func (r *fakeReader) GetIncomeBaseline(
	_ context.Context,
	_ int,
) (domain.IncomeBaseline, bool, error) {
	return domain.IncomeBaseline{}, false, r.err
}

func (r *fakeReader) YTDActualPayStubGross(
	_ context.Context,
	_ int,
) (domain.Money, error) {
	return 0, r.err
}

type fakeBatchStore struct {
	stageErr          error
	updateStateErr    error
	getBatchErr       error
	commitStmtErr     error
	commitPayStubErr  error
	commitSnapshotErr error
	rollbackErr       error
	rejectErr         error
	rejectEvent       domain.AuditEvent

	stagedArtifact domain.RawArtifact
	stagedBatch    domain.ImportBatch
	loadedBatch    domain.ImportBatch
	loadedArtifact domain.RawArtifact
	committedAcct  domain.Account
	committedStmt  domain.Statement
}

func (s *fakeBatchStore) StageBatch(
	_ context.Context,
	artifact domain.RawArtifact,
	batch domain.ImportBatch,
) error {
	s.stagedArtifact = artifact
	s.stagedBatch = batch

	return s.stageErr
}

func (s *fakeBatchStore) UpdateBatchState(
	_ context.Context,
	_ string,
	_ domain.BatchStateName,
	_ string,
) error {
	return s.updateStateErr
}

func (s *fakeBatchStore) GetBatchWithArtifact(
	_ context.Context,
	_ string,
) (domain.ImportBatch, domain.RawArtifact, error) {
	return s.loadedBatch, s.loadedArtifact, s.getBatchErr
}

func (s *fakeBatchStore) CommitStatement(
	_ context.Context,
	_ string,
	account domain.Account,
	stmt domain.Statement,
	txs []domain.Transaction,
) (int, []domain.AuditEvent, error) {
	s.committedAcct = account
	s.committedStmt = stmt

	return len(txs), nil, s.commitStmtErr
}

func (s *fakeBatchStore) CommitPayStubs(
	_ context.Context,
	_ string,
	stubs []domain.PayStub,
) (int, error) {
	return len(stubs), s.commitPayStubErr
}

func (s *fakeBatchStore) CommitAccountSnapshot(
	_ context.Context,
	_ string,
	accounts []domain.Account,
) (int, error) {
	return len(accounts), s.commitSnapshotErr
}

func (s *fakeBatchStore) RollbackBatch(
	_ context.Context,
	_ string,
	_ bool,
) (domain.AuditEvent, error) {
	return domain.AuditEvent{ID: "rb-1", Source: domain.AuditSourceRollback}, s.rollbackErr
}

func (s *fakeBatchStore) RejectBatch(
	_ context.Context,
	_ string,
	_ string,
) (domain.AuditEvent, error) {
	return s.rejectEvent, s.rejectErr
}

func mustDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", raw, err)
	}

	return d
}

func validStatementPayload(
	t *testing.T,
	opening, closing *domain.Money,
	apy *domain.MicroPct,
) *schema.ImportPayload {
	t.Helper()

	return &schema.ImportPayload{
		SchemaVersion:   1,
		OriginalVersion: 0,
		PayloadType:     domain.PayloadTypeStatement,
		SourceFormat:    "fake",
		Source:          "test",
		ArtifactSHA256:  "abc123",
		Statement: &schema.StatementPayload{
			Account: schema.AccountRef{
				Institution:  "Amex",
				Name:         "Checking",
				MaskLast4:    "1234",
				AccountGroup: domain.AccountGroupCash,
				TaxBucket:    domain.TaxBucketTaxable,
			},
			Period: schema.PeriodRange{
				StartDate: mustDate(t, "2026-11-01"),
				EndDate:   mustDate(t, "2026-11-30"),
			},
			OpeningBalance: opening,
			ClosingBalance: closing,
			APYPct:         apy,
			Transactions: []schema.StatementTransaction{
				{
					PostedDate:  mustDate(t, "2026-11-10"),
					Description: "COFFEE",
					Amount:      -500,
				},
			},
		},
	}
}

func TestBatchAccessorsAndNilObservers(t *testing.T) {
	t.Parallel()

	b, err := ingest.NewBatch(domain.ImportBatch{ID: "b-acc", State: domain.BatchStateStaged})
	if err != nil {
		t.Fatalf("NewBatch: %v", err)
	}

	if b.ID() != "b-acc" {
		t.Fatalf("ID() = %q, want b-acc", b.ID())
	}

	b.Subscribe(nil)
	b.Unsubscribe(nil)

	if b.Record().State != domain.BatchStateStaged {
		t.Fatalf("Record().State = %q, want staged", b.Record().State)
	}
}

func TestPipelineBuilderReaderMissingAndNilOptions(t *testing.T) {
	t.Parallel()

	dec := &fakeDecoder{format: "fake"}
	store := &fakeBatchStore{}

	if _, err := ingest.NewPipelineBuilder().
		WithDecoder(nil).
		WithDecoder(dec).
		WithStore(store).
		WithObserver(nil).
		Build(); !errors.Is(err, ingest.ErrInvalidPipelineConfig) {
		t.Fatalf("expected ErrInvalidPipelineConfig when reader missing, got %v", err)
	}
}

func TestPipelineDryRunAndStageErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")

	p, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "fake", err: boom}).
		WithStore(&fakeBatchStore{}).
		WithReader(&fakeReader{}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err = p.DryRun(ctx, "unknown", nil, "f.json"); !errors.Is(
		err,
		ingest.ErrUnsupportedFormat,
	) {
		t.Fatalf("expected ErrUnsupportedFormat, got %v", err)
	}

	if _, err = p.DryRun(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected decode error from DryRun, got %v", err)
	}

	if _, err = p.StageAndVerify(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected decode error from StageAndVerify, got %v", err)
	}

	payload := validStatementPayload(t, nil, nil, nil)

	pReadErr, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "fake", payload: payload}).
		WithStore(&fakeBatchStore{}).
		WithReader(&fakeReader{err: boom}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err = pReadErr.DryRun(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected verify error from DryRun, got %v", err)
	}

	if _, err = pReadErr.StageAndVerify(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected verify error from StageAndVerify, got %v", err)
	}
}

func TestPipelineStageIDGenVersionAndStoreErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")
	payload := validStatementPayload(t, nil, nil, nil)

	pIDErr, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "fake", payload: payload}).
		WithStore(&fakeBatchStore{}).
		WithReader(&fakeReader{}).
		WithIDGenerator(func() (string, error) { return "", boom }).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err = pIDErr.StageAndVerify(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected idGen error, got %v", err)
	}

	storeStageErr := &fakeBatchStore{stageErr: boom}

	pStageErr, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "fake", payload: payload}).
		WithStore(storeStageErr).
		WithReader(&fakeReader{}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err = pStageErr.StageAndVerify(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected StageBatch error, got %v", err)
	}

	if storeStageErr.stagedArtifact.SchemaVersion != 1 {
		t.Fatalf(
			"expected SchemaVersion fallback to 1 when OriginalVersion==0, got %d",
			storeStageErr.stagedArtifact.SchemaVersion,
		)
	}

	payloadWithOrig := validStatementPayload(t, nil, nil, nil)
	payloadWithOrig.SchemaVersion = 2
	payloadWithOrig.OriginalVersion = 1
	storeUpdateErr := &fakeBatchStore{updateStateErr: boom}

	pUpdateErr, err := ingest.NewPipelineBuilder().
		WithDecoder(&fakeDecoder{format: "fake", payload: payloadWithOrig}).
		WithStore(storeUpdateErr).
		WithReader(&fakeReader{}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, err = pUpdateErr.StageAndVerify(ctx, "fake", nil, "f.json"); !errors.Is(err, boom) {
		t.Fatalf("expected UpdateBatchState error, got %v", err)
	}

	if storeUpdateErr.stagedArtifact.SchemaVersion != 1 {
		t.Fatalf(
			"expected OriginalVersion 1 preserved, got %d",
			storeUpdateErr.stagedArtifact.SchemaVersion,
		)
	}
}

func TestPipelineCommitConversionAndErrorPaths(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")

	openBal := domain.Money(1000)
	closeBal := domain.Money(500)
	apy := domain.MicroPct(42500)

	cases := []struct {
		name           string
		opening        *domain.Money
		closing        *domain.Money
		apy            *domain.MicroPct
		wantReconciled bool
		wantRate       domain.MicroPct
	}{
		{"both balances and apy", &openBal, &closeBal, &apy, true, apy},
		{"missing opening", nil, &closeBal, nil, false, 0},
		{"missing closing", &openBal, nil, nil, false, 0},
	}

	for _, tc := range cases {
		store := &fakeBatchStore{
			loadedBatch: domain.ImportBatch{
				ID:             "b1",
				State:          domain.BatchStateVerified,
				ArtifactSHA256: domain.SHA256Hex(nil),
			},
			loadedArtifact: domain.RawArtifact{
				SHA256:           domain.SHA256Hex(nil),
				SourceFormat:     "fake",
				OriginalFilename: "s.json",
			},
		}
		payload := validStatementPayload(t, tc.opening, tc.closing, tc.apy)

		p, err := ingest.NewPipelineBuilder().
			WithDecoder(&fakeDecoder{format: "fake", payload: payload}).
			WithStore(store).
			WithReader(&fakeReader{}).
			Build()
		if err != nil {
			t.Fatalf("%s: Build: %v", tc.name, err)
		}

		if _, err = p.Commit(ctx, "b1"); err != nil {
			t.Fatalf("%s: Commit: %v", tc.name, err)
		}

		if store.committedStmt.Reconciled != tc.wantReconciled {
			t.Errorf(
				"%s: Reconciled = %v, want %v",
				tc.name,
				store.committedStmt.Reconciled,
				tc.wantReconciled,
			)
		}

		if store.committedAcct.AnnualRate != tc.wantRate {
			t.Errorf(
				"%s: AnnualRate = %d, want %d",
				tc.name,
				store.committedAcct.AnnualRate,
				tc.wantRate,
			)
		}
	}

	assertCommitErr := func(
		label string,
		dec *fakeDecoder,
		store *fakeBatchStore,
		reader *fakeReader,
		want error,
	) {
		t.Helper()

		p, err := ingest.NewPipelineBuilder().
			WithDecoder(dec).
			WithStore(store).
			WithReader(reader).
			Build()
		if err != nil {
			t.Fatalf("%s: Build: %v", label, err)
		}

		if _, err = p.Commit(ctx, "b1"); !errors.Is(err, want) {
			t.Errorf("%s: Commit err = %v, want %v", label, err, want)
		}
	}

	verifiedStore := func() *fakeBatchStore {
		return &fakeBatchStore{
			loadedBatch: domain.ImportBatch{
				ID:             "b1",
				State:          domain.BatchStateVerified,
				ArtifactSHA256: domain.SHA256Hex(nil),
			},
			loadedArtifact: domain.RawArtifact{
				SHA256:           domain.SHA256Hex(nil),
				SourceFormat:     "fake",
				OriginalFilename: "s.json",
			},
		}
	}

	stmtPayload := validStatementPayload(t, nil, nil, nil)
	mismatched := verifiedStore()
	mismatched.loadedBatch.ArtifactSHA256 = domain.SHA256Hex([]byte("other artifact"))
	assertCommitErr(
		"wrong artifact",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		mismatched,
		&fakeReader{},
		domain.ErrVerificationFailed,
	)

	assertCommitErr(
		"get batch error",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		&fakeBatchStore{getBatchErr: boom},
		&fakeReader{},
		boom,
	)
	assertCommitErr(
		"invalid state",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		&fakeBatchStore{loadedBatch: domain.ImportBatch{ID: "b1", State: "bogus"}},
		&fakeReader{},
		domain.ErrInvalidState,
	)
	assertCommitErr(
		"decode error",
		&fakeDecoder{format: "fake", err: boom},
		verifiedStore(),
		&fakeReader{},
		boom,
	)
	assertCommitErr(
		"re-verify reader error",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		verifiedStore(),
		&fakeReader{err: boom},
		boom,
	)
	assertCommitErr(
		"re-verify blocking error",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		verifiedStore(),
		&fakeReader{hasArtifact: true},
		domain.ErrDuplicateArtifact,
	)

	sStmtErr := verifiedStore()
	sStmtErr.commitStmtErr = boom
	assertCommitErr(
		"commit statement error",
		&fakeDecoder{format: "fake", payload: stmtPayload},
		sStmtErr,
		&fakeReader{},
		boom,
	)

	sStubErr := verifiedStore()
	sStubErr.commitPayStubErr = boom
	assertCommitErr(
		"commit pay stubs error",
		&fakeDecoder{format: "fake", payload: &schema.ImportPayload{
			SchemaVersion:  1,
			PayloadType:    domain.PayloadTypePayStubs,
			SourceFormat:   "fake",
			ArtifactSHA256: "ps-sha",
			PayStubs: &schema.PayStubsPayload{
				Records: []schema.PayStubRecord{
					{
						PayDate:        mustDate(t, "2026-11-28"),
						Source:         "Acme",
						StubType:       domain.StubTypePaycheck,
						Status:         domain.StubStatusActual,
						Gross:          100000,
						PreTax:         10000,
						FederalTax:     10000,
						StateTax:       5000,
						SocialSecurity: 5000,
						Medicare:       1000,
						Net:            69000,
					},
				},
			},
		}},
		sStubErr,
		&fakeReader{},
		boom,
	)

	sSnapErr := verifiedStore()
	sSnapErr.commitSnapshotErr = boom
	assertCommitErr(
		"commit snapshot error",
		&fakeDecoder{format: "fake", payload: &schema.ImportPayload{
			SchemaVersion:  1,
			PayloadType:    domain.PayloadTypeAccountSnapshot,
			SourceFormat:   "fake",
			ArtifactSHA256: "snap-sha",
			AccountSnapshot: &schema.AccountSnapshotPayload{
				AsOfDate: mustDate(t, "2026-11-30"),
				Accounts: []schema.AccountSnapshotEntry{
					{
						Institution:  "Amex",
						Name:         "HYSA",
						MaskLast4:    "2270",
						AccountGroup: domain.AccountGroupCash,
						TaxBucket:    domain.TaxBucketTaxable,
						RateType:     domain.RateTypeAPY,
						Balance:      100000,
					},
				},
			},
		}},
		sSnapErr,
		&fakeReader{},
		boom,
	)

	assertCommitErr(
		"invalid payload type",
		&fakeDecoder{format: "fake", payload: &schema.ImportPayload{
			SchemaVersion: 1,
			PayloadType:   domain.PayloadType("unknown"),
			SourceFormat:  "fake",
		}},
		verifiedStore(),
		&fakeReader{},
		domain.ErrInvalidPayloadType,
	)
}

func TestPipelineRejectAndRollbackErrorPaths(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("boom")

	makePipeline := func(store *fakeBatchStore) *ingest.Pipeline {
		t.Helper()

		p, err := ingest.NewPipelineBuilder().
			WithDecoder(&fakeDecoder{format: "fake"}).
			WithStore(store).
			WithReader(&fakeReader{}).
			Build()
		if err != nil {
			t.Fatalf("Build: %v", err)
		}

		return p
	}

	if _, err := makePipeline(&fakeBatchStore{getBatchErr: boom}).Reject(ctx, "b1"); !errors.Is(
		err,
		boom,
	) {
		t.Fatalf("Reject getBatchErr = %v, want %v", err, boom)
	}

	if _, err := makePipeline(&fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b1", State: "bogus"},
	}).Reject(ctx, "b1"); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("Reject invalid state = %v, want ErrInvalidState", err)
	}

	if _, err := makePipeline(&fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b1", State: domain.BatchStateCommitted},
	}).Reject(ctx, "b1"); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("Reject committed = %v, want ErrInvalidTransition", err)
	}

	if _, err := makePipeline(&fakeBatchStore{
		loadedBatch:    domain.ImportBatch{ID: "b1", State: domain.BatchStateVerified},
		updateStateErr: boom,
	}).Reject(ctx, "b1"); !errors.Is(err, boom) {
		t.Fatalf("Reject updateStateErr = %v, want %v", err, boom)
	}

	if _, _, err := makePipeline(&fakeBatchStore{getBatchErr: boom}).Rollback(
		ctx,
		"b1",
		false,
	); !errors.Is(err, boom) {
		t.Fatalf("Rollback getBatchErr = %v, want %v", err, boom)
	}

	if _, _, err := makePipeline(&fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b1", State: "bogus"},
	}).Rollback(ctx, "b1", false); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("Rollback invalid state = %v, want ErrInvalidState", err)
	}

	if _, _, err := makePipeline(&fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b1", State: domain.BatchStateVerified},
	}).Rollback(ctx, "b1", false); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("Rollback verified = %v, want ErrInvalidTransition", err)
	}

	if _, _, err := makePipeline(&fakeBatchStore{
		loadedBatch: domain.ImportBatch{ID: "b1", State: domain.BatchStateCommitted},
		rollbackErr: boom,
	}).Rollback(ctx, "b1", false); !errors.Is(err, boom) {
		t.Fatalf("Rollback rollbackErr = %v, want %v", err, boom)
	}
}

func TestPipelineStageAndReplayCSVProfile(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	profile := `{
		"account":{"institution":"Test Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"invert_sign":true,
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`

	decoder, err := (&csvadaptor.Decoder{}).WithProfileJSON(profile)
	if err != nil {
		t.Fatal(err)
	}

	store := &fakeBatchStore{}

	pipeline, err := ingest.NewPipelineBuilder().
		WithDecoder(decoder).
		WithStore(store).
		WithReader(&fakeReader{}).
		Build()
	if err != nil {
		t.Fatal(err)
	}

	input := []byte("Date,Desc,Amt\n2026-11-01,Payment,100.00\n")
	if _, err = pipeline.StageAndVerify(ctx, "csv", input, "input.csv"); err != nil {
		t.Fatal(err)
	}

	artifact := store.stagedArtifact
	if artifact.ProfileJSON == "" {
		t.Fatal("staging discarded the profile")
	}

	replayed, err := pipeline.StageArtifact(ctx, artifact)
	if err != nil || replayed.Report.HasErrors() {
		t.Fatalf("replay result = %v, %v", replayed, err)
	}

	artifact.RawBytes = []byte("Date,Desc,Amt\n2026-11-01,Payment,900.00\n")
	if _, err = pipeline.StageArtifact(
		ctx,
		artifact,
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("replay accepted altered CSV: %v", err)
	}
}

func TestPipelineReplayRejectsMissingMappingAndInvalidCSV(t *testing.T) {
	t.Parallel()

	pipeline, err := ingest.NewPipelineBuilder().WithDecoder(&csvadaptor.Decoder{}).
		WithStore(&fakeBatchStore{}).WithReader(&fakeReader{}).Build()
	if err != nil {
		t.Fatal(err)
	}

	artifact := domain.RawArtifact{SourceFormat: "csv", SHA256: domain.SHA256Hex(nil)}
	if _, err = pipeline.StageArtifact(
		t.Context(),
		artifact,
	); !errors.Is(
		err,
		csvadaptor.ErrInvalidProfile,
	) {
		t.Fatalf("replay without stored mapping: %v", err)
	}

	artifact.ProfileJSON = `{
		"account":{"institution":"Test Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`

	if _, err = pipeline.StageArtifact(
		t.Context(),
		artifact,
	); !errors.Is(
		err,
		csvadaptor.ErrInvalidCSV,
	) {
		t.Fatalf("replay with empty CSV: %v", err)
	}
}
