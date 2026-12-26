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
	LatestDeployed(context.Context, ReviewIdentity) (*Predecessor, error)
}

type PrepareRequest struct {
	Identity ReviewIdentity `json:"identity"`
	// ProvidedEvidence is retained for compatibility with unbound mechanical
	// callers. Producer-bound and human-review criteria always resolve through
	// their owner or review repository and ignore request-supplied evidence.
	ProvidedEvidence           []EvidenceItem                   `json:"evidence,omitempty"`
	Facts                      map[string]string                `json:"facts,omitempty"`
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
	Producers   map[string]EvidenceProducer
	Now         func() time.Time
}

func (p *Preparer) Prepare(ctx context.Context, request PrepareRequest) (PrepareDecision, error) {
	if p == nil || p.Repository == nil {
		return PrepareDecision{}, errors.New("readiness preparer is not configured")
	}
	policy := p.Policy
	if len(policy.Items) == 0 {
		policy = DefaultChecklist()
	}
	if err := policy.Validate(); err != nil {
		return PrepareDecision{}, err
	}
	identity, err := request.Identity.Canonical()
	if err != nil {
		return PrepareDecision{}, err
	}
	if identity.PolicyVersion != policy.Version {
		return PrepareDecision{}, fmt.Errorf("candidate policy version %d does not match active version %d", identity.PolicyVersion, policy.Version)
	}
	now := time.Now().UTC()
	if p.Now != nil {
		now = p.Now().UTC()
	}
	review := Review{Identity: identity, Status: ReviewCollecting, ComparisonMode: ComparisonFirstRelease}
	if p.Predecessor != nil {
		predecessor, resolveErr := p.Predecessor.LatestDeployed(ctx, identity)
		switch {
		case resolveErr != nil:
			review.ComparisonMode = ComparisonUnavailable
		case predecessor == nil:
			review.ComparisonMode = ComparisonFirstRelease
		case predecessor.Commit == "" || predecessor.ArtifactDigest == "" || predecessor.PolicyVersion <= 0:
			review.ComparisonMode = ComparisonUnavailable
			review.PredecessorReleaseID, review.PredecessorCommit, review.PredecessorArtifactDigest = predecessor.ReleaseID, predecessor.Commit, predecessor.ArtifactDigest
		default:
			review.ComparisonMode = ComparisonComparable
			review.PredecessorReleaseID, review.PredecessorCommit, review.PredecessorArtifactDigest = predecessor.ReleaseID, predecessor.Commit, predecessor.ArtifactDigest
		}
	}
	deduped, err := p.Repository.CreateOrGet(ctx, &review)
	if err != nil {
		return PrepareDecision{}, err
	}
	if !CanPrepareReview(review.Status) {
		return PrepareDecision{}, ErrInvalidReviewTransition{From: review.Status, To: ReviewAgentReview}
	}
	if review.ComparisonMode == ComparisonComparable {
		request.ResolvedPredecessor = &Predecessor{
			ReleaseID: review.PredecessorReleaseID, Commit: review.PredecessorCommit,
			ArtifactDigest: review.PredecessorArtifactDigest,
		}
	} else {
		request.ResolvedPredecessor = nil
	}
	expectedStatus := review.Status
	provided := make(map[string]EvidenceItem, len(request.ProvidedEvidence))
	for _, evidence := range request.ProvidedEvidence {
		if _, exists := provided[evidence.CriterionID]; exists {
			return PrepareDecision{}, fmt.Errorf("duplicate provided evidence for %q", evidence.CriterionID)
		}
		provided[evidence.CriterionID] = evidence
	}
	activeWaivers, err := p.Repository.ListActiveWaivers(ctx, review.Key, now)
	if err != nil {
		return PrepareDecision{}, err
	}
	waivers := make(map[string]ReviewWaiver, len(activeWaivers))
	for _, waiver := range activeWaivers {
		waivers[waiver.CriterionID] = waiver
	}
	target := strings.Join(identity.Targets, ",")
	// The owner-backed preview input is itself the applicability signal for an
	// existing cloud update. Callers cannot submit this through the general
	// facts map; the registered producer validates it against the durable
	// destination before it can produce evidence.
	if request.ExistingCloudUpdatePreview != nil {
		if request.Facts == nil {
			request.Facts = make(map[string]string)
		}
		request.Facts["existing_cloud_update"] = "true"
	}
	evidence := make([]EvidenceItem, 0, len(policy.Items))
	signals := make([]Signal, 0, len(policy.Items))
	for _, criterion := range policy.Items {
		applicability, reason := resolveApplicability(criterion.Applicability, request.Facts, review.ComparisonMode, identity.Scenario)
		if applicability == "not_applicable" {
			item := notApplicableEvidence(review.Key, identity, criterion, target, now, reason)
			evidence = append(evidence, item)
			signals = append(signals, Signal{ItemID: criterion.ID, Status: item.Status, Source: item.Producer, Commit: item.CandidateCommit, ObservedAt: item.ObservedAt, ArtifactDigest: item.ArtifactDigest, Target: item.Target, Environment: item.Environment, PolicyVersion: item.PolicyVersion, Reference: item.Reference, Applicability: item.Applicability, ApplicabilityReason: item.ApplicabilityReason})
			continue
		}
		item, ok := provided[criterion.ID]
		predecessorContextRequired := criterion.Applicability == "deployed_predecessor_with_schema_change" && review.ComparisonMode == ComparisonComparable
		migrationInputProducerRan := false
		// Request-supplied evidence is a compatibility seam for unbound
		// mechanical criteria only. A declared producer or human review must
		// execute through its owner/repository path; otherwise a caller could
		// submit a passed signal and bypass an unavailable or failed owner.
		if criterion.ProducerBinding() != "" || criterion.HumanReview != nil {
			ok = false
		}
		if !ok {
			binding := criterion.ProducerBinding()
			if producer := p.Producers[binding]; producer != nil {
				if inputProducer, ok := producer.(PrepareInputEvidenceProducer); ok {
					migrationInputProducerRan = predecessorContextRequired
					item, err = inputProducer.CollectForPrepare(ctx, identity, criterion, &request)
				} else if predecessorContextRequired {
					item = unavailableEvidence(review.Key, identity, criterion, target, now, "predecessor-dependent evidence requires an owner producer that consumes the exact resolved predecessor")
				} else {
					item, err = producer.Collect(ctx, identity, criterion)
				}
				if err != nil {
					item = unavailableEvidence(review.Key, identity, criterion, target, now, err.Error())
				}
			} else if binding != "" {
				if predecessorContextRequired {
					item = unavailableEvidence(review.Key, identity, criterion, target, now, "predecessor-dependent evidence requires current owner execution with the exact resolved predecessor")
				} else {
					// Owner-reported observations are persisted by the readiness
					// repository, but the repository is not itself a producer. Read
					// the exact owner result here so a registry entry cannot imply
					// that the owner ran or delivered evidence.
					var observed *EvidenceItem
					observed, err = p.Repository.FindObservation(ctx, identity, criterion.ID, binding)
					if err != nil {
						item = unavailableEvidence(review.Key, identity, criterion, target, now, fmt.Sprintf("read %s observation: %v", binding, err))
					} else if observed == nil {
						item = unavailableEvidence(review.Key, identity, criterion, target, now, fmt.Sprintf("read %s observation: owner returned no observation", binding))
					} else {
						item = *observed
					}
				}
			} else if criterion.HumanReview != nil {
				item = pendingHumanEvidence(review.Key, identity, criterion, target, now)
			} else {
				item = unavailableEvidence(review.Key, identity, criterion, target, now, "producer binding is unavailable")
			}
		}
		item.ReviewKey = review.Key
		if item.CriterionID != criterion.ID {
			return PrepareDecision{}, fmt.Errorf("producer returned criterion %q for %q", item.CriterionID, criterion.ID)
		}
		if item.CandidateCommit != identity.CandidateCommit || item.ArtifactDigest != identity.ArtifactDigest || item.PolicyVersion != identity.PolicyVersion {
			item.Status = SignalStale
			item.Detail = "evidence identity does not match the candidate review"
		}
		if item.Target == "" {
			item.Target = target
		}
		if item.Environment == "" {
			item.Environment = identity.Channel
		}
		if item.Applicability == "" {
			item.Applicability = "applicable"
		}
		if item.ObservedAt.IsZero() {
			item.ObservedAt = now
		}
		if item.Reference == "" {
			return PrepareDecision{}, fmt.Errorf("evidence for %q has no external reference", criterion.ID)
		}
		// The destination owner can resolve cloud-preview applicability, and the
		// migration owner can resolve whether a comparable predecessor actually
		// needs a schema migration. These are owner observations, not facts the
		// review caller can assert in the request map.
		ownerResolvedApplicability := (criterion.ID == "existing-cloud-update-preview" && item.Applicability == "not_applicable" && item.Status == SignalNotApplicable) ||
			(migrationInputProducerRan && item.Producer == criterion.Owner &&
				((item.Applicability == "not_applicable" && item.Status == SignalNotApplicable) ||
					(item.Applicability == "applicable" && item.Status != SignalNotApplicable)))
		if applicability == "unknown" && !ownerResolvedApplicability {
			item.Status = SignalUnknown
			item.Applicability = "unknown"
			item.Detail = reason
		}
		if waiver, ok := waivers[criterion.ID]; ok && criterion.Waiver.Eligible && item.Status != SignalPassed && item.Status != SignalNotApplicable {
			item.Status = SignalWaived
			item.Detail = fmt.Sprintf("waived by %s until %s: %s", waiver.Actor, waiver.ExpiresAt.UTC().Format(time.RFC3339), waiver.Reason)
		}
		evidence = append(evidence, item)
		signals = append(signals, Signal{ItemID: criterion.ID, Status: item.Status, Source: item.Producer, Commit: item.CandidateCommit, ObservedAt: item.ObservedAt, Detail: item.Detail, ProducerVersion: item.ProducerVersion, ArtifactDigest: item.ArtifactDigest, Target: item.Target, Environment: item.Environment, PolicyVersion: item.PolicyVersion, Reference: item.Reference, Applicability: item.Applicability, ApplicabilityReason: item.ApplicabilityReason})
	}
	verdict, err := Aggregate(identity.Scenario, identity.CandidateCommit, policy, signals, now)
	if err != nil {
		return PrepareDecision{}, err
	}
	findings := make([]ReviewFinding, 0, len(verdict.Findings))
	mechanicalBlocker := false
	byID := make(map[string]Item, len(policy.Items))
	for _, item := range policy.Items {
		byID[item.ID] = item
	}
	for _, finding := range verdict.Findings {
		findings = append(findings, ReviewFinding{ReviewKey: review.Key, CriterionID: finding.ItemID, Severity: finding.Severity, Status: finding.Status, Message: finding.Message})
		if finding.Severity == "error" && byID[finding.ItemID].CleanRequirement != Uncheckable {
			mechanicalBlocker = true
		}
	}
	status := ReviewAgentReview
	if mechanicalBlocker {
		status = ReviewBlocked
	}
	if err := review.ApplyEvaluationStatus(status); err != nil {
		return PrepareDecision{}, err
	}
	if err := p.Repository.ReplaceEvaluation(ctx, review.Key, expectedStatus, evidence, findings, review.Status); err != nil {
		return PrepareDecision{}, err
	}
	decision := PrepareDecision{Review: review, Verdict: verdict, Deduped: deduped}
	if len(verdict.Findings) > 0 {
		if p.Goals == nil {
			return PrepareDecision{}, errors.New("readiness goal service is unavailable")
		}
		spec, err := BuildGoalSpec(identity.Scenario, identity.CandidateCommit, request.Deliverable, request.Trigger, policy, verdict)
		if err != nil {
			return PrepareDecision{}, err
		}
		spec.Name = "readiness-" + review.Key
		goal, goalDeduped, err := p.Goals.Open(ctx, spec)
		if err != nil {
			return PrepareDecision{}, err
		}
		if err := p.Repository.SetGoal(ctx, review.Key, goal); err != nil {
			return PrepareDecision{}, err
		}
		decision.GoalRef, decision.Deduped = goal, deduped && goalDeduped
	}
	for _, finding := range verdict.Findings {
		decision.Next = append(decision.Next, nextAction(byID[finding.ItemID], finding))
	}
	sort.Strings(decision.Next)
	stored, err := p.Repository.Get(ctx, review.Key)
	if err != nil {
		return PrepareDecision{}, err
	}
	decision.Review = *stored
	return decision, nil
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
	case "deployed_predecessor":
		if comparison == ComparisonFirstRelease {
			return "not_applicable", "no deployed predecessor exists"
		}
		if comparison == ComparisonComparable {
			return "applicable", ""
		}
		return "unknown", "deployed predecessor evidence is unavailable"
	case "deployed_predecessor_with_schema_change":
		if comparison == ComparisonFirstRelease {
			return "not_applicable", "first release has no deployed schema to migrate"
		}
		if comparison == ComparisonUnavailable {
			return "unknown", "deployed predecessor evidence is unavailable"
		}
		return "unknown", "candidate and predecessor schema compatibility must be resolved by the migration owner"
	default:
		// Scenario-scoped criteria use scenario:<scenario-name> instead of
		// pretending the scenario name is a caller-supplied release fact.
		if requiredScenario, ok := strings.CutPrefix(rule, "scenario:"); ok {
			if requiredScenario == scenario {
				return "applicable", ""
			}
			return "not_applicable", fmt.Sprintf("criterion applies only to scenario %s", requiredScenario)
		}
		if value, ok := facts[rule]; ok && value == "false" {
			return "not_applicable", fmt.Sprintf("release fact %s=false", rule)
		}
		if facts[rule] == "true" {
			return "applicable", ""
		}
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
