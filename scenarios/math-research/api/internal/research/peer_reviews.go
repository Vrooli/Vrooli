package research

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

type PeerReviewEvidenceKind string

const (
	PeerReviewManuscript       PeerReviewEvidenceKind = "manuscript"
	PeerReviewFormalProof      PeerReviewEvidenceKind = "formal_proof"
	PeerReviewExactComputation PeerReviewEvidenceKind = "exact_computation"
	PeerReviewSimulation       PeerReviewEvidenceKind = "simulation"
)

var peerReviewEvidenceKinds = []PeerReviewEvidenceKind{
	PeerReviewManuscript, PeerReviewFormalProof, PeerReviewExactComputation, PeerReviewSimulation,
}

type PeerReviewVerdict string

const (
	PeerReviewAccepted        PeerReviewVerdict = "accepted"
	PeerReviewChangesRequired PeerReviewVerdict = "changes_required"
	PeerReviewInconclusive    PeerReviewVerdict = "inconclusive"
)

type PeerReviewFindingKind string

const (
	PeerReviewPriorWork       PeerReviewFindingKind = "prior_work"
	PeerReviewCoverage        PeerReviewFindingKind = "coverage"
	PeerReviewCorrectness     PeerReviewFindingKind = "correctness"
	PeerReviewReproducibility PeerReviewFindingKind = "reproducibility"
	PeerReviewExposition      PeerReviewFindingKind = "exposition"
)

type PeerReviewFindingResolution string

const (
	PeerReviewFindingOpen     PeerReviewFindingResolution = "open"
	PeerReviewFindingResolved PeerReviewFindingResolution = "resolved"
)

type PeerReviewFinding struct {
	Kind            PeerReviewFindingKind       `json:"kind"`
	Description     string                      `json:"description"`
	Resolution      PeerReviewFindingResolution `json:"resolution"`
	ResolutionNotes string                      `json:"resolution_notes,omitempty"`
}

type PeerReviewRevision struct {
	ClaimID      string `json:"claim_id"`
	TargetSHA256 string `json:"target_sha256"`
	DraftSHA256  string `json:"draft_sha256"`
}

type PeerReviewInput struct {
	PeerReviewRevision
	Author             string                 `json:"author"`
	Reviewer           string                 `json:"reviewer"`
	EvidenceKind       PeerReviewEvidenceKind `json:"evidence_kind"`
	ReviewedScope      string                 `json:"reviewed_scope"`
	CoverageLimits     string                 `json:"coverage_limits"`
	Verdict            PeerReviewVerdict      `json:"verdict"`
	Findings           []PeerReviewFinding    `json:"findings,omitempty"`
	SupersedesReviewID string                 `json:"supersedes_review_id,omitempty"`
	ReplayID           string                 `json:"replay_id,omitempty"`
}

type PeerReview struct {
	ID         string
	Input      PeerReviewInput
	RecordedAt time.Time
	Current    bool
}

type PeerReviewDisposition struct {
	EvidenceKind PeerReviewEvidenceKind
	Verdict      PeerReviewVerdict
}

type PeerReviewPage struct {
	Claim             ReviewedClaim
	Reviews           []PeerReview
	Dispositions      []PeerReviewDisposition
	NextAfterReviewID string
}

type PeerReviewsRepository interface {
	InsertPeerReview(context.Context, PeerReviewInput, time.Time) (PeerReview, error)
	GetPeerReview(context.Context, string) (PeerReview, error)
	ListPeerReviews(context.Context, PeerReviewRevision, string, int) ([]PeerReview, []PeerReviewDisposition, error)
}

func (s *Service) RecordPeerReview(ctx context.Context, input PeerReviewInput) (PeerReview, error) {
	if err := validatePeerReview(input); err != nil {
		return PeerReview{}, err
	}
	if _, err := s.repo.GetReviewedClaim(ctx, input.ClaimID); err != nil {
		return PeerReview{}, err
	}
	if input.ReplayID != "" {
		replay, err := s.repo.GetResearchReplay(ctx, input.ClaimID, input.ReplayID)
		if err != nil {
			return PeerReview{}, err
		}
		if input.EvidenceKind != PeerReviewManuscript {
			if ResearchReplayKind(input.EvidenceKind) != replay.Input.Kind {
				return PeerReview{}, fmt.Errorf("%w: replay evidence kind differs from the review evidence kind", ErrPrecondition)
			}
			if input.Verdict == PeerReviewAccepted && replay.Input.Outcome != ReplayPassed {
				return PeerReview{}, fmt.Errorf("%w: an accepted review cannot rely on a replay that did not pass", ErrPrecondition)
			}
		}
	}
	if input.SupersedesReviewID != "" {
		prior, err := s.repo.GetPeerReview(ctx, input.SupersedesReviewID)
		if err != nil {
			return PeerReview{}, err
		}
		if err := validateSupersedingReview(input, prior.Input); err != nil {
			return PeerReview{}, err
		}
	}
	return s.repo.InsertPeerReview(ctx, input, s.clock.Now().UTC())
}

func (s *Service) GetPeerReviews(ctx context.Context, revision PeerReviewRevision, afterReviewID string) (PeerReviewPage, error) {
	if err := validatePeerReviewRevision(revision, true); err != nil {
		return PeerReviewPage{}, err
	}
	if afterReviewID != "" {
		if err := requireID("review cursor", afterReviewID); err != nil {
			return PeerReviewPage{}, err
		}
	}
	claim, err := s.repo.GetReviewedClaim(ctx, revision.ClaimID)
	if err != nil {
		return PeerReviewPage{}, err
	}
	reviews, dispositions, err := s.repo.ListPeerReviews(ctx, revision, afterReviewID, claimPageSize+1)
	if err != nil {
		return PeerReviewPage{}, err
	}
	page := PeerReviewPage{Claim: claim, Reviews: reviews, Dispositions: dispositions}
	if len(reviews) > claimPageSize {
		page.Reviews = reviews[:claimPageSize]
		page.NextAfterReviewID = reviews[claimPageSize-1].ID
	}
	return page, nil
}

