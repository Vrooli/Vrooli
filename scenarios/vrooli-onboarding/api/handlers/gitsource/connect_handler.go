// Package gitsource serves the app-facing Git source flow over the generated
// Connect contract. It never returns a repository locator or host path.
package gitsource

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	internal "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/gitsource"
)

type connectHandler struct {
	gitsourceconnect.UnimplementedGitSourceServiceHandler
	service *internal.Service
}

func NewConnectHandler(service *internal.Service) gitsourceconnect.GitSourceServiceHandler {
	return &connectHandler{service: service}
}

func (h *connectHandler) InspectGitSource(ctx context.Context, request *connect.Request[gitsourcev1.InspectGitSourceRequest]) (*connect.Response[gitsourcev1.InspectGitSourceResponse], error) {
	message := request.Msg
	kind := "official"
	switch message.GetRepositoryKind() {
	case gitsourcev1.RepositoryKind_REPOSITORY_KIND_PERSONAL:
		kind = "personal"
	case gitsourcev1.RepositoryKind_REPOSITORY_KIND_OFFICIAL, gitsourcev1.RepositoryKind_REPOSITORY_KIND_UNSPECIFIED:
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Choose the official repository or a personal repository."))
	}
	buildTarget := "package"
	switch message.GetBuildTarget() {
	case gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_DESKTOP:
		buildTarget = "desktop"
	case gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_PACKAGE, gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_UNSPECIFIED:
	}
	result, err := h.service.InspectSource(ctx, internal.InspectRequest{
		Target: message.GetTarget(), RepositoryKind: kind, Repository: message.GetRepository(),
		Branch: message.GetBranch(), Tag: message.GetTag(), Commit: message.GetCommit(),
		Scenario: message.GetScenario(), Version: message.GetVersion(),
		BuildTarget: buildTarget, Platform: message.GetPlatform(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&gitsourcev1.InspectGitSourceResponse{
		ReviewHandle: result.ReviewHandle,
		Inspection:   inspectionToProto(result.Inspection),
	}), nil
}

func (h *connectHandler) ExecuteGitSource(ctx context.Context, request *connect.Request[gitsourcev1.ExecuteGitSourceRequest]) (*connect.Response[gitsourcev1.ExecuteGitSourceResponse], error) {
	result, err := h.service.ExecuteSource(ctx, request.Msg.GetTarget(), request.Msg.GetReviewHandle())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(resultToProto(result)), nil
}

func (h *connectHandler) BindGitSource(ctx context.Context, request *connect.Request[gitsourcev1.BindGitSourceRequest]) (*connect.Response[gitsourcev1.ExecuteGitSourceResponse], error) {
	if len(request.Msg.GetStartupJson()) > 1<<20 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Choose a startup proof file that is 1 MB or smaller."))
	}
	result, err := h.service.BindSource(ctx, request.Msg.GetTarget(), request.Msg.GetReviewHandle(), request.Msg.GetEntrySignedJson(), request.Msg.GetComponentArchiveBase64(), request.Msg.GetStartupJson())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(resultToProto(result)), nil
}

func resultToProto(result internal.ExecuteResult) *gitsourcev1.ExecuteGitSourceResponse {
	return &gitsourcev1.ExecuteGitSourceResponse{
		Status: result.Status, PackageHandle: result.PackageHandle, AppId: result.AppID,
		AppName: result.AppName, Version: result.Version, Reference: referenceToProto(result.Reference),
		Artifact: artifactToProto(result.Artifact), Isolation: result.Isolation,
		Outstanding: append([]string(nil), result.Outstanding...), Trust: result.Trust,
		Guidance: result.Guidance, Requirements: requirementsToProto(result.Requirements),
	}
}

func (h *connectHandler) PlanGitSource(ctx context.Context, request *connect.Request[gitsourcev1.PlanGitSourceRequest]) (*connect.Response[gitsourcev1.PlanGitSourceResponse], error) {
	result, err := h.service.PlanSource(ctx, request.Msg.GetTarget(), request.Msg.GetPackageHandle())
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&gitsourcev1.PlanGitSourceResponse{
		PlanId: result.PlanID, AppId: result.AppID, AppName: result.AppName,
		Version: result.Version, SourceFingerprint: result.SourceFingerprint,
	}), nil
}

