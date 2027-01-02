package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// generateDocument is the service-owned long-form path. The outline is a
// normal candidate round, followed by one passage-level session per section.
// Callers do not manufacture committed ids or context snapshots.
func (s *Service) generateDocument(ctx context.Context, doc Document, creating bool) (Document, error) {
	callerPlanned := doc.BookBrief == nil && doc.OutlineID == "" && len(doc.Outline) > 0
	if err := s.prepareDocument(ctx, &doc, callerPlanned); err != nil {
		return Document{}, err
	}
	outlineProfile, sectionProfile, err := s.resolveDocumentProfiles(ctx, doc)
	if err != nil {
		return Document{}, err
	}
	if err := s.prepareDocumentOutline(ctx, &doc, outlineProfile, sectionProfile, callerPlanned, creating); err != nil {
		return Document{}, err
	}
	doc.SectionProfileVersion = fmt.Sprintf("%s@%d", sectionProfile.Key, sectionProfile.Version)
	intents, err := s.generateMissingSections(ctx, &doc, sectionProfile)
	if err != nil {
		return Document{}, err
	}
	doc.Status = "sectioned"
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
		return Document{}, err
	}
	assembled, err := s.assembleDocument(ctx, doc.ID)
	if err != nil {
		return Document{}, err
	}
	return s.repairDocument(ctx, assembled, sectionProfile, intents)
}

