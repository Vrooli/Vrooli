package main

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"
	"web-console/internal/errorcontract"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/shared"
	targetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/targets"
	targetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/targets/targets_v1connect"
)

// targetCatalogRPC is the safe, typed projection of the server-side Bridge
// adapter. It deliberately does not expose the adapter's credential-bearing
// fields or allow clients to choose an arbitrary Bridge endpoint.
type targetCatalogRPC struct {
	server *Server
}

func (h *targetCatalogRPC) List(_ context.Context, _ *connect.Request[targetsv1.ListRequest]) (*connect.Response[targetsv1.ListResponse], error) {
	remote := h.server.remoteTargets()
	state, message, action := remoteCatalogState(remote)
	all := append([]targetConnection{{Target: localTerminalTarget()}}, remote...)
	targets := make([]*sharedv1.Target, 0, len(all))
	for _, target := range all {
		targets = append(targets, targetToProto(target))
	}
	projected := &targetsv1.ListResponse{
		State:   state,
		Targets: targets,
		Message: message,
	}
	setCatalogText(projected, "recovery_action", action)
	return connect.NewResponse(projected), nil
}

func (h *targetCatalogRPC) Get(_ context.Context, req *connect.Request[targetsv1.GetRequest]) (*connect.Response[targetsv1.GetResponse], error) {
	target, ok := h.server.targetByID(strings.TrimSpace(req.Msg.GetId()))
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("target %q not found", req.Msg.GetId()))
	}
	return connect.NewResponse(&targetsv1.GetResponse{Target: targetToProto(target)}), nil
}

func (h *targetCatalogRPC) Doctor(ctx context.Context, req *connect.Request[targetsv1.DoctorRequest]) (*connect.Response[targetsv1.DoctorResponse], error) {
	response, err := h.Get(ctx, connect.NewRequest(&targetsv1.GetRequest{Id: req.Msg.GetId()}))
	if err != nil {
		return nil, err
	}
	target := response.Msg.GetTarget()
	summary := "target is dispatchable"
	if !target.GetDispatchable() {
		summary = targetText(target, "failure_rung")
		if summary == "" {
			summary = "target is not dispatchable"
		}
	}
	return connect.NewResponse(&targetsv1.DoctorResponse{Target: target, Summary: summary}), nil
}

func (s *Server) mountTargetCatalog() {
	path, handler := targetsconnect.NewTargetCatalogServiceHandler(&targetCatalogRPC{server: s}, connect.WithInterceptors(errorcontract.ConnectFailureInterceptor(nil)))
	connectx.RegisterServices(s.router, connectx.ServiceMount{Path: path, Handler: handler})
}

func (s *Server) targetByID(id string) (targetConnection, bool) {
	if id == "local" {
		return targetConnection{Target: localTerminalTarget()}, true
	}
	remote := s.remoteTargets()
	inventory := make([]targetmodel.Target, 0, len(remote))
	for _, target := range remote {
		inventory = append(inventory, target.Target)
	}
	selection := targetmodel.SelectByID(targetmodel.Inventory{Targets: inventory}, id)
	if !selection.Found || selection.Target.ID != id {
		return targetConnection{}, false
	}
	// Selection decides which target; the connection carries how to reach it.
	// Returning the bare Target dropped the Bridge URL and owner credential, so
	// every remote session opened with no Authorization header (Bridge 401) and
	// every remote install failed with "Bridge URL is not configured".
	for _, connection := range remote {
		if connection.ID == id {
			connection.Target = selection.Target
			return connection, true
		}
	}
	return targetConnection{Target: selection.Target}, true
}

