package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Composition defaults. They are named constants rather than literals in the
// outline prompt because "three sections" was previously spread across the
// prompt, the decoder, and the eval, which made article shape unchangeable.
const (
	defaultTargetSectionWords   = 350
	defaultSectionWordTolerance = 0.25
	defaultMinSections          = 3
	defaultFullTextTokenBudget  = 4096
	defaultSectionCandidates    = 3
	defaultSectionOutputFloor   = 2048
	defaultSectionTokenHeadroom = 6
	minimumEmbeddingDimension   = 64
	defaultDocumentListLimit    = 20
	maxDocumentListLimit        = 200
	defaultGatewayAttempts      = 3
	excerptWordBudget           = 60
	defaultMaxSections          = 9
	policyContinuation          = "continuation_least_redundant"
)

// resolveSectionPlan returns the count to ask for and the band the decoder will
// accept. An explicitly declared count is exact; a derived count is a target
// inside the declared band, because the model chooses the shape that fits the
// subject and only the policy decides the range it may choose within.
func resolveSectionPlan(doc Document, profile Profile, maxWords int) (want, minSections, maxSections int) {
	want = resolveSectionCount(doc, profile, maxWords)
	if doc.SectionCount > 0 || profile.Composition.SectionCount > 0 {
		return want, want, want
	}
	minSections, maxSections = profile.Composition.MinSections, profile.Composition.MaxSections
	if minSections <= 0 {
		minSections = defaultMinSections
	}
	if maxSections <= 0 {
		maxSections = defaultMaxSections
	}
	if maxSections < minSections {
		maxSections = minSections
	}
	return want, minSections, maxSections
}

// resolveSectionCount decides how many sections an outline carries. Precedence
// is the document override, then the profile policy, then a count derived from
// the article's word budget and the declared words-per-section target.
func resolveSectionCount(doc Document, profile Profile, maxWords int) int {
	if doc.SectionCount > 0 {
		return doc.SectionCount
	}
	policy := profile.Composition
	if policy.SectionCount > 0 {
		return policy.SectionCount
	}
	target := policy.TargetSectionWords
	if target <= 0 {
		target = defaultTargetSectionWords
	}
	minSections, maxSections := policy.MinSections, policy.MaxSections
	if minSections <= 0 {
		minSections = defaultMinSections
	}
	if maxSections <= 0 {
		maxSections = defaultMaxSections
	}
	if maxSections < minSections {
		maxSections = minSections
	}
	count := maxWords / target
	if maxWords%target != 0 {
		count++
	}
	if count < minSections {
		count = minSections
	}
	if count > maxSections {
		count = maxSections
	}
	return count
}

// sectionWordBand converts an outline cell target into the floor and ceiling
// the section eligibility gate enforces.
func sectionWordBand(profile Profile, target int) (int, int) {
	tolerance := profile.Composition.SectionWordTolerance
	if tolerance <= 0 || tolerance >= 1 {
		tolerance = defaultSectionWordTolerance
	}
	minWords := int(float64(target) * (1 - tolerance))
	maxWords := int(float64(target) * (1 + tolerance))
	if minWords < 1 {
		minWords = 1
	}
	if maxWords <= minWords {
		maxWords = minWords + 1
	}
	return minWords, maxWords
}

// sectionRequiredFormat honours the profile instead of forcing paragraph.
// matchesRequiredFormat rejects any text carrying a list marker under
// "paragraph", so forcing that value also banned headings, lists, and code
// blocks from every long-form section.
func sectionRequiredFormat(profile Profile) string {
	if format := strings.TrimSpace(profile.Composition.SectionFormat); format != "" {
		return format
	}
	return "paragraph"
}

// sectionSelectionPolicy defaults sections to continuation rather than letting
// them inherit the profile's ideation policy.
func sectionSelectionPolicy(profile Profile) string {
	if policy := strings.TrimSpace(profile.Composition.SectionSelectionPolicy); policy != "" {
		return policy
	}
	return policyContinuation
}

