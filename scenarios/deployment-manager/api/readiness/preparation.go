package readiness

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type EvidenceProducer interface {
	Collect(context.Context, ReviewIdentity, Item) (EvidenceItem, error)
}

type Predecessor struct {
	ReleaseID      string `json:"release_id"`
	Commit         string `json:"commit"`
	ArtifactDigest string `json:"artifact_digest"`
	PolicyVersion  int    `json:"policy_version"`
}

type PredecessorResolver interface {
	// Only confirmed absence returns (nil, nil). Missing history or an
	// unavailable owner must return an error.
	// The owner preview is collected before comparison. Errors must be
	// suitable for the operator's readiness checklist.
	LatestDeployed(context.Context, ReviewIdentity, []EvidenceItem) (*Predecessor, error)
}

type PrepareRequest struct {
	Identity ReviewIdentity `json:"identity"`
	// ProvidedEvidence is retained for compatibility with unbound mechanical
	// callers. Producer-bound and human-review criteria always resolve through
	// their owner or review repository and ignore request-supplied evidence.
	ProvidedEvidence           []EvidenceItem                   `json:"evidence,omitempty"`
	Facts                      map[string]string                `json:"facts,omitempty"`
	DeclaredBy                 string                           `json:"-"`
	Deliverable                string                           `json:"deliverable,omitempty"`
	Trigger                    string                           `json:"trigger,omitempty"`
	ExistingCloudUpdatePreview *ExistingCloudUpdatePreviewInput `json:"existing_cloud_update_preview,omitempty"`
	// ResolvedPredecessor is populated only by Preparer from its owner resolver
	// and the durable review. It is not an API input and gives owner-backed
	// migration producers the exact baseline selected for this comparison.
	ResolvedPredecessor *Predecessor `json:"-"`
}

// ExistingCloudUpdatePreviewInput contains inputs needed for the owner-backed
// S2C preview compiler. It never carries a preview result or evidence verdict.
type ExistingCloudUpdatePreviewInput struct {
	DeploymentID string `json:"deployment_id"`
	TargetID     string `json:"target_id"`
	// CandidateReleaseDigest is an exact immutable S2C release reference. DM
	// does not derive this from its artifact manifest digest.
	CandidateReleaseDigest   string `json:"candidate_release_digest,omitempty"`
	CandidateSourceRevision  string `json:"candidate_source_revision,omitempty"`
	ManifestJSON             string `json:"manifest_json"`
	CandidateBundleSHA256    string `json:"candidate_bundle_sha256"`
	CandidateBundleSizeBytes int64  `json:"candidate_bundle_size_bytes"`
	CandidateBundlePath      string `json:"candidate_bundle_path,omitempty"`
	DataCompatibility        string `json:"data_compatibility"`
}

// PrepareInputEvidenceProducer is an owner-backed producer that requires
// typed review-time inputs. The input is passed only to the registered owner
// adapter; callers cannot provide the resulting EvidenceItem directly.
type PrepareInputEvidenceProducer interface {
	CollectForPrepare(context.Context, ReviewIdentity, Item, *PrepareRequest) (EvidenceItem, error)
}

type PrepareDecision struct {
	Review  Review   `json:"review"`
	Verdict Verdict  `json:"verdict"`
	GoalRef string   `json:"goal_ref,omitempty"`
	Deduped bool     `json:"deduped"`
	Next    []string `json:"next_actions,omitempty"`
}

type Preparer struct {
	Policy      Checklist
	Repository  ReviewRepository
	Goals       goalOpener
	Predecessor PredecessorResolver
	Scope       ScopeResolver
	Producers   map[string]EvidenceProducer
	Now         func() time.Time
}

func (p *Preparer) Prepare(ctx context.Context, request PrepareRequest) (PrepareDecision, error) {
	if p == nil || p.Repository == nil {
		return PrepareDecision{}, errors.New("readiness preparer is not configured")
	}
	eval, err := p.startEvaluation(ctx, request)
	if err != nil {
		return PrepareDecision{}, err
	}
	deduped, err := p.Repository.CreateOrGet(ctx, &eval.review)
	if err != nil {
		return PrepareDecision{}, err
	}
	if !CanPrepareReview(eval.review.Status) {
		return PrepareDecision{}, ErrInvalidReviewTransition{From: eval.review.Status, To: ReviewAgentReview}
	}
	evidence, signals, err := eval.collect(ctx)
	if err != nil {
		return PrepareDecision{}, err
	}
	id := eval.review.Identity
	verdict, err := aggregateValidated(id.Scenario, id.CandidateCommit, eval.policy, signals, eval.now)
	if err != nil {
		return PrepareDecision{}, err
	}
	return eval.record(ctx, verdict, evidence, deduped)
}

type reviewEvaluation struct {
	preparer        *Preparer
	request         PrepareRequest
	policy          Checklist
	review          Review
	resolved        map[string]string
	comparisonIssue string
	target          string
	now             time.Time
}

