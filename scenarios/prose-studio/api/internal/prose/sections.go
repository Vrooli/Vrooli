package prose

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/textmetrics"
)

// produceSection draws, gates, selects, and commits the candidate set for one
// position in a document. It is shared by first assembly and by repair so a
// regenerated section is produced under exactly the same band, format, and
// selection rules as an original one; the previous inline body could only be
// reached by the first path, which is how a repair path would have drifted.
func (s *Service) produceSection(ctx context.Context, doc Document, sectionProfile Profile, position int, planned OutlineSection, prior []Section, followingIntents []string, totalSections int, negative NegativeContext, reuseID string) (Section, RequestAccounting, error) {
	id := reuseID
	if strings.TrimSpace(id) == "" {
		id = uuid.NewString()
	}
	section := Section{ID: id, DocumentID: doc.ID, Position: position, Intent: planned.Intent, Summary: planned.Summary, TargetWords: planned.TargetWords, ProfileKey: sectionProfile.Key, Context: s.buildContextSnapshot(ctx, doc, prior, followingIntents), Kind: planned.Kind}
	if doc.BookBrief != nil {
		bookSection, err := s.produceBookSectionChunked(ctx, doc, sectionProfile, section, planned, prior, followingIntents, totalSections)
		if err != nil {
			return Section{}, RequestAccounting{}, err
		}
		accounting, err := s.accountingForCandidate(ctx, bookSection.CommittedCandidateID, "section")
		return bookSection, accounting, err
	}
	preparedContext, err := s.prepareContextSnapshot(ctx, doc, prior, section.Context)
	if err != nil {
		return Section{}, RequestAccounting{}, err
	}
	section.Context = preparedContext
	contextText, err := s.assembleSectionContext(ctx, doc, doc.OutlineText, section, totalSections, prior)
	if err != nil {
		return Section{}, RequestAccounting{}, err
	}
	sectionProfile, sectionTargetWords := profileForSection(sectionProfile, planned.TargetWords)
	sectionMinWords, sectionMaxWords := sectionProfile.Constraints.MinWords, sectionProfile.Constraints.MaxWords
	sectionQuery := sectionRequestQuery(doc, planned, contextText, sectionMinWords, sectionMaxWords, sectionTargetWords)
	if err := validateSectionContextFeasibility(sectionProfile, sectionQuery); err != nil {
		return Section{}, RequestAccounting{}, err
	}
	selectionContext := &SelectionContext{PriorText: s.committedSectionTexts(ctx, prior), TargetWords: sectionTargetWords}
	req := GenerateRequest{ProfileKey: sectionProfile.Key, Query: sectionQuery, IncludeCandidates: true, Negative: negative, Selection: selectionContext, Artifacts: doc.Artifacts}
	generated, selected, err := s.generateSectionCandidate(ctx, req, sectionProfile, position)
	if err != nil {
		return Section{}, RequestAccounting{}, err
	}
	section.SessionID = generated.Session.ID
	if err := s.commitSectionCandidate(ctx, section.ID, selected.ID, section); err != nil {
		return Section{}, RequestAccounting{}, err
	}
	section.CommittedCandidateID = selected.ID
	section.GenerationRun = ptrGenerationRun(generationRun(generated.Session.Query, *selected, s.now()))
	if err := s.saveSection(ctx, section); err != nil {
		return Section{}, RequestAccounting{}, err
	}
	return section, accountingFromGenerated(generated, "section"), nil
}

func (s *Service) generateSectionCandidate(ctx context.Context, req GenerateRequest, profile Profile, position int) (GenerateResponse, *Candidate, error) {
	generated, err := s.generateWithRetry(ctx, req, profile, fmt.Sprintf("section %d generation", position))
	if err != nil {
		return GenerateResponse{}, nil, err
	}
	selected := eligibleCandidate(generated)
	if selected == nil {
		// Retry once with a directive specific to the failed constraint.
		req.Query += "\n\n" + sectionRetryDirective(generated.Candidates, profile.Constraints.MinWords)
		req.SessionID = generated.Session.ID
		generated, err = s.generateWithRetry(ctx, req, profile, fmt.Sprintf("section %d retry", position))
		if err != nil {
			return GenerateResponse{}, nil, err
		}
		selected = eligibleCandidate(generated)
	}
	if selected == nil {
		return GenerateResponse{}, nil, fmt.Errorf("section %d candidate is ineligible: %s", position, sectionFailureReceipt(generated, firstCandidate(generated)))
	}
	return generated, selected, nil
}

