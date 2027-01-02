package prose

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/textmetrics"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func (s *Service) Generate(ctx context.Context, req GenerateRequest) (GenerateResponse, error) {
	resolved, err := s.ResolveProfile(ctx, req.ProfileKey)
	if err != nil {
		return GenerateResponse{}, err
	}
	return s.generateResolved(ctx, req, resolved)
}

func (s *Service) generateWithProfile(ctx context.Context, req GenerateRequest, profile Profile) (GenerateResponse, error) {
	resolved, err := s.ResolveProfile(ctx, req.ProfileKey)
	if err != nil {
		return GenerateResponse{}, err
	}
	resolved.Profile.Sampler = profile.Sampler
	resolved.Profile.Constraints = profile.Constraints
	resolved.Profile.MeasurementTiers = profile.MeasurementTiers
	resolved.Profile.Coherence = profile.Coherence
	// Selection policy, budget, and composition are carried too. Omitting the
	// selection policy meant a caller could compute a per-section policy, pass
	// it in, and silently get the stored profile's policy instead: the section
	// path asked for continuation selection and received the document's
	// ideation policy on every call.
	resolved.Profile.SelectionPolicy = profile.SelectionPolicy
	resolved.Profile.SelectionParams = profile.SelectionParams
	resolved.Profile.Budget = profile.Budget
	resolved.Profile.Composition = profile.Composition
	resolved.Profile.PrivacyClass = profile.PrivacyClass
	if profile.Constraints.MinWords > 0 || profile.Constraints.MaxWords > 0 || profile.Constraints.MaxCodePoints > 0 || profile.Constraints.RequiredFormat != "" || profile.Constraints.RequireArtifacts || profile.Constraints.MinArtifacts > 0 || profile.Constraints.RequireExactClaimPhrases {
		resolved.InstructionText += fmt.Sprintf(
			"\nHARD OUTPUT CONSTRAINTS: minimum %d words, maximum %d words, maximum %d Unicode code points, required format %q, source artifacts required %t, minimum quoted artifacts %d. Stay within these bounds; do not explain the constraints.",
			profile.Constraints.MinWords,
			profile.Constraints.MaxWords,
			profile.Constraints.MaxCodePoints,
			profile.Constraints.RequiredFormat,
			profile.Constraints.RequireArtifacts,
			profile.Constraints.MinArtifacts,
		)
	}
	return s.generateResolved(ctx, req, resolved)
}

func (s *Service) generateResolved(ctx context.Context, req GenerateRequest, resolved ResolvedProfile) (GenerateResponse, error) {
	persist, err := req.persistence(resolved.Profile)
	if err != nil {
		return GenerateResponse{}, err
	}
	if err := req.checkEvidence(resolved.Profile); err != nil {
		return GenerateResponse{}, err
	}
	session, err := s.openGenerationSession(ctx, &req, resolved.Profile, persist)
	if err != nil {
		return GenerateResponse{}, err
	}
	if err := session.allowGeneration(req.Query, resolved.Profile); err != nil {
		return GenerateResponse{}, err
	}
	gateway, err := generationRequest(req, resolved)
	if err != nil {
		return GenerateResponse{}, err
	}
	result := generationRound{req: req, resolved: resolved, persist: persist, gateway: gateway, promptSHA256: generationPromptSHA256(gateway)}
	if err := result.sample(ctx, s, session.ID); err != nil {
		return GenerateResponse{}, err
	}
	if err := result.recordCandidates(ctx, s); err != nil {
		return GenerateResponse{}, err
	}
	if err := result.finish(ctx, s, &session); err != nil {
		return GenerateResponse{}, err
	}
	return result.selectResponse(session), nil
}

func (session Session) allowGeneration(query string, profile Profile) error {
	if session.BudgetUsed >= int64(profile.Budget.MaxSessionCost) && profile.Budget.MaxSessionCost > 0 {
		return ErrBudgetExceeded
	}
	if strings.TrimSpace(query) == "" {
		return ErrEmptyQuery
	}
	return nil
}

