package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	ledger "deployment-manager/internal/evidence"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	"github.com/vrooli/api-core/desktopupdate"
	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
)

type desktopDeliveryProducer struct {
	resolver rampEvidenceResolver
	reviews  readiness.ReviewRepository
	history  interface {
		PublishedPredecessor(context.Context, releases.PredecessorQuery) (*releases.Release, error)
	}
	reader interface {
		ReadDesktopMatrix(context.Context, string) (*matrix.MatrixRun, error)
	}
}

// A successful launch or even a full workflow cannot attest to installing,
// interrupting an update, restoring work or removing the product. Re-read the
// executing owner for every signed Windows scope, including at approval.
func (p desktopDeliveryProducer) Collect(ctx context.Context, id readiness.ReviewIdentity, criterion readiness.Item) (readiness.EvidenceItem, error) {
	var empty readiness.EvidenceItem
	if criterion.ID != readiness.DesktopDeliveryCriterion || criterion.ProducerBinding() != readiness.DesktopDeliveryBinding {
		return empty, errors.New("wrong platform delivery criterion")
	}
	if !readiness.WindowsDeliveryRequired(id) {
		if p.reviews == nil {
			return empty, errors.New("delivery evidence owner unavailable")
		}
		stored, err := p.reviews.FindObservation(ctx, id, criterion.ID, criterion.ProducerBinding())
		if err != nil || stored == nil {
			return empty, errors.New("missing platform delivery observation")
		}
		return *stored, nil
	}
	r := p.resolver
	if r.repository == nil || r.targets == nil || r.candidates == nil || p.history == nil || p.reader == nil ||
		len(id.Targets) != 1 || id.CandidateID == "" {
		return empty, errors.New("Windows delivery requires one signed candidate and the validation owner")
	}
	candidate, err := reviewCandidate(ctx, r.candidates, id)
	if err != nil {
		return empty, err
	}
	if err := ledger.CheckCandidate(candidate, id.CandidateCommit, id.ArtifactDigest); err != nil {
		return empty, err
	}
	required, err := r.targets.GetRequiredTargets(ctx, id.ProfileID)
	if err != nil {
		return empty, err
	}
	artifacts, err := ledger.DesktopRequirements(candidate, required)
	if err != nil {
		return empty, err
	}
	target := id.Targets[0]
	artifact, ok := artifacts[target]
	if !ok || len(artifacts) != 1 || artifact.Target.Format != "nsis" {
		return empty, errors.New("Windows profile changed package target")
	}
	base, err := p.deliveryBaseline(ctx, id, candidate)
	if err != nil {
		return empty, err
	}
	verdicts, err := r.repository.List(ctx, id.ProfileID, id.CandidateCommit, 1000)
	if err != nil {
		return empty, err
	}
	result := readiness.EvidenceItem{
		CriterionID: criterion.ID, Status: readiness.SignalPassed, Applicability: "applicable", Producer: ledger.DesktopRamp, ProducerVersion: matrix.WindowsDeliveryKind,
		CandidateCommit: id.CandidateCommit, ArtifactDigest: id.ArtifactDigest, Target: target, Environment: id.Channel, PolicyVersion: id.PolicyVersion,
	}
	var scopes, refs []string
	checked := map[string]*commonv1.TargetVerdict{}
	for _, requiredTarget := range required {
		if requiredTarget.Ramp != ledger.DesktopRamp {
			continue
		}
		observation := ledger.CurrentDesktop(candidate, artifact, requiredTarget, verdicts)
		if observation.Reason != "" {
			return empty, fmt.Errorf("Windows delivery %s for %s", observation.Reason, requiredTarget.InstallationScope)
		}
		verdict := observation.Verdict
		scope := requiredTarget.InstallationScope
		proof, ref, err := p.observeScope(ctx, id, verdict, base)
		if err != nil {
			return empty, fmt.Errorf("verify Windows %s delivery: %w", scope, err)
		}
		if result.ObservedAt.IsZero() || proof.UninstalledAt.Before(result.ObservedAt) {
			result.ObservedAt = proof.UninstalledAt
		}
		scopes = append(scopes, scope)
		refs = append(refs, scope+":"+verdict.GetRunId()+":"+ref)
		checked[scope] = verdict
	}
	sort.Strings(scopes)
	if len(scopes) == 0 || !slices.Equal(scopes, strings.Split(candidate.Candidate.BuildInputs["delivery.installation_scopes"], ",")) {
		return empty, errors.New("Windows profile does not cover every signed scope")
	}
	// A failure arriving during producer readback must take precedence.
	latest, err := r.repository.List(ctx, id.ProfileID, id.CandidateCommit, 1000)
	if err != nil {
		return empty, err
	}
	for _, target := range required {
		if target.Ramp == ledger.DesktopRamp && !proto.Equal(checked[target.InstallationScope], ledger.CurrentDesktop(candidate, artifact, target, latest).Verdict) {
			return empty, errors.New("Windows evidence changed during readback")
		}
	}
	sort.Strings(refs)
	result.Reference = "desktop:delivery:" + strings.Join(refs, ",")
	result.Detail = fmt.Sprintf("Verified installation, geometry, saved work, %s recovery, replacement and removal for %s", base.transition, strings.Join(scopes, ", "))
	return result, nil
}