// Keep the same per-section word band in the prompt and eligibility gate.
func profileForSection(sectionProfile Profile, sectionTargetWords int) (Profile, int) {
	if sectionTargetWords <= 0 {
		sectionTargetWords = defaultTargetSectionWords
	}
	sectionMinWords, sectionMaxWords := sectionWordBand(sectionProfile, sectionTargetWords)
	sectionProfile.Constraints.MinWords = sectionMinWords
	sectionProfile.Constraints.MaxWords = sectionMaxWords
	sectionProfile.Constraints.RequiredFormat = sectionRequiredFormat(sectionProfile)
	sectionProfile.Constraints.MinSectionNovelty = sectionProfile.Coherence.MinSectionNovelty
	sectionProfile.Sampler.MaxOutputTokens = sectionOutputCap(sectionProfile, sectionMaxWords)
	sectionProfile.Budget.MaxOutputTokens = sectionProfile.Sampler.MaxOutputTokens
	sectionProfile.SelectionPolicy = sectionSelectionPolicy(sectionProfile)
	sectionProfile.Sampler.Kind, sectionProfile.Sampler.K = sectionSampler(sectionProfile)
	return sectionProfile, sectionTargetWords
}

// eligibleCandidate returns the policy's choice, and never an ineligible
// candidate. The previous form fell back to candidates[0] whenever the policy
// declined to choose, which silently committed a candidate the constraint gate
// had already rejected.
// sectionRetryDirective states what to fix, chosen from the reason the first
// attempt was actually rejected for. A novelty rejection and a length
// rejection call for opposite corrections, and the previous single directive
// answered both with "write more", which is the wrong instruction for a
// section whose fault was that it had already said everything it contained.
func sectionRetryDirective(candidates []Candidate, minWords int) string {
	for _, candidate := range candidates {
		if candidate.Eligibility.Eligible {
			continue
		}
		switch {
		case strings.HasPrefix(candidate.Eligibility.Reason, "min_section_novelty:"):
			return "The previous attempt was rejected: it restated the preceding section instead of advancing past it. Most of what it said was already established. Write this section about what only it carries -- the next step, the consequence, the case the previous section does not cover -- and do not re-explain, re-introduce, or re-summarise any point the reader has already been given."
		case strings.HasPrefix(candidate.Eligibility.Reason, "min_artifacts:"):
			return "The previous attempt was rejected: it described the mechanism without ever showing it. Quote the specific commands, paths, or identifiers from the artifact list verbatim, in the sentences that explain what they do, rather than referring to them in general terms."
		case strings.HasPrefix(candidate.Eligibility.Reason, "output_integrity:"):
			return "The previous attempt was rejected: it contained output that is not prose -- a leaked placeholder or identifier, a bare number no source supplied, or a repeated line. Write the section again as connected prose: no standalone numbers or identifiers, no template tokens, no repeated sentences, and no invented figures."
		case strings.HasPrefix(candidate.Eligibility.Reason, "banned_lexicon:"):
			return "The previous attempt used a banned cliché. Rewrite it without the flagged word or any near-equivalent hype; name the concrete thing it stood in for instead."
		case strings.HasPrefix(candidate.Eligibility.Reason, "demonstrative_openers:"):
			return "The previous attempt opened too many sentences with This/That/These. Rewrite it: name the actual subject of each sentence instead of pointing at it (say 'the machine-checked proof', not 'this'), and vary the sentence openers."
		}
	}
	return fmt.Sprintf("The previous attempt was rejected: it produced %d words against a floor of %d. Write a longer section by developing the point with a concrete example and its consequence, not by adding adjectives or restating the same sentence.", closestMiss(candidates), minWords)
}

func eligibleCandidate(generated GenerateResponse) *Candidate {
	if generated.Selected != nil && generated.Selected.Eligibility.Eligible {
		return generated.Selected
	}
	for i := range generated.Candidates {
		if generated.Candidates[i].Eligibility.Eligible {
			return &generated.Candidates[i]
		}
	}
	return nil
}

func firstCandidate(generated GenerateResponse) *Candidate {
	if generated.Selected != nil {
		return generated.Selected
	}
	if len(generated.Candidates) > 0 {
		return &generated.Candidates[0]
	}
	return nil
}

