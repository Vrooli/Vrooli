package prose

import (
	"context"
	"fmt"
	"strings"
)

func (s *Service) buildContextSnapshot(ctx context.Context, doc Document, prior []Section, following []string) ContextSnapshot {
	snapshot := ContextSnapshot{OutlineRef: doc.OutlineID, OutlineText: doc.OutlineText, FollowingIntents: append([]string(nil), following...)}
	for _, section := range prior {
		snapshot.PriorSectionRefs = append(snapshot.PriorSectionRefs, section.ID)
		snapshot.FullTextSectionRefs = append(snapshot.FullTextSectionRefs, section.ID)
	}
	return snapshot
}

func (s *Service) prepareContextSnapshot(ctx context.Context, doc Document, prior []Section, snapshot ContextSnapshot) (ContextSnapshot, error) {
	profile, err := s.latestProfile(ctx, doc.ProfileKey)
	if err != nil {
		return ContextSnapshot{}, err
	}
	snapshot.PriorSectionRefs = nil
	snapshot.FullTextSectionRefs = nil
	snapshot.SummarizedSectionRefs = nil
	snapshot.SectionSummaries = map[string]string{}
	fullBudget := profile.ContextPolicy.FullTextTokenBudget
	if fullBudget <= 0 {
		// Not the output cap. How many tokens of prior sections a prompt may
		// carry is an input-context question and has nothing to do with how long
		// a section may be; borrowing the output cap made a profile that writes
		// short sections also forget its own document, summarising prior prose
		// through a small model exactly when the sections were short enough to
		// carry whole.
		fullBudget = defaultFullTextTokenBudget
	}
	summarizeBeyond := profile.ContextPolicy.SummarizeBeyond
	if summarizeBeyond <= 0 {
		summarizeBeyond = fullBudget
	}
	fullTokens := 0
	for index := len(prior) - 1; index >= 0; index-- {
		section := prior[index]
		if section.CommittedCandidateID == "" {
			continue
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate); err != nil {
			return ContextSnapshot{}, err
		}
		tokens := estimateContextTokens(candidate.Text)
		shouldSummarize := !profile.ContextPolicy.AlwaysFullPrevious && (fullTokens+tokens > fullBudget || fullTokens+tokens > summarizeBeyond)
		if shouldSummarize {
			summary, degraded := s.summarizeSection(ctx, candidate.Text)
			snapshot.SummarizedSectionRefs = append([]string{section.ID}, snapshot.SummarizedSectionRefs...)
			snapshot.SectionSummaries[section.ID] = summary
			if degraded {
				// Losing the summary of one predecessor costs later sections some
				// context quality. Losing the article costs the operator the run.
				snapshot.DegradedSummaryRefs = append([]string{section.ID}, snapshot.DegradedSummaryRefs...)
			}
		} else {
			snapshot.FullTextSectionRefs = append([]string{section.ID}, snapshot.FullTextSectionRefs...)
			fullTokens += tokens
		}
		snapshot.PriorSectionRefs = append([]string{section.ID}, snapshot.PriorSectionRefs...)
	}
	snapshot.EstimatedTokens = fullTokens
	for _, summary := range snapshot.SectionSummaries {
		snapshot.EstimatedTokens += estimateContextTokens(summary)
	}
	return snapshot, nil
}

// summarizeSection compresses a prior section for the context budget. It
// reports whether the result is a deterministic excerpt rather than a written
// summary, and never fails: a summarising call is a supporting request inside a
// larger composition, and discarding a nearly complete article because one
// support call did not return is a worse outcome than carrying a weaker summary
// into the sections that follow.
func (s *Service) summarizeSection(ctx context.Context, text string) (string, bool) {
	responses, err := s.gateway.Generate(ctx, GatewayRequest{
		Role: "summarize.faithful", Locality: "local_only",
		Instruction: "Summarize the supplied prose faithfully in two or three sentences. Return only the summary.",
		Query:       text, Strategy: samplerDirect, K: 1, MaxOutputTokens: 256,
		PrivacyClass: prosePrivacyClass, PrivacySource: prosePrivacySource,
	})
	if err != nil || len(responses) == 0 || strings.TrimSpace(responses[0].Text) == "" {
		return deterministicExcerpt(text), true
	}
	return responses[0].Text, false
}

