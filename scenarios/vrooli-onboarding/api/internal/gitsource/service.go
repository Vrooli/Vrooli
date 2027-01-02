package gitsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// Service owns Git source inspection, reviewed execution and the opaque
// handoff into the existing library planner.
type Service struct {
	Client     Client
	Planner    Planner
	Packages   PackageStore
	StateDir   func(context.Context) (string, error)
	Now        func() time.Time
	ReviewTTL  time.Duration
	PackageTTL time.Duration
}

const (
	defaultReviewTTL  = 20 * time.Minute
	defaultPackageTTL = time.Hour
)

func New(config Config) *Service {
	service := &Service{
		Client:     config.Client,
		Planner:    config.Planner,
		Packages:   config.Packages,
		StateDir:   config.StateDir,
		Now:        config.Now,
		ReviewTTL:  config.ReviewTTL,
		PackageTTL: config.PackageTTL,
	}
	if service.ReviewTTL <= 0 {
		service.ReviewTTL = defaultReviewTTL
	}
	if service.PackageTTL <= 0 {
		service.PackageTTL = defaultPackageTTL
	}
	return service
}

func (s *Service) InspectSource(ctx context.Context, request InspectRequest) (InspectResult, error) {
	if err := localOnly(request.Target); err != nil {
		return InspectResult{}, err
	}
	producer, kind, err := s.producerRequest(request)
	if err != nil {
		return InspectResult{}, err
	}
	if s.Client == nil {
		return InspectResult{}, refuse("unavailable", "The source build service is not configured on this computer.")
	}
	inspection, err := s.Client.Inspect(ctx, producer)
	if err != nil {
		return InspectResult{}, err
	}
	if inspection.Status != StatusInspected || strings.TrimSpace(inspection.ReviewSHA256) == "" || strings.TrimSpace(inspection.Repository.Commit) == "" {
		return InspectResult{}, refuse("unavailable", "The source build service did not return a pinned revision.")
	}
	resolvedVersion := strings.TrimSpace(inspection.Request.Version)
	if resolvedVersion == "" {
		resolvedVersion = strings.TrimSpace(inspection.Source.ScenarioVersion)
	}
	if resolvedVersion == "" {
		return InspectResult{}, refuse("unavailable", "The source build service did not resolve an exact scenario version.")
	}
	producer.Version = resolvedVersion
	handle, err := opaqueID("gitreview-")
	if err != nil {
		return InspectResult{}, refuse("unavailable", "The source review could not be kept on this computer.")
	}
	now := s.now()
	actorSource, actorSubject := actorOf(ctx)
	record := reviewRecord{
		Handle: handle, Request: producer, RepositoryKind: kind,
		ReviewSHA256: inspection.ReviewSHA256, Requirements: cloneRequirements(inspection.Requirements),
		Trust: trustLabel(inspection.Plan), Isolation: isolationLabel(inspection.Requirements),
		CreatedAt: now.UTC().Format(time.RFC3339), ExpiresAt: now.Add(s.ReviewTTL).UTC().Format(time.RFC3339),
		ActorSource: actorSource, ActorSubject: actorSubject,
	}
	if err := s.saveReview(ctx, record); err != nil {
		return InspectResult{}, refuse("unavailable", "The source review could not be kept on this computer.")
	}
	reference := inspection.Repository.Reference
	reference.Commit = inspection.Repository.Commit
	return InspectResult{
		ReviewHandle: handle,
		Inspection: InspectionView{
			RepositoryKind: kind,
			Reference:      reference,
			Source:         inspection.Source,
			Plan:           inspection.Plan,
			Requirements:   cloneRequirements(inspection.Requirements),
			Trust:          record.Trust,
			Isolation:      record.Isolation,
		},
	}, nil
}

