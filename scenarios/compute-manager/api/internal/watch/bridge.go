package watch

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/platform-go/managedservice"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	grantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
)

// needsUpdate is said of a computer whose Bridge can't tell yet whether it
// could host a watcher.
const needsUpdate = "needs_update"

// callWithin bounds every question to Bridge itself.
const callWithin = 30 * time.Second

// Bridge reaches other computers through Vrooli Bridge. Nothing here opens a
// port or connects to another computer directly.
type Bridge struct{ Client *nodereach.Client }

var _ Reach = Bridge{}

// Computers lists what is joined. This computer is in it, when Bridge knows it.
func (b Bridge) Computers(ctx context.Context) ([]Computer, error) {
	nodes, err := b.Client.List(ctx, callWithin)
	if err != nil {
		return nil, err
	}
	var out []Computer
	for _, n := range nodes {
		switch n.GetKind() {
		case registryv1.NodeKind_NODE_KIND_AGENT, registryv1.NodeKind_NODE_KIND_UNSPECIFIED, registryv1.NodeKind_NODE_KIND_CONTROL_PLANE:
		default:
			// Reached another way, with no agent that could host anything.
			continue
		}
		if n.GetRevokedAt() != nil {
			continue
		}
		why, starts := canHost(n)
		out = append(out, Computer{Node: n.GetId(), Name: n.GetName(), OS: n.GetOs(), Arch: cmp.Or(n.GetBinaryArch(), n.GetArch()),
			This: n.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE, Answering: n.GetOnline(), Refusal: why, WillStartWithoutSignIn: starts})
	}
	return out, nil
}

// canHost says why a computer can't host the watcher, or else whether it must
// first be told to run programs with nobody signed in.
func canHost(n *registryv1.Node) (refusal string, startsWithoutSignIn bool) {
	for _, seen := range n.GetCapabilityInventory() {
		if seen.GetCapability() != managedservice.CapabilityID || seen.GetId() != managedservice.ComputeWatcher {
			continue
		}
		if seen.GetState() == sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY {
			return "", seen.GetDetail() == managedservice.WillStartWithoutSignIn
		}
		return cmp.Or(seen.GetDetail(), string(managedservice.StoreUnknown)), false
	}
	return needsUpdate, false
}

func (b Bridge) companion(ctx context.Context) (companionconnect.CompanionServiceClient, error) {
	base, err := b.Client.ResolveURL(ctx)
	if err != nil {
		return nil, err
	}
	return companionconnect.NewCompanionServiceClient(b.Client.ConnectTransport(ctx, base), base), nil
}

func (b Bridge) Install(ctx context.Context, node string, p Program) error {
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	client, err := b.companion(ctx)
	if err != nil {
		return err
	}
	return started(client.Install(ctx, connect.NewRequest(&companionv1.InstallRequest{NodeId: node, ServiceId: managedservice.ComputeWatcher, ArtifactSourceRef: p.Path})))
}

func (b Bridge) Remove(ctx context.Context, node string) error {
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	client, err := b.companion(ctx)
	if err != nil {
		return err
	}
	return started(client.Remove(ctx, connect.NewRequest(&companionv1.RemoveRequest{NodeId: node, ServiceId: managedservice.ComputeWatcher})))
}

func started(answer *connect.Response[companionv1.CompanionOperation], err error) error {
	if err != nil {
		return err
	}
	if c := condition(answer.Msg); c.Failed {
		return &Refused{Reason: c.Reason, Detail: c.Detail}
	}
	return nil
}

func (b Bridge) Condition(ctx context.Context, node string) (Condition, error) {
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	client, err := b.companion(ctx)
	if err != nil {
		return Condition{}, err
	}
	answer, err := client.Inspect(ctx, connect.NewRequest(&companionv1.InspectRequest{NodeId: node, ServiceId: managedservice.ComputeWatcher}))
	if err != nil {
		return Condition{}, err
	}
	return condition(answer.Msg), nil
}