// closestMiss reports the word count of the longest candidate drawn, which is
// the number worth telling the model about when every candidate fell short.
func closestMiss(candidates []Candidate) int {
	best := 0
	for _, c := range candidates {
		if words := candidateWordCount(c); words > best {
			best = words
		}
	}
	return best
}

// repairDocument regenerates the section that most repeats the rest of the
// document, using the other committed sections as negative conditioning, until
// the coherence verdict passes or the declared repair budget is spent. Without
// it the verdict is inert: assembly measured repetition, wrote the number onto
// the document, and returned that document unchanged whether it passed or not.
func (s *Service) repairDocument(ctx context.Context, doc Document, sectionProfile Profile, intents []string) (Document, error) {
	rounds := sectionProfile.Composition.MaxRepairRounds
	for attempt := 0; attempt < rounds; attempt++ {
		if coherenceVerdictPassed(doc.Coherence) {
			return doc, nil
		}
		sections, texts, err := s.loadCommittedSections(ctx, doc)
		if err != nil {
			return doc, err
		}
		target := repairTarget(sections, texts, doc.Outline)
		if target < 0 {
			return doc, nil
		}
		negative := NegativeContext{Rejected: append([]string{texts[target]}, otherTexts(texts, target)...)}
		prior := sections[:target]
		following := []string{}
		if target+1 < len(intents) {
			following = intents[target+1:]
		}
		replaced, request, err := s.produceSection(ctx, doc, sectionProfile, target, doc.Outline[target], prior, following, len(doc.Outline), negative, sections[target].ID)
		if err != nil {
			// A repair that cannot produce an eligible section leaves the prior
			// document standing with its failed verdict intact. Reporting the
			// honest failed verdict beats replacing it with nothing.
			return doc, nil
		}
		request.Kind = "repair"
		doc.RequestAccounting = append(doc.RequestAccounting, request)
		doc.Sections[target] = replaced
		if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
			return doc, err
		}
		reassembled, err := s.assembleDocument(ctx, doc.ID)
		if err != nil {
			return doc, err
		}
		doc = reassembled
	}
	return doc, nil
}

func repairTarget(sections []Section, texts []string, outline []OutlineSection) int {
	if len(sections) < 2 {
		return -1
	}
	target := mostRedundantSection(texts)
	if target >= len(sections) || target >= len(outline) {
		return -1
	}
	return target
}

// coherenceVerdictPassed reads the assembled verdict without assuming it is
// present: a document that was never assembled has no verdict, and treating
// that as a pass would skip repair exactly when it is needed.
func coherenceVerdictPassed(coherence any) bool {
	container, ok := coherence.(map[string]any)
	if !ok {
		return false
	}
	verdict, ok := container["verdict"].(map[string]any)
	if !ok {
		return false
	}
	passed, ok := verdict["coherent"].(bool)
	return ok && passed
}

// mostRedundantSection names the section carrying the highest lexical overlap
// with any other single section, which is the one worth rewriting first.
func mostRedundantSection(texts []string) int {
	if len(texts) < 2 {
		return -1
	}
	worst, worstScore := -1, -1.0
	for i := range texts {
		var score float64
		for j := range texts {
			if i == j {
				continue
			}
			if overlap := textmetrics.CrossSectionRepetition([]string{texts[i], texts[j]}); overlap > score {
				score = overlap
			}
		}
		if score > worstScore {
			worst, worstScore = i, score
		}
	}
	return worst
}

func otherTexts(texts []string, skip int) []string {
	out := make([]string, 0, len(texts))
	for i, text := range texts {
		if i == skip {
			continue
		}
		out = append(out, text)
	}
	return out
}

// loadCommittedSections re-reads the document's sections from storage so repair
// operates on committed state rather than on an in-memory copy.
func (s *Service) loadCommittedSections(ctx context.Context, doc Document) ([]Section, []string, error) {
	sections := make([]Section, 0, len(doc.SectionIDs))
	texts := make([]string, 0, len(doc.SectionIDs))
	for _, id := range doc.SectionIDs {
		var section Section
		if err := s.loadJSON(ctx, "prose_sections", id, &section); err != nil {
			return nil, nil, err
		}
		if section.CommittedCandidateID == "" {
			continue
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate); err != nil {
			return nil, nil, err
		}
		sections = append(sections, section)
		texts = append(texts, candidate.Text)
	}
	return sections, texts, nil
}
