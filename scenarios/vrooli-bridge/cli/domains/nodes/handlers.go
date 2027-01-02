package nodes

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/proto"
	"vrooli-bridge/cli/internal/session"
)

// handlers bundles the closure over *cliapp.ScenarioApp so each RunCtx-func has
// typed access to the API client without re-resolving it. The owner JWT rides
// the configured token source (set it via `configure token` or $VROOLI_BRIDGE_API_TOKEN).
type handlers struct {
	core   *cliapp.ScenarioApp
	client registryconnect.NodeRegistryServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := session.NewConnectHTTPClient(core)
	return &handlers{
		core:   core,
		client: registryconnect.NewNodeRegistryServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) register(ctx cliapp.RunContext) error {
	resp, err := h.client.RegisterNode(context.Background(), connect.NewRequest(&registryv1.RegisterNodeRequest{
		Name:         ctx.Flag("name"),
		Kind:         nodeKind(ctx.Flag("kind")),
		Os:           ctx.Flag("os"),
		Arch:         ctx.Flag("arch"),
		Endpoint:     ctx.Flag("endpoint"),
		Capabilities: splitCSV(ctx.Flag("capabilities")),
		Scopes:       splitCSV(ctx.Flag("scopes")),
	}))
	if err != nil {
		return cliapp.WrapAPIError("register node (set a token via `configure token` or $VROOLI_BRIDGE_API_TOKEN if unauthenticated)", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Node == nil {
		return fmt.Errorf("server returned no node")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Registered node %s.", resp.Msg.Node.Id)},
		Changes: []string{formatNode(resp.Msg.Node)},
		NextCommand: []string{
			fmt.Sprintf("`nodes get %s` — show this node", resp.Msg.Node.Id),
			"`nodes list` — show the fleet",
		},
	})
}

func nodeKind(raw string) registryv1.NodeKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ssh":
		return registryv1.NodeKind_NODE_KIND_SSH
	case "attached":
		return registryv1.NodeKind_NODE_KIND_ATTACHED
	case "control_plane", "control-plane":
		return registryv1.NodeKind_NODE_KIND_CONTROL_PLANE
	case "":
		return registryv1.NodeKind_NODE_KIND_UNSPECIFIED
	default:
		return registryv1.NodeKind_NODE_KIND_AGENT
	}
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	resp, err := h.client.ListNodes(context.Background(), connect.NewRequest(&registryv1.ListNodesRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list nodes", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no nodes response")
	}
	results := make([]string, 0, len(resp.Msg.Nodes))
	for _, n := range resp.Msg.Nodes {
		results = append(results, formatNode(n))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d node(s) in the fleet.", len(resp.Msg.Nodes))},
		ResultsHeading: "Nodes",
		Results:        results,
		RetrievalHints: []string{
			"`nodes get <id>` — show a single node",
			"`nodes register --name <n> --os <os> --arch <arch>` — add a node",
		},
	})
}