// assembleSectionContext is the single seam where record references become
// prose context. Keeping this conversion centralized prevents UUIDs and other
// storage identifiers from leaking into prompts as the composition path grows.
func (s *Service) assembleSectionContext(ctx context.Context, doc Document, outlineText string, section Section, total int, prior []Section) (string, error) {
	parts := make([]string, 0, 8+len(prior))
	if doc.BookBrief == nil {
		parts = append(parts, "Document title: "+doc.Title, "Full outline:\n"+outlineText)
	}
	parts = append(parts, fmt.Sprintf("Current section: %d of %d", section.Position+1, total))
	if section.Intent != "" {
		parts = append(parts, "Section intent: "+section.Intent)
	}
	if section.Kind != "" {
		parts = append(parts, "Section kind: "+section.Kind+". Author this kind only; preserve the declared sequence and intent.")
	}
	if doc.BookBrief != nil {
		parts = append(parts, doc.BookBrief.PromptText())
	}
	if section.Summary != "" {
		parts = append(parts, "Section summary: "+section.Summary)
	}
	if section.TargetWords > 0 {
		parts = append(parts, fmt.Sprintf("Length target: approximately %d words.", section.TargetWords))
	}
	for _, previous := range prior {
		if previous.CommittedCandidateID == "" {
			continue
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", previous.CommittedCandidateID, &candidate); err != nil {
			return "", err
		}
		label := previous.Intent
		if label == "" {
			label = fmt.Sprintf("section %d", previous.Position+1)
		}
		priorText := candidate.Text
		if summary, ok := section.Context.SectionSummaries[previous.ID]; ok {
			priorText = summary
		}
		parts = append(parts, fmt.Sprintf("Prior section %d (%s): %s", previous.Position+1, label, priorText))
	}
	if doc.BookBrief == nil && len(section.Context.FollowingIntents) > 0 {
		parts = append(parts, "Following section intents: "+strings.Join(section.Context.FollowingIntents, "; "))
	}
	// Artifacts are supplied as permission, not as decoration. A brief that
	// forbids invention without offering anything specific to quote leaves
	// abstraction as the only compliant register, which is how an accuracy
	// rule turns into a vagueness rule.
	if len(doc.Artifacts) > 0 {
		parts = append(parts, "Artifacts you may quote verbatim, and the only specifics you may state: "+strings.Join(doc.Artifacts, " | ")+
			"\nQuote the ones this section actually needs, exactly as written, in the sentence that explains them. Do not invent commands, paths, identifiers, figures, or numbers that are not in this list, and do not describe an artifact in words instead of showing it.")
	}
	// Prior text alone is not an instruction. Supplying it without saying what
	// to do with it produces a section that re-derives the same argument in new
	// words, which reads as repetition and measures as low lexical overlap.
	if doc.BookBrief == nil && doc.OutlineID == "" && len(doc.Outline) > 0 {
		parts = append(parts, "Continuity requirement: follow the supplied beat order. Begin where any prior passage leaves off. Deliver only the current beat, preserving established details and leaving later developments for their own beats.")
	} else if len(prior) > 0 {
		parts = append(parts, "Continuity requirement: the passages above are already written and already published to the reader. Advance the argument from where they end. Do not restate, re-introduce, or re-summarise a point they already establish; assume the reader has read them. Introduce what only this section carries, and if this is the final section, close rather than recapitulate.")
	} else {
		parts = append(parts, "Continuity requirement: this is the opening section. Establish the subject and earn the reader's attention; do not summarise the whole article in advance.")
	}
	assembled := strings.Join(parts, "\n\n")
	if recordIdentifierPattern.MatchString(assembled) {
		return "", fmt.Errorf("%w: section context", ErrPromptContainsIdentifier)
	}
	return assembled, nil
}

func sectionRequestQuery(doc Document, planned OutlineSection, contextText string, minWords, maxWords, targetWords int) string {
	parts := []string{contextText}
	if doc.BookBrief == nil {
		// Legacy article requests historically carried these before contextText;
		// keep that contract while book briefs carry title and intent inside the
		// canonical context exactly once.
		parts = []string{doc.Title, planned.Intent, contextText}
	}
	parts = append(parts,
		"AUTHOR THIS SECTION NOW: return the complete, developed prose for this one section. Do not return a heading alone, a one-word answer, an outline, a summary, or commentary about the request. Preserve the section kind and intent above.",
		"Write connected prose paragraphs. Do not output standalone numbers, identifiers, template tokens, or placeholders, and do not invent statistics, figures, dates, names, or quotations that the material above does not give. Keep concrete detail tied to what is supplied; where it is not supplied, write plainly without inventing it. Vary the sentence openers: name the subject instead of starting many sentences with This or That. Return only the prose.",
		fmt.Sprintf("HARD SECTION LENGTH: write between %d and %d words; aim for approximately %d words. A section materially shorter than the floor is rejected.", minWords, maxWords, targetWords),
	)
	return strings.Join(parts, "\n\n")
}
