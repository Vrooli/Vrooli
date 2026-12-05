package research

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

const claimPageSize = 20

type ReviewedClaimInput struct {
	CatalogSnapshotID    string                 `json:"catalog_snapshot_id"`
	CatalogReferenceURL  string                 `json:"catalog_reference_url"`
	SourceLocator        string                 `json:"source_locator"`
	SourceVersion        string                 `json:"source_version"`
	SourceDocumentSHA256 string                 `json:"source_document_sha256"`
	Subproblem           string                 `json:"subproblem"`
	Statement            string                 `json:"statement"`
	Scope                string                 `json:"scope"`
	OutOfScope           string                 `json:"out_of_scope"`
	Reviewer             string                 `json:"reviewer"`
	PriorWork            []PriorWorkObservation `json:"prior_work"`
}

type PriorWorkKind string

const (
	PriorActiveWork       PriorWorkKind = "active_work"
	PriorPublishedResults PriorWorkKind = "published_results"
	PriorPrimaryReference PriorWorkKind = "primary_reference"
)

type PriorWorkOutcome string

const (
	PriorNoMatch     PriorWorkOutcome = "no_match_in_search"
	PriorRelated     PriorWorkOutcome = "related"
	PriorDirectMatch PriorWorkOutcome = "direct_match"
	PriorIncomplete  PriorWorkOutcome = "incomplete"
)

type PriorWorkObservation struct {
	Kind               PriorWorkKind    `json:"kind"`
	Outcome            PriorWorkOutcome `json:"outcome"`
	ReferenceURL       string           `json:"reference_url"`
	CheckedAt          time.Time        `json:"checked_at"`
	Notes              string           `json:"notes"`
	EvidenceSHA256     string           `json:"evidence_sha256,omitempty"`
	Source             string           `json:"source,omitempty"`
	SearchPacketSHA256 string           `json:"search_packet_sha256,omitempty"`
	CandidateID        string           `json:"candidate_id,omitempty"`
	Attribution        string           `json:"attribution,omitempty"`
}

type ReviewedClaim struct {
	ID         string
	Input      ReviewedClaimInput
	RecordedAt time.Time
}

type ResearchReplayKind string

const (
	ReplayFormalProof      ResearchReplayKind = "formal_proof"
	ReplayExactComputation ResearchReplayKind = "exact_computation"
	ReplaySimulation       ResearchReplayKind = "simulation"
)

type ResearchReplayOutcome string

const (
	ReplayPassed       ResearchReplayOutcome = "passed"
	ReplayFailed       ResearchReplayOutcome = "failed"
	ReplayInconclusive ResearchReplayOutcome = "inconclusive"
)

type ReplayArtifactRole string

const (
	ReplayInputArtifact  ReplayArtifactRole = "input"
	ReplayReportArtifact ReplayArtifactRole = "report"
	ReplayOtherArtifact  ReplayArtifactRole = "other"
)

type ReplayArtifact struct {
	Role    ReplayArtifactRole `json:"role"`
	Locator string             `json:"locator"`
	SHA256  string             `json:"sha256"`
}

type ResearchReplayInput struct {
	ClaimID        string                `json:"claim_id"`
	Kind           ResearchReplayKind    `json:"kind"`
	Outcome        ResearchReplayOutcome `json:"outcome"`
	Checker        string                `json:"checker"`
	CheckerVersion string                `json:"checker_version"`
	CheckerSHA256  string                `json:"checker_sha256"`
	CheckedScope   string                `json:"checked_scope"`
	CoverageLimits string                `json:"coverage_limits"`
	ReplayCommand  string                `json:"replay_command"`
	Artifacts      []ReplayArtifact      `json:"artifacts"`
	CheckedAt      time.Time             `json:"checked_at"`
	Reporter       string                `json:"reporter"`
}

type ResearchReplay struct {
	ID         string
	Input      ResearchReplayInput
	RecordedAt time.Time
}

type ReviewedClaimsRepository interface {
	InsertReviewedClaim(context.Context, ReviewedClaimInput, time.Time) (ReviewedClaim, error)
	GetReviewedClaim(context.Context, string) (ReviewedClaim, error)
	ListReviewedClaims(context.Context, string, string, int) ([]ReviewedClaim, error)
	InsertResearchReplay(context.Context, ResearchReplayInput, time.Time) (ResearchReplay, error)
	GetResearchReplay(context.Context, string, string) (ResearchReplay, error)
	ListResearchReplays(context.Context, string, string, int) ([]ResearchReplay, error)
}

func (s *Service) RecordReviewedClaim(ctx context.Context, input ReviewedClaimInput) (ReviewedClaim, error) {
	now := s.clock.Now().UTC()
	if err := validateReviewedClaim(input, now); err != nil {
		return ReviewedClaim{}, err
	}
	snapshot, err := s.GetCatalogSnapshot(ctx, input.CatalogSnapshotID)
	if err != nil {
		return ReviewedClaim{}, err
	}
	if !snapshot.Source.matchesURL(input.CatalogReferenceURL) &&
		!slices.ContainsFunc(snapshot.Source.References, func(ref CatalogReference) bool { return ref.URL == input.CatalogReferenceURL }) {
		return ReviewedClaim{}, fmt.Errorf("%w: catalog reference URL is absent from the saved catalog entry", ErrPrecondition)
	}
	input.PriorWork = slices.Clone(input.PriorWork)
	for i := range input.PriorWork {
		input.PriorWork[i].CheckedAt = input.PriorWork[i].CheckedAt.UTC()
	}
	return s.repo.InsertReviewedClaim(ctx, input, now)
}