func (req GenerateRequest) persistence(profile Profile) (bool, error) {
	persist := true
	switch req.PersistenceMode {
	case "", "persistent":
	case "private_ephemeral":
		persist = false
		if req.SessionID != "" {
			return false, ErrPrivateSessionResume
		}
		if strings.TrimSpace(strings.ToLower(profile.Locality)) != "local_only" {
			return false, ErrPrivateRouteNotLocal
		}
	default:
		return false, fmt.Errorf("%w: %q", ErrUnknownPersistenceMode, req.PersistenceMode)
	}
	return persist, nil
}

func (req GenerateRequest) checkEvidence(profile Profile) error {
	if (profile.Constraints.RequireArtifacts || profile.Constraints.MinArtifacts > 0) && len(req.Artifacts) == 0 {
		return ErrArtifactsRequired
	}
	if profile.Constraints.RequireExactClaimPhrases {
		if len(req.SupportedClaimPhrases) == 0 {
			return ErrSupportedClaimsRequired
		}
		if err := validateSupportedClaimPhrases(req.SupportedClaimPhrases); err != nil {
			return err
		}
	}
	return nil
}

func (req GenerateRequest) sessionDetails(persist bool) (string, string) {
	if !persist {
		return "", "ephemeral"
	}
	return req.Query, "active"
}

func (s *Service) openGenerationSession(ctx context.Context, req *GenerateRequest, profile Profile, persist bool) (Session, error) {
	session := Session{ID: req.SessionID, ProfileKey: req.ProfileKey, CPUOnly: req.CPUOnly}
	session.Query, session.Status = req.sessionDetails(persist)
	newSession := session.ID == ""
	if newSession {
		session.ID = uuid.NewString()
	} else if persist {
		if err := s.loadJSON(ctx, "prose_sessions", session.ID, &session); err != nil {
			return Session{}, err
		}
	}
	req.CPUOnly = req.CPUOnly || session.CPUOnly
	if req.CPUOnly && strings.TrimSpace(strings.ToLower(profile.Locality)) != "local_only" {
		return Session{}, ErrCPUOnlyRouteNotLocal
	}
	session.CPUOnly = req.CPUOnly
	if newSession && persist {
		if err := s.saveJSON(ctx, "prose_sessions", session.ID, session); err != nil {
			return Session{}, err
		}
	}
	return session, nil
}

func generationRequest(req GenerateRequest, resolved ResolvedProfile) (GatewayRequest, error) {
	effectiveCap := effectiveOutputCap(resolved.Profile)
	instruction := resolved.InstructionText
	if resolved.Profile.Constraints.RequireExactClaimPhrases {
		instruction += "\nSTRICT SUPPORTED-CLAIM MODE: Output only complete sentences that match one of these supported claim phrases exactly, allowing only case, whitespace and final punctuation changes. Do not paraphrase, strengthen, add a number, add a result or add transition text. If the supplied phrases cannot answer the request, return no candidate. Supported claim phrases: " + strings.Join(req.SupportedClaimPhrases, " | ")
	}
	privacyClass, err := profilePrivacyClass(resolved.Profile)
	if err != nil {
		return GatewayRequest{}, err
	}
	gwReq := GatewayRequest{CPUOnly: req.CPUOnly, Role: resolved.Profile.GatewayRole, Instruction: instruction, Query: req.Query, SchemaJSON: req.SchemaJSON, Strategy: resolved.Profile.Sampler.Kind, K: resolved.Profile.Sampler.K, Tau: resolved.Profile.Sampler.Tau, MaxOutputTokens: effectiveCap, TemperatureStance: resolved.Profile.Sampler.TemperatureStance, Locality: resolved.Profile.Locality, PrivacyClass: privacyClass, PrivacySource: prosePrivacySource, Negative: req.Negative}
	return gwReq, nil
}

type generationRound struct {
	req          GenerateRequest
	resolved     ResolvedProfile
	persist      bool
	gateway      GatewayRequest
	promptSHA256 string
	round        Round
	responses    []GatewayCandidate
	candidates   []Candidate
}

