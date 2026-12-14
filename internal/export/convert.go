package export

import (
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func snapshotToBundleV1(
	snap ledger.VaultSnapshot,
	exportedAt string,
	includeRawArtifacts bool,
) BundleV1 {
	rawArtifacts := make([]RawArtifactDTO, 0)
	if includeRawArtifacts {
		rawArtifacts = rawArtifactsToDTO(snap.RawArtifacts)
	}

	return BundleV1{
		AccountSnapshotChanges: snapshotChangesToDTO(snap.AccountSnapshotChanges),
		SchemaVersion:          BundleSchemaVersionV1,
		ExportedAt:             exportedAt,
		Accounts:               accountsToDTO(snap.Accounts),
		ContributionCaps:       contributionCapsToDTO(snap.ContributionCaps),
		AccountRateSchedules:   rateSchedulesToDTO(snap.AccountRateSchedules),
		Statements:             statementsToDTO(snap.Statements),
		Transactions:           transactionsToDTO(snap.Transactions),
		PayStubs:               payStubsToDTO(snap.PayStubs),
		IncomeBaselines:        incomeBaselinesToDTO(snap.IncomeBaselines),
		MonthlyIncomePeriods:   monthlyIncomeToDTO(snap.MonthlyIncomePeriods),
		FlowTypes:              flowTypesToDTO(snap.FlowTypes),
		Buckets:                bucketsToDTO(snap.Buckets),
		MerchantGroups:         merchantGroupsToDTO(snap.MerchantGroups),
		CategorizationRules:    rulesToDTO(snap.CategorizationRules),
		ImportBatches:          batchesToDTO(snap.ImportBatches),
		AuditEvents:            auditEventsToDTO(snap.AuditEvents),
		RawArtifacts:           rawArtifacts,
	}
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}

	return slices.Clone(in)
}

func formatMoneyPtr(m *domain.Money) *string {
	if m == nil {
		return nil
	}

	s := m.Format()

	return &s
}

func accountsToDTO(in []domain.Account) []AccountDTO {
	out := make([]AccountDTO, 0, len(in))
	for _, a := range in {
		out = append(out, AccountDTO{
			ID:             a.ID,
			Institution:    a.Institution,
			Name:           a.Name,
			MaskLast4:      a.MaskLast4,
			AccountGroup:   string(a.AccountGroup),
			Management:     string(a.Management),
			TaxBucket:      string(a.TaxBucket),
			RateType:       string(a.RateType),
			AnnualRatePct:  a.AnnualRate.Format(),
			FeePct:         a.Fee.Format(),
			MonthlyContrib: a.MonthlyContrib.Format(),
			CurrentBalance: a.CurrentBalance.Format(),
			Archived:       a.Archived,
			CreatedAt:      a.CreatedAt,
			UpdatedAt:      a.UpdatedAt,
		})
	}

	return out
}

func rateSchedulesToDTO(in []domain.AccountRateSchedule) []AccountRateScheduleDTO {
	out := make([]AccountRateScheduleDTO, 0, len(in))
	for _, s := range in {
		out = append(out, AccountRateScheduleDTO{
			AccountID:      s.AccountID,
			Year:           s.Year,
			Month:          s.Month,
			RatePct:        s.Rate.Format(),
			MonthlyContrib: s.MonthlyContrib.Format(),
		})
	}

	return out
}

func statementsToDTO(in []domain.Statement) []StatementDTO {
	out := make([]StatementDTO, 0, len(in))
	for _, s := range in {
		out = append(out, StatementDTO{
			ID:             s.ID,
			AccountID:      s.AccountID,
			BatchID:        s.BatchID,
			PeriodStart:    s.PeriodStart.String(),
			PeriodEnd:      s.PeriodEnd.String(),
			OpeningBalance: formatMoneyPtr(s.OpeningBalance),
			ClosingBalance: formatMoneyPtr(s.ClosingBalance),
			Reconciled:     s.Reconciled,
			CreatedAt:      s.CreatedAt,
		})
	}

	return out
}

func transactionsToDTO(in []domain.Transaction) []TransactionDTO {
	out := make([]TransactionDTO, 0, len(in))
	for _, t := range in {
		out = append(out, TransactionDTO{
			ID:                 t.ID,
			AccountID:          t.AccountID,
			StatementID:        t.StatementID,
			BatchID:            t.BatchID,
			PostedDate:         t.PostedDate.String(),
			RawDescription:     t.RawDescription,
			DisplayDescription: t.DisplayDescription,
			Amount:             t.Amount.Format(),
			RunningBalance:     formatMoneyPtr(t.RunningBalance),
			FlowTypeID:         t.FlowTypeID,
			MerchantGroupID:    t.MerchantGroupID,
			BucketID:           t.BucketID,
			DedupeFingerprint:  t.DedupeFingerprint,
			OverriddenFields:   nonNilStrings(t.OverriddenFields),
			CreatedAt:          t.CreatedAt,
			UpdatedAt:          t.UpdatedAt,
		})
	}

	return out
}