func (s *Service) ExecuteSource(ctx context.Context, target, handle string) (ExecuteResult, error) {
	if err := localOnly(target); err != nil {
		return ExecuteResult{}, err
	}
	record, err := s.loadReview(ctx, strings.TrimSpace(handle))
	if err != nil {
		return ExecuteResult{}, err
	}
	if s.Client == nil {
		return ExecuteResult{}, refuse("unavailable", "The source build service is not configured on this computer.")
	}
	request := record.Request
	request.ExecutionReviewSHA256 = record.ReviewSHA256
	receipt, err := s.Client.Build(ctx, request)
	if err != nil {
		return ExecuteResult{}, err
	}
	return s.completeReceipt(ctx, record, receipt)
}

// BindSource imports separately signed matching media only as content. The
// producer verifies the publisher signature and exact pinned artifact; this
// service still refuses to hand off anything that is not artifact_verified.
func (s *Service) BindSource(ctx context.Context, target, handle, entrySignedJSON, componentBase64 string, startupJSON ...string) (ExecuteResult, error) {
	if err := localOnly(target); err != nil {
		return ExecuteResult{}, err
	}
	record, err := s.loadReview(ctx, strings.TrimSpace(handle))
	if err != nil {
		return ExecuteResult{}, err
	}
	if s.Client == nil {
		return ExecuteResult{}, refuse("unavailable", "The source build service is not configured on this computer.")
	}
	entrySignedJSON = strings.TrimSpace(entrySignedJSON)
	if len(entrySignedJSON) == 0 || len(entrySignedJSON) > 1<<20 || entrySignedJSON[0] != '{' || !json.Valid([]byte(entrySignedJSON)) {
		return ExecuteResult{}, userError("Choose a signed entry file to bind.")
	}
	componentBase64 = strings.TrimSpace(componentBase64)
	if componentBase64 == "" || len(componentBase64) > 700<<20 {
		return ExecuteResult{}, userError("Choose the matching signed component archive.")
	}
	var startup json.RawMessage
	if len(startupJSON) > 0 {
		raw := strings.TrimSpace(startupJSON[0])
		if raw != "" {
			if record.Request.Target != TargetDesktop {
				return ExecuteResult{}, userError("Startup proof applies only to a desktop build.")
			}
			if len(raw) > 1<<20 || raw[0] != '{' || !json.Valid([]byte(raw)) {
				return ExecuteResult{}, userError("Choose the matching startup proof from the reviewed release files.")
			}
			startup = json.RawMessage(raw)
		}
	}
	receipt, err := s.Client.Bind(ctx, BindRequest{
		Scenario: record.Request.Scenario, Version: record.Request.Version,
		Repository: record.Request.Repository, Branch: record.Request.Branch, Tag: record.Request.Tag,
		Commit: record.Request.Commit, Target: record.Request.Target, Platform: record.Request.Platform,
		ExecutionReviewSHA256: record.ReviewSHA256,
		EntrySigned:           json.RawMessage(entrySignedJSON), ComponentArchiveB64: componentBase64,
		Startup: startup,
	})
	if err != nil {
		return ExecuteResult{}, err
	}
	return s.completeReceipt(ctx, record, receipt)
}