func (h *handlers) get(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := h.client.GetNode(context.Background(), connect.NewRequest(&registryv1.GetNodeRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("get node %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Node == nil {
		return fmt.Errorf("server returned no node")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Fetched node %s.", resp.Msg.Node.Id)},
		ResultsHeading: "Node",
		Results:        []string{formatNode(resp.Msg.Node)},
	})
}

func (h *handlers) doctor(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := h.client.GetNodeReadiness(context.Background(), connect.NewRequest(&registryv1.GetNodeRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("diagnose node %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Node == nil {
		return fmt.Errorf("server returned no node readiness")
	}
	n := resp.Msg.Node
	rungs := []struct {
		name, observed, remediation string
		ok                          bool
	}{
		{"registry_record_present", fmt.Sprintf("%t", n.RegistryRecordPresent), "re-register the node with `nodes register`", n.RegistryRecordPresent},
		{"protocol_compatible", fmt.Sprintf("%t", n.ProtocolCompatible), "provision the node with the current Bridge agent", n.ProtocolCompatible},
		{"dispatchable", fmt.Sprintf("%t", n.Dispatchable), "resolve the first failing readiness rung above", n.Dispatchable},
	}
	if n.Kind != registryv1.NodeKind_NODE_KIND_CONTROL_PLANE {
		rungs = append(rungs[:1], append([]struct {
			name, observed, remediation string
			ok                          bool
		}{
			{"heartbeat_fresh", fmt.Sprintf("%t (age=%ds)", n.HeartbeatFresh, n.HeartbeatAgeSeconds), "restart the node agent and verify heartbeats", n.HeartbeatFresh},
			{"channel_held", fmt.Sprintf("%t", n.ChannelHeld), "start the node agent and reconnect its dial-out channel", n.ChannelHeld},
		}, rungs[1:]...)...)
	}
	for _, rung := range rungs {
		if !rung.ok {
			return fmt.Errorf("nodes doctor %s: FAIL rung=%s observed=%s remediation=%s", id, rung.name, rung.observed, rung.remediation)
		}
	}
	return ctx.RenderOperational(cliapp.OperationalReport{
		Status:    []string{fmt.Sprintf("Node %s readiness: PASS", id), formatNode(n)},
		NextSteps: []string{"The node is dispatchable; use `nodes list` for the fleet."},
	})
}

// updated is a node's record with what the flags change.
func updated(node *registryv1.Node, flag func(string) string) *registryv1.UpdateNodeRequest {
	change := &registryv1.UpdateNodeRequest{
		Id: node.GetId(), Name: node.GetName(), Endpoint: node.GetEndpoint(), Capabilities: node.GetCapabilities(),
		Scopes: node.GetScopes(), Revision: node.GetRevision(), Kind: node.GetKind(),
		ExpectedRevision: proto.Int64(node.GetOwnerRevision()), RequestId: rand.Text(),
	}
	for name, field := range map[string]*string{"name": &change.Name, "endpoint": &change.Endpoint, "revision": &change.Revision} {
		if value := flag(name); value != "" {
			*field = value
		}
	}
	for name, field := range map[string]*[]string{"capabilities": &change.Capabilities, "scopes": &change.Scopes} {
		if values := splitCSV(flag(name)); len(values) > 0 {
			*field = values
		}
	}
	if kind := flag("kind"); kind != "" {
		change.Kind = nodeKind(kind)
	}
	return change
}

func (h *handlers) update(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	// The call replaces the record, so what is left out is sent back as it is.
	// Without this a new name alone would take every right away.
	current, err := h.client.GetNode(context.Background(), connect.NewRequest(&registryv1.GetNodeRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("read node %q", id), err, nil)
	}
	resp, err := h.client.UpdateNode(context.Background(), connect.NewRequest(updated(current.Msg.GetNode(), ctx.Flag)))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("update node %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Node == nil {
		return fmt.Errorf("server returned no node")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Updated node %s.", resp.Msg.Node.Id)},
		Changes:     []string{formatNode(resp.Msg.Node)},
		NextCommand: []string{fmt.Sprintf("`nodes get %s` — show this node", resp.Msg.Node.Id)},
	})
}

func (h *handlers) revoke(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := h.client.RevokeNode(context.Background(), connect.NewRequest(&registryv1.RevokeNodeRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("revoke node %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Node == nil {
		return fmt.Errorf("server returned no node")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Revoked node %s — its access is severed.", resp.Msg.Node.Id)},
		Changes:     []string{formatNode(resp.Msg.Node)},
		NextCommand: []string{"`nodes list` — confirm the fleet"},
	})
}

func (h *handlers) remove(ctx cliapp.RunContext) error {
	id := ctx.Positional("id")
	resp, err := h.client.RemoveNode(context.Background(), connect.NewRequest(&registryv1.RemoveNodeRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("remove node %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no remove response")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{fmt.Sprintf("Removed revoked node %s from the fleet.", resp.Msg.RemovedNodeId)}, NextCommand: []string{"`nodes list` — confirm the fleet"}})
}

// splitCSV parses a comma-separated flag value into a trimmed, empty-free slice.
func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// formatNode produces a one-line representation for ListReport / MutationReport.
func formatNode(n *registryv1.Node) string {
	if n == nil {
		return "(nil)"
	}
	created := ""
	if n.CreatedAt != nil {
		created = n.CreatedAt.AsTime().Format(time.RFC3339)
	}
	return fmt.Sprintf("%s — %s [%s kind=%s/%s status=%s online=%t channel=%t heartbeat=%t age=%ds protocol=%t dispatchable=%t rev=%s update=%s scopes=%d created=%s]",
		n.Id, n.Name, n.Os, n.Kind.String(), n.Arch, statusLabel(n.Status), n.Online, n.ChannelHeld, n.HeartbeatFresh, n.HeartbeatAgeSeconds, n.ProtocolCompatible, n.Dispatchable, formatRevision(n.Revision), formatUpdatePath(n), len(n.Scopes), created)
}

// formatUpdatePath says how this node can be brought to a new revision, so a
// node that `provision sync` cannot reach is visible before a sync fails on it.
// "provision" means `provision sync` works; "reonboard(<reason>)" means only
// re-running `onboard connect` can update it. The reason is the agent's own
// stable code, or "working-tree"/"unreported" when Bridge knows better.
func formatUpdatePath(n *registryv1.Node) string {
	if n.GetKind() != registryv1.NodeKind_NODE_KIND_AGENT {
		return "-"
	}
	workingTree := strings.HasSuffix(strings.TrimSpace(n.GetRevision()), "+dirty")
	for _, item := range n.GetCapabilityInventory() {
		if item.GetId() != "bridge-provisioner" {
			continue
		}
		if item.GetState() == sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY {
			return "provision"
		}
		if workingTree {
			return "reonboard(working-tree)"
		}
		if code, _, ok := strings.Cut(item.GetDetail(), ":"); ok && !strings.ContainsAny(code, " `") {
			return "reonboard(" + code + ")"
		}
		return "reonboard(blocked)"
	}
	if workingTree {
		return "reonboard(working-tree)"
	}
	return "reonboard(unreported)"
}

// formatRevision renders a node's provenance revision for a one-line listing,
// shortening a long commit sha but PRESERVING the "+dirty" working-tree marker so
// a dirty node reads loudly as "e767613fca+dirty" — visibly not a pinned node.
func formatRevision(rev string) string {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return "-"
	}
	base, dirty := strings.CutSuffix(rev, "+dirty")
	if len(base) > 12 {
		base = base[:12]
	}
	if dirty {
		return base + "+dirty"
	}
	return base
}

// statusLabel renders the NodeStatus enum as a short lowercase word.
func statusLabel(s registryv1.NodeStatus) string {
	switch s {
	case registryv1.NodeStatus_NODE_STATUS_ONLINE:
		return "online"
	case registryv1.NodeStatus_NODE_STATUS_OFFLINE:
		return "offline"
	case registryv1.NodeStatus_NODE_STATUS_NEEDS_UPDATE:
		return "needs-update"
	case registryv1.NodeStatus_NODE_STATUS_REVOKED:
		return "revoked"
	default:
		return "unknown"
	}
}
