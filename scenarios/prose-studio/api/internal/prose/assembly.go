package prose

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/textmetrics"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func (s *Service) AssembleDocument(ctx context.Context, documentID string) (Document, error) {
	release, err := s.beginDocumentWrite(documentID)
	if err != nil {
		return Document{}, err
	}
	defer release()
	return s.assembleDocument(ctx, documentID)
}

// assembleDocument requires the caller to hold the document write claim.
func (s *Service) assembleDocument(ctx context.Context, documentID string) (Document, error) {
	var doc Document
	if err := s.loadJSON(ctx, "prose_documents", documentID, &doc); err != nil {
		return Document{}, err
	}
	sectionTexts, err := s.assembleCommittedText(ctx, &doc)
	if err != nil {
		return Document{}, err
	}
	// Ground the assembled text against the caller's sources, so a long-form
	// document is fact-checkable even though it does not run web research.
	if len(doc.Artifacts) > 0 {
		doc.Grounding = GroundDraft(doc.AssembledText, artifactCitations(doc.Artifacts))
	}
	profile, err := s.latestProfile(ctx, doc.ProfileKey)
	if err != nil {
		return Document{}, err
	}
	styleKey := doc.StyleKey
	if styleKey == "" && len(profile.StyleRefs) > 0 {
		styleKey = profile.StyleRefs[0]
	}
	sectionScores, err := s.scoreSectionStyle(ctx, styleKey, sectionTexts)
	if err != nil {
		return Document{}, err
	}
	doc.StyleKey = styleKey
	doc.Coherence = s.documentCoherence(ctx, profile, sectionTexts, sectionScores)
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
		return Document{}, err
	}
	return doc, nil
}

func (s *Service) assembleCommittedText(ctx context.Context, doc *Document) ([]string, error) {
	var text strings.Builder
	var sectionTexts []string
	var structure []Section
	var sectionProvenances []Provenance
	for _, id := range doc.SectionIDs {
		var section Section
		if err := s.loadJSON(ctx, "prose_sections", id, &section); err != nil {
			return nil, err
		}
		if section.CommittedCandidateID == "" {
			continue
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate); err != nil {
			return nil, err
		}
		if text.Len() > 0 {
			text.WriteString("\n\n")
		}
		text.WriteString(candidate.Text)
		sectionTexts = append(sectionTexts, candidate.Text)
		structure = append(structure, section)
		sectionProvenances = append(sectionProvenances, candidate.Provenance)
	}
	doc.AssembledText = text.String()
	doc.Status = "assembled"
	doc.Sections = structure
	doc.Provenance = documentProvenance(doc, structure, sectionProvenances)
	return sectionTexts, nil
}

// documentProvenance reports every request the assembled document consumed.
// Article documents use the full request ledger so an outline call and a repair
// replacement still count; book documents keep the committed-section aggregate
// their manuscript export validates against.
func documentProvenance(doc *Document, structure []Section, sectionProvenances []Provenance) DocumentProvenance {
	var provenance DocumentProvenance
	if doc.BookBrief != nil || len(doc.RequestAccounting) == 0 {
		for _, section := range sectionProvenances {
			provenance.addSection(section)
		}
	} else {
		seen := make(map[string]bool, len(doc.RequestAccounting))
		for _, request := range doc.RequestAccounting {
			provenance.addRequest(request)
			if request.CandidateID != "" {
				seen[request.CandidateID] = true
			}
		}
		for index, section := range structure {
			if !seen[section.CommittedCandidateID] && index < len(sectionProvenances) {
				provenance.addRequest(accountingFromProvenance(sectionProvenances[index], "section"))
			}
		}
	}
	provenance.SectionCount = len(structure)
	provenance.WordCount = textmetrics.Analyze(doc.AssembledText, nil).WordCount
	return provenance
}

func (provenance *DocumentProvenance) addSection(section Provenance) {
	provenance.SectionCount++
	provenance.addRequest(accountingFromProvenance(section, "section"))
}

func (provenance *DocumentProvenance) addRequest(request RequestAccounting) {
	provenance.TotalCostMicros += request.CostMicros
	provenance.InputTokens += request.InputTokens
	provenance.OutputTokens += request.OutputTokens
	for _, provider := range request.Providers {
		if provider != "" {
			provenance.Providers = appendUnique(provenance.Providers, provider)
		}
	}
	for _, model := range request.Models {
		if model != "" {
			provenance.Models = appendUnique(provenance.Models, model)
		}
	}
}