func localTerminalTarget() targetmodel.Target {
	return targetmodel.Target{
		ID: "local", Ramp: "local", Label: "This machine", Platform: "local",
		OS: runtime.GOOS, Architecture: runtime.GOARCH, DeviceKind: "local",
		Available: true, Mode: "dispatchable", SurvivesRestart: true,
		Transport:          targetmodel.Transport{Kind: targetmodel.TransportLocal, ID: "local", Available: true},
		Health:             targetmodel.TargetHealth{Status: "LOCAL"},
		Readiness:          append([]targetmodel.ReadinessCheck{{Identity: "local_process", Label: "Web Console process", Passed: true, State: targetmodel.ReadinessReady, Detail: "This machine is available to the Web Console"}}, localCapabilityFacts()...),
		OperationReadiness: targetmodel.EvaluateOperations(targetmodel.Target{ID: "local", Platform: "local", OS: runtime.GOOS, Architecture: runtime.GOARCH, DeviceKind: "local", Available: true, Mode: "dispatchable", SurvivesRestart: true, Transport: targetmodel.Transport{Kind: targetmodel.TransportLocal, ID: "local", Available: true}}, time.Now().UTC()),
	}
}

func localCapabilityFacts() []targetmodel.ReadinessCheck {
	observations := capabilityprobe.Probe(context.Background(), capabilityprobe.AITools)
	result := make([]targetmodel.ReadinessCheck, 0, len(observations))
	for _, item := range observations {
		fact := targetmodel.CapabilityReadinessCheck(item.ID, item.Label, targetmodel.ReadinessState(item.State), item.Detail, capabilityRecovery(item.State))
		fact.Version = item.Version
		result = append(result, fact)
	}
	return result
}

func capabilityRecovery(state capabilityprobe.State) string {
	switch state {
	case capabilityprobe.Missing:
		return "Install this coding agent on the selected machine"
	case capabilityprobe.Unknown:
		// Never tell an operator to "refresh the probe": a node reporting an
		// unknown capability IS reporting, and re-probing repeats the same
		// failing command. The observation's own detail names the cause (a
		// runtime that is not on the service's PATH, a command that hung, a
		// non-zero exit); the action is to repair that on the machine.
		return "This machine reported the agent but could not run it; fix the cause named above on that machine, or reinstall the agent there"
	case capabilityprobe.NotApplicable:
		return "Choose another coding agent or a supported machine"
	default:
		return ""
	}
}

func readinessFactsForNode(node *registryv1.Node) []targetmodel.ReadinessCheck {
	hasSessionGrant := false
	for _, scope := range node.GetScopes() {
		transportScope, ok := scopecatalog.TransportScope("interactive-session:write")
		if ok && (scope == transportScope || scope == "vrooli-bridge:*" || scope == "*:write" || scope == "*") {
			hasSessionGrant = true
			break
		}
	}
	result := []targetmodel.ReadinessCheck{
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessRegistry, node.GetRegistryRecordPresent(), "Bridge registry record is present"),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessHeartbeat, node.GetHeartbeatFresh(), "Node heartbeat is within the freshness window"),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessChannel, node.GetChannelHeld(), "Bridge has a live channel to this node"),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessProtocol, node.GetProtocolCompatible(), "Node and Bridge can speak the same session protocol"),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessDispatch, node.GetDispatchable(), "Web Console may start a session on this node"),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessBridgeScope, hasSessionGrant, grantDetailForScopes(node.GetScopes())),
		targetmodel.ReadinessCheckFor(targetmodel.ReadinessSessionSupport, hasSessionGrant && node.GetKind() == registryv1.NodeKind_NODE_KIND_AGENT, "Interactive sessions require a Bridge agent and the vrooli-bridge:write grant"),
	}
	for _, item := range node.GetCapabilityInventory() {
		state := targetmodel.ReadinessUnknown
		switch item.GetState() {
		case 1:
			state = targetmodel.ReadinessReady
		case 2:
			state = targetmodel.ReadinessMissing
		case 3:
			state = targetmodel.ReadinessNotApplicable
		}
		fact := targetmodel.CapabilityReadinessCheck(item.GetId(), item.GetLabel(), state, item.GetDetail(), capabilityRecoveryString(string(state)))
		fact.Version = item.GetVersion()
		result = append(result, fact)
	}
	return result
}

func capabilityRecoveryString(state string) string {
	return capabilityRecovery(capabilityprobe.State(state))
}

func grantSummaryForScopes(scopes []string) string {
	return scopecatalog.SummarizeScopes(scopes)
}