func (g *generationRound) sample(ctx context.Context, s *Service, sessionID string) error {
	req, resolved, persist := g.req, g.resolved, g.persist
	responses, err := s.gateway.Generate(ctx, g.gateway)
	if err != nil {
		if !persist {
			// Provider diagnostics can contain prompt text. Do not return them
			// through the caller-facing error path for private ephemeral input.
			slog.WarnContext(ctx, "Private Prose Studio inference failed",
				"failure_code", privateInferenceFailureCode(err), "cpu_only", req.CPUOnly)
			return ErrPrivateInferenceFailed
		}
		return err
	}
	shortSet := len(responses) < resolved.Profile.Sampler.K
	if len(responses) > resolved.Profile.Sampler.K {
		responses = responses[:resolved.Profile.Sampler.K]
	}
	selectionSeed := time.Now().UnixNano()
	round := Round{ID: uuid.NewString(), SessionID: sessionID, Strategy: resolved.Profile.Sampler, SelectionSeed: selectionSeed, SamplingKey: samplingKeyOf(resolved.Profile.Sampler, responses)}
	if persist {
		round.NegativeContext = req.Negative
	}
	if shortSet && len(responses) == 0 {
		return fmt.Errorf("sampler returned no candidates")
	}
	g.round, g.responses = round, responses
	return nil
}

func (g *generationRound) texts() ([]string, error) {
	responses, req := g.responses, g.req
	texts := make([]string, len(responses))
	for i, response := range responses {
		if req.CPUOnly && !validCPUWorker(response.CPUWorker, response.Provider, response.Model) {
			return nil, errors.New("generation did not return a verified CPU worker receipt")
		}
		texts[i] = response.Text
	}
	return texts, nil
}

func (g *generationRound) measure(ctx context.Context, s *Service, texts []string) ([]textmetrics.Metrics, textmetrics.SetMetrics) {
	metrics, lexical := textmetrics.AnalyzeSet(texts, mergedLexicon(g.resolved.Styles))
	g.round.LexicalSetMeasurements = lexical
	g.round.MeasurementBasis = lexical.Basis
	if g.req.CPUOnly || !profileRequestsSemantic(g.resolved.Profile) {
		return metrics, lexical
	}
	embedder, ok := s.gateway.(EmbeddingGateway)
	if !ok {
		g.round.MeasurementFallback = "embedding_unavailable: gateway has no embedding surface"
		return metrics, lexical
	}
	embedded, err := embedder.Embed(ctx, EmbeddingRequest{
		Role: "embedding.default", Texts: texts, Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY,
		PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, PrivacyProvenance: prosePrivacySource,
	})
	if err != nil {
		g.round.MeasurementFallback = "embedding_unavailable: " + err.Error()
		return metrics, lexical
	}
	items, semantic, err := textmetrics.AnalyzeSetSemantic(texts, embedded.Vectors)
	if err != nil {
		g.round.MeasurementFallback = err.Error()
		return metrics, lexical
	}
	g.round.SamplingKey.MeasurementTier = "deterministic_and_semantic"
	g.round.MeasurementBasis = semantic.Basis
	g.round.SemanticSetMeasurements = semantic
	return items, semantic
}