func (s *Service) scoreSectionStyle(ctx context.Context, styleKey string, sectionTexts []string) ([]float64, error) {
	var sectionScores []float64
	for _, sectionText := range sectionTexts {
		result, conformanceErr := s.Conformance(ctx, styleKey, sectionText)
		if conformanceErr != nil && styleKey == "" {
			result = map[string]any{"targets_met": true}
		} else if conformanceErr != nil {
			return nil, conformanceErr
		}
		sectionScores = append(sectionScores, conformanceScore(result))
	}
	return sectionScores, nil
}

func (s *Service) documentCoherence(ctx context.Context, profile Profile, sectionTexts []string, sectionScores []float64) map[string]any {
	repetition := textmetrics.CrossSectionRepetition(sectionTexts)
	drift := textmetrics.StyleDrift(sectionScores)
	// Semantic repetition can catch paraphrased arguments with little lexical overlap.
	semanticRepetition, semanticBasis, semanticErr := s.semanticSectionRepetition(ctx, sectionTexts)
	semanticMeasured := semanticErr == nil
	verdict := map[string]any{"cross_section_repetition": true, "style_drift": true, "semantic_section_repetition": true, "coherent": true}
	if profile.Coherence.MaxCrossSectionRepetition > 0 {
		verdict["cross_section_repetition"] = repetition <= profile.Coherence.MaxCrossSectionRepetition
	}
	if profile.Coherence.MaxStyleDrift > 0 {
		verdict["style_drift"] = drift <= profile.Coherence.MaxStyleDrift
	}
	if profile.Coherence.MaxSemanticSectionRepetition > 0 {
		if semanticMeasured {
			verdict["semantic_section_repetition"] = semanticRepetition <= profile.Coherence.MaxSemanticSectionRepetition
		} else {
			verdict["semantic_section_repetition"] = false
		}
	}
	verdict["coherent"] = verdict["cross_section_repetition"] == true && verdict["style_drift"] == true && verdict["semantic_section_repetition"] == true
	coherence := map[string]any{"cross_section_repetition": repetition, "style_drift": drift, "thresholds": profile.Coherence, "verdict": verdict, "basis": "textmetrics.CrossSectionRepetition and textmetrics.StyleDrift over committed section text", "semantic_measured": semanticMeasured}
	if semanticMeasured {
		coherence["semantic_section_repetition"] = semanticRepetition
		coherence["semantic_basis"] = semanticBasis
	} else if semanticErr != nil {
		coherence["semantic_unavailable"] = semanticErr.Error()
	}
	return coherence
}

// semanticSectionRepetition reports mean pairwise cosine similarity across
// section embeddings. It always attempts the measurement rather than gating on
// the profile's candidate-level measurement tier: whether a document repeats
// itself is a property of the document, not of how its candidate sets were
// scored, and a caller that declines the semantic tier for sampling still needs
// an honest answer here.
func (s *Service) semanticSectionRepetition(ctx context.Context, sections []string) (float64, string, error) {
	if len(sections) < 2 {
		return 0, "", errors.New("semantic_section_repetition_requires_two_sections")
	}
	embedder, ok := s.gateway.(EmbeddingGateway)
	if !ok {
		return 0, "", errors.New("embedding_unavailable: gateway exposes no embedding surface")
	}
	embedded, err := embedder.Embed(ctx, EmbeddingRequest{
		Role: "embedding.default", Texts: sections, Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: prosePrivacySource,
	})
	if err != nil {
		return 0, "", fmt.Errorf("embedding_unavailable: %w", err)
	}
	// A similarity threshold is only meaningful over an embedding with enough
	// dimensions to separate meanings. A degraded embedder returning a handful
	// of components still yields a number between zero and one, and that number
	// will sit near any threshold you pick; publishing it as a measured semantic
	// verdict would be the silent pass this gate exists to remove. This is a
	// guard on the gateway's reported dimension, which is the only place the
	// fact is available before the similarity is computed.
	if embedded.Dimension < minimumEmbeddingDimension {
		return 0, "", fmt.Errorf("embedding_degenerate: dimension %d is below the %d required to support a similarity threshold", embedded.Dimension, minimumEmbeddingDimension)
	}
	_, set, err := textmetrics.AnalyzeSetSemantic(sections, embedded.Vectors)
	if err != nil {
		return 0, "", err
	}
	return set.MeanSimilarity, set.Basis, nil
}