func (p *Preparer) startEvaluation(ctx context.Context, request PrepareRequest) (*reviewEvaluation, error) {
	policy := p.Policy
	if len(policy.Items) == 0 {
		policy = DefaultChecklist()
	}
	if err := policy.Validate(); err != nil {
		return nil, err
	}
	identity, err := request.Identity.Canonical()
	if err != nil {
		return nil, err
	}
	if identity.PolicyVersion != policy.Version {
		return nil, fmt.Errorf("candidate policy version %d does not match active version %d", identity.PolicyVersion, policy.Version)
	}
	resolved, err := p.ReleaseFacts(ctx, identity)
	if err != nil {
		return nil, err
	}
	request.Facts, err = mergeScope(request.Facts, resolved)
	if err != nil {
		return nil, err
	}
	// The qualification producer follows the signed identity. A caller's
	// release declarations cannot suppress a desktop qualification.
	request.Facts["web_console_download"] = "false"
	if identity.Scenario == "web-console" && identity.Channel == "stable" {
		request.Facts["web_console_download"] = "true"
	}
	// Only the typed preview input may request this check. The producer
	// verifies applicability against the durable destination.
	if request.ExistingCloudUpdatePreview != nil {
		request.Facts["existing_cloud_update"] = "true"
	}
	clock := time.Now
	if p.Now != nil {
		clock = p.Now
	}
	return &reviewEvaluation{
		preparer: p, request: request, policy: policy, resolved: resolved,
		now: clock().UTC(), target: strings.Join(identity.Targets, ","),
		review: Review{Identity: identity, Status: ReviewCollecting, ComparisonMode: ComparisonUnavailable},
	}, nil
}

// A retry loads the previous evaluation in CreateOrGet. Resolve again only
// after that lookup and persist the comparison together with its evidence.
func (e *reviewEvaluation) resolveComparison(ctx context.Context, evidence []EvidenceItem) {
	review := &e.review
	review.ComparisonMode = ComparisonUnavailable
	review.PredecessorReleaseID, review.PredecessorCommit, review.PredecessorArtifactDigest = "", "", ""
	if e.preparer.Predecessor == nil {
		return
	}
	predecessor, err := e.preparer.Predecessor.LatestDeployed(ctx, review.Identity, evidence)
	if err != nil {
		e.comparisonIssue = err.Error()
		return
	}
	if predecessor == nil {
		review.ComparisonMode = ComparisonFirstRelease
		return
	}
	review.PredecessorReleaseID = predecessor.ReleaseID
	review.PredecessorCommit = predecessor.Commit
	review.PredecessorArtifactDigest = predecessor.ArtifactDigest
	if predecessor.ReleaseID != "" && predecessor.Commit != "" && predecessor.ArtifactDigest != "" && predecessor.PolicyVersion > 0 {
		review.ComparisonMode = ComparisonComparable
		e.request.ResolvedPredecessor = predecessor
	}
}

func (e *reviewEvaluation) record(ctx context.Context, verdict Verdict, evidence []EvidenceItem, deduped bool) (PrepareDecision, error) {
	findings := make([]ReviewFinding, 0, len(verdict.Findings))
	status := ReviewAgentReview
	byID := e.policy.ByID()
	decision := PrepareDecision{Verdict: verdict, Deduped: deduped}
	for _, finding := range verdict.Findings {
		item := byID[finding.ItemID]
		findings = append(findings, ReviewFinding{ReviewKey: e.review.Key, CriterionID: finding.ItemID, Severity: finding.Severity, Status: finding.Status, Message: finding.Message})
		if finding.Severity == "error" && item.CleanRequirement != Uncheckable {
			status = ReviewBlocked
		}
		decision.Next = append(decision.Next, nextAction(item, finding))
	}
	sort.Strings(decision.Next)
	repo := e.preparer.Repository
	if err := repo.ReplaceEvaluation(ctx, e.review, evidence, findings, status); err != nil {
		return PrepareDecision{}, err
	}
	if len(findings) > 0 {
		if err := e.openGoal(ctx, &decision); err != nil {
			return PrepareDecision{}, err
		}
	}
	stored, err := repo.Get(ctx, e.review.Key)
	if err != nil {
		return PrepareDecision{}, err
	}
	decision.Review = *stored
	return decision, nil
}

func (e *reviewEvaluation) openGoal(ctx context.Context, decision *PrepareDecision) error {
	if e.preparer.Goals == nil {
		return errors.New("readiness goal service is unavailable")
	}
	id := e.review.Identity
	spec, err := BuildGoalSpec(id.Scenario, id.CandidateCommit, e.request.Deliverable, e.request.Trigger, e.policy, decision.Verdict)
	if err != nil {
		return err
	}
	spec.Name = "readiness-" + e.review.Key
	goal, goalDeduped, err := e.preparer.Goals.Open(ctx, spec)
	if err != nil {
		return err
	}
	if err := e.preparer.Repository.SetGoal(ctx, e.review.Key, goal); err != nil {
		return err
	}
	decision.GoalRef, decision.Deduped = goal, decision.Deduped && goalDeduped
	return nil
}