func (s *Service) completeReceipt(ctx context.Context, record reviewRecord, receipt Receipt) (ExecuteResult, error) {
	result := ExecuteResult{
		Status: receipt.Status, Reference: receipt.Repository.Reference,
		Artifact: receipt.Artifact, Isolation: isolationReceiptLabel(receipt.Isolation),
		Outstanding: append([]string(nil), receipt.Outstanding...), Trust: record.Trust,
		Requirements: cloneRequirements(record.Requirements),
	}
	result.Reference.Commit = receipt.Repository.Commit
	result.AppID = strings.TrimSpace(receipt.Artifact.App.ID)
	if result.AppID == "" {
		result.AppID = strings.TrimSpace(receipt.Scenario)
	}
	result.AppName = result.AppID
	result.Version = strings.TrimSpace(receipt.Version)
	if result.Version == "" {
		result.Version = strings.TrimSpace(receipt.Artifact.App.Version)
	}
	result.Guidance = guidanceFor(receipt)
	if receipt.Status != StatusArtifactVerified || !receipt.Artifact.Signed || receipt.Artifact.EntryName != entryFile {
		return result, nil
	}
	if s.Packages == nil {
		return ExecuteResult{}, refuse("unavailable", "The verified package store is not configured on this computer.")
	}
	stage, err := s.fetchVerifiedStage(ctx, record, receipt)
	if err != nil {
		return ExecuteResult{}, err
	}
	stageDir, err := s.Packages.Prepare(ctx, stage)
	if err != nil {
		return ExecuteResult{}, err
	}
	packageHandle, err := opaqueID("gitpkg-")
	if err != nil {
		return ExecuteResult{}, refuse("unavailable", "The verified package could not be kept on this computer.")
	}
	now := s.now()
	actorSource, actorSubject := actorOf(ctx)
	startupSHA := ""
	if len(stage.Startup) > 0 {
		startupSHA = hashBytes(stage.Startup)
	}
	if err := s.savePackage(ctx, packageRecord{
		Handle: packageHandle, AppID: result.AppID, Version: result.Version,
		ReviewSHA256: record.ReviewSHA256,
		ArtifactSHA:  receipt.Artifact.SHA256, ArtifactSize: receipt.Artifact.SizeBytes,
		EntryName: receipt.Artifact.EntryName, EntrySHA256: receipt.Artifact.EntrySHA256,
		StartupProof: stage.StartupProof, StartupSHA256: startupSHA,
		StageDir: stageDir, CreatedAt: now.UTC().Format(time.RFC3339),
		ExpiresAt:   now.Add(s.PackageTTL).UTC().Format(time.RFC3339),
		ActorSource: actorSource, ActorSubject: actorSubject,
	}); err != nil {
		return ExecuteResult{}, refuse("unavailable", "The verified package could not be kept on this computer.")
	}
	result.PackageHandle = packageHandle
	return result, nil
}

func (s *Service) PlanSource(ctx context.Context, target, packageHandle string) (PlanResult, error) {
	if err := localOnly(target); err != nil {
		return PlanResult{}, err
	}
	record, err := s.loadPackage(ctx, strings.TrimSpace(packageHandle))
	if err != nil {
		return PlanResult{}, err
	}
	if s.Planner == nil {
		return PlanResult{}, refuse("unavailable", "The library planner is not available on this computer.")
	}
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{
		AppId: record.AppID, Source: record.StageDir,
	}}}
	plan, err := s.Planner.PlanChange(ctx, []*libraryv1.Wish{wish})
	if err != nil {
		return PlanResult{}, err
	}
	if plan == nil || strings.TrimSpace(plan.GetPlanId()) == "" {
		return PlanResult{}, refuse("failed_precondition", "The library could not prepare a plan for this package.")
	}
	sum := sha256.Sum256([]byte(record.StageDir))
	return PlanResult{
		PlanID: plan.GetPlanId(), AppID: record.AppID, AppName: record.AppID,
		Version: record.Version, SourceFingerprint: hex.EncodeToString(sum[:]),
	}, nil
}