func (g *generationRound) recordCandidates(ctx context.Context, s *Service) error {
	texts, err := g.texts()
	if err != nil {
		return err
	}
	measurements, setMeasurements := g.measure(ctx, s, texts)
	req, resolved, round, responses := g.req, g.resolved, &g.round, g.responses
	candidates := make([]Candidate, len(responses))
	var totalCost int64
	for _, response := range responses {
		totalCost += response.CostMicros
	}
	for i, response := range responses {
		id := uuid.NewString()
		cost := totalCost / int64(len(responses))
		if i == len(responses)-1 {
			cost += totalCost - cost*int64(len(responses))
		}
		capValue, capSource := response.MaxOutputTokensEffective, response.MaxOutputTokensSource
		if capValue == 0 && capSource == "" {
			capValue, capSource = g.gateway.MaxOutputTokens, "profile"
		}
		candidate := Candidate{ID: id, RoundID: round.ID, Text: response.Text, SetIndex: i, Measurements: measurements[i], SetMeasurements: setMeasurements, Eligibility: gate(measurements[i], resolved.Profile.Constraints, response.Text, gateInputs{Selection: req.Selection, Artifacts: req.Artifacts, SupportedClaimPhrases: req.SupportedClaimPhrases}), Provenance: Provenance{CPUWorker: response.CPUWorker, ProfileVersion: fmt.Sprintf("%s@%d", resolved.Profile.Key, resolved.Profile.Version), Locality: transformLocality(resolved.Profile.Locality), PrivacyClass: g.gateway.PrivacyClass, PrivacySource: prosePrivacySource, StyleVersions: styleVersions(resolved.Styles), Strategy: resolved.Profile.Sampler.Kind, StrategyParameters: resolved.Profile.Sampler, Provider: response.Provider, ResolvedModelRef: response.Model, DeclaredContextWindow: response.ContextWindow, PromptSHA256: g.promptSHA256, GatewayRole: resolved.Profile.GatewayRole, TemperatureSent: response.Temperature, TemperatureSupport: response.TemperatureSupport, MaxOutputTokensEffective: capValue, MaxOutputTokensSource: capSource, InputTokens: response.InputTokens, OutputTokens: response.OutputTokens, CostMicros: cost, MachineGenerated: true, Disclosure: "machine_generated", ContextSnapshot: &ContextSnapshot{EstimatedTokens: estimateContextTokens(req.Query)}}}
		if resolved.Profile.Sampler.Kind == samplerVSStandard {
			candidate.VerbalizedHint = &VerbalizedHint{Ordinal: response.HintOrdinal, Calibrated: false}
		}
		if g.persist {
			if err := s.saveJSON(ctx, "prose_candidates", candidate.ID, candidate); err != nil {
				return err
			}
		}
		candidates[i] = candidate
		round.CandidateIDs = append(round.CandidateIDs, candidate.ID)
	}
	round.TotalCostMicros = totalCost
	g.candidates = candidates
	return nil
}

func (g *generationRound) finish(ctx context.Context, s *Service, session *Session) error {
	round, persist := g.round, g.persist
	if persist {
		if err := s.saveJSON(ctx, "prose_rounds", round.ID, round); err != nil {
			return err
		}
	}
	session.RoundIDs = append(session.RoundIDs, round.ID)
	session.BudgetUsed += round.TotalCostMicros
	if persist {
		if err := s.saveJSON(ctx, "prose_sessions", session.ID, *session); err != nil {
			return err
		}
	}
	return nil
}

func (g *generationRound) selectResponse(session Session) GenerateResponse {
	req, resolved, round, candidates := g.req, g.resolved, g.round, g.candidates
	responses, effectiveCap := g.responses, g.gateway.MaxOutputTokens
	selected := choose(candidates, resolved.Profile.SelectionPolicy, resolved.Profile.SelectionParams, round.SelectionSeed, req.Selection)
	response := GenerateResponse{Session: session, Round: round, Candidates: candidates}
	if len(responses) < resolved.Profile.Sampler.K {
		response.Degraded = &DegradedOutcome{Kind: "short_candidate_set", Reason: fmt.Sprintf("received %d of %d candidates", len(responses), resolved.Profile.Sampler.K), RequestedCandidates: resolved.Profile.Sampler.K, ReceivedCandidates: len(responses), MaxOutputTokensEffective: effectiveCap, MaxOutputTokensSource: "profile_derived"}
	}
	if selected != nil {
		response.Selected = selected
	}
	response.SelectedCandidates = coverageCandidates(candidates, resolved.Profile.SelectionPolicy, resolved.Profile.SelectionParams)
	if !req.IncludeCandidates {
		response.Candidates = nil
	}
	return response
}

func profileRequestsSemantic(profile Profile) bool {
	for _, tier := range profile.MeasurementTiers {
		if tier == "deterministic_and_semantic" || tier == "semantic" {
			return true
		}
	}
	return false
}

func effectiveOutputCap(profile Profile) int {
	cap := profile.Sampler.MaxOutputTokens
	if cap <= 0 {
		cap = profile.Budget.MaxOutputTokens
	}
	if cap <= 0 {
		cap = 8192
	}
	if profile.Sampler.Kind == samplerVSStandard && profile.Sampler.K > 1 {
		return cap * profile.Sampler.K
	}
	return cap
}

func estimateContextTokens(text string) int {
	count := len([]rune(strings.TrimSpace(text))) / 4
	if count < 1 && strings.TrimSpace(text) != "" {
		return 1
	}
	return count
}
