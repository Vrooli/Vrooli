package host

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	hostv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"google.golang.org/protobuf/types/known/structpb"
)

type connectHandler struct {
	hostv1connect.UnimplementedHostServiceHandler
	service host.Service
}

func NewConnectHandler(service host.Service) hostv1connect.HostServiceHandler {
	return &connectHandler{service: service}
}

func (h *connectHandler) ListHostRequirements(ctx context.Context, req *connect.Request[hostv1.ListHostRequirementsRequest]) (*connect.Response[hostv1.ListHostRequirementsResponse], error) {
	tools, safeguards, err := h.service.ListRequirements(ctx, req.Msg.GetTarget())
	if err != nil {
		if problem := module.CatalogError(err); problem != nil {
			return nil, problem
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list host requirements: %w", err))
	}
	answer := &hostv1.ListHostRequirementsResponse{Tools: requirementsToProto(tools), Safeguards: requirementsToProto(safeguards)}
	if h.service.ThisComputer != nil {
		answer.Computer = h.service.ThisComputer()
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) ListHostCatalog(ctx context.Context, req *connect.Request[hostv1.ListHostCatalogRequest]) (*connect.Response[hostv1.ListHostCatalogResponse], error) {
	items, note, err := h.service.ListCatalog(ctx, req.Msg.GetTarget(), req.Msg.GetQuery())
	if err != nil {
		if problem := module.CatalogError(err); problem != nil {
			return nil, problem
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("list host catalog: %w", err))
	}
	answer := &hostv1.ListHostCatalogResponse{Items: catalogItemsToProto(items), CatalogNote: note}
	if h.service.ThisComputer != nil {
		answer.Computer = h.service.ThisComputer()
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) PlanPortableMedia(ctx context.Context, req *connect.Request[hostv1.PlanPortableMediaRequest]) (*connect.Response[hostv1.PlanPortableMediaResponse], error) {
	operation, source, err := portableRequestDomain(req.Msg.GetOperation(), req.Msg.GetSource(), req.Msg.GetArchivePath())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	plan, current, err := h.service.PortablePlan(ctx, req.Msg.GetTarget(), operation, source)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&hostv1.PlanPortableMediaResponse{Plan: portablePlanToProto(plan), Current: portableStatusToProto(current)}), nil
}

func (h *connectHandler) ApplyPortableMedia(ctx context.Context, req *connect.Request[hostv1.ApplyPortableMediaRequest]) (*connect.Response[hostv1.ApplyPortableMediaResponse], error) {
	operation, source, err := portableRequestDomain(req.Msg.GetOperation(), req.Msg.GetSource(), req.Msg.GetArchivePath())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	status, current, err := h.service.PortableApply(ctx, req.Msg.GetTarget(), operation, source, req.Msg.GetReviewSha256(), req.Msg.GetApprove())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&hostv1.ApplyPortableMediaResponse{Status: status, Current: portableStatusToProto(current)}), nil
}

func (h *connectHandler) RecheckPortableMedia(ctx context.Context, req *connect.Request[hostv1.RecheckPortableMediaRequest]) (*connect.Response[hostv1.RecheckPortableMediaResponse], error) {
	current, err := h.service.PortableRecheck(ctx, req.Msg.GetTarget())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&hostv1.RecheckPortableMediaResponse{Current: portableStatusToProto(current)}), nil
}

func (h *connectHandler) PlanAccountTool(ctx context.Context, req *connect.Request[hostv1.PlanAccountToolRequest]) (*connect.Response[hostv1.PlanAccountToolResponse], error) {
	plan, err := h.service.AccountToolReview(ctx, req.Msg.GetTarget(), req.Msg.GetName())
	if err != nil {
		return nil, accountToolConnectError(err)
	}
	return connect.NewResponse(&hostv1.PlanAccountToolResponse{Plan: accountToolPlanToProto(plan)}), nil
}

func (h *connectHandler) ApplyAccountTool(ctx context.Context, req *connect.Request[hostv1.ApplyAccountToolRequest]) (*connect.Response[hostv1.ApplyAccountToolResponse], error) {
	current, err := h.service.AccountToolApply(ctx, req.Msg.GetTarget(), req.Msg.GetName(), req.Msg.GetReviewSha256(), req.Msg.GetApprove())
	if err != nil {
		return nil, accountToolConnectError(err)
	}
	return connect.NewResponse(&hostv1.ApplyAccountToolResponse{Current: accountToolPlanToProto(current)}), nil
}