func (s *Service) producerRequest(request InspectRequest) (ProducerRequest, string, error) {
	target := strings.TrimSpace(request.Target)
	if target == "" {
		target = "local"
	}
	if target != "local" {
		return ProducerRequest{}, "", refuse("failed_precondition", "Source builds run only on the computer you are using.")
	}
	kind := strings.ToLower(strings.TrimSpace(request.RepositoryKind))
	if kind == "" {
		kind = RepositoryOfficial
	}
	repository := strings.TrimSpace(request.Repository)
	switch kind {
	case RepositoryOfficial:
		// The official repository is server-owned. A browser cannot replace it.
		repository = OfficialRepository
	case RepositoryPersonal:
		if repository == "" {
			return ProducerRequest{}, "", userError("Enter the repository to build from.")
		}
	default:
		return ProducerRequest{}, "", userError("Choose the official repository or a personal repository.")
	}
	branch, tag, commit := strings.TrimSpace(request.Branch), strings.TrimSpace(request.Tag), strings.TrimSpace(request.Commit)
	if countNonEmpty(branch, tag, commit) > 1 {
		return ProducerRequest{}, "", userError("Choose one of branch, tag or exact commit, not more than one.")
	}
	if commit != "" && !fullCommit(commit) {
		return ProducerRequest{}, "", userError("Enter the full lowercase 40- or 64-character Git commit ID.")
	}
	scenario := strings.TrimSpace(request.Scenario)
	version := strings.TrimSpace(request.Version)
	if scenario == "" {
		return ProducerRequest{}, "", userError("Enter the scenario ID.")
	}
	if version != "" && !exactVersion(version) {
		return ProducerRequest{}, "", userError("Enter an exact semantic version, or leave it blank to use the pinned scenario manifest.")
	}
	buildTarget := strings.ToLower(strings.TrimSpace(request.BuildTarget))
	if buildTarget == "" {
		buildTarget = TargetPackage
	}
	platform := strings.ToLower(strings.TrimSpace(request.Platform))
	if buildTarget != TargetPackage && buildTarget != TargetDesktop {
		return ProducerRequest{}, "", userError("Choose the package or desktop target.")
	}
	if buildTarget == TargetPackage && platform != "" {
		return ProducerRequest{}, "", userError("A platform is only needed for a desktop build.")
	}
	producer := ProducerRequest{
		Scenario: scenario, Version: version, Repository: repository,
		Branch: branch, Tag: tag, Commit: commit, Target: buildTarget, Platform: platform,
	}
	return producer, kind, nil
}

func fullCommit(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	return strings.Trim(value, "0123456789abcdef") == ""
}

var exactVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func exactVersion(value string) bool {
	return value != "" && len(value) <= 64 && exactVersionPattern.MatchString(value)
}

func countNonEmpty(values ...string) int {
	count := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			count++
		}
	}
	return count
}

func localOnly(target string) error {
	target = strings.TrimSpace(target)
	if target != "" && target != "local" {
		return refuse("failed_precondition", "Source builds run only on this computer.")
	}
	return nil
}

func guidanceFor(receipt Receipt) string {
	switch receipt.Status {
	case StatusArtifactVerified:
		return "The package is signed and verified. Review the installation before anything changes."
	case StatusStagedNeedsReleaseSigning:
		return "The package was built, but it is not signed. Nothing can be installed until the release owner binds a separately signed matching release."
	case StatusCandidateValidated:
		return "The desktop candidate was built, but it is not verified and signed. Nothing can be installed until the release owner binds a matching signed release and startup proof."
	default:
		return "The source build did not return a verified signed package. Nothing was installed."
	}
}

func trustLabel(plan Plan) string {
	if plan.Target == TargetDesktop && plan.RequiresStartupProof {
		return "signed release package and native startup proof required"
	}
	return "signed release package required"
}

func isolationLabel(requirements []Requirement) string {
	for _, requirement := range requirements {
		if requirement.ID == "workspace-sandbox" {
			if requirement.Satisfied {
				return "workspace-sandbox protected"
			}
			return "workspace-sandbox protected (unavailable)"
		}
	}
	return "workspace-sandbox protected"
}

func isolationReceiptLabel(isolation Isolation) string {
	parts := []string{}
	if isolation.Kind != "" {
		parts = append(parts, isolation.Kind)
	}
	if isolation.Level != "" {
		parts = append(parts, isolation.Level)
	}
	if len(isolation.Enforcements) > 0 {
		parts = append(parts, strings.Join(isolation.Enforcements, ", "))
	}
	if len(parts) == 0 {
		return "protected isolation required"
	}
	return strings.Join(parts, " · ")
}

func cloneRequirements(in []Requirement) []Requirement {
	return append([]Requirement(nil), in...)
}