// sentence is what a person reads about a step the other computer couldn't do.
// The raw answer of its system goes to the log.
func sentence(code string) string {
	switch code {
	case string(managedservice.StartsAfterSignIn):
		return "Programs there start only after somebody signs in, and that couldn't be changed. Run `sudo loginctl enable-linger` with your user name there, then choose it again, or choose another computer"
	case string(managedservice.NeedsFullAccess):
		return "It may only send readings. Allow it to run work first, then choose it again"
	case "program_not_placed", "folder_not_made":
		return "The watcher couldn't be copied there. Check that it has free disk space, then choose it again"
	case "service_not_started", "not_running":
		return "The watcher was copied there but doesn't run. Restart that computer, or choose another"
	case "service_not_removed", "service_still_running", "files_not_removed":
		return "The watcher there couldn't be removed yet. Restart that computer"
	}
	return "That computer couldn't do it (" + strings.ReplaceAll(code, "_", " ") + "). Choose it again, or choose another"
}

func condition(op *companionv1.CompanionOperation) Condition {
	switch op.GetState() {
	case companionv1.CompanionState_COMPANION_STATE_ABSENT, companionv1.CompanionState_COMPANION_STATE_REMOVED:
		return Condition{Gone: true}
	case companionv1.CompanionState_COMPANION_STATE_FAILED, companionv1.CompanionState_COMPANION_STATE_DEGRADED, companionv1.CompanionState_COMPANION_STATE_REVOKED:
		return Condition{Failed: true, Reason: sentence(op.GetReasonCode()), Detail: op.GetReasonCode() + ": " + op.GetRecovery()}
	}
	return Condition{}
}

func (b Bridge) grants(ctx context.Context) (grantconnect.CredentialGrantServiceClient, error) {
	base, err := b.Client.ResolveURL(ctx)
	if err != nil {
		return nil, err
	}
	return grantconnect.NewCredentialGrantServiceClient(b.Client.ConnectTransport(ctx, base), base), nil
}

// Lend asks Bridge to seal the key for that computer. The value never passes
// through here: Bridge reads it from this computer's own store.
func (b Bridge) Lend(ctx context.Context, node, identity, field string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	client, err := b.grants(ctx)
	if err != nil {
		return "", err
	}
	have, err := client.ListGrants(ctx, connect.NewRequest(&grantv1.ListGrantsRequest{NodeId: node}))
	if err != nil {
		return "", err
	}
	for _, grant := range have.Msg.GetGrants() {
		if grant.GetLogicalId() == identity && grant.GetField() == field && grant.GetRevokedAt() == nil {
			// Delivered before and not usable there: the next generation sends the
			// value again.
			_, err := client.RotateAddress(ctx, connect.NewRequest(&grantv1.RotateAddressRequest{LogicalId: identity, Field: field}))
			return grant.GetId(), err
		}
	}
	made, err := client.CreateGrant(ctx, connect.NewRequest(&grantv1.CreateGrantRequest{NodeId: node, LogicalId: identity, Field: field, Class: "user_prompt", Retention: "durable"}))
	if err != nil {
		return "", err
	}
	return made.Msg.GetId(), nil
}

// TakeBack deletes the key from that computer's store. Bridge keeps asking a
// computer that is off.
func (b Bridge) TakeBack(ctx context.Context, grant string) error {
	ctx, cancel := context.WithTimeout(ctx, callWithin)
	defer cancel()
	client, err := b.grants(ctx)
	if err != nil {
		return err
	}
	if _, err = client.RevokeGrant(ctx, connect.NewRequest(&grantv1.RevokeGrantRequest{Id: grant})); err == nil {
		return nil
	}
	// It may have been taken back before the answer was lost.
	have, listErr := client.ListGrants(ctx, connect.NewRequest(&grantv1.ListGrantsRequest{}))
	if listErr != nil || slices.ContainsFunc(have.Msg.GetGrants(), func(g *grantv1.CredentialGrant) bool { return g.GetId() == grant && g.GetRevokedAt() == nil }) {
		return err
	}
	return nil
}

func (b Bridge) Exchange(ctx context.Context, node string, list *watchv1.WatchList) (*watchv1.WatchReport, error) {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	base, err := b.Client.ScenarioURL(ctx, node, row.Scenario)
	if err != nil {
		return nil, err
	}
	answer, err := watchconnect.NewWatchKeeperServiceClient(b.Client.ConnectTransport(ctx, base), base).Exchange(ctx, connect.NewRequest(list))
	if err != nil {
		return nil, err
	}
	return answer.Msg, nil
}