func (s *Service) prepareDocument(ctx context.Context, doc *Document, callerPlanned bool) error {
	if strings.TrimSpace(doc.ProfileKey) == "" {
		return errors.New("document profile_key is required")
	}
	if doc.BookBrief != nil {
		if err := doc.BookBrief.Validate(); err != nil {
			return err
		}
		// The typed approved title is canonical and survives every resume/readback.
		doc.Title = doc.BookBrief.Title
	}
	if !callerPlanned {
		if err := s.saveJSON(ctx, "prose_documents", doc.ID, *doc); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) prepareDocumentOutline(ctx context.Context, doc *Document, outlineProfile, sectionProfile Profile, callerPlanned, creating bool) error {
	if doc.BookBrief != nil {
		outline, err := bookBriefOutline(*doc.BookBrief, sectionProfile)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(outline)
		doc.OutlineText = string(raw)
		doc.OutlineProfileKey = outlineProfile.Key
		doc.OutlineProfileVersion = fmt.Sprintf("%s@%d", outlineProfile.Key, outlineProfile.Version)
		doc.Outline = outline
		doc.SectionCount = len(outline)
		return nil
	}
	if callerPlanned {
		return s.prepareCallerOutline(ctx, doc, sectionProfile, creating)
	}
	if doc.OutlineID != "" && len(doc.Outline) > 0 {
		return nil
	}
	return s.generateOutline(ctx, doc, outlineProfile, sectionProfile)
}

func (s *Service) prepareCallerOutline(ctx context.Context, doc *Document, sectionProfile Profile, creating bool) error {
	if err := applyCallerOutline(doc, sectionProfile); err != nil {
		return err
	}
	if creating {
		if len(doc.SectionIDs) > 0 || len(doc.Sections) > 0 || doc.AssembledText != "" {
			return fmt.Errorf("%w: supplied outline requires a fresh document", ErrMalformedOutline)
		}
		if err := s.insertCallerPlannedDocument(ctx, *doc); err != nil {
			return err
		}
	}
	return nil
}

func outlineWordBand(sectionProfile Profile) (int, int) {
	overallMinWords, overallMaxWords := sectionProfile.Constraints.MinWords, sectionProfile.Constraints.MaxWords
	if overallMaxWords <= 0 {
		overallMaxWords = 1400
	}
	if overallMinWords <= 0 {
		overallMinWords = maxInt(80, overallMaxWords/2)
	}
	// Leave a production margin above the declared floor: generated prose
	// naturally varies below outline targets, and a target sum close to the
	// floor can fail the assembled article by a material amount.
	if overallMinWords+300 < overallMaxWords {
		overallMinWords += 300
	}
	return overallMinWords, overallMaxWords
}

func (s *Service) generateOutline(ctx context.Context, doc *Document, outlineProfile, sectionProfile Profile) error {
	outlineProfile.Constraints = Constraints{}
	overallMinWords, overallMaxWords := outlineWordBand(sectionProfile)
	sectionCount, minSections, maxSections := resolveSectionPlan(*doc, sectionProfile, overallMaxWords)
	outlineQuery := fmt.Sprintf("Create a concise ordered outline as a JSON array of %d sections for: %s. Each section must carry a distinct claim and advance the argument; no two sections may restate the same point in different words. The %d target_words values must sum to between %d and %d words for the assembled article.", sectionCount, doc.Title, sectionCount, overallMinWords, overallMaxWords)
	outline, outlineCandidate, err := s.requestOutline(ctx, outlineProfile, outlineQuery, false)
	if err != nil {
		return err
	}
	parsedOutline, parseErr := decodeOutline(outlineCandidate.Text, minSections, maxSections)
	if parseErr != nil {
		// A weak provider may satisfy the schema while returning only one
		// section because minItems is intentionally outside the gateway's
		// enforceable subset. Retry with the named structural requirement;
		// never manufacture a fallback outline in the service.
		outlineQuery += fmt.Sprintf(" Return a JSON array of between %d and %d ordered section objects; do not return a single object and do not return fewer than %d.", minSections, maxSections, minSections)
		outline, outlineCandidate, err = s.requestOutline(ctx, outlineProfile, outlineQuery, true)
		if err != nil {
			return err
		}
		parsedOutline, parseErr = decodeOutline(outlineCandidate.Text, minSections, maxSections)
	}
	if parseErr != nil {
		return parseErr
	}
	if err := s.commit(ctx, outline.Session, outlineCandidate.ID); err != nil {
		return err
	}
	doc.GenerationRuns = append(doc.GenerationRuns, generationRun(outline.Session.Query, *outlineCandidate, s.now()))
	appendRequestAccounting(doc, accountingFromGenerated(outline, "outline"))
	doc.OutlineID = outlineCandidate.ID
	doc.OutlineText = outlineCandidate.Text
	doc.OutlineProfileKey = outlineProfile.Key
	doc.OutlineProfileVersion = fmt.Sprintf("%s@%d", outlineProfile.Key, outlineProfile.Version)
	doc.Outline = parsedOutline
	doc.SectionCount = len(parsedOutline)
	return nil
}

func (s *Service) requestOutline(ctx context.Context, profile Profile, query string, retry bool) (GenerateResponse, *Candidate, error) {
	step, label := "outline generation", "outline candidate"
	if retry {
		step, label = "outline retry", "outline retry"
	}
	outline, err := s.generateWithRetry(ctx, GenerateRequest{ProfileKey: profile.Key, Query: query, SchemaJSON: outlineSchema, IncludeCandidates: true}, profile, step)
	if err != nil {
		return GenerateResponse{}, nil, err
	}
	candidate := firstCandidate(outline)
	if candidate == nil || !candidate.Eligibility.Eligible {
		return GenerateResponse{}, nil, fmt.Errorf("%s is ineligible: %s", label, candidateReason(candidate))
	}
	return outline, candidate, nil
}

func (s *Service) prepareCommittedSections(ctx context.Context, doc *Document) ([]Section, error) {
	if err := s.ensureRequestAccounting(ctx, doc); err != nil {
		return nil, err
	}
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, *doc); err != nil {
		return nil, err
	}
	sections := make([]Section, 0, len(doc.SectionIDs))
	for _, id := range doc.SectionIDs {
		var existing Section
		if err := s.loadJSON(ctx, "prose_sections", id, &existing); err == nil && existing.CommittedCandidateID != "" {
			sections = append(sections, existing)
		}
	}
	return sections, nil
}

