package prose

import "context"

// accountingFromProvenance records the provenance of one committed candidate.
func accountingFromProvenance(provenance Provenance, kind string) RequestAccounting {
	request := RequestAccounting{
		Kind:         kind,
		Providers:    nonEmpty(provenance.Provider),
		Models:       nonEmpty(provenance.ResolvedModelRef),
		InputTokens:  provenance.InputTokens,
		OutputTokens: provenance.OutputTokens,
		CostMicros:   provenance.CostMicros,
	}
	return request
}

func nonEmpty(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

// accountingFromGenerated records the whole request a generation step consumed.
// Cost comes from the round so every candidate in a set is attributed, while
// token counts sum across calls for a direct set and read once for a
// verbalized set, which shares one provider response across its entries.
func accountingFromGenerated(generated GenerateResponse, kind string) RequestAccounting {
	request := RequestAccounting{Kind: kind, CostMicros: generated.Round.TotalCostMicros}
	if generated.Selected != nil {
		request.CandidateID = generated.Selected.ID
	}
	sharedResponse := generated.Round.Strategy.Kind == samplerVSStandard
	for _, candidate := range generated.Candidates {
		request.Providers = appendUnique(request.Providers, candidate.Provenance.Provider)
		request.Models = appendUnique(request.Models, candidate.Provenance.ResolvedModelRef)
		if sharedResponse {
			request.InputTokens = maxInt(request.InputTokens, candidate.Provenance.InputTokens)
			request.OutputTokens = maxInt(request.OutputTokens, candidate.Provenance.OutputTokens)
			continue
		}
		request.InputTokens += candidate.Provenance.InputTokens
		request.OutputTokens += candidate.Provenance.OutputTokens
		if request.CostMicros == 0 {
			request.CostMicros += candidate.Provenance.CostMicros
		}
	}
	return request
}

func (s *Service) accountingForCandidate(ctx context.Context, candidateID, kind string) (RequestAccounting, error) {
	var candidate Candidate
	if err := s.loadJSON(ctx, "prose_candidates", candidateID, &candidate); err != nil {
		return RequestAccounting{}, err
	}
	request := accountingFromProvenance(candidate.Provenance, kind)
	request.CandidateID = candidateID
	return request, nil
}

func appendRequestAccounting(doc *Document, request RequestAccounting) {
	if request.CandidateID == "" && len(request.Providers) == 0 {
		return
	}
	for _, existing := range doc.RequestAccounting {
		if request.CandidateID != "" && existing.CandidateID == request.CandidateID {
			return
		}
	}
	doc.RequestAccounting = append(doc.RequestAccounting, request)
}

// ensureRequestAccounting backfills the ledger for a document loaded from an
// older record or resumed mid-run, so the outline and committed sections are
// not lost from whole-document reporting.
func (s *Service) ensureRequestAccounting(ctx context.Context, doc *Document) error {
	if doc.BookBrief != nil {
		return nil
	}
	if doc.OutlineID != "" {
		request, err := s.accountingForCandidate(ctx, doc.OutlineID, "outline")
		if err != nil {
			return err
		}
		appendRequestAccounting(doc, request)
	}
	for _, id := range doc.SectionIDs {
		var section Section
		if err := s.loadJSON(ctx, "prose_sections", id, &section); err != nil {
			continue
		}
		if section.CommittedCandidateID == "" {
			continue
		}
		request, err := s.accountingForCandidate(ctx, section.CommittedCandidateID, "section")
		if err != nil {
			return err
		}
		appendRequestAccounting(doc, request)
	}
	return nil
}