type deliveryBaseline struct {
	current, previous, transition string
	removedFiles                  int64
}

func (p desktopDeliveryProducer) deliveryBaseline(ctx context.Context, id readiness.ReviewIdentity, candidate *releases.CandidateRecord) (deliveryBaseline, error) {
	var empty deliveryBaseline
	target := id.Targets[0]
	version := candidate.Candidate.BuildInputs["desktop.version"]
	current, err := candidate.Candidate.WindowsPackageDigest(target, version)
	if err != nil {
		return empty, err
	}
	count, err := strconv.ParseInt(candidate.Candidate.BuildInputs["windows.payload_files"], 10, 64)
	if err != nil {
		return empty, err
	}
	baseline := deliveryBaseline{current: current, previous: current, removedFiles: count + 1, transition: "same-version repair"}
	prior, err := p.history.PublishedPredecessor(ctx, releases.PredecessorQuery{
		ProfileID: id.ProfileID, Channel: id.Channel, DestinationRevisionID: id.DestinationRevisionID, Commit: id.CandidateCommit,
		ArtifactDigest: id.ArtifactDigest, Targets: id.Targets, Scenario: id.Scenario,
	})
	if err != nil {
		return empty, errors.New("cannot verify the serving Windows release")
	}
	if prior == nil {
		return baseline, nil
	}
	record, err := p.resolver.candidates.GetCandidate(ctx, prior.CandidateID)
	if err != nil || !desktopupdate.NewerVersion(version, prior.ReleaseVersion) || prior.Status != releases.StatusPublished ||
		ledger.CheckCandidate(record, prior.GitCommitHash, prior.ArtifactDigest) != nil || record.ID != prior.CandidateID {
		return empty, errors.New("Windows update requires the exact published predecessor")
	}
	previous, err := record.Candidate.WindowsPackageDigest(target, prior.ReleaseVersion)
	if err != nil {
		return empty, err
	}
	baseline.previous = previous
	baseline.transition = "upgrade"
	return baseline, nil
}

func (p desktopDeliveryProducer) observeScope(ctx context.Context, id readiness.ReviewIdentity, verdict *commonv1.TargetVerdict, base deliveryBaseline) (*matrix.WindowsDelivery, string, error) {
	var checksum string
	for _, ref := range verdict.GetRefs() {
		if ref.GetKind() == matrix.WindowsDeliveryKind {
			checksum = ref.GetChecksum()
		}
	}
	if checksum == "" {
		return nil, "", errors.New("missing native installation and recovery evidence")
	}
	run, err := p.reader.ReadDesktopMatrix(ctx, verdict.GetRunId())
	if err != nil || run == nil || run.Selection.DeploymentProfileID != id.ProfileID || run.Selection.DeploymentGitCommit != id.CandidateCommit ||
		run.Matrix.GetScenarioName() != id.Scenario || run.Selection.ScenarioName != id.Scenario {
		return nil, "", errors.New("the retained Windows matrix is missing or covers different release inputs")
	}
	proof, err := matrix.CheckWindowsDelivery(run, verdict)
	if err != nil {
		return nil, "", err
	}
	if proof.InstalledPackage != base.current || proof.PredecessorPackage != base.previous || proof.RemovedFiles != base.removedFiles {
		return nil, "", errors.New("installed payload, recovered predecessor or removal count differs from the reviewed release")
	}
	return proof, checksum, nil
}
