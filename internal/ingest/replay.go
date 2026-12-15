package ingest

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// ReplayBatchError records a committed batch that failed to decode, verify,
// or commit when replayed into an ephemeral vault.
type ReplayBatchError struct {
	BatchID  string
	Filename string
	Err      error
}

// ReplayDrift describes a field-level or record-level difference between a
// replayed vault and the live vault.
type ReplayDrift struct {
	Kind          string
	Key           string
	Field         string
	ReplayedValue string
	LiveValue     string
	Reason        string
}

// ReplayReport summarizes the outcome of replaying all committed raw artifacts
// into an ephemeral vault and comparing canonical state against the live vault.
type ReplayReport struct {
	Clean           bool
	BatchesReplayed int
	BatchErrors     []ReplayBatchError
	ExpectedDrift   []ReplayDrift
	Divergences     []ReplayDrift
}

// ReplaySnapshot captures the canonical ledger records and audit history used
// to compare a live vault against an ephemerally replayed vault.
type ReplaySnapshot struct {
	Transactions   []domain.Transaction
	PayStubs       []domain.PayStub
	Accounts       []domain.Account
	FlowTypes      []domain.FlowType
	Buckets        []domain.Bucket
	MerchantGroups []domain.MerchantGroup
	AuditEvents    []domain.AuditEvent
}

type taxonomyNames struct {
	flowTypes      map[string]string
	buckets        map[string]string
	merchantGroups map[string]string
}

func buildTaxonomyNames(s ReplaySnapshot) taxonomyNames {
	ft := make(map[string]string, len(s.FlowTypes))
	for _, x := range s.FlowTypes {
		ft[x.ID] = x.Name
	}

	bk := make(map[string]string, len(s.Buckets))
	for _, x := range s.Buckets {
		bk[x.ID] = x.Name
	}

	mg := make(map[string]string, len(s.MerchantGroups))
	for _, x := range s.MerchantGroups {
		mg[x.ID] = x.Name
	}

	return taxonomyNames{flowTypes: ft, buckets: bk, merchantGroups: mg}
}

func resolveTaxonomyName(id string, names map[string]string) string {
	if name, ok := names[id]; ok {
		return name
	}

	return id
}

type auditFieldKey struct {
	entityType string
	entityID   string
	field      string
}

type fieldPair struct {
	name     string
	replayed string
	live     string
}

const (
	replayKindTransaction = "transaction"
	replayKindPayStub     = "pay_stub"
	replayKindAccount     = "account"
	replayFieldRecord     = "record"
	replayValuePresent    = "present"
	replayValueMissing    = "missing"
	reasonManualOverride  = "manual_override"
	reasonUnexplained     = "unexplained_divergence"
)

// CompareReplaySnapshots compares replayed canonical state against live state,
// classifying manual overrides and rule-applied changes as ExpectedDrift and
// any unexplained differences as Divergences.
func CompareReplaySnapshots(live, replayed ReplaySnapshot) ReplayReport {
	auditIdx := buildExpectedAuditIndex(live.AuditEvents)

	var report ReplayReport

	liveTxKeys := buildTransactionReplayKeys(live.Transactions, live.Accounts)
	repTxKeys := buildTransactionReplayKeys(replayed.Transactions, replayed.Accounts)
	liveTax := buildTaxonomyNames(live)
	repTax := buildTaxonomyNames(replayed)

	compareKeyedRecords(
		replayKindTransaction,
		live.Transactions,
		replayed.Transactions,
		func(tx domain.Transaction) string { return liveTxKeys[tx.ID] },
		func(tx domain.Transaction) string { return repTxKeys[tx.ID] },
		func(l, r domain.Transaction) {
			compareTransactionFields(l, r, liveTax, repTax, auditIdx, &report)
		},
		&report,
	)

	compareKeyedRecords(
		replayKindPayStub,
		live.PayStubs,
		replayed.PayStubs,
		func(ps domain.PayStub) string { return ps.DedupeFingerprint },
		func(ps domain.PayStub) string { return ps.DedupeFingerprint },
		func(l, r domain.PayStub) { comparePayStubFields(l, r, auditIdx, &report) },
		&report,
	)

	compareAccounts(live.Accounts, replayed.Accounts, auditIdx, &report)

	report.Clean = len(report.BatchErrors) == 0 && len(report.Divergences) == 0

	return report
}

