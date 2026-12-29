package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/textmetrics"
)

func (s *Service) SessionAction(ctx context.Context, action, sessionID, candidateID string) (Session, error) {
	var session Session
	if err := s.loadJSON(ctx, "prose_sessions", sessionID, &session); err != nil {
		return Session{}, err
	}
	if err := s.applySessionAction(ctx, &session, action, candidateID); err != nil {
		return Session{}, err
	}
	if err := s.saveJSON(ctx, "prose_sessions", session.ID, session); err != nil {
		return Session{}, err
	}
	return session, nil
}

func (s *Service) applySessionAction(ctx context.Context, session *Session, action, candidateID string) error {
	switch action {
	case "pin":
		session.Pinned = appendUnique(session.Pinned, candidateID)
	case "unpin":
		session.Pinned = remove(session.Pinned, candidateID)
	case "reject":
		session.Rejected = appendUnique(session.Rejected, candidateID)
	case "refine":
		if err := s.refineSession(ctx, session, candidateID); err != nil {
			return err
		}
	case "abandon":
		session.Status = "abandoned"
	case "commit":
		if err := s.commit(ctx, *session, candidateID); err != nil {
			return err
		}
		session.Status = "committed"
	default:
		return fmt.Errorf("unknown session action %q", action)
	}
	return nil
}

func (s *Service) refineSession(ctx context.Context, session *Session, candidateID string) error {
	if session.Status == "abandoned" || session.Status == "committed" {
		return fmt.Errorf("cannot refine %s session", session.Status)
	}
	if candidateID == "" {
		return errors.New("refine requires a candidate id")
	}
	operation := "reading_level"
	refined, err := s.TransformCandidate(ctx, candidateID, operation, map[string]any{"target_grade": 8})
	if err != nil {
		return err
	}
	session.Pinned = appendUnique(session.Pinned, refined.ID)
	session.Status = "active"
	return nil
}

// TransformCandidate applies one typed, gateway-owned rewrite and records its
// derivation on the resulting candidate. The source candidate remains intact;
// transforms are additions to the candidate graph, never silent replacement.
func (s *Service) TransformCandidate(ctx context.Context, candidateID, operation string, parameters map[string]any) (Candidate, error) {
	var source Candidate
	if err := s.loadJSON(ctx, "prose_candidates", candidateID, &source); err != nil {
		return Candidate{}, err
	}
	request, err := source.transformRequest(operation, parameters)
	if err != nil {
		return Candidate{}, err
	}
	responses, err := s.gateway.Generate(ctx, request)
	if err != nil {
		return Candidate{}, err
	}
	if len(responses) == 0 || strings.TrimSpace(responses[0].Text) == "" {
		return Candidate{}, errors.New("transform returned no candidate")
	}
	response := responses[0]
	if request.CPUOnly && !validCPUWorker(response.CPUWorker, response.Provider, response.Model) {
		return Candidate{}, errors.New("transform did not return a verified CPU worker receipt")
	}
	derived := Candidate{ID: uuid.NewString(), RoundID: source.RoundID, DerivedFrom: []string{source.ID}, Text: response.Text, SetIndex: source.SetIndex, Measurements: textmetrics.Analyze(response.Text, nil), SetMeasurements: source.SetMeasurements, Provenance: source.Provenance, Eligibility: Eligibility{Eligible: true}, Transform: &Transform{Operation: operation, Parameters: parameters, SourceCandidate: source.ID, GatewayRole: "write.default", CreatedAt: s.now()}}
	derived.Provenance.CPUWorker = response.CPUWorker
	derived.Provenance.Locality = request.Locality
	derived.Provenance.GatewayRole = request.Role
	derived.Provenance.PromptSHA256 = generationPromptSHA256(request)
	derived.Provenance.PrivacyClass, derived.Provenance.PrivacySource = request.PrivacyClass, request.PrivacySource
	derived.Provenance.Provider, derived.Provenance.ResolvedModelRef, derived.Provenance.CostMicros = response.Provider, response.Model, response.CostMicros
	if err := s.saveJSON(ctx, "prose_candidates", derived.ID, derived); err != nil {
		return Candidate{}, err
	}
	var round Round
	if err := s.loadJSON(ctx, "prose_rounds", source.RoundID, &round); err == nil {
		round.CandidateIDs = append(round.CandidateIDs, derived.ID)
		_ = s.saveJSON(ctx, "prose_rounds", round.ID, round)
	}
	return derived, nil
}