// deterministicRequestError reports whether re-asking the provider would be
// pointless. These are caller-side defects: the same request yields the same
// answer, so retrying only spends money and delays the real error. Everything
// else -- a malformed candidate set, a schema validation failure, an
// unreachable provider -- is a property of one response and is worth re-asking.
func deterministicRequestError(err error) bool {
	if err == nil {
		return false
	}
	for _, deterministic := range []error{
		ErrBudgetExceeded,
		ErrContextInfeasible,
		ErrEmptyQuery,
		ErrPromptContainsIdentifier,
		ErrUnknownLocality,
		ErrUnknownTemperature,
		ErrProfileUnregistered,
		ErrProfileDeclared,
		ErrStyleResolutionConflict,
	} {
		if errors.Is(err, deterministic) {
			return true
		}
	}
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// validateSectionContextFeasibility is the dynamic pre-call check for one
// section: the assembled prompt plus its output cap must fit the profile's
// declared ceiling before a provider is asked to run it. A caller-side overflow
// would otherwise be refused only after the request crossed the gateway.
func validateSectionContextFeasibility(profile Profile, query string) error {
	ceiling := profile.ContextPolicy.DeclaredContextCeiling
	if ceiling <= 0 {
		return nil
	}
	output := profile.Sampler.MaxOutputTokens
	if output <= 0 {
		output = profile.Budget.MaxOutputTokens
	}
	required := estimateContextTokens(query) + output
	if required > ceiling {
		return fmt.Errorf("%w: section context requires %d tokens, profile ceiling is %d", ErrContextInfeasible, required, ceiling)
	}
	return nil
}

func gatewayAttempts(profile Profile) int {
	if declared := profile.Composition.GatewayAttempts; declared > 0 {
		return declared
	}
	return defaultGatewayAttempts
}

// generateWithRetry re-asks the provider for one long-form step.
//
// A document is not one request. It is an outline call, a call per section,
// a summarising call per carried predecessor, and a call per repair round, and
// every one of them was previously able to discard the whole document by coming
// back malformed once. Providers are stochastic: the same request that returned
// a candidate set missing a required field returns a well-formed one on the next
// attempt often enough that abandoning an otherwise complete article for it is
// the wrong trade.
//
// The last attempt drops a verbalized draw to a direct one. A set that will not
// decode is a failure of the envelope rather than of the content, and re-asking
// the same sampler for the same shape tends to fail the same way; a direct draw
// has no envelope to get wrong. Diversity is what is given up, and for a section
// that is the cheaper loss -- continuation wants the best next passage, not a
// distribution over framings.
func (s *Service) generateWithRetry(ctx context.Context, req GenerateRequest, profile Profile, step string) (GenerateResponse, error) {
	attempts := gatewayAttempts(profile)
	var last error
	for attempt := 1; attempt <= attempts; attempt++ {
		out, err := s.generateWithProfile(ctx, req, profile)
		if err == nil {
			return out, nil
		}
		if deterministicRequestError(err) {
			return GenerateResponse{}, err
		}
		last = err
		if ctxErr := ctx.Err(); ctxErr != nil {
			return GenerateResponse{}, ctxErr
		}
		if attempt == attempts-1 && profile.Sampler.Kind != samplerDirect {
			profile.Sampler.Kind = samplerDirect
			profile.Sampler.K = minInt(maxInt(1, profile.Sampler.K), defaultSectionCandidates)
		}
	}
	return GenerateResponse{}, fmt.Errorf("%s failed after %d attempts: %w", step, attempts, last)
}

// deterministicExcerpt is the summary of last resort: the opening sentences of
// a passage, up to a bounded length. It is not a good summary and is not meant
// to be one. It exists so that a summarising call that cannot be completed
// costs the later sections some context quality instead of costing the operator
// the entire article, and the snapshot records which sections carried one.
func deterministicExcerpt(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	var out []string
	words := 0
	for _, sentence := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '.' || r == '!' || r == '?' }) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" {
			continue
		}
		out = append(out, sentence)
		words += len(strings.Fields(sentence))
		if words >= excerptWordBudget {
			break
		}
	}
	if len(out) == 0 {
		return trimmed
	}
	return strings.Join(out, ". ") + "."
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// sectionOutputCap sizes the output budget for one section.
//
// The former value, twice the section's word ceiling, was wrong by roughly an
// order of magnitude against a reasoning model. max_output_tokens bounds every
// token the model emits, and a reasoning model spends most of that budget
// before it writes a visible word: at a 624-token cap the provider returned a
// truncated JSON string and the section arrived as a 12-word fragment, which
// then failed the word floor. Nothing in the failure named the cap, and the
// verbalized path masked it entirely because a k-candidate cap is k times
// larger for the same section.
//
// The multiplier is therefore headroom for invisible tokens rather than an
// estimate of prose length, and the floor matters more than the multiplier for
// the short sections where the ratio is worst.
func sectionOutputCap(profile Profile, sectionMaxWords int) int {
	if declared := profile.Composition.SectionMaxOutputTokens; declared > 0 {
		return declared
	}
	return maxInt(defaultSectionOutputFloor, sectionMaxWords*defaultSectionTokenHeadroom)
}

// sectionSampler decides how a section's candidate set is drawn. Sections
// default to direct draws rather than the profile's verbalized sampler: an
// outline wants a distribution over framings, a section wants the best
// continuation of the framing the outline already fixed, and the verbalized
// envelope adds a whole-document failure mode when one entry in the set comes
// back malformed.
func sectionSampler(profile Profile) (string, int) {
	kind := strings.TrimSpace(profile.Composition.SectionSamplerKind)
	if kind == "" {
		kind = samplerDirect
	}
	count := profile.Composition.SectionCandidates
	if count <= 0 {
		count = defaultSectionCandidates
	}
	return kind, count
}