func payStubsToDTO(in []domain.PayStub) []PayStubDTO {
	out := make([]PayStubDTO, 0, len(in))
	for _, p := range in {
		out = append(out, PayStubDTO{
			ID:                p.ID,
			BatchID:           p.BatchID,
			PayDate:           p.PayDate.String(),
			Source:            p.Source,
			StubType:          string(p.StubType),
			Status:            string(p.Status),
			Gross:             p.Gross.Format(),
			PreTax:            p.PreTax.Format(),
			Fed:               p.Fed.Format(),
			State:             p.State.Format(),
			SS:                p.SS.Format(),
			Med:               p.Med.Format(),
			Net:               p.Net.Format(),
			DedupeFingerprint: p.DedupeFingerprint,
			OverriddenFields:  nonNilStrings(p.OverriddenFields),
			CreatedAt:         p.CreatedAt,
			UpdatedAt:         p.UpdatedAt,
		})
	}

	return out
}

func incomeBaselinesToDTO(in []domain.IncomeBaseline) []IncomeBaselineDTO {
	out := make([]IncomeBaselineDTO, 0, len(in))
	for _, b := range in {
		out = append(out, IncomeBaselineDTO{
			Year:             b.Year,
			BaseSalary:       b.BaseSalary.Format(),
			AnnualBonus:      b.AnnualBonus.Format(),
			BonusMonth:       b.BonusMonth,
			PaychecksPerYear: b.PaychecksPerYear,
			FedRatePct:       b.FedRate.Format(),
			StateRatePct:     b.StateRate.Format(),
			SSRatePct:        b.SSRate.Format(),
			SSWageCap:        b.SSWageCap.Format(),
			MedRatePct:       b.MedRate.Format(),
			PreTaxAnnual:     b.PreTaxAnnual.Format(),
		})
	}

	return out
}

func monthlyIncomeToDTO(in []domain.MonthlyIncomePeriod) []MonthlyIncomePeriodDTO {
	out := make([]MonthlyIncomePeriodDTO, 0, len(in))
	for _, m := range in {
		out = append(out, MonthlyIncomePeriodDTO{
			Year:             m.Year,
			Month:            m.Month,
			Status:           string(m.Status),
			PaychecksCount:   m.PaychecksCount,
			Pay:              m.Pay.Format(),
			Bonus:            m.Bonus.Format(),
			Passive:          m.Passive.Format(),
			PreTax:           m.PreTax.Format(),
			Fed:              m.Fed.Format(),
			State:            m.State.Format(),
			SS:               m.SS.Format(),
			Med:              m.Med.Format(),
			OverriddenFields: nonNilStrings(m.OverriddenFields),
		})
	}

	return out
}

func flowTypesToDTO(in []domain.FlowType) []FlowTypeDTO {
	out := make([]FlowTypeDTO, 0, len(in))
	for _, f := range in {
		out = append(out, FlowTypeDTO{
			ID:       f.ID,
			Name:     f.Name,
			Behavior: string(f.Behavior),
			IsPreset: f.IsPreset,
		})
	}

	return out
}

func bucketsToDTO(in []domain.Bucket) []BucketDTO {
	out := make([]BucketDTO, 0, len(in))
	for _, b := range in {
		out = append(out, BucketDTO{ID: b.ID, Name: b.Name, IsPreset: b.IsPreset})
	}

	return out
}

func merchantGroupsToDTO(in []domain.MerchantGroup) []MerchantGroupDTO {
	out := make([]MerchantGroupDTO, 0, len(in))
	for _, g := range in {
		out = append(out, MerchantGroupDTO{ID: g.ID, BucketID: g.BucketID, Name: g.Name})
	}

	return out
}

func rulesToDTO(in []domain.CategorizationRule) []CategorizationRuleDTO {
	out := make([]CategorizationRuleDTO, 0, len(in))
	for _, r := range in {
		out = append(out, CategorizationRuleDTO{
			ID:              r.ID,
			Priority:        r.Priority,
			Pattern:         r.Pattern,
			MatchMode:       string(r.MatchMode),
			FlowTypeID:      r.FlowTypeID,
			MerchantGroupID: r.MerchantGroupID,
			BucketID:        r.BucketID,
			Enabled:         r.Enabled,
		})
	}

	return out
}

func batchesToDTO(in []domain.ImportBatch) []ImportBatchDTO {
	out := make([]ImportBatchDTO, 0, len(in))
	for _, b := range in {
		out = append(out, ImportBatchDTO{
			ID:             b.ID,
			State:          string(b.State),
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

func auditEventsToDTO(in []domain.AuditEvent) []AuditEventDTO {
	out := make([]AuditEventDTO, 0, len(in))
	for _, e := range in {
		out = append(out, AuditEventDTO{
			ID:         e.ID,
			EntityType: e.EntityType,
			EntityID:   e.EntityID,
			FieldName:  e.FieldName,
			OldValue:   e.OldValue,
			NewValue:   e.NewValue,
			Reason:     e.Reason,
			Source:     string(e.Source),
			BatchID:    e.BatchID,
			CreatedAt:  e.CreatedAt,
		})
	}

	return out
}

func rawArtifactsToDTO(in []domain.RawArtifact) []RawArtifactDTO {
	out := make([]RawArtifactDTO, 0, len(in))
	for _, a := range in {
		out = append(out, RawArtifactDTO{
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

func contributionCapsToDTO(in []domain.ContributionCap) []ContributionCapDTO {
	out := make([]ContributionCapDTO, 0, len(in))
	for _, limitConfig := range in {
		out = append(out, ContributionCapDTO{
			Year:      limitConfig.Year,
			Label:     limitConfig.Label,
			AccountID: limitConfig.AccountID,
			AnnualCap: limitConfig.AnnualCap.Format(),
		})
	}

	return out
}