func inspectionToProto(view internal.InspectionView) *gitsourcev1.GitSourceInspection {
	return &gitsourcev1.GitSourceInspection{
		RepositoryKind: repositoryKindToProto(view.RepositoryKind),
		Reference:      referenceToProto(view.Reference),
		SourceSnapshot: view.Source.Snapshot, ContentManifestSha256: view.Source.ContentManifestSHA256,
		ScenarioTreeSha256: view.Source.ScenarioTreeSHA256, ScenarioRoot: view.Source.ScenarioRoot,
		FileCount: int32(view.Source.FileCount), ScenarioVersion: view.Source.ScenarioVersion,
		BuildTarget: view.Plan.Target, Platform: view.Plan.Platform, Os: view.Plan.OS, Arch: view.Plan.Arch,
		Builder: view.Plan.Builder, Packaging: view.Plan.Packaging, Signing: view.Plan.Signing,
		RequiresStartupProof: view.Plan.RequiresStartupProof, Trust: view.Trust, Isolation: view.Isolation,
		Requirements: requirementsToProto(view.Requirements),
	}
}

func referenceToProto(reference internal.Reference) *gitsourcev1.GitSourceReference {
	return &gitsourcev1.GitSourceReference{Kind: referenceKindToProto(reference.Kind), Name: reference.Name, Commit: reference.Commit}
}

func referenceKindToProto(kind string) gitsourcev1.ReferenceKind {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "default":
		return gitsourcev1.ReferenceKind_REFERENCE_KIND_DEFAULT
	case "branch":
		return gitsourcev1.ReferenceKind_REFERENCE_KIND_BRANCH
	case "tag":
		return gitsourcev1.ReferenceKind_REFERENCE_KIND_TAG
	case "commit":
		return gitsourcev1.ReferenceKind_REFERENCE_KIND_COMMIT
	default:
		return gitsourcev1.ReferenceKind_REFERENCE_KIND_UNSPECIFIED
	}
}

func repositoryKindToProto(kind string) gitsourcev1.RepositoryKind {
	if kind == internal.RepositoryPersonal {
		return gitsourcev1.RepositoryKind_REPOSITORY_KIND_PERSONAL
	}
	if kind == internal.RepositoryOfficial {
		return gitsourcev1.RepositoryKind_REPOSITORY_KIND_OFFICIAL
	}
	return gitsourcev1.RepositoryKind_REPOSITORY_KIND_UNSPECIFIED
}

func requirementsToProto(requirements []internal.Requirement) []*gitsourcev1.GitSourceRequirement {
	result := make([]*gitsourcev1.GitSourceRequirement, 0, len(requirements))
	for _, requirement := range requirements {
		result = append(result, &gitsourcev1.GitSourceRequirement{Id: requirement.ID, Satisfied: requirement.Satisfied, Detail: requirement.Detail})
	}
	return result
}

func artifactToProto(artifact internal.Artifact) *gitsourcev1.GitSourceArtifact {
	return &gitsourcev1.GitSourceArtifact{
		Kind: artifact.Kind, Name: artifact.Name, Sha256: artifact.SHA256, SizeBytes: artifact.SizeBytes,
		EntryName: artifact.EntryName, EntrySha256: artifact.EntrySHA256, Signed: artifact.Signed,
		AppId: artifact.App.ID, AppVersion: artifact.App.Version, AppOs: artifact.App.OS,
		AppArch: artifact.App.Arch, AppSha256: artifact.App.SHA256, AppTreeSha256: artifact.App.TreeSHA256,
		AppSizeBytes: artifact.App.SizeBytes, StartupProof: artifact.App.StartupProof,
	}
}

func asConnect(err error) error {
	if err == nil {
		return nil
	}
	var already *connect.Error
	if errors.As(err, &already) {
		return err
	}
	var refusal *internal.Error
	if errors.As(err, &refusal) {
		code := connect.CodeFailedPrecondition
		switch refusal.Code {
		case "invalid_argument":
			code = connect.CodeInvalidArgument
		case "permission_denied":
			code = connect.CodePermissionDenied
		case "aborted":
			code = connect.CodeAborted
		case "unavailable":
			code = connect.CodeUnavailable
		}
		connectErr := connect.NewError(code, errors.New(refusal.Error()))
		if len(refusal.Prerequisites) > 0 {
			connectErr.Meta().Set("Vrooli-Source-Prerequisites", strings.Join(refusal.Prerequisites, "|"))
		}
		return connectErr
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

// Keep the library import visible in this package's contract tests.
var _ = libraryv1.AddApp{}
