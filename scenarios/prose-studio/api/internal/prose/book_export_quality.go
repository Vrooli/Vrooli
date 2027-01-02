package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/textmetrics"
)

const bookChapterWordTarget = 550
const bookMatterWordTarget = 250

func (s *Service) loadBookProfileVersion(ctx context.Context, ref string) (Profile, error) {
	separator := strings.LastIndex(ref, "@")
	if separator <= 0 || separator == len(ref)-1 {
		return Profile{}, errors.New("book source export requires a pinned section profile version")
	}
	key := ref[:separator]
	version, err := strconv.Atoi(ref[separator+1:])
	if err != nil || version <= 0 {
		return Profile{}, errors.New("book source export requires a valid pinned section profile version")
	}
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT payload FROM prose_records WHERE kind='profile' AND record_key=? AND version=?`, key, version).Scan(&raw); err != nil {
		return Profile{}, fmt.Errorf("book source export cannot resolve pinned section profile %s: %w", ref, err)
	}
	var profile Profile
	if err := json.Unmarshal([]byte(raw), &profile); err != nil {
		return Profile{}, fmt.Errorf("book source export cannot decode pinned section profile %s: %w", ref, err)
	}
	if profile.Key != key || profile.Version != version {
		return Profile{}, errors.New("book source export profile version record does not match its pinned reference")
	}
	return profile, nil
}

func (s *Service) validateStoredBookSource(ctx context.Context, doc Document, candidates map[string]Candidate) error {
	if doc.BookBrief == nil || doc.BookBrief.ProductionMetadata == nil {
		return ErrInvalidBookBrief
	}
	if len(doc.Sections) == 0 {
		return errors.New("book source export requires at least one committed section")
	}
	if !requiresBookChunks(doc, candidates) {
		return validateBookSourceOrder(doc, false, defaultTargetSectionWords)
	}
	if doc.BookBrief.ProductionMetadata.GeneratedWithAI && doc.Status != "assembled" {
		return errors.New("book source export requires an assembled AI manuscript")
	}
	profile, err := s.loadBookProfileVersion(ctx, doc.SectionProfileVersion)
	if err != nil {
		return err
	}
	if err := validateBookExportProfile(profile); err != nil {
		return err
	}
	if err := validateBookSourceOrder(doc, true, profile.Composition.TargetSectionWords); err != nil {
		return err
	}
	return s.validateBookAggregate(ctx, doc, candidates, profile)
}

func requiresBookChunks(doc Document, candidates map[string]Candidate) bool {
	if doc.BookBrief.ProductionMetadata.GeneratedWithAI || doc.BookBrief.CPUOnly {
		return true
	}
	for _, section := range doc.Sections {
		candidate := candidates[section.CommittedCandidateID]
		if candidate.SectionAssembly != nil || len(section.PartGenerationRuns) > 0 {
			return true
		}
	}
	return false
}

func validateBookExportProfile(profile Profile) error {
	if !isLocalBookRoute(profile) {
		return ErrPrivateRouteNotLocal
	}
	profileChapterMin, profileChapterMax := sectionWordBand(profile, bookChapterWordTarget)
	if profile.Composition.TargetSectionWords != bookChapterWordTarget || profileChapterMin != 440 || profileChapterMax != 660 {
		return errors.New("book source export pinned profile does not declare the unchanged 440-660 chapter band")
	}
	return nil
}

func (s *Service) validateBookAggregate(ctx context.Context, doc Document, candidates map[string]Candidate, profile Profile) error {
	assembled := make([]string, len(doc.Sections))
	var totals DocumentProvenance
	for i, section := range doc.Sections {
		persistedSection, err := s.loadSection(ctx, section.ID)
		if err != nil {
			return fmt.Errorf("book source export missing durable section %s: %w", section.ID, err)
		}
		if !sameSectionBinding(section, persistedSection) {
			return fmt.Errorf("book source export document and durable section binding differ at position %d", i)
		}
		candidate, ok := candidates[section.CommittedCandidateID]
		if !ok {
			return fmt.Errorf("book source export missing canonical candidate at position %d", i)
		}
		if err := s.validateStoredBookSection(ctx, doc, section, candidate, profile, i); err != nil {
			return fmt.Errorf("book source export section %d quality/provenance rejected: %w", i+1, err)
		}
		assembled[i] = candidate.Text
		totals.WordCount += textmetrics.Analyze(candidate.Text, nil).WordCount
		totals.addSection(candidate.Provenance)
	}
	assembledText := strings.Join(assembled, "\n\n")
	if doc.AssembledText != assembledText || !matchesBookTotals(doc.Provenance, totals) {
		return errors.New("book source export document aggregate text or generation provenance is stale or mismatched")
	}
	return nil
}

func matchesBookTotals(a, b DocumentProvenance) bool {
	return a.SectionCount == b.SectionCount && a.WordCount == b.WordCount &&
		a.InputTokens == b.InputTokens && a.OutputTokens == b.OutputTokens &&
		a.TotalCostMicros == b.TotalCostMicros && slices.Equal(a.Providers, b.Providers) &&
		slices.Equal(a.Models, b.Models)
}

func validateBookSourceOrder(doc Document, strictTargets bool, chapterTarget int) error {
	if doc.BookBrief == nil || doc.BookBrief.ProductionMetadata == nil {
		return ErrInvalidBookBrief
	}
	expected := bookBriefSlots(*doc.BookBrief, chapterTarget)
	if len(doc.Sections) != len(expected) || len(doc.SectionIDs) != len(expected) {
		return errors.New("book source export section count/order does not match brief intents")
	}
	if len(doc.Outline) != len(expected) {
		return errors.New("book source export outline count does not match brief intents")
	}
	for i, wanted := range expected {
		section := doc.Sections[i]
		outline := doc.Outline[i]
		if !sectionAtPosition(section, doc, i) || !matchesBookIntent(section.Kind, section.Intent, section.TargetWords, wanted, strictTargets) {
			return fmt.Errorf("book source export section order/kind/intent drift at position %d: kind=%q intent=%q target=%d position=%d section_id=%q listed_id=%q document_id=%q; want kind=%q intent=%q target=%d", i, section.Kind, section.Intent, section.TargetWords, section.Position, section.ID, doc.SectionIDs[i], section.DocumentID, wanted.Kind, wanted.Intent, wanted.TargetWords)
		}
		if !matchesBookIntent(outline.Kind, outline.Intent, outline.TargetWords, wanted, strictTargets) {
			return fmt.Errorf("book source export outline order/kind/intent drift at position %d", i)
		}
	}
	return nil
}

func sectionAtPosition(section Section, doc Document, i int) bool {
	return section.ID != "" && doc.SectionIDs[i] == section.ID && section.DocumentID == doc.ID && section.Position == i
}

func matchesBookIntent(kind, intent string, target int, wanted OutlineSection, strict bool) bool {
	return kind == wanted.Kind && intent == wanted.Intent && (target == wanted.TargetWords || (!strict && target == 0))
}

func sameSectionBinding(docSection, stored Section) bool {
	generationRunEqual := docSection.GenerationRun == nil && stored.GenerationRun == nil
	if docSection.GenerationRun != nil && stored.GenerationRun != nil {
		generationRunEqual = *docSection.GenerationRun == *stored.GenerationRun
	}
	return sameSectionPlan(docSection, stored) && generationRunEqual &&
		docSection.SessionID == stored.SessionID && docSection.CommittedCandidateID == stored.CommittedCandidateID &&
		slices.Equal(docSection.PartGenerationRuns, stored.PartGenerationRuns)
}

func sameSectionPlan(docSection, stored Section) bool {
	return docSection.ID == stored.ID && docSection.DocumentID == stored.DocumentID &&
		docSection.Position == stored.Position && docSection.Intent == stored.Intent && docSection.Summary == stored.Summary &&
		docSection.TargetWords == stored.TargetWords && docSection.ProfileKey == stored.ProfileKey &&
		docSection.Kind == stored.Kind
}

func validCPUWorker(receipt CPUWorkerReceipt, provider, model string) bool {
	at, err := time.Parse(time.RFC3339Nano, receipt.ObservedAt)
	return provider == "ollama" && model != "" && receipt.Model == model &&
		isSHA256(receipt.ArtifactDigestSHA256) && err == nil && !at.IsZero()
}

func (s *Service) validateStoredBookSection(ctx context.Context, doc Document, section Section, assembly Candidate, profile Profile, position int) error {
	if err := validateCanonicalIdentity(section, assembly); err != nil {
		return err
	}
	if err := validateCanonicalRoute(doc, profile, assembly); err != nil {
		return err
	}
	if err := validateBookBounds(section, profile, assembly.SectionAssembly); err != nil {
		return err
	}
	plans, err := canonicalPartPlans(doc, position, section, assembly)
	if err != nil {
		return err
	}
	parts, latest, err := s.loadValidatedParts(ctx, doc, section, assembly, profile)
	if err != nil {
		return err
	}
	if err := validateRebuiltSection(doc.BookBrief, section, assembly, plans, parts); err != nil {
		return err
	}
	if err := validateFullBookGate(doc.BookBrief, assembly, profile); err != nil {
		return err
	}
	if err := s.validateAssemblyRun(doc, section, assembly, parts, latest); err != nil {
		return err
	}
	if err := s.validateCandidateBinding(ctx, assembly, section.SessionID, profile.Key); err != nil {
		return fmt.Errorf("canonical candidate lineage is unbound: %w", err)
	}
	return nil
}

func validateCanonicalRoute(doc Document, profile Profile, assembly Candidate) error {
	if assembly.Provenance.GatewayRole != profile.GatewayRole || assembly.Provenance.Locality != "local_only" ||
		assembly.Provenance.ProfileVersion != doc.SectionProfileVersion || assembly.Provenance.Provider == "" || assembly.Provenance.ResolvedModelRef == "" ||
		assembly.Provenance.Strategy != "book_section_chunked" || !assembly.Eligibility.Eligible {
		return errors.New("canonical candidate route/profile/eligibility provenance is incomplete or mismatched")
	}
	return nil
}

func canonicalPartPlans(doc Document, position int, section Section, assembly Candidate) ([]BookSectionPartPlan, error) {
	assemblyMeta := assembly.SectionAssembly
	following := []string(nil)
	if position+1 < len(doc.Outline) {
		following = []string{doc.Outline[position+1].Intent}
	}
	plans := bookSectionPartPlans(section, section.TargetWords, assemblyMeta.MinWords, following)
	if len(assemblyMeta.Parts) != len(plans) || len(assembly.DerivedFrom) != len(plans) || len(section.PartGenerationRuns) != len(plans) {
		return nil, errors.New("canonical assembly has incomplete part evidence or generation runs")
	}
	return plans, nil
}

func validateCanonicalIdentity(section Section, assembly Candidate) error {
	if assembly.ID != section.CommittedCandidateID || !assembly.Committed || assembly.ID == "" || assembly.RoundID == "" {
		return errors.New("canonical assembled candidate is not the committed section candidate")
	}
	if assembly.Provenance.CPUWorker != (CPUWorkerReceipt{}) || (section.GenerationRun != nil && section.GenerationRun.CPUWorker != (CPUWorkerReceipt{})) {
		return errors.New("canonical assembly cannot carry a CPU worker receipt")
	}
	if assembly.SectionAssembly == nil {
		return errors.New("canonical candidate is missing its chunk assembly contract")
	}
	return nil
}

func validateBookBounds(section Section, profile Profile, assemblyMeta *SectionAssembly) error {
	minWords, maxWords := sectionWordBand(profile, section.TargetWords)
	if err := validateBookTarget(section, minWords, maxWords); err != nil {
		return err
	}
	if assemblyMeta.Kind != section.Kind || assemblyMeta.Intent != section.Intent || assemblyMeta.MinWords != minWords || assemblyMeta.MaxWords != maxWords {
		return errors.New("canonical assembly kind/intent/word bounds are stale or mismatched")
	}
	return nil
}

func validateBookTarget(section Section, minWords, maxWords int) error {
	if section.Kind == "chapter" && (section.TargetWords != bookChapterWordTarget || minWords != 440 || maxWords != 660) {
		return errors.New("chapter does not use the exact 440-660 word gate")
	}
	if section.Kind != "chapter" && (section.TargetWords != bookMatterWordTarget || minWords != 200 || maxWords != 300) {
		return errors.New("matter does not use the declared 200-300 word band")
	}
	return nil
}

func (s *Service) loadValidatedParts(ctx context.Context, doc Document, section Section, assembly Candidate, profile Profile) ([]Candidate, time.Time, error) {
	parts := make([]Candidate, len(assembly.DerivedFrom))
	var latest time.Time
	for i, partID := range assembly.DerivedFrom {
		evidence := assembly.SectionAssembly.Parts[i]
		run := section.PartGenerationRuns[i]
		if err := validatePartIdentity(i, section.ID, partID, evidence, run); err != nil {
			return nil, time.Time{}, err
		}
		part, err := s.loadCandidate(ctx, partID)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("part %d candidate is missing: %w", i+1, err)
		}
		if err := validateStoredPart(doc, profile, part, run, i); err != nil {
			return nil, time.Time{}, err
		}
		date, err := validateBookRunDate(run, doc.CreatedAt, s.now())
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("part %d generation date is invalid: %w", i+1, err)
		}
		if date.After(latest) {
			latest = date
		}
		if !matchesPartRun(part, evidence, run) {
			return nil, time.Time{}, fmt.Errorf("part %d text/hash/metrics/generation run does not match its stored candidate", i+1)
		}
		if err := s.validateCandidateBinding(ctx, part, section.SessionID, profile.Key); err != nil {
			return nil, time.Time{}, fmt.Errorf("part %d candidate lineage is unbound: %w", i+1, err)
		}
		parts[i] = part
	}
	return parts, latest, nil
}

func validatePartIdentity(i int, sectionID, partID string, evidence SectionPartEvidence, run BookGenerationRun) error {
	if partID == "" || evidence.Index != i+1 || evidence.CandidateID != partID ||
		run.PartIndex != i+1 || run.CandidateID != partID || run.SectionID != sectionID {
		return fmt.Errorf("part %d identity or order drift", i+1)
	}
	return nil
}

func validateStoredPart(doc Document, profile Profile, part Candidate, run BookGenerationRun, i int) error {
	if part.ID != run.CandidateID || part.RoundID == "" || part.SectionAssembly != nil || len(part.DerivedFrom) > 0 || !part.Eligibility.Eligible {
		return fmt.Errorf("part %d candidate identity, lineage, or eligibility is invalid", i+1)
	}
	if !hasLocalPartEvidence(part) || !hasDirectBookRoute(part.Provenance, profile, doc.SectionProfileVersion) {
		return fmt.Errorf("part %d route/model/token/prompt provenance is incomplete", i+1)
	}
	return validatePartReceipt(doc.BookBrief.CPUOnly, part, run, i)
}

func validatePartReceipt(cpuOnly bool, part Candidate, run BookGenerationRun, i int) error {
	worker := part.Provenance.CPUWorker
	if worker != run.CPUWorker || (cpuOnly && !validCPUWorker(worker, part.Provenance.Provider, part.Provenance.ResolvedModelRef)) {
		return fmt.Errorf("part %d CPU worker receipt is missing or differs from its stored candidate", i+1)
	}
	return nil
}

func hasDirectBookRoute(p Provenance, profile Profile, version string) bool {
	return p.GatewayRole == profile.GatewayRole && p.ProfileVersion == version &&
		p.Strategy == samplerDirect && p.StrategyParameters.Kind == samplerDirect &&
		p.StrategyParameters.K == 1 && p.MaxOutputTokensEffective > 0 &&
		p.OutputTokens <= p.MaxOutputTokensEffective
}

func matchesPartRun(part Candidate, evidence SectionPartEvidence, run BookGenerationRun) bool {
	text := strings.TrimSpace(part.Text)
	words := textmetrics.Analyze(text, nil).WordCount
	expected := partEvidence(part, BookSectionPartPlan{Index: evidence.Index, Purpose: evidence.Purpose}, text, words)
	return expected == evidence && run.WordCount == words &&
		run.InputTokens == expected.InputTokens && run.OutputTokens == expected.OutputTokens &&
		run.PromptSHA256 == expected.PromptSHA256 && run.OutputSHA256 == expected.OutputSHA256 &&
		run.Provider == expected.Provider && run.Model == expected.Model
}

func validateRebuiltSection(brief *BookBrief, section Section, assembly Candidate, plans []BookSectionPartPlan, parts []Candidate) error {
	assemblyMeta := assembly.SectionAssembly
	combined, expectedEvidence, err := validateBookChunkCandidate(brief, plans, parts)
	if err != nil {
		return fmt.Errorf("stored part text fails quality boundary: %w", err)
	}
	if combined != assembly.Text {
		return errors.New("canonical section text is not exactly derived from its ordered part texts")
	}
	if assemblyMeta.SchemaVersion != bookSectionChunkVersion {
		return errors.New("canonical candidate uses a stale chunk assembly contract")
	}
	for i := range plans {
		if assemblyMeta.Parts[i].Purpose != plans[i].Purpose || section.PartGenerationRuns[i].Purpose != plans[i].Purpose {
			return fmt.Errorf("part %d purpose differs from the current ordered section plan", i+1)
		}
	}
	for i := range expectedEvidence {
		if expectedEvidence[i] != assemblyMeta.Parts[i] {
			return fmt.Errorf("part %d assembly metadata does not match recomputed evidence", i+1)
		}
	}
	return nil
}

func validateFullBookGate(brief *BookBrief, assembly Candidate, profile Profile) error {
	assemblyMeta := assembly.SectionAssembly
	fullMetrics := textmetrics.Analyze(assembly.Text, nil)
	constraints := profile.Constraints
	constraints.MinWords, constraints.MaxWords = assemblyMeta.MinWords, assemblyMeta.MaxWords
	constraints.RequiredFormat = sectionRequiredFormat(profile)
	fullGate := gate(fullMetrics, constraints, assembly.Text, gateInputs{})
	if !fullGate.Eligible || assemblyMeta.WordCount != fullMetrics.WordCount || candidateWordCount(assembly) != fullMetrics.WordCount {
		return fmt.Errorf("canonical section fails the unchanged full word/quality gate: %s", fullGate.Reason)
	}
	if violation := bookBriefViolation(brief, assembly.Text); violation != "" {
		return fmt.Errorf("canonical section violates the evidence boundary: %s", violation)
	}
	return nil
}

func (s *Service) validateAssemblyRun(doc Document, section Section, assembly Candidate, parts []Candidate, partRunsLatest time.Time) error {
	sectionRun := section.GenerationRun
	if sectionRun == nil {
		return errors.New("canonical section generation run is missing")
	}
	sectionDate, err := validateBookRunDate(*sectionRun, doc.CreatedAt, s.now())
	if err != nil {
		return fmt.Errorf("canonical section generation date is invalid: %w", err)
	}
	if sectionDate.Before(partRunsLatest) {
		return errors.New("canonical section generation run predates a part generation run")
	}
	_, expected := bookAssemblyProvenance(parts)
	if !matchesAssemblyRun(*sectionRun, section, assembly) || !matchesAssemblyProvenance(assembly.Provenance, expected) {
		return errors.New("canonical generation provenance is incomplete, stale, or mismatched")
	}
	return nil
}

func matchesAssemblyRun(run BookGenerationRun, section Section, assembly Candidate) bool {
	p := assembly.Provenance
	return run.SectionID == section.ID && run.CandidateID == assembly.ID && run.Purpose == "canonical assembled manuscript section" &&
		run.WordCount == assembly.SectionAssembly.WordCount && run.OutputSHA256 == hash([]byte(assembly.Text)) &&
		run.PromptSHA256 == p.PromptSHA256 && run.Provider == p.Provider &&
		run.Model == p.ResolvedModelRef && run.InputTokens == p.InputTokens &&
		run.OutputTokens == p.OutputTokens
}

func matchesAssemblyProvenance(p, expected Provenance) bool {
	return p.PromptSHA256 == expected.PromptSHA256 && p.Provider == expected.Provider &&
		p.ResolvedModelRef == expected.ResolvedModelRef && p.InputTokens == expected.InputTokens &&
		p.OutputTokens == expected.OutputTokens
}

func validateBookRunDate(run BookGenerationRun, documentCreatedAt, now time.Time) (time.Time, error) {
	if run.Date == "" {
		return time.Time{}, errors.New("generation date is missing")
	}
	date, err := time.Parse(time.RFC3339, run.Date)
	if err != nil {
		return time.Time{}, errors.New("generation date is not RFC3339")
	}
	if documentCreatedAt.IsZero() || date.Before(documentCreatedAt.Truncate(time.Second)) || date.After(now.Add(5*time.Minute)) {
		return time.Time{}, errors.New("generation date is outside the document's durable lifetime")
	}
	return date, nil
}

func (s *Service) validateCandidateBinding(ctx context.Context, candidate Candidate, sectionSessionID, profileKey string) error {
	var round Round
	if err := s.loadJSON(ctx, "prose_rounds", candidate.RoundID, &round); err != nil {
		return err
	}
	if round.ID != candidate.RoundID || round.SessionID != sectionSessionID || !slices.Contains(round.CandidateIDs, candidate.ID) {
		return errors.New("candidate round does not bind the candidate to the section session")
	}
	if err := validateBookRound(candidate, round); err != nil {
		return err
	}
	var session Session
	if err := s.loadJSON(ctx, "prose_sessions", sectionSessionID, &session); err != nil {
		return err
	}
	if session.ID != sectionSessionID || session.ProfileKey != profileKey || !slices.Contains(session.RoundIDs, round.ID) {
		return errors.New("candidate session does not bind its round to the pinned profile")
	}
	return nil
}

func validateBookRound(candidate Candidate, round Round) error {
	if candidate.SectionAssembly != nil && round.CompositionMode != bookSectionChunkVersion {
		return errors.New("canonical candidate round has a stale composition version")
	}
	if candidate.SectionAssembly == nil && (round.CompositionMode != "" || round.Strategy.Kind != samplerDirect || round.Strategy.K != 1) {
		return errors.New("part candidate round has an unexpected strategy")
	}
	return nil
}

func (s *Service) loadCandidate(ctx context.Context, id string) (Candidate, error) {
	var candidate Candidate
	if err := s.loadJSON(ctx, "prose_candidates", id, &candidate); err != nil {
		return Candidate{}, err
	}
	return candidate, nil
}

func (s *Service) loadSection(ctx context.Context, id string) (Section, error) {
	var section Section
	if err := s.loadJSON(ctx, "prose_sections", id, &section); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Section{}, fmt.Errorf("section %s has no durable record", id)
		}
		return Section{}, err
	}
	return section, nil
}