func (s *Service) generateMissingSections(ctx context.Context, doc *Document, sectionProfile Profile) ([]string, error) {
	sections, err := s.prepareCommittedSections(ctx, doc)
	if err != nil {
		return nil, err
	}
	intents := make([]string, len(doc.Outline))
	for i := range doc.Outline {
		intents[i] = doc.Outline[i].Intent
	}
	for position, planned := range doc.Outline {
		// Only committed sections are loaded above.
		if position < len(sections) {
			continue
		}
		section, request, err := s.produceSection(ctx, *doc, sectionProfile, position, planned, sections, intents[position+1:], len(intents), NegativeContext{}, "")
		if err != nil {
			return nil, err
		}
		doc.RequestAccounting = append(doc.RequestAccounting, request)
		sections = append(sections, section)
		doc.SectionIDs = append(doc.SectionIDs, section.ID)
		doc.Sections = append(doc.Sections, section)
		if err := s.saveJSON(ctx, "prose_documents", doc.ID, *doc); err != nil {
			return nil, err
		}
	}
	return intents, nil
}

// applyCallerOutline keeps the caller's beat order and word targets. An empty
// outline ID distinguishes supplied plans from committed model candidates.
func applyCallerOutline(doc *Document, profile Profile) error {
	maxSections := profile.Composition.MaxSections
	if maxSections <= 0 {
		maxSections = defaultMaxSections
	}
	if len(doc.Outline) > maxSections {
		return fmt.Errorf("%w: supplied outline supports at most %d sections", ErrMalformedOutline, maxSections)
	}
	remaining := profile.Constraints.MaxWords
	if remaining <= 0 {
		remaining = 1400
	}
	for i, section := range doc.Outline {
		if strings.TrimSpace(section.Intent) == "" || strings.TrimSpace(section.Summary) == "" || section.TargetWords <= 0 {
			return fmt.Errorf("%w: section %d requires intent, summary, and positive target_words", ErrMalformedOutline, i+1)
		}
		if section.TargetWords > remaining {
			return fmt.Errorf("%w: supplied outline exceeds the profile's total target word budget at section %d", ErrMalformedOutline, i+1)
		}
		remaining -= section.TargetWords
	}
	raw, err := json.Marshal(doc.Outline)
	if err != nil {
		return err
	}
	doc.OutlineText = string(raw)
	doc.SectionCount = len(doc.Outline)
	return nil
}

func (s *Service) insertCallerPlannedDocument(ctx context.Context, doc Document) error {
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO prose_documents(id,payload) VALUES(?,?) ON CONFLICT(id) DO NOTHING`, doc.ID, string(raw))
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return fmt.Errorf("%w: %s", ErrDocumentExists, doc.ID)
	}
	return nil
}

func bookBriefOutline(brief BookBrief, profile Profile) ([]OutlineSection, error) {
	outline := bookBriefSlots(brief, profile.Composition.TargetSectionWords)
	maxSections := profile.Composition.MaxSections
	if maxSections <= 0 {
		maxSections = defaultMaxSections
	}
	if len(outline) == 0 || len(outline) > maxSections {
		return nil, fmt.Errorf("book brief has %d ordered matter/chapter slots; profile supports 1..%d", len(outline), maxSections)
	}
	return outline, nil
}

func bookBriefSlots(brief BookBrief, chapterTarget int) []OutlineSection {
	outline := make([]OutlineSection, 0, len(brief.FrontMatterIntent)+len(brief.ChapterIntent)+len(brief.BackMatterIntent))
	for _, intent := range brief.FrontMatterIntent {
		outline = append(outline, OutlineSection{Kind: "front_matter", Intent: intent, Summary: "Author reader-facing front matter that fulfills this brief intent.", TargetWords: bookMatterWordTarget})
	}
	if chapterTarget <= 0 {
		chapterTarget = defaultTargetSectionWords
	}
	for _, intent := range brief.ChapterIntent {
		outline = append(outline, OutlineSection{Kind: "chapter", Intent: intent, Summary: "Write this chapter in the requested book structure and advance the reader promise.", TargetWords: chapterTarget})
	}
	for _, intent := range brief.BackMatterIntent {
		outline = append(outline, OutlineSection{Kind: "back_matter", Intent: intent, Summary: "Author reader-facing back matter that fulfills this brief intent.", TargetWords: bookMatterWordTarget})
	}
	return outline
}