func (source Candidate) transformRequest(operation string, parameters map[string]any) (GatewayRequest, error) {
	instruction := map[string]string{
		"reading_level":  "Rewrite this prose for the requested reading grade while preserving every claim.",
		"elaboration":    "Expand this prose to the requested word count while preserving every claim.",
		"simplification": "Shorten this prose to the requested word count without dropping any declared claim.",
	}[operation]
	if instruction == "" {
		return GatewayRequest{}, fmt.Errorf("unknown transform operation %q", operation)
	}
	params, err := json.Marshal(parameters)
	if err != nil {
		return GatewayRequest{}, err
	}
	locality := transformLocality(source.Provenance.Locality)
	privacyClass, privacySource := source.Provenance.PrivacyClass, source.Provenance.PrivacySource
	if privacyClass == "" {
		privacyClass = prosePrivacyClass
	}
	if privacySource == "" {
		privacySource = prosePrivacySource
	}
	request := GatewayRequest{CPUOnly: validCPUWorker(source.Provenance.CPUWorker, source.Provenance.Provider, source.Provenance.ResolvedModelRef), Role: "write.default", Instruction: instruction, Query: string(params) + "\n\nSOURCE:\n" + source.Text, Strategy: samplerDirect, K: 1, MaxOutputTokens: source.Provenance.MaxOutputTokensEffective, Locality: locality, PrivacyClass: privacyClass, PrivacySource: privacySource}
	return request, nil
}

func PlanAxisCells(space AxisSpace) []AxisCell {
	if len(space.Axes) == 0 {
		return nil
	}
	cells := []AxisCell{{Variants: map[string]string{}}}
	for _, axis := range space.Axes {
		var next []AxisCell
		for _, cell := range cells {
			for _, variant := range axis.Variants {
				variants := map[string]string{}
				for key, value := range cell.Variants {
					variants[key] = value
				}
				variants[axis.Name] = variant
				next = append(next, AxisCell{Variants: variants})
			}
		}
		cells = next
	}
	for i := range cells {
		parts := make([]string, 0, len(cells[i].Variants))
		for _, axis := range space.Axes {
			parts = append(parts, axis.Name+"="+cells[i].Variants[axis.Name])
		}
		cells[i].Key = strings.Join(parts, ";")
	}
	return cells
}

func (s *Service) compositeCellProfile(ctx context.Context, key string) (Profile, error) {
	profile, err := s.latestProfile(ctx, key)
	if err != nil {
		return Profile{}, err
	}
	if profile.Sampler.Kind != samplerComposite {
		return Profile{}, fmt.Errorf("composite_sampler_requires_composite_profile: %s", profile.Sampler.Kind)
	}
	if profile.Sampler.K < 1 {
		profile.Sampler.K = 1
	}
	if profile.Sampler.K == 1 {
		profile.Sampler.Kind = samplerDirect
	} else {
		profile.Sampler.Kind = samplerVSStandard
	}
	return profile, nil
}

// GenerateComposite executes the composite sampler as a bounded Cartesian
// plan. Each cell gets its own ordinary generation round, so provider/model,
// cost, and measurement evidence remain attached to the candidate rather than
// being flattened into an opaque aggregate.
func (s *Service) GenerateComposite(ctx context.Context, req GenerateRequest, space AxisSpace) (CompositeGeneration, error) {
	cells := PlanAxisCells(space)
	if len(cells) == 0 {
		return CompositeGeneration{}, errors.New("composite_sampler_requires_nonempty_axis_space")
	}
	profile, err := s.compositeCellProfile(ctx, req.ProfileKey)
	if err != nil {
		return CompositeGeneration{}, err
	}
	result := CompositeGeneration{Candidates: make([]Candidate, 0, len(cells)*profile.Sampler.K), Rounds: make([]Round, 0, len(cells)), Sessions: make([]Session, 0, len(cells))}
	for _, cell := range cells {
		variants := make([]string, 0, len(cell.Variants))
		for _, axis := range space.Axes {
			variants = append(variants, axis.Name+"="+cell.Variants[axis.Name])
		}
		cellReq := req
		cellReq.SessionID = ""
		cellReq.IncludeCandidates = true
		cellReq.Query = req.Query + "\n\nAXIS CELL: " + strings.Join(variants, "; ")
		generated, generateErr := s.generateWithProfile(ctx, cellReq, profile)
		if generateErr != nil {
			return CompositeGeneration{}, fmt.Errorf("composite cell %s: %w", cell.Key, generateErr)
		}
		result.Rounds = append(result.Rounds, generated.Round)
		result.Sessions = append(result.Sessions, generated.Session)
		for _, candidate := range generated.Candidates {
			candidate.AxisCell = cell.Key
			if saveErr := s.saveJSON(ctx, "prose_candidates", candidate.ID, candidate); saveErr != nil {
				return CompositeGeneration{}, saveErr
			}
			result.Candidates = append(result.Candidates, candidate)
		}
	}
	result.Coverage = ComputeCellCoverage(space, result.Candidates)
	return result, nil
}