func nextAction(criterion Item, finding Finding) string {
	return ActionForFinding(criterion, finding.ItemID, finding.Signal.Detail)
}

// ActionForFinding turns a persisted finding detail into an operator action.
// Persisted findings may predate the structured next-action projection, so the
// policy remediation is appended when the owner detail does not provide one.
func ActionForFinding(criterion Item, itemID, detail string) string {
	detail = strings.TrimSpace(detail)
	if detail != "" {
		if !strings.Contains(strings.ToLower(detail), "next action:") {
			detail += "; next action: " + criterionRepairAction(criterion)
		}
		return fmt.Sprintf("%s: %s", itemID, detail)
	}
	return fmt.Sprintf("%s: %s", itemID, criterionRepairAction(criterion))
}

func criterionRepairAction(criterion Item) string {
	if criterion.HumanReview != nil {
		return fmt.Sprintf("complete independent %s review", criterion.HumanReview.Kind)
	}
	if strings.TrimSpace(criterion.Remediation.Skill) != "" && strings.TrimSpace(criterion.Remediation.Topic) != "" {
		return fmt.Sprintf("run %s for %s", criterion.Remediation.Skill, criterion.Remediation.Topic)
	}
	return fmt.Sprintf("owner %q must report a current observation", criterion.Owner)
}

func resolveApplicability(rule string, facts map[string]string, comparison ComparisonMode, scenario string) (string, string) {
	switch rule {
	case "all", "declared_targets":
		return "applicable", ""
	case "deployed_predecessor", "deployed_predecessor_with_schema_change":
		migration := rule == "deployed_predecessor_with_schema_change"
		switch comparison {
		case ComparisonFirstRelease:
			if migration {
				return "not_applicable", "first release has no deployed schema to migrate"
			}
			return "not_applicable", "no deployed predecessor exists"
		case ComparisonComparable:
			if migration {
				return "unknown", "candidate and predecessor schema compatibility must be resolved by the migration owner"
			}
			return "applicable", ""
		default:
			return "unknown", "The deployed predecessor could not be verified. Restore the matching release and review history, then prepare again"
		}
	default:
		return releaseApplicability(rule, facts, scenario)
	}
}

func releaseApplicability(rule string, facts map[string]string, scenario string) (string, string) {
	if requiredScenario, ok := strings.CutPrefix(rule, "scenario:"); ok {
		if requiredScenario == scenario {
			return "applicable", ""
		}
		return "not_applicable", fmt.Sprintf("criterion applies only to scenario %s", requiredScenario)
	}
	switch facts[rule] {
	case "false":
		return "not_applicable", fmt.Sprintf("release fact %s=false", rule)
	case "true":
		return "applicable", ""
	default:
		return "unknown", fmt.Sprintf("release fact %s is unknown", rule)
	}
}

func (i Item) ProducerBinding() string {
	if i.Producer == nil {
		return ""
	}
	return i.Producer.Binding
}

func unavailableEvidence(key string, identity ReviewIdentity, criterion Item, target string, now time.Time, detail string) EvidenceItem {
	return EvidenceItem{ReviewKey: key, CriterionID: criterion.ID, Status: SignalUnavailable, Applicability: "unknown", Producer: criterion.Owner, CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Target: target, Environment: identity.Channel, PolicyVersion: identity.PolicyVersion, ObservedAt: now, Reference: unavailableReference(criterion), Detail: unavailableDetail(criterion, detail)}
}

func unavailableReference(criterion Item) string {
	if binding := strings.TrimSpace(criterion.ProducerBinding()); binding != "" {
		return "binding:" + binding
	}
	return "owner:" + strings.TrimSpace(criterion.Owner)
}

func unavailableDetail(criterion Item, detail string) string {
	return fmt.Sprintf("owner %q has no usable observation for binding %q: %s; next action: %s", criterion.Owner, criterion.ProducerBinding(), strings.TrimSpace(detail), criterionRepairAction(criterion))
}

func pendingHumanEvidence(key string, identity ReviewIdentity, criterion Item, target string, now time.Time) EvidenceItem {
	return EvidenceItem{ReviewKey: key, CriterionID: criterion.ID, Status: SignalUnknown, Applicability: "applicable", Producer: "swarm-manager", CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Target: target, Environment: identity.Channel, PolicyVersion: identity.PolicyVersion, ObservedAt: now, Reference: "human-review:" + criterion.HumanReview.Kind, Detail: "independent human review is pending"}
}

func notApplicableEvidence(key string, identity ReviewIdentity, criterion Item, target string, now time.Time, reason string) EvidenceItem {
	return EvidenceItem{ReviewKey: key, CriterionID: criterion.ID, Status: SignalNotApplicable, Applicability: "not_applicable", ApplicabilityReason: reason, Producer: "deployment-manager", CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Target: target, Environment: identity.Channel, PolicyVersion: identity.PolicyVersion, ObservedAt: now, Reference: "applicability:" + criterion.Applicability, Detail: reason}
}

type goalOpener interface {
	Open(ctx context.Context, spec GoalSpec) (string, bool, error)
}