func grantDetailForScopes(scopes []string) string {
	summary := grantSummaryForScopes(scopes)
	clean := make([]string, 0, len(scopes))
	seen := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		scope = strings.TrimSpace(scope)
		if scope == "" {
			continue
		}
		if _, ok := seen[scope]; ok {
			continue
		}
		seen[scope] = struct{}{}
		clean = append(clean, scope)
	}
	sort.Strings(clean)
	if len(clean) == 0 {
		return summary
	}
	return summary + ". Granted scopes: " + strings.Join(clean, ", ")
}

func targetStateForNode(node *registryv1.Node, dispatchable bool) string {
	if dispatchable {
		return "dispatchable"
	}
	switch node.GetStatus() {
	case registryv1.NodeStatus_NODE_STATUS_NEEDS_UPDATE:
		return "needs-update"
	case registryv1.NodeStatus_NODE_STATUS_OFFLINE:
		return "offline"
	default:
		if !node.GetOnline() || !node.GetHeartbeatFresh() {
			return "offline"
		}
		return "unavailable"
	}
}

func recoveryActionForNode(node *registryv1.Node, failure string) string {
	switch failure {
	case "heartbeat freshness", "live channel":
		return "Reconnect the Bridge agent on this node, then refresh the catalog"
	case "protocol compatibility":
		return "Update the Bridge agent on this node, then refresh the catalog"
	case "dispatchability":
		return "Check this node's Bridge session capability and owner grants"
	default:
		if node.GetKind() != registryv1.NodeKind_NODE_KIND_AGENT {
			return "This node is registered, but it does not host Web Console agent sessions"
		}
		return "Refresh the catalog and inspect Bridge readiness"
	}
}

func remoteCatalogState(targets []targetConnection) (targetsv1.CatalogState, string, string) {
	if len(targets) == 0 {
		return targetsv1.CatalogState_CATALOG_STATE_CONFIGURED_EMPTY,
			"Bridge is connected, but no remote nodes are registered.",
			"Register a node with vrooli-bridge, then refresh this catalog."
	}
	if len(targets) == 1 && !targets[0].Available {
		failure := strings.ToLower(targets[0].Reason)
		switch {
		case strings.Contains(failure, "credential") || strings.Contains(failure, "configured"):
			return targetsv1.CatalogState_CATALOG_STATE_UNCONFIGURED,
				"Remote nodes are not configured for this Web Console.",
				targets[0].NextAction
		case strings.Contains(failure, "registry"):
			return targetsv1.CatalogState_CATALOG_STATE_REGISTRY_ERROR,
				"Bridge is configured, but its node registry could not be read.",
				"Check Bridge health and refresh the catalog."
		case strings.Contains(failure, "no registered"):
			return targetsv1.CatalogState_CATALOG_STATE_CONFIGURED_EMPTY,
				"Bridge is connected, but no remote nodes are registered.",
				"Register a node with vrooli-bridge, then refresh this catalog."
		}
	}
	return targetsv1.CatalogState_CATALOG_STATE_READY,
		"Remote node readiness is shown for every registered node.", ""
}

// NodeCapabilityPrefix marks a node capability that is not a coding agent,
// such as the Bridge provisioning helper. The browser treats "capability:"
// facts as launchable, installable agents, so a node fact under that prefix
// became an "agent" card with an Install button that could never work.
const NodeCapabilityPrefix = "node_capability:"

// NodeHealthPrefix marks a machine-health reading (disk, memory, swap,
// onboarding leftovers, logs). The Bridge agent reports these through its
// capability inventory under ids prefixed "node-health."; the browser shows
// them as a Health section, not as features that are missing.
const NodeHealthPrefix = "node_health:"

const agentHealthIDPrefix = "node-health."

func browserFactKey(identity string) string {
	id, ok := strings.CutPrefix(identity, targetmodel.ReadinessCapabilityPrefix)
	if !ok || isCodingAgent(id) {
		return identity
	}
	if reading, isHealth := strings.CutPrefix(id, agentHealthIDPrefix); isHealth {
		return NodeHealthPrefix + reading
	}
	return NodeCapabilityPrefix + id
}