func buildExpectedAuditIndex(events []domain.AuditEvent) map[auditFieldKey]domain.AuditSource {
	idx := make(map[auditFieldKey]domain.AuditSource)

	for _, ev := range events {
		if ev.Source != domain.AuditSourceManual && ev.Source != domain.AuditSourceRule {
			continue
		}

		idx[auditFieldKey{
			entityType: ev.EntityType,
			entityID:   ev.EntityID,
			field:      ev.FieldName,
		}] = ev.Source
	}

	return idx
}

// Database IDs are random on replay. Reconstruct each source occurrence
// from the fingerprint before assigning slots within a date and description.
func orderedReplayTransactions(txs []domain.Transaction) []domain.Transaction {
	type group struct {
		account, date, description string
		amount                     domain.Money
	}

	counts := make(map[group]int)

	ranks := make(map[string]int, len(txs))
	for _, tx := range txs {
		key := group{
			tx.AccountID,
			tx.PostedDate.String(),
			domain.NormalizeText(tx.RawDescription),
			tx.Amount,
		}
		index := counts[key]
		counts[key]++
		fp := domain.TransactionFingerprint(
			tx.AccountID,
			tx.PostedDate,
			tx.Amount,
			tx.RawDescription,
			index,
		)
		ranks[fp] = index
	}

	ordered := slices.Clone(txs)
	slices.SortFunc(ordered, func(a, b domain.Transaction) int {
		return cmp.Or(
			cmp.Compare(a.Amount, b.Amount),
			cmp.Compare(ranks[a.DedupeFingerprint], ranks[b.DedupeFingerprint]),
		)
	})

	return ordered
}

func buildTransactionReplayKeys(
	txs []domain.Transaction,
	accts []domain.Account,
) map[string]string {
	acctKeyByID := make(map[string]string, len(accts))
	for _, a := range accts {
		acctKeyByID[a.ID] = domain.AccountKey(a.Institution, a.Name, a.MaskLast4)
	}

	keys := make(map[string]string, len(txs))
	seen := make(map[string]int, len(txs))

	for _, tx := range orderedReplayTransactions(txs) {
		acctKey, ok := acctKeyByID[tx.AccountID]
		if !ok {
			keys[tx.ID] = tx.DedupeFingerprint

			continue
		}

		base := acctKey + "|" + tx.PostedDate.String() + "|" + domain.NormalizeText(
			tx.RawDescription,
		)
		idx := seen[base]
		seen[base] = idx + 1
		keys[tx.ID] = base + "#" + strconv.Itoa(idx)
	}

	return keys
}

func compareKeyedRecords[T any](
	kind string,
	liveList, replayedList []T,
	liveKeyFn func(T) string,
	repKeyFn func(T) string,
	compareFn func(live, rep T),
	report *ReplayReport,
) {
	liveByKey := make(map[string]T, len(liveList))
	for _, item := range liveList {
		liveByKey[liveKeyFn(item)] = item
	}

	replayedByKey := make(map[string]T, len(replayedList))
	for _, item := range replayedList {
		replayedByKey[repKeyFn(item)] = item
	}

	for _, rep := range replayedList {
		k := repKeyFn(rep)

		live, ok := liveByKey[k]
		if !ok {
			report.Divergences = append(report.Divergences, ReplayDrift{
				Kind:          kind,
				Key:           k,
				Field:         replayFieldRecord,
				ReplayedValue: replayValuePresent,
				LiveValue:     replayValueMissing,
				Reason:        reasonUnexplained,
			})

			continue
		}

		compareFn(live, rep)
	}

	for _, live := range liveList {
		k := liveKeyFn(live)
		if _, ok := replayedByKey[k]; !ok {
			report.Divergences = append(report.Divergences, ReplayDrift{
				Kind:          kind,
				Key:           k,
				Field:         replayFieldRecord,
				ReplayedValue: replayValueMissing,
				LiveValue:     replayValuePresent,
				Reason:        reasonUnexplained,
			})
		}
	}
}

func classifyDrift(
	kind, key, entityID, field, replayedVal, liveVal string,
	overridden []string,
	auditIdx map[auditFieldKey]domain.AuditSource,
	report *ReplayReport,
) {
	if replayedVal == liveVal {
		return
	}

	drift := ReplayDrift{
		Kind:          kind,
		Key:           key,
		Field:         field,
		ReplayedValue: replayedVal,
		LiveValue:     liveVal,
		Reason:        reasonUnexplained,
	}

	if slices.Contains(overridden, field) {
		drift.Reason = reasonManualOverride
		report.ExpectedDrift = append(report.ExpectedDrift, drift)

		return
	}

	if src, ok := auditIdx[auditFieldKey{
		entityType: kind,
		entityID:   entityID,
		field:      field,
	}]; ok {
		drift.Reason = string(src)
		report.ExpectedDrift = append(report.ExpectedDrift, drift)

		return
	}

	report.Divergences = append(report.Divergences, drift)
}

