package control

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/platform-go/hostruntime"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/placement"
)

// FleetReader lists the trusted Vrooli nodes the placement inventory may place
// work on. Bridge owns node identity and reach; this reader only projects the
// durable facts placement needs.
type FleetReader interface {
	Nodes(context.Context) ([]placement.Node, error)
}

func NewBridgeNodeReader(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) FleetReader {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if resolveURL == nil {
		resolveURL = discovery.ResolveScenarioURLDefault
	}
	return &lazyBridgeNodeReader{
		httpClient: &ownerSessionHTTPClient{
			base: httpClient,
			resolveCredential: func(ctx context.Context) (string, string, error) {
				return resolveBridgeOwnerCredential(ctx, credentials)
			},
		},
		resolveURL: resolveURL,
	}
}

type lazyBridgeNodeReader struct {
	httpClient connect.HTTPClient
	resolveURL func(context.Context, string) (string, error)
}

func (r *lazyBridgeNodeReader) Nodes(ctx context.Context) ([]placement.Node, error) {
	base, err := r.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return nil, err
	}
	client := registryconnect.NewNodeRegistryServiceClient(r.httpClient, strings.TrimRight(base, "/"))
	resp, err := client.ListNodes(ctx, connect.NewRequest(&registryv1.ListNodesRequest{}))
	if err != nil {
		return nil, fmt.Errorf("list bridge nodes: %w", err)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("bridge returned no node list")
	}
	return placementNodesFromBridge(resp.Msg.Nodes), nil
}

// A linked machine can appear in Devices while offline. Its optional
// runtimes must be present in the heartbeat before placement can use them.
func placementNodesFromBridge(nodes []*registryv1.Node) []placement.Node {
	out := make([]placement.Node, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_REVOKED {
			continue
		}
		// The control plane is the machine device-control runs on; its substrates
		// are already the local node, so a fleet copy would be a duplicate
		// "remote" candidate for the same hardware.
		if node.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE {
			continue
		}
		hostOS := placement.HostOSFromGOOS(node.GetOs())
		if hostOS == "" {
			continue
		}
		id := strings.TrimSpace(node.GetId())
		if id == "" {
			continue
		}
		out = append(out, placement.Node{
			ID:        id,
			Name:      strings.TrimSpace(node.GetName()),
			OS:        hostOS,
			Kind:      placement.FleetNode,
			Present:   bridgeSubstrates(node, hostOS),
			Reachable: node.GetOnline(),
		})
	}
	return out
}

// bridgeSubstrates combines the substrates the node's operating system
// inevitably provides with those its agent probe reported ready. A substrate
// the agent reported missing, unknown or not-applicable is never added, so an
// unproven hypervisor or compatibility layer is left off rather than assumed.
func bridgeSubstrates(node *registryv1.Node, hostOS placement.HostOS) []placement.SubstrateKind {
	present := substratesForHostOS(hostOS)
	seen := make(map[placement.SubstrateKind]bool, len(present))
	for _, kind := range present {
		seen[kind] = true
	}
	for _, observation := range node.GetCapabilityInventory() {
		if observation.GetCapability() != hostruntime.Capability {
			continue
		}
		if observation.GetState() != sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY {
			continue
		}
		kind := placement.SubstrateKind(strings.TrimSpace(observation.GetId()))
		if seen[kind] {
			continue
		}
		if _, known := placement.Lookup(kind); !known {
			continue
		}
		present = append(present, kind)
		seen[kind] = true
	}
	return present
}

// substratesForHostOS derives the substrates a node's operating system
// inevitably provides. The operating system alone establishes a native host
// and, on macOS, the toolchain host the iOS strategies require. It never
// establishes a virtualisation substrate; those need a probe that reports the
// capability, not an inference from the OS name.
func substratesForHostOS(hostOS placement.HostOS) []placement.SubstrateKind {
	if hostOS == placement.MacOS {
		return []placement.SubstrateKind{placement.Native, placement.MacOSHost}
	}
	return []placement.SubstrateKind{placement.Native}
}
