package host

import (
	"context"
	"fmt"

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