func isCodingAgent(id string) bool {
	for _, def := range capabilityprobe.AITools {
		if def.ID == id {
			return true
		}
	}
	return false
}

func targetToProto(target targetConnection) *sharedv1.Target {
	facts := make([]*sharedv1.ReadinessFact, 0, len(target.Readiness))
	for _, fact := range target.Readiness {
		facts = append(facts, &sharedv1.ReadinessFact{Key: browserFactKey(fact.Identity), Label: fact.Label, Passed: fact.Passed, Detail: fact.Detail, State: string(fact.State), Version: fact.Version, RecoveryAction: fact.RecoveryAction})
	}
	operations := make([]*sharedv1.OperationReadiness, 0, len(target.OperationReadiness))
	for _, readiness := range target.OperationReadiness {
		item := &sharedv1.OperationReadiness{Operation: readiness.Operation, Ready: readiness.Ready, State: string(readiness.State), ReasonCode: readiness.ReasonCode, Detail: readiness.Detail, RecoveryAction: readiness.RecoveryAction, Source: readiness.Source}
		if !readiness.ObservedAt.IsZero() {
			item.ObservedAt = timestamppb.New(readiness.ObservedAt)
		}
		if !readiness.FreshUntil.IsZero() {
			item.FreshUntil = timestamppb.New(readiness.FreshUntil)
		}
		operations = append(operations, item)
	}
	var lastSeen *timestamppb.Timestamp
	if !target.LastSeenAt.IsZero() {
		lastSeen = timestamppb.New(target.LastSeenAt)
	}
	projected := &sharedv1.Target{
		Id:                 target.ID,
		Kind:               target.DeviceKind,
		Label:              target.Label,
		Os:                 target.OS,
		Arch:               target.Architecture,
		NodeId:             target.NodeID,
		Revision:           target.Revision,
		Status:             target.Health.Status,
		Online:             target.BridgeTrust != nil && target.BridgeTrust.Online,
		LastSeenAt:         lastSeen,
		Readiness:          facts,
		Dispatchable:       target.Available,
		State:              targetProtoState(targetAvailability(target)),
		SurvivesRestart:    target.SurvivesRestart,
		OperationReadiness: operations,
	}
	setTargetText(projected, "failure_rung", target.Reason)
	setTargetText(projected, "recovery_action", target.NextAction)
	return projected
}

func targetAvailability(target targetConnection) string {
	if strings.TrimSpace(target.Mode) != "" {
		return target.Mode
	}
	if target.Available {
		return "dispatchable"
	}
	return "unavailable"
}

func setTargetText(target *sharedv1.Target, name, value string) {
	if target == nil || value == "" {
		return
	}
	field := target.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name))
	if field != nil && field.Kind() == protoreflect.StringKind {
		target.ProtoReflect().Set(field, protoreflect.ValueOfString(value))
	}
}

func targetText(target *sharedv1.Target, name string) string {
	if target == nil {
		return ""
	}
	field := target.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name))
	if field == nil || field.Kind() != protoreflect.StringKind {
		return ""
	}
	return target.ProtoReflect().Get(field).String()
}

func setCatalogText(response *targetsv1.ListResponse, name, value string) {
	if response == nil || value == "" {
		return
	}
	field := response.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name))
	if field != nil && field.Kind() == protoreflect.StringKind {
		response.ProtoReflect().Set(field, protoreflect.ValueOfString(value))
	}
}

func targetProtoState(state string) sharedv1.TargetState {
	switch state {
	case "dispatchable":
		return sharedv1.TargetState_TARGET_STATE_DISPATCHABLE
	case "offline":
		return sharedv1.TargetState_TARGET_STATE_OFFLINE
	case "needs-update":
		return sharedv1.TargetState_TARGET_STATE_NEEDS_UPDATE
	default:
		return sharedv1.TargetState_TARGET_STATE_UNAVAILABLE
	}
}

var _ targetsconnect.TargetCatalogServiceHandler = (*targetCatalogRPC)(nil)