func (s *Service) GetReviewedClaim(ctx context.Context, id, afterReplayID string) (ReviewedClaim, []ResearchReplay, string, error) {
	if err := requireID("claim ID", id); err != nil {
		return ReviewedClaim{}, nil, "", err
	}
	if afterReplayID != "" {
		if err := requireID("replay cursor", afterReplayID); err != nil {
			return ReviewedClaim{}, nil, "", err
		}
	}
	claim, err := s.repo.GetReviewedClaim(ctx, id)
	if err != nil {
		return ReviewedClaim{}, nil, "", err
	}
	replays, err := s.repo.ListResearchReplays(ctx, id, afterReplayID, claimPageSize+1)
	if len(replays) > claimPageSize {
		return claim, replays[:claimPageSize], replays[claimPageSize-1].ID, err
	}
	return claim, replays, "", err
}

func (s *Service) ListReviewedClaims(ctx context.Context, snapshotID, afterClaimID string) ([]ReviewedClaim, string, error) {
	if afterClaimID != "" {
		if err := requireID("claim cursor", afterClaimID); err != nil {
			return nil, "", err
		}
	}
	if _, err := s.GetCatalogSnapshot(ctx, snapshotID); err != nil {
		return nil, "", err
	}
	claims, err := s.repo.ListReviewedClaims(ctx, snapshotID, afterClaimID, claimPageSize+1)
	if len(claims) > claimPageSize {
		return claims[:claimPageSize], claims[claimPageSize-1].ID, err
	}
	return claims, "", err
}

func (s *Service) RecordResearchReplay(ctx context.Context, input ResearchReplayInput) (ResearchReplay, error) {
	now := s.clock.Now().UTC()
	if err := validateResearchReplay(input, now); err != nil {
		return ResearchReplay{}, err
	}
	if _, err := s.repo.GetReviewedClaim(ctx, input.ClaimID); err != nil {
		return ResearchReplay{}, err
	}
	input.CheckedAt = input.CheckedAt.UTC()
	return s.repo.InsertResearchReplay(ctx, input, now)
}

func validateReviewedClaim(input ReviewedClaimInput, now time.Time) error {
	if err := requireID("catalog snapshot ID", input.CatalogSnapshotID); err != nil {
		return err
	}
	if err := requireDigest("source document SHA-256", input.SourceDocumentSHA256); err != nil {
		return err
	}
	if err := requireClaimURL("catalog reference URL", input.CatalogReferenceURL); err != nil {
		return err
	}
	if err := requireClaimURL("source locator", input.SourceLocator); err != nil {
		return err
	}
	for _, field := range []struct{ label, value string }{
		{"source version", input.SourceVersion}, {"subproblem", input.Subproblem}, {"statement", input.Statement},
		{"scope", input.Scope}, {"out of scope", input.OutOfScope}, {"reviewer", input.Reviewer},
	} {
		if err := requireClaimText(field.label, field.value); err != nil {
			return err
		}
	}
	const maxObservations = 20
	if len(input.PriorWork) > maxObservations {
		return fmt.Errorf("%w: provide at most %d prior-work observations", ErrInvalid, maxObservations)
	}
	kinds := make(map[PriorWorkKind]bool)
	for index, observation := range input.PriorWork {
		if err := validatePriorWork(observation, now); err != nil {
			return fmt.Errorf("prior work observation %d: %w", index+1, err)
		}
		kinds[observation.Kind] = true
	}
	for _, kind := range []PriorWorkKind{PriorActiveWork, PriorPublishedResults, PriorPrimaryReference} {
		if !kinds[kind] {
			return fmt.Errorf("%w: prior-work observation about %s is required", ErrInvalid, kind)
		}
	}
	return nil
}

func validatePriorWork(observation PriorWorkObservation, now time.Time) error {
	switch observation.Kind {
	case PriorActiveWork, PriorPublishedResults, PriorPrimaryReference:
	default:
		return fmt.Errorf("%w: unknown prior-work kind %q", ErrInvalid, observation.Kind)
	}
	switch observation.Outcome {
	case PriorNoMatch, PriorRelated, PriorDirectMatch, PriorIncomplete:
	default:
		return fmt.Errorf("%w: unknown prior-work outcome %q", ErrInvalid, observation.Outcome)
	}
	if err := requireClaimURL("prior-work reference URL", observation.ReferenceURL); err != nil {
		return err
	}
	if err := requireClaimTime(observation.CheckedAt, now); err != nil {
		return err
	}
	if err := requireClaimText("prior-work notes", observation.Notes); err != nil {
		return err
	}
	if observation.EvidenceSHA256 != "" {
		if err := requireDigest("prior-work evidence SHA-256", observation.EvidenceSHA256); err != nil {
			return err
		}
	}
	return validatePriorityProvenance(observation)
}