// committedSectionTexts resolves the prose already committed to a document.
// Selection receives text, never record identifiers.
func (s *Service) committedSectionTexts(ctx context.Context, sections []Section) []string {
	out := make([]string, 0, len(sections))
	for _, section := range sections {
		if section.CommittedCandidateID == "" {
			continue
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate); err != nil {
			continue
		}
		if strings.TrimSpace(candidate.Text) != "" {
			out = append(out, candidate.Text)
		}
	}
	return out
}

func decodeOutline(text string, minSections, maxSections int) ([]OutlineSection, error) {
	if minSections <= 0 {
		minSections = defaultMinSections
	}
	if maxSections < minSections {
		maxSections = minSections
	}
	outline, err := parseOutlineSections(text)
	if err != nil {
		return nil, err
	}
	if len(outline) < minSections || len(outline) > maxSections {
		return nil, fmt.Errorf("%w: outline must contain between %d and %d sections, got %d", ErrMalformedOutline, minSections, maxSections, len(outline))
	}
	for i, section := range outline {
		if strings.TrimSpace(section.Intent) == "" || strings.TrimSpace(section.Summary) == "" || section.TargetWords <= 0 {
			return nil, fmt.Errorf("%w: section %d requires intent, summary, and positive target_words", ErrMalformedOutline, i+1)
		}
	}
	return outline, nil
}

func parseOutlineSections(text string) ([]OutlineSection, error) {
	var outline []OutlineSection
	if err := json.Unmarshal([]byte(text), &outline); err != nil {
		// A weak provider sometimes returns an object keyed section_1, section_2
		// rather than an array. Decode it by sorted key so the recovery is not
		// tied to a fixed section count the way the previous three-field struct
		// was, and so key order in the JSON cannot reorder the article.
		var keyed map[string]OutlineSection
		if fixedErr := json.Unmarshal([]byte(text), &keyed); fixedErr != nil || len(keyed) == 0 {
			return nil, fmt.Errorf("%w: %v", ErrMalformedOutline, err)
		}
		keys := make([]string, 0, len(keyed))
		for key := range keyed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		outline = outline[:0]
		for _, key := range keys {
			outline = append(outline, keyed[key])
		}
	}
	return outline, nil
}

func candidateReason(candidate *Candidate) string {
	if candidate == nil {
		return "no candidate returned"
	}
	if candidate.Eligibility.Reason != "" {
		return candidate.Eligibility.Reason
	}
	return "candidate not returned"
}

// candidateReasonWithMeasurements preserves the gate reason and adds the
// observed candidate word count for length failures. This makes an owner-side
// diagnosis possible without changing eligibility or exposing candidate text.
func candidateReasonWithMeasurements(candidate *Candidate) string {
	reason := candidateReason(candidate)
	if candidate != nil && strings.HasPrefix(reason, "min_words:") {
		return fmt.Sprintf("%s:measured_words=%d", reason, candidateWordCount(*candidate))
	}
	return reason
}

// sectionFailureReceipt adds durable lookup and route facts while keeping
// generated prose out of errors and logs. Candidate payloads already persist
// these facts; the receipt makes a rejected (uncommitted) candidate findable.
func sectionFailureReceipt(generated GenerateResponse, candidate *Candidate) string {
	reason := candidateReasonWithMeasurements(candidate)
	if candidate == nil {
		return fmt.Sprintf("%s session_id=%s", reason, generated.Session.ID)
	}
	return fmt.Sprintf("%s session_id=%s candidate_id=%s provider=%s model=%s output_tokens=%d prompt_sha256=%s",
		reason,
		generated.Session.ID,
		candidate.ID,
		candidate.Provenance.Provider,
		candidate.Provenance.ResolvedModelRef,
		candidate.Provenance.OutputTokens,
		candidate.Provenance.PromptSHA256,
	)
}

func (s *Service) commitSectionCandidate(ctx context.Context, sectionID, candidateID string, section Section) error {
	var candidate Candidate
	if err := s.loadJSON(ctx, "prose_candidates", candidateID, &candidate); err != nil {
		return err
	}
	if !candidate.Eligibility.Eligible {
		return fmt.Errorf("candidate %s is ineligible: %s", candidateID, candidate.Eligibility.Reason)
	}
	section.ID = sectionID
	section.CommittedCandidateID = candidateID
	if err := s.saveSection(ctx, section); err != nil {
		return err
	}
	return s.commit(ctx, Session{ID: section.SessionID, ProfileKey: section.ProfileKey}, candidateID)
}