func validatePeerReviewRevision(revision PeerReviewRevision, allowHistory bool) error {
	if err := requireID("claim ID", revision.ClaimID); err != nil {
		return err
	}
	if allowHistory && revision.TargetSHA256 == "" && revision.DraftSHA256 == "" {
		return nil
	}
	if err := requireDigest("target SHA-256", revision.TargetSHA256); err != nil {
		return err
	}
	return requireDigest("draft SHA-256", revision.DraftSHA256)
}

func validatePeerReview(input PeerReviewInput) error {
	if err := validatePeerReviewRevision(input.PeerReviewRevision, false); err != nil {
		return err
	}
	for _, field := range []struct{ label, value string }{
		{"author", input.Author}, {"reviewer", input.Reviewer},
		{"reviewed scope", input.ReviewedScope}, {"coverage limits", input.CoverageLimits},
	} {
		if err := requireClaimText(field.label, field.value); err != nil {
			return err
		}
	}
	if sameReviewIdentity(input.Author, input.Reviewer) {
		return fmt.Errorf("%w: the peer reviewer must be distinct from the author", ErrPrecondition)
	}
	if !slices.Contains(peerReviewEvidenceKinds, input.EvidenceKind) {
		return fmt.Errorf("%w: unknown peer review evidence kind %q", ErrInvalid, input.EvidenceKind)
	}
	switch input.Verdict {
	case PeerReviewAccepted, PeerReviewChangesRequired, PeerReviewInconclusive:
	default:
		return fmt.Errorf("%w: unknown peer review verdict %q", ErrInvalid, input.Verdict)
	}
	for _, field := range []struct{ label, value string }{
		{"replay ID", input.ReplayID}, {"superseded review ID", input.SupersedesReviewID},
	} {
		if field.value != "" {
			if err := requireID(field.label, field.value); err != nil {
				return err
			}
		}
	}
	const maxFindings = 20
	if len(input.Findings) > maxFindings {
		return fmt.Errorf("%w: provide at most %d peer review findings", ErrInvalid, maxFindings)
	}
	hasOpen := false
	findings := make(map[reviewFindingKey]bool, len(input.Findings))
	for i, finding := range input.Findings {
		if err := validatePeerReviewFinding(finding); err != nil {
			return fmt.Errorf("finding %d: %w", i+1, err)
		}
		key := finding.key()
		if findings[key] {
			return fmt.Errorf("%w: duplicate finding %d", ErrInvalid, i+1)
		}
		findings[key] = true
		hasOpen = hasOpen || finding.Resolution == PeerReviewFindingOpen
	}
	if input.Verdict == PeerReviewAccepted && hasOpen {
		return fmt.Errorf("%w: an accepted review cannot have open findings", ErrPrecondition)
	}
	if input.Verdict == PeerReviewChangesRequired && !hasOpen {
		return fmt.Errorf("%w: a changes-required review must identify an open finding", ErrInvalid)
	}
	return nil
}

func validatePeerReviewFinding(finding PeerReviewFinding) error {
	switch finding.Kind {
	case PeerReviewPriorWork, PeerReviewCoverage, PeerReviewCorrectness, PeerReviewReproducibility, PeerReviewExposition:
	default:
		return fmt.Errorf("%w: unknown finding kind %q", ErrInvalid, finding.Kind)
	}
	if err := requireClaimText("description", finding.Description); err != nil {
		return err
	}
	switch finding.Resolution {
	case PeerReviewFindingOpen:
		if finding.ResolutionNotes == "" {
			return nil
		}
	case PeerReviewFindingResolved:
	default:
		return fmt.Errorf("%w: unknown finding resolution %q", ErrInvalid, finding.Resolution)
	}
	return requireClaimText("resolution notes", finding.ResolutionNotes)
}

type reviewFindingKey struct {
	Kind        PeerReviewFindingKind
	Description string
}

func (finding PeerReviewFinding) key() reviewFindingKey {
	return reviewFindingKey{Kind: finding.Kind, Description: finding.Description}
}

func validateSupersedingReview(input, prior PeerReviewInput) error {
	if input.PeerReviewRevision != prior.PeerReviewRevision || input.EvidenceKind != prior.EvidenceKind ||
		!sameReviewIdentity(input.Reviewer, prior.Reviewer) || !sameReviewIdentity(input.Author, prior.Author) {
		return fmt.Errorf("%w: supersession requires the same revision, evidence kind, reviewer, and author", ErrPrecondition)
	}
	findings := make(map[reviewFindingKey]bool, len(input.Findings))
	for _, finding := range input.Findings {
		findings[finding.key()] = true
	}
	for _, finding := range prior.Findings {
		if finding.Resolution == PeerReviewFindingOpen && !findings[finding.key()] {
			return fmt.Errorf("%w: a superseding review must retain or resolve every previously open finding", ErrPrecondition)
		}
	}
	return nil
}

func sameReviewIdentity(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func mergePeerReviewVerdicts(first, second PeerReviewVerdict) PeerReviewVerdict {
	switch {
	case first == PeerReviewChangesRequired || second == PeerReviewChangesRequired:
		return PeerReviewChangesRequired
	case first == PeerReviewInconclusive || second == PeerReviewInconclusive:
		return PeerReviewInconclusive
	default:
		return PeerReviewAccepted
	}
}
