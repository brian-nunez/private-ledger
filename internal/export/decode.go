package export

import (
	"fmt"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type parseAcc struct {
	err error
}

func (p *parseAcc) money(raw string) domain.Money {
	if p.err != nil {
		return 0
	}

	m, err := domain.ParseMoney(raw)
	if err != nil {
		p.err = fmt.Errorf("parse money %q: %w: %w", raw, ErrInvalidBundle, err)
	}

	return m
}

func (p *parseAcc) optMoney(raw *string) *domain.Money {
	if p.err != nil || raw == nil {
		return nil
	}

	m := p.money(*raw)
	if p.err != nil {
		return nil
	}

	return &m
}

func (p *parseAcc) rate(raw string) domain.MicroPct {
	if p.err != nil {
		return 0
	}

	r, err := domain.ParseMicroPct(raw)
	if err != nil {
		p.err = fmt.Errorf("parse rate %q: %w: %w", raw, ErrInvalidBundle, err)
	}

	return r
}

func (p *parseAcc) date(raw string) domain.Date {
	if p.err != nil {
		return domain.Date{}
	}

	d, err := domain.ParseDate(raw)
	if err != nil {
		p.err = fmt.Errorf("parse date %q: %w: %w", raw, ErrInvalidBundle, err)
	}

	return d
}

func (p *parseAcc) checkEnum(valid bool, kind, val string) {
	if p.err == nil && !valid {
		p.err = fmt.Errorf("invalid %s %q: %w", kind, val, ErrInvalidBundle)
	}
}

func bundleV1ToSnapshot(b BundleV1) (ledger.VaultSnapshot, error) {
	for _, a := range b.RawArtifacts {
		if domain.SHA256Hex(a.RawBytes) != a.SHA256 {
			return ledger.VaultSnapshot{}, fmt.Errorf(
				"raw artifact %q checksum mismatch: %w",
				a.SHA256,
				ErrInvalidBundle,
			)
		}
	}

	p := &parseAcc{err: nil}

	snap := ledger.VaultSnapshot{
		AccountSnapshotChanges: snapshotChangesFromDTO(b.AccountSnapshotChanges, p),
		Accounts:               accountsFromDTO(b.Accounts, p),
		ContributionCaps:       contributionCapsFromDTO(b.ContributionCaps, p),
		AccountRateSchedules:   rateSchedulesFromDTO(b.AccountRateSchedules, p),
		Statements:             statementsFromDTO(b.Statements, p),
		Transactions:           transactionsFromDTO(b.Transactions, p),
		PayStubs:               payStubsFromDTO(b.PayStubs, p),
		IncomeBaselines:        incomeBaselinesFromDTO(b.IncomeBaselines, p),
		MonthlyIncomePeriods:   monthlyIncomeFromDTO(b.MonthlyIncomePeriods, p),
		FlowTypes:              flowTypesFromDTO(b.FlowTypes, p),
		Buckets:                bucketsFromDTO(b.Buckets),
		MerchantGroups:         merchantGroupsFromDTO(b.MerchantGroups),
		CategorizationRules:    rulesFromDTO(b.CategorizationRules, p),
		ImportBatches:          batchesFromDTO(b.ImportBatches, p),
		AuditEvents:            auditEventsFromDTO(b.AuditEvents, p),
		RawArtifacts:           rawArtifactsFromDTO(b.RawArtifacts),
	}

	if p.err != nil {
		return ledger.VaultSnapshot{}, p.err
	}

	return snap, nil
}

func accountsFromDTO(in []AccountDTO, p *parseAcc) []domain.Account {
	out := make([]domain.Account, 0, len(in))
	for _, a := range in {
		grp := domain.AccountGroup(a.AccountGroup)
		management := domain.AccountManagement(a.Management)
		p.checkEnum(management.Valid(), "account management", a.Management)
		tb := domain.TaxBucket(a.TaxBucket)
		rt := domain.RateType(a.RateType)
		p.checkEnum(grp.Valid(), "account_group", a.AccountGroup)
		p.checkEnum(tb.Valid(), "tax_bucket", a.TaxBucket)
		p.checkEnum(rt.Valid(), "rate_type", a.RateType)

		out = append(out, domain.Account{
			ID:             a.ID,
			Institution:    a.Institution,
			Name:           a.Name,
			MaskLast4:      a.MaskLast4,
			AccountGroup:   grp,
			Management:     management,
			TaxBucket:      tb,
			RateType:       rt,
			AnnualRate:     p.rate(a.AnnualRatePct),
			Fee:            p.rate(a.FeePct),
			MonthlyContrib: p.money(a.MonthlyContrib),
			CurrentBalance: p.money(a.CurrentBalance),
			Archived:       a.Archived,
			CreatedAt:      a.CreatedAt,
			UpdatedAt:      a.UpdatedAt,
		})
	}

	return out
}

func rateSchedulesFromDTO(in []AccountRateScheduleDTO, p *parseAcc) []domain.AccountRateSchedule {
	out := make([]domain.AccountRateSchedule, 0, len(in))
	for _, s := range in {
		out = append(out, domain.AccountRateSchedule{
			AccountID:      s.AccountID,
			Year:           s.Year,
			Month:          s.Month,
			Rate:           p.rate(s.RatePct),
			MonthlyContrib: p.money(s.MonthlyContrib),
		})
	}

	return out
}

func statementsFromDTO(in []StatementDTO, p *parseAcc) []domain.Statement {
	out := make([]domain.Statement, 0, len(in))
	for _, s := range in {
		out = append(out, domain.Statement{
			ID:             s.ID,
			AccountID:      s.AccountID,
			BatchID:        s.BatchID,
			PeriodStart:    p.date(s.PeriodStart),
			PeriodEnd:      p.date(s.PeriodEnd),
			OpeningBalance: p.optMoney(s.OpeningBalance),
			ClosingBalance: p.optMoney(s.ClosingBalance),
			Reconciled:     s.Reconciled,
			CreatedAt:      s.CreatedAt,
		})
	}

	return out
}

func transactionsFromDTO(in []TransactionDTO, p *parseAcc) []domain.Transaction {
	out := make([]domain.Transaction, 0, len(in))
	for _, t := range in {
		out = append(out, domain.Transaction{
			ID:                 t.ID,
			AccountID:          t.AccountID,
			StatementID:        t.StatementID,
			BatchID:            t.BatchID,
			PostedDate:         p.date(t.PostedDate),
			RawDescription:     t.RawDescription,
			DisplayDescription: t.DisplayDescription,
			Amount:             p.money(t.Amount),
			RunningBalance:     p.optMoney(t.RunningBalance),
			FlowTypeID:         t.FlowTypeID,
			MerchantGroupID:    t.MerchantGroupID,
			BucketID:           t.BucketID,
			DedupeFingerprint:  t.DedupeFingerprint,
			OverriddenFields:   slices.Clone(t.OverriddenFields),
			CreatedAt:          t.CreatedAt,
			UpdatedAt:          t.UpdatedAt,
		})
	}

	return out
}

func payStubsFromDTO(in []PayStubDTO, p *parseAcc) []domain.PayStub {
	out := make([]domain.PayStub, 0, len(in))
	for _, s := range in {
		st := domain.StubType(s.StubType)
		status := domain.StubStatus(s.Status)
		p.checkEnum(st.Valid(), "stub_type", s.StubType)
		p.checkEnum(status.Valid(), "stub_status", s.Status)

		out = append(out, domain.PayStub{
			ID:                s.ID,
			BatchID:           s.BatchID,
			PayDate:           p.date(s.PayDate),
			Source:            s.Source,
			StubType:          st,
			Status:            status,
			Gross:             p.money(s.Gross),
			PreTax:            p.money(s.PreTax),
			Fed:               p.money(s.Fed),
			State:             p.money(s.State),
			SS:                p.money(s.SS),
			Med:               p.money(s.Med),
			Net:               p.money(s.Net),
			DedupeFingerprint: s.DedupeFingerprint,
			OverriddenFields:  slices.Clone(s.OverriddenFields),
			CreatedAt:         s.CreatedAt,
			UpdatedAt:         s.UpdatedAt,
		})
	}

	return out
}

func incomeBaselinesFromDTO(in []IncomeBaselineDTO, p *parseAcc) []domain.IncomeBaseline {
	out := make([]domain.IncomeBaseline, 0, len(in))
	for _, b := range in {
		out = append(out, domain.IncomeBaseline{
			Year:             b.Year,
			BaseSalary:       p.money(b.BaseSalary),
			AnnualBonus:      p.money(b.AnnualBonus),
			BonusMonth:       b.BonusMonth,
			PaychecksPerYear: b.PaychecksPerYear,
			FedRate:          p.rate(b.FedRatePct),
			StateRate:        p.rate(b.StateRatePct),
			SSRate:           p.rate(b.SSRatePct),
			SSWageCap:        p.money(b.SSWageCap),
			MedRate:          p.rate(b.MedRatePct),
			PreTaxAnnual:     p.money(b.PreTaxAnnual),
		})
	}

	return out
}

func monthlyIncomeFromDTO(in []MonthlyIncomePeriodDTO, p *parseAcc) []domain.MonthlyIncomePeriod {
	out := make([]domain.MonthlyIncomePeriod, 0, len(in))
	for _, m := range in {
		st := domain.IncomePeriodStatus(m.Status)
		p.checkEnum(st.Valid(), "income_period_status", m.Status)

		out = append(out, domain.MonthlyIncomePeriod{
			Year:             m.Year,
			Month:            m.Month,
			Status:           st,
			PaychecksCount:   m.PaychecksCount,
			Pay:              p.money(m.Pay),
			Bonus:            p.money(m.Bonus),
			Passive:          p.money(m.Passive),
			PreTax:           p.money(m.PreTax),
			Fed:              p.money(m.Fed),
			State:            p.money(m.State),
			SS:               p.money(m.SS),
			Med:              p.money(m.Med),
			OverriddenFields: slices.Clone(m.OverriddenFields),
		})
	}

	return out
}

func flowTypesFromDTO(in []FlowTypeDTO, p *parseAcc) []domain.FlowType {
	out := make([]domain.FlowType, 0, len(in))
	for _, f := range in {
		beh := domain.FlowBehavior(f.Behavior)
		p.checkEnum(beh.Valid(), "flow_behavior", f.Behavior)
		out = append(out, domain.FlowType{
			ID:       f.ID,
			Name:     f.Name,
			Behavior: beh,
			IsPreset: f.IsPreset,
		})
	}

	return out
}

func bucketsFromDTO(in []BucketDTO) []domain.Bucket {
	out := make([]domain.Bucket, 0, len(in))
	for _, b := range in {
		out = append(out, domain.Bucket{ID: b.ID, Name: b.Name, IsPreset: b.IsPreset})
	}

	return out
}

func merchantGroupsFromDTO(in []MerchantGroupDTO) []domain.MerchantGroup {
	out := make([]domain.MerchantGroup, 0, len(in))
	for _, g := range in {
		out = append(out, domain.MerchantGroup{ID: g.ID, BucketID: g.BucketID, Name: g.Name})
	}

	return out
}

func rulesFromDTO(in []CategorizationRuleDTO, p *parseAcc) []domain.CategorizationRule {
	out := make([]domain.CategorizationRule, 0, len(in))
	for _, r := range in {
		mode := domain.MatchMode(r.MatchMode)
		p.checkEnum(mode.Valid(), "match_mode", r.MatchMode)
		out = append(out, domain.CategorizationRule{
			ID:              r.ID,
			Priority:        r.Priority,
			Pattern:         r.Pattern,
			MatchMode:       mode,
			FlowTypeID:      r.FlowTypeID,
			MerchantGroupID: r.MerchantGroupID,
			BucketID:        r.BucketID,
			Enabled:         r.Enabled,
		})
	}

	return out
}

func batchesFromDTO(in []ImportBatchDTO, p *parseAcc) []domain.ImportBatch {
	out := make([]domain.ImportBatch, 0, len(in))
	for _, b := range in {
		st := domain.BatchStateName(b.State)
		p.checkEnum(st.Valid(), "batch_state", b.State)
		out = append(out, domain.ImportBatch{
			ID:             b.ID,
			State:          st,
			SourceFormat:   b.SourceFormat,
			SchemaVersion:  b.SchemaVersion,
			ArtifactSHA256: b.ArtifactSHA256,
			SummaryJSON:    b.SummaryJSON,
			CreatedAt:      b.CreatedAt,
			CommittedAt:    b.CommittedAt,
			RolledBackAt:   b.RolledBackAt,
		})
	}

	return out
}

func auditEventsFromDTO(in []AuditEventDTO, p *parseAcc) []domain.AuditEvent {
	out := make([]domain.AuditEvent, 0, len(in))
	for _, e := range in {
		src := domain.AuditSource(e.Source)
		p.checkEnum(src.Valid(), "audit_source", e.Source)
		out = append(out, domain.AuditEvent{
			ID:         e.ID,
			EntityType: e.EntityType,
			EntityID:   e.EntityID,
			FieldName:  e.FieldName,
			OldValue:   e.OldValue,
			NewValue:   e.NewValue,
			Reason:     e.Reason,
			Source:     src,
			BatchID:    e.BatchID,
			CreatedAt:  e.CreatedAt,
		})
	}

	return out
}

func rawArtifactsFromDTO(in []RawArtifactDTO) []domain.RawArtifact {
	out := make([]domain.RawArtifact, 0, len(in))
	for _, a := range in {
		out = append(out, domain.RawArtifact{
			SHA256:           a.SHA256,
			SourceFormat:     a.SourceFormat,
			SchemaVersion:    a.SchemaVersion,
			OriginalFilename: a.OriginalFilename,
			RawBytes:         slices.Clone(a.RawBytes),
			ProfileJSON:      a.ProfileJSON,
			CreatedAt:        a.CreatedAt,
		})
	}

	return out
}

func contributionCapsFromDTO(in []ContributionCapDTO, p *parseAcc) []domain.ContributionCap {
	out := make([]domain.ContributionCap, 0, len(in))
	for _, limitConfig := range in {
		annual := p.money(limitConfig.AnnualCap)
		p.checkEnum(annual >= 0, "annual cap", limitConfig.AnnualCap)
		out = append(out, domain.ContributionCap{
			Year:      limitConfig.Year,
			Label:     limitConfig.Label,
			AccountID: limitConfig.AccountID,
			AnnualCap: annual,
		})
	}

	return out
}