func classifyFieldPairs(
	kind, key, entityID string,
	pairs []fieldPair,
	overridden []string,
	auditIdx map[auditFieldKey]domain.AuditSource,
	report *ReplayReport,
) {
	for _, f := range pairs {
		classifyDrift(kind, key, entityID, f.name, f.replayed, f.live, overridden, auditIdx, report)
	}
}

func moneyStr(m domain.Money) string {
	return strconv.FormatInt(int64(m), 10)
}

func compareTransactionFields(
	live, rep domain.Transaction,
	liveTax, repTax taxonomyNames,
	auditIdx map[auditFieldKey]domain.AuditSource,
	report *ReplayReport,
) {
	pairs := []fieldPair{
		{
			name:     "display_description",
			replayed: rep.DisplayDescription,
			live:     live.DisplayDescription,
		},
		{name: "amount_cents", replayed: moneyStr(rep.Amount), live: moneyStr(live.Amount)},
		{
			name:     "flow_type_name",
			replayed: resolveTaxonomyName(rep.FlowTypeID, repTax.flowTypes),
			live:     resolveTaxonomyName(live.FlowTypeID, liveTax.flowTypes),
		},
		{
			name:     "merchant_group_name",
			replayed: resolveTaxonomyName(rep.MerchantGroupID, repTax.merchantGroups),
			live:     resolveTaxonomyName(live.MerchantGroupID, liveTax.merchantGroups),
		},
		{
			name:     "bucket_name",
			replayed: resolveTaxonomyName(rep.BucketID, repTax.buckets),
			live:     resolveTaxonomyName(live.BucketID, liveTax.buckets),
		},
	}

	classifyFieldPairs(
		replayKindTransaction, live.DedupeFingerprint, live.ID,
		pairs, live.OverriddenFields, auditIdx, report,
	)
}

func comparePayStubFields(
	live, rep domain.PayStub,
	auditIdx map[auditFieldKey]domain.AuditSource,
	report *ReplayReport,
) {
	pairs := []fieldPair{
		{name: "source", replayed: rep.Source, live: live.Source},
		{name: "stub_type", replayed: string(rep.StubType), live: string(live.StubType)},
		{name: "status", replayed: string(rep.Status), live: string(live.Status)},
		{name: "gross_cents", replayed: moneyStr(rep.Gross), live: moneyStr(live.Gross)},
		{name: "pre_tax_cents", replayed: moneyStr(rep.PreTax), live: moneyStr(live.PreTax)},
		{name: "fed_cents", replayed: moneyStr(rep.Fed), live: moneyStr(live.Fed)},
		{name: "state_cents", replayed: moneyStr(rep.State), live: moneyStr(live.State)},
		{name: "ss_cents", replayed: moneyStr(rep.SS), live: moneyStr(live.SS)},
		{name: "med_cents", replayed: moneyStr(rep.Med), live: moneyStr(live.Med)},
		{name: "net_cents", replayed: moneyStr(rep.Net), live: moneyStr(live.Net)},
	}

	classifyFieldPairs(
		replayKindPayStub, rep.DedupeFingerprint, live.ID,
		pairs, live.OverriddenFields, auditIdx, report,
	)
}

func compareAccounts(
	liveList, replayedList []domain.Account,
	auditIdx map[auditFieldKey]domain.AuditSource,
	report *ReplayReport,
) {
	liveByKey := make(map[string]domain.Account, len(liveList))
	for _, acct := range liveList {
		liveByKey[domain.AccountKey(acct.Institution, acct.Name, acct.MaskLast4)] = acct
	}

	for _, rep := range replayedList {
		key := domain.AccountKey(rep.Institution, rep.Name, rep.MaskLast4)

		live, ok := liveByKey[key]
		if !ok {
			report.Divergences = append(report.Divergences, ReplayDrift{
				Kind:          replayKindAccount,
				Key:           key,
				Field:         replayFieldRecord,
				ReplayedValue: replayValuePresent,
				LiveValue:     replayValueMissing,
				Reason:        reasonUnexplained,
			})

			continue
		}

		classifyDrift(
			replayKindAccount, key, live.ID, "current_balance_cents",
			moneyStr(rep.CurrentBalance), moneyStr(live.CurrentBalance),
			nil, auditIdx, report,
		)
	}
}