func ComputeCellCoverage(space AxisSpace, candidates []Candidate) CellCoverage {
	planned := PlanAxisCells(space)
	coveredSet := map[string]bool{}
	for _, candidate := range candidates {
		if candidate.AxisCell != "" {
			coveredSet[candidate.AxisCell] = true
		}
	}
	coverage := CellCoverage{Planned: planned}
	for _, cell := range planned {
		if coveredSet[cell.Key] {
			coverage.Covered = append(coverage.Covered, cell.Key)
		} else {
			coverage.Missed = append(coverage.Missed, cell.Key)
		}
	}
	return coverage
}

// Reroll reuses the session path and generates only the unpinned slots. The
// negative context is persisted on the new round so an audit can prove what
// the gateway was told not to repeat.
func (s *Service) Reroll(ctx context.Context, sessionID string, includeCandidates bool) (GenerateResponse, error) {
	var session Session
	if err := s.loadJSON(ctx, "prose_sessions", sessionID, &session); err != nil {
		return GenerateResponse{}, err
	}
	profile, err := s.latestProfile(ctx, session.ProfileKey)
	if err != nil {
		return GenerateResponse{}, err
	}
	if len(session.Pinned) >= profile.Sampler.K {
		return GenerateResponse{}, errors.New("all candidate slots are pinned")
	}
	profile.Sampler.K -= len(session.Pinned)
	negative, err := s.resolveNegativeContext(ctx, session)
	if err != nil {
		return GenerateResponse{}, err
	}
	return s.generateWithProfile(ctx, GenerateRequest{ProfileKey: session.ProfileKey, Query: session.Query, SessionID: session.ID, IncludeCandidates: includeCandidates, Negative: negative}, profile)
}

func (s *Service) resolveNegativeContext(ctx context.Context, session Session) (NegativeContext, error) {
	resolve := func(ids []string) ([]string, error) {
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			var candidate Candidate
			if err := s.loadJSON(ctx, "prose_candidates", id, &candidate); err != nil {
				return nil, err
			}
			out = append(out, candidate.Text)
		}
		return out, nil
	}
	pinned, err := resolve(session.Pinned)
	if err != nil {
		return NegativeContext{}, err
	}
	rejected, err := resolve(session.Rejected)
	if err != nil {
		return NegativeContext{}, err
	}
	return NegativeContext{Pinned: pinned, Rejected: rejected}, nil
}

func (s *Service) commit(ctx context.Context, session Session, candidateID string) error {
	var candidate Candidate
	if err := s.loadJSON(ctx, "prose_candidates", candidateID, &candidate); err != nil {
		return err
	}
	if candidate.RoundID == "" {
		return errors.New("candidate has no round")
	}
	var profile Profile
	if err := s.latest(ctx, "profile", session.ProfileKey, &profile); err != nil {
		return err
	}
	for _, styleKey := range profile.StyleRefs {
		_, err := s.db.ExecContext(ctx, `UPDATE prose_records SET frozen=1 WHERE kind='style' AND record_key=?`, styleKey)
		if err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE prose_candidates SET payload=json_set(payload,'$.committed',json('true')) WHERE id=?`, candidateID)
	if err != nil {
		return err
	}
	distanceBasis := "lexical"
	var candidateSet textmetrics.SetMetrics
	if raw, marshalErr := json.Marshal(candidate.SetMeasurements); marshalErr == nil {
		_ = json.Unmarshal(raw, &candidateSet)
		if strings.Contains(candidateSet.Basis, "semantic") {
			distanceBasis = "semantic"
		}
	}
	event := SelectionEvent{ID: uuid.NewString(), SessionID: session.ID, CandidateID: candidateID, ConsideredCandidateIDs: roundCandidates(ctx, s.db, candidate.RoundID), Measurements: candidate.Measurements, DistanceBasis: distanceBasis, CreatedAt: s.now()}
	return s.saveJSON(ctx, "prose_selection_events", event.ID, event)
}

func roundCandidates(ctx context.Context, db *sql.DB, roundID string) []string {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT payload FROM prose_rounds WHERE id=?`, roundID).Scan(&raw); err != nil {
		return nil
	}
	var round Round
	_ = json.Unmarshal([]byte(raw), &round)
	return round.CandidateIDs
}