func accountToolConnectError(err error) error {
	if code := connect.CodeOf(err); code != connect.CodeUnknown {
		return err
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func accountToolPlanToProto(value host.AccountToolPlan) *hostv1.AccountToolPlan {
	return &hostv1.AccountToolPlan{
		Name: value.Name, Version: value.Version, Action: value.Action,
		Sha256: value.SHA256, ReviewSha256: value.ReviewSHA256, Reason: value.Reason,
		DownloadBytes: value.DownloadBytes, InstalledBytes: value.InstalledBytes,
		RequiredBytes: value.RequiredBytes,
	}
}

func catalogItemsToProto(items []host.CatalogItem) []*hostv1.HostCatalogItem {
	result := make([]*hostv1.HostCatalogItem, 0, len(items))
	for _, item := range items {
		result = append(result, &hostv1.HostCatalogItem{
			Id: item.ID, Kind: catalogKind(item.Kind), Name: item.Name,
			PlainName: item.PlainName, PlainLine: item.PlainLine, Description: item.Description,
			Reason: item.Reason, Notes: item.Notes, Required: item.Required, Selected: item.Selected,
			State: catalogState(item.State), StateDetail: item.StateDetail, Remediation: item.Remediation,
			Risk: item.Risk, Privilege: item.Privilege, Bundling: item.Bundling, Platforms: item.Platforms,
			CostKnown: item.CostKnown, DownloadBytes: item.DownloadBytes, InstallBytes: item.InstallBytes,
			CostNote: item.CostNote, Operations: catalogOperations(item.Operations),
			Actionability: item.Actionability, Source: item.Source,
			ConfigSchema: structValue(item.ConfigSchema), Config: structValue(item.Config),
		})
	}
	return result
}

func catalogKind(value string) hostv1.HostCatalogKind {
	switch value {
	case "tool":
		return hostv1.HostCatalogKind_HOST_CATALOG_KIND_TOOL
	case "resource":
		return hostv1.HostCatalogKind_HOST_CATALOG_KIND_RESOURCE
	case "safeguard":
		return hostv1.HostCatalogKind_HOST_CATALOG_KIND_SAFEGUARD
	default:
		return hostv1.HostCatalogKind_HOST_CATALOG_KIND_UNSPECIFIED
	}
}

func catalogState(value string) hostv1.HostCatalogState {
	switch value {
	case "ready":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_READY
	case "missing":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_MISSING
	case "deferred":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_DEFERRED
	case "not_applicable":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_NOT_APPLICABLE
	case "unsupported":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_UNSUPPORTED
	case "permission_denied":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_PERMISSION_DENIED
	case "content_mismatch":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_CONTENT_MISMATCH
	case "not_known":
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_NOT_KNOWN
	default:
		return hostv1.HostCatalogState_HOST_CATALOG_STATE_UNSPECIFIED
	}
}

func catalogOperations(values []string) []hostv1.HostCatalogOperation {
	result := make([]hostv1.HostCatalogOperation, 0, len(values))
	for _, value := range values {
		switch value {
		case "portable_media":
			result = append(result, hostv1.HostCatalogOperation_HOST_CATALOG_OPERATION_PORTABLE_MEDIA)
		case "safeguard_config":
			result = append(result, hostv1.HostCatalogOperation_HOST_CATALOG_OPERATION_SAFEGUARD_CONFIG)
		case "account_tool":
			result = append(result, hostv1.HostCatalogOperation_HOST_CATALOG_OPERATION_ACCOUNT_TOOL)
		}
	}
	return result
}

func portableRequestDomain(operation hostv1.PortableMediaOperation, source hostv1.PortableMediaSource, archivePath string) (string, host.PortableSource, error) {
	switch operation {
	case hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_UNSPECIFIED, hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_INSTALL:
		converted, err := portableSourceDomain(source, archivePath)
		if err != nil {
			return "", host.PortableSource{}, err
		}
		return "install", converted, nil
	case hostv1.PortableMediaOperation_PORTABLE_MEDIA_OPERATION_REMOVE:
		if source != hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_UNSPECIFIED || strings.TrimSpace(archivePath) != "" {
			return "", host.PortableSource{}, fmt.Errorf("removal takes no source or archive path")
		}
		return "remove", host.PortableSource{}, nil
	default:
		return "", host.PortableSource{}, fmt.Errorf("choose install or remove")
	}
}

func portableSourceDomain(value hostv1.PortableMediaSource, archivePath string) (host.PortableSource, error) {
	switch value {
	case hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_UNSPECIFIED, hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_PINNED:
		return host.PortableSource{Kind: "pinned"}, nil
	case hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE:
		if strings.TrimSpace(archivePath) == "" {
			return host.PortableSource{}, fmt.Errorf("choose the exact local archive file")
		}
		return host.PortableSource{Kind: "local_archive", Path: archivePath}, nil
	default:
		return host.PortableSource{}, fmt.Errorf("choose the pinned release or an exact local archive")
	}
}

func portableSourceProto(value string) hostv1.PortableMediaSource {
	switch value {
	case "local_archive":
		return hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE
	case "pinned":
		return hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_PINNED
	default:
		return hostv1.PortableMediaSource_PORTABLE_MEDIA_SOURCE_UNSPECIFIED
	}
}

func portableStatusToProto(value host.PortableStatus) *hostv1.PortableMediaStatus {
	return &hostv1.PortableMediaStatus{
		Status: value.Status, Detail: value.Detail, Remediation: value.Remediation,
		FfmpegReady: value.FFmpegReady, FfprobeReady: value.FFprobeReady,
		FfmpegVersion: value.FFmpegVersion, FfprobeVersion: value.FFprobeVersion,
		InstallDir: value.InstallDir, License: value.License,
		SystemChanges: value.SystemChanges, PathChanges: value.PathChanges,
	}
}

func portablePlanToProto(value host.PortablePlan) *hostv1.PortableMediaPlan {
	return &hostv1.PortableMediaPlan{
		ReviewSha256: value.ReviewSHA256, Action: value.Action,
		Source: portableSourceProto(value.Source), Version: value.Version,
		ArchiveSha256: value.ArchiveSHA256, License: value.License,
		DownloadBytes: value.DownloadBytes, InstallBytes: value.InstallBytes,
		CostKnown: value.CostKnown, InstallDir: value.InstallDir, Files: value.Files,
		Summary: value.Summary, Risk: value.Risk, Privilege: value.Privilege,
		SystemChanges: value.SystemChanges, PathChanges: value.PathChanges,
		NetworkRequired: value.NetworkRequired, BlockedReason: value.BlockedReason,
		SourceNote: value.SourceNote,
	}
}

func (h *connectHandler) PatchHostSafeguardConfig(ctx context.Context, req *connect.Request[hostv1.PatchHostSafeguardConfigRequest]) (*connect.Response[hostv1.PatchHostSafeguardConfigResponse], error) {
	value := any(nil)
	if req.Msg.GetValue() != nil {
		value = req.Msg.GetValue().AsInterface()
	}
	if err := h.service.PatchSafeguardConfig(ctx, req.Msg.GetTarget(), req.Msg.GetSafeguardName(), req.Msg.GetConfigKey(), value); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&hostv1.PatchHostSafeguardConfigResponse{Status: "committed"}), nil
}

func (h *connectHandler) SetNotificationRecipient(ctx context.Context, req *connect.Request[hostv1.SetNotificationRecipientRequest]) (*connect.Response[hostv1.SetNotificationRecipientResponse], error) {
	if err := h.service.SetRecipient(ctx, req.Msg.GetTarget(), req.Msg.GetSubject()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&hostv1.SetNotificationRecipientResponse{Status: "committed"}), nil
}

func requirementsToProto(items []host.Requirement) []*hostv1.HostRequirement {
	result := make([]*hostv1.HostRequirement, 0, len(items))
	for _, item := range items {
		result = append(result, &hostv1.HostRequirement{Name: item.Name, Required: item.Required, Reason: item.Reason, Notes: item.Notes, Description: item.Description, PlainName: item.PlainName, PlainLine: item.PlainLine, Risk: item.Risk, Privilege: item.Privilege, Bundling: item.Bundling, Platforms: item.Platforms, Commands: item.Commands, ConfigSchema: structValue(item.ConfigSchema), Config: structValue(item.Config), Status: item.Status, Disposition: disposition(item.Disposition), Detail: item.Detail, Remediation: item.Remediation})
	}
	return result
}

func structValue(values map[string]any) *structpb.Struct {
	if len(values) == 0 {
		return nil
	}
	value, err := structpb.NewStruct(values)
	if err != nil {
		return nil
	}
	return value
}

func disposition(value string) hostv1.SafeguardDisposition {
	switch value {
	case "ready":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_READY
	case "missing":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_MISSING
	case "permission_denied":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_PERMISSION_DENIED
	case "content_mismatch":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_CONTENT_MISMATCH
	case "deferred":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_DEFERRED
	case "unsupported":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_UNSUPPORTED
	case "not_applicable":
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_NOT_APPLICABLE
	default:
		return hostv1.SafeguardDisposition_SAFEGUARD_DISPOSITION_UNSPECIFIED
	}
}