func validatePriorityProvenance(observation PriorWorkObservation) error {
	if observation.Source == "" && observation.SearchPacketSHA256 == "" && observation.CandidateID == "" && observation.Attribution == "" {
		return nil
	}
	if err := requireID("prior-work search source", observation.Source); err != nil {
		return err
	}
	if err := requireDigest("prior-work search packet SHA-256", observation.SearchPacketSHA256); err != nil {
		return err
	}
	if observation.CandidateID == "" {
		if observation.Attribution != "" || observation.Outcome == PriorDirectMatch {
			return fmt.Errorf("%w: direct matches and attribution require a candidate ID", ErrInvalid)
		}
		return nil
	}
	if err := requireDigest("prior-work candidate ID", observation.CandidateID); err != nil {
		return err
	}
	switch observation.Attribution {
	case "external", "own_submission", "unknown":
	default:
		return fmt.Errorf("%w: prior-work candidate attribution must be external, own_submission or unknown", ErrInvalid)
	}
	if observation.Outcome == PriorDirectMatch && (observation.Attribution != "external" || observation.EvidenceSHA256 == "") {
		return fmt.Errorf("%w: a direct match requires external attribution and an evidence SHA-256", ErrInvalid)
	}
	return nil
}

func validateResearchReplay(input ResearchReplayInput, now time.Time) error {
	if err := requireID("claim ID", input.ClaimID); err != nil {
		return err
	}
	if err := requireClaimTime(input.CheckedAt, now); err != nil {
		return err
	}
	switch input.Kind {
	case ReplayFormalProof, ReplayExactComputation, ReplaySimulation:
	default:
		return fmt.Errorf("%w: unknown replay kind %q", ErrInvalid, input.Kind)
	}
	switch input.Outcome {
	case ReplayPassed, ReplayFailed, ReplayInconclusive:
	default:
		return fmt.Errorf("%w: unknown replay outcome %q", ErrInvalid, input.Outcome)
	}
	if err := requireDigest("checker SHA-256", input.CheckerSHA256); err != nil {
		return err
	}
	for _, field := range []struct{ label, value string }{
		{"checker", input.Checker}, {"checker version", input.CheckerVersion}, {"checked scope", input.CheckedScope},
		{"coverage limits", input.CoverageLimits}, {"replay command", input.ReplayCommand}, {"reporter", input.Reporter},
	} {
		if err := requireClaimText(field.label, field.value); err != nil {
			return err
		}
	}
	return validateReplayArtifacts(input.Artifacts)
}

func validateReplayArtifacts(artifacts []ReplayArtifact) error {
	const maxArtifacts = 20
	if len(artifacts) > maxArtifacts {
		return fmt.Errorf("%w: provide at most %d replay artifacts", ErrInvalid, maxArtifacts)
	}
	locators := make(map[string]bool)
	roles := make(map[ReplayArtifactRole]bool)
	for i, artifact := range artifacts {
		switch artifact.Role {
		case ReplayInputArtifact, ReplayReportArtifact, ReplayOtherArtifact:
		default:
			return fmt.Errorf("%w: artifact %d has unknown role %q", ErrInvalid, i+1, artifact.Role)
		}
		if err := requireProofReference("artifact locator", artifact.Locator); err != nil {
			return fmt.Errorf("artifact %d: %w", i+1, err)
		}
		if err := requireDigest("artifact SHA-256", artifact.SHA256); err != nil {
			return fmt.Errorf("artifact %d: %w", i+1, err)
		}
		if locators[artifact.Locator] {
			return fmt.Errorf("%w: duplicate artifact locator %q", ErrInvalid, artifact.Locator)
		}
		locators[artifact.Locator] = true
		roles[artifact.Role] = true
	}
	if !roles[ReplayInputArtifact] || !roles[ReplayReportArtifact] {
		return fmt.Errorf("%w: replay evidence requires an input and a report artifact", ErrInvalid)
	}
	return nil
}

func requireClaimURL(label, value string) error {
	if err := requireProofReference(label, value); err != nil {
		return err
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("%w: %s must be an absolute HTTP or HTTPS URL without credentials", ErrInvalid, label)
	}
	return nil
}

func requireClaimText(label, value string) error {
	const limit = 4096
	if len(value) > limit || strings.ContainsRune(value, '\x00') || requireText(label, value) != nil {
		return fmt.Errorf("%w: %s must be non-empty UTF-8 without NUL and at most %d bytes", ErrInvalid, label, limit)
	}
	return nil
}

func requireClaimTime(checkedAt, now time.Time) error {
	if checkedAt.IsZero() || checkedAt.After(now) {
		return fmt.Errorf("%w: checked_at must be supplied and cannot be in the future", ErrInvalid)
	}
	return nil
}

func claimRecordPayload(kind string, input any) (id, payload string, err error) {
	body, err := json.Marshal(input)
	if err != nil {
		return "", "", err
	}
	payload = string(body)
	return kind + "-" + digest("math-research/"+kind+"/v1\n"+payload), payload, nil
}
