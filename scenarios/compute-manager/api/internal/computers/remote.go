package computers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"compute-manager/internal/naming"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	readingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings"
	readingsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings/readings_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
)

type proofKey struct{}

// WithProof keeps the caller's own Authorization header, so another app judges
// the person who asked rather than this server.
func WithProof(ctx context.Context, authorization string) context.Context {
	if authorization == "" {
		return ctx
	}
	return context.WithValue(ctx, proofKey{}, authorization)
}

// Remote calls the other apps. A request carries the caller's own proof.
// Bridge is owner-only, so without one Owner says what to show there.
type Remote struct {
	Client  *http.Client
	Resolve func(ctx context.Context, scenario string) (string, error)
	// Owner is the whole Authorization header of the person this computer
	// belongs to.
	Owner func(context.Context) (string, error)
}

// bridge sends a call to Bridge with an owner's credential.
type bridge struct{ *Remote }

func (b bridge) Do(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if proof, _ := ctx.Value(proofKey{}).(string); (proof == "" || ownership.Owns(ctx)) && b.Owner != nil {
		// The owner's request may only carry a proof that Bridge cannot read,
		// such as the tunnel's.
		if owner, err := b.Owner(ctx); err == nil && owner != "" {
			req.Header.Set("Authorization", owner)
			return b.send(req)
		}
	}
	return b.Remote.Do(req)
}

func (r *Remote) Do(req *http.Request) (*http.Response, error) {
	if proof, _ := req.Context().Value(proofKey{}).(string); proof != "" {
		req.Header.Set("Authorization", proof)
	}
	return r.send(req)
}

func (r *Remote) send(req *http.Request) (*http.Response, error) {
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: fetchLimit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return client.Do(req)
}

func (r *Remote) base(ctx context.Context, scenario string) (string, error) {
	resolve := r.Resolve
	if resolve == nil {
		resolve = discovery.ResolveScenarioURLDefault
	}
	base, err := resolve(ctx, scenario)
	if err != nil {
		return "", plain.New("is not running")
	}
	return strings.TrimRight(base, "/"), nil
}

// reason keeps a transport's detail out of what a person reads.
func reason(err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		return plain.New("did not accept your sign-in")
	case connect.CodeUnimplemented:
		return plain.New("needs a restart or an update")
	}
	return plain.New("is not answering")
}

// Nodes joins Bridge's registry with its machines, in two calls.
func (r *Remote) Nodes(ctx context.Context) ([]Node, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return nil, err
	}
	var (
		registry   *connect.Response[registryv1.ListNodesResponse]
		machines   *connect.Response[machinesv1.ListMachinesResponse]
		nodeErr    error
		machineErr error
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		registry, nodeErr = registryconnect.NewNodeRegistryServiceClient(bridge{r}, base).ListNodes(ctx, connect.NewRequest(&registryv1.ListNodesRequest{}))
	}()
	go func() {
		defer wg.Done()
		machines, machineErr = machinesconnect.NewMachineServiceClient(bridge{r}, base).ListMachines(ctx, connect.NewRequest(&machinesv1.ListMachinesRequest{}))
	}()
	wg.Wait()
	if err := errors.Join(nodeErr, machineErr); err != nil {
		return nil, reason(err)
	}
	return nodesFrom(registry.Msg.GetNodes(), machines.Msg.GetMachines()), nil
}

// nodesFrom drops revoked nodes and those a newer join of the same machine
// replaced, so that one computer is one node.
func nodesFrom(nodes []*registryv1.Node, machines []*machinesv1.Machine) []Node {
	machineOf, superseded := map[string]*machinesv1.Machine{}, map[string]bool{}
	for _, m := range machines {
		for _, link := range m.GetNodeLineage() {
			if link.GetCurrent() {
				machineOf[link.GetNodeId()] = m
			} else {
				superseded[link.GetNodeId()] = true
			}
		}
	}
	var out []Node
	for _, n := range nodes {
		if n.GetStatus() == registryv1.NodeStatus_NODE_STATUS_REVOKED || superseded[n.GetId()] && machineOf[n.GetId()] == nil {
			continue
		}
		node := Node{
			ID: n.GetId(), Name: n.GetName(), OS: n.GetOs(), Arch: firstNonEmpty(n.GetMachineArch(), n.GetArch()),
			ControlPlane: n.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE, Online: n.GetOnline(),
			Scopes: n.GetScopes(), EnrollmentGeneration: n.GetEnrollmentGeneration(),
			LooksLike: n.GetLooksLikeNodeId(), OwnLimit: n.GetOwnLimit(),
		}
		if seen := n.GetLastSeenAt(); seen != nil {
			node.LastSeenAt = seen.AsTime()
		}
		if m := machineOf[n.GetId()]; m != nil {
			node.MachineID = m.GetId()
			for _, locator := range m.GetLocators() {
				node.Addresses = append(node.Addresses, strings.TrimSpace(locator.GetValue()))
			}
		}
		out = append(out, node)
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Readings reads Bridge's last hour.
func (r *Remote) Readings(ctx context.Context, nodeIDs []string, latestOnly, looking bool) (map[string]NodeReadings, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return nil, err
	}
	resp, err := readingsconnect.NewReadingsServiceClient(bridge{r}, base).ListReadings(ctx, connect.NewRequest(&readingsv1.ListReadingsRequest{NodeIds: nodeIDs, LatestOnly: latestOnly, Looking: looking}))
	if err != nil {
		return nil, reason(err)
	}
	out := map[string]NodeReadings{}
	for _, node := range resp.Msg.GetNodes() {
		entry := NodeReadings{Current: node.GetCurrent()}
		for _, b := range node.GetReadings() {
			entry.History = append(entry.History, Reading{
				Moment: &computersv1.Reading{At: b.GetTakenAt(), CpuPercent: b.CpuPercent, MemoryUsedBytes: b.MemoryUsedBytes, GpuMemoryUsedBytes: b.GpuMemoryUsedBytes, DiskUsedBytes: b.DiskUsedBytes},
				Cores:  b.GetCpuCores(), Memory: b.GetMemoryTotalBytes(), GPU: b.GetGpuMemoryTotalBytes(), Disk: b.GetDiskTotalBytes(), GPUName: b.GetGpuName(),
			})
		}
		out[node.GetNodeId()] = entry
	}
	return out, nil
}

// Forget revokes a node's trust, which takes it off every list.
func (r *Remote) Forget(ctx context.Context, nodeID string) error {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return err
	}
	if _, err := registryconnect.NewNodeRegistryServiceClient(bridge{r}, base).RevokeNode(ctx, connect.NewRequest(&registryv1.RevokeNodeRequest{Id: nodeID})); err != nil {
		return reason(err)
	}
	return nil
}

// Tasks reads System Monitor's list once for every computer.
func (r *Remote) Tasks(ctx context.Context) (TaskList, error) {
	base, err := r.base(ctx, "system-monitor")
	if err != nil {
		return TaskList{}, err
	}
	resp, err := tasksconnect.NewTaskServiceClient(r, base).ListTasks(ctx, connect.NewRequest(&tasksv1.ListTasksRequest{}))
	if err != nil {
		return TaskList{}, reason(err)
	}
	out := TaskList{Unread: resp.Msg.GetUnreadComputerIds()}
	for _, t := range resp.Msg.GetTasks() {
		if t.GetComputerId() != "" {
			out.Tasks = append(out.Tasks, taskOf(t))
		}
	}
	return out, nil
}

var repeats = map[tasksv1.RepeatRule]string{
	tasksv1.RepeatRule_REPEAT_RULE_DAILY:    "daily",
	tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS: "weekdays",
	tasksv1.RepeatRule_REPEAT_RULE_WEEKLY:   "weekly",
}

func taskOf(t *tasksv1.Task) Task {
	title, command := naming.Task(t.GetSpec())
	return Task{ComputerID: t.GetComputerId(), Command: command, Slice: &computersv1.TaskSlice{
		Id: t.GetId(), Title: title, State: strings.ToLower(strings.TrimPrefix(t.GetState().String(), "TASK_STATE_")),
		StartsAt: t.GetStartsAt(), EndsAt: t.GetEndsAt(), AlwaysOn: t.GetSpec().GetAlwaysOn(),
		Repeat: repeats[t.GetSpec().GetRepeat().GetRule()], Progress: t.Progress,
		WhoKind: t.GetWho().GetKind(), WhoName: t.GetWho().GetName(),
	}}
}

// Screens lists the computer screens Device Control can show. This computer's
// is asked for by itself, since only that answer says it can be opened.
func (r *Remote) Screens(ctx context.Context) ([]Screen, error) {
	// Device Control keeps the device list for this machine's operator. A
	// verified agent drives a device only through its own target grant, so
	// Device Control refuses the operator's list to an agent. Compute Manager
	// assembles that list for this machine, so it asks as this machine instead
	// of forwarding an agent identity into a read an agent may not make. The
	// owner's own proof, if any, is still carried by Do.
	ctx = provenance.WithoutCallerIdentity(ctx)
	base, err := r.base(ctx, "device-control")
	if err != nil {
		return nil, err
	}
	resp, err := devicesconnect.NewDeviceServiceClient(r, base).ListDevices(ctx, connect.NewRequest(&devicesv1.ListDevicesRequest{}))
	if err != nil {
		return nil, reason(err)
	}
	var out []Screen
	for _, d := range resp.Msg.GetDevices() {
		// An empty host is this computer, which is asked for below.
		if d.GetKind() == "desktop" && d.GetHostNodeId() != "" {
			out = append(out, Screen{DeviceID: d.GetId(), HostNodeID: d.GetHostNodeId()})
		}
	}
	if local, ok := r.localScreen(ctx, base); ok {
		out = append(out, local)
	}
	return out, nil
}

// localScreen is not known when Device Control does not answer, and that is
// not worth a word to anyone.
func (r *Remote) localScreen(ctx context.Context, base string) (Screen, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/surfaces/desktop/local", nil)
	if err != nil {
		return Screen{}, false
	}
	resp, err := r.Do(req)
	if err != nil {
		return Screen{}, false
	}
	defer resp.Body.Close()
	var body struct {
		NodeID    string `json:"node_id"`
		SurfaceID string `json:"surface_id"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body) != nil || body.NodeID == "" || body.SurfaceID == "" {
		return Screen{}, false
	}
	return Screen{DeviceID: body.SurfaceID, HostNodeID: body.NodeID}, true
}

// BrowserLinks builds addresses a person's browser can open from where they
// are. A port is looked up once a minute.
type BrowserLinks struct {
	Port func(ctx context.Context, scenario string) (int, error)

	mu    sync.Mutex
	ports map[string]struct {
		port int
		at   time.Time
	}
}

func (l *BrowserLinks) address(ctx context.Context, scenario string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	known, ok := l.ports[scenario]
	if !ok || time.Since(known.at) > time.Minute {
		port := l.Port
		if port == nil {
			port = func(ctx context.Context, scenario string) (int, error) {
				return discovery.DefaultResolver().ResolveScenarioPort(ctx, scenario, discovery.UIPortKey)
			}
		}
		lookup, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		found, err := port(lookup, scenario)
		if err != nil {
			found = 0
		}
		known.port, known.at = found, time.Now()
		if l.ports == nil {
			l.ports = map[string]struct {
				port int
				at   time.Time
			}{}
		}
		l.ports[scenario] = known
	}
	if known.port == 0 {
		return ""
	}
	return discovery.BrowserURLForHost(discovery.ExternalHostFromContext(ctx), scenario, known.port)
}

// Screen opens a computer's screen in Device Control.
func (l *BrowserLinks) Screen(ctx context.Context, nodeID string) string {
	if base := l.address(ctx, "device-control"); base != "" {
		return fmt.Sprintf("%s/devices/by-node/%s", base, url.PathEscape(nodeID))
	}
	return ""
}

// SystemMonitor opens System Monitor's page for this computer.
func (l *BrowserLinks) SystemMonitor(ctx context.Context, _ string) string {
	return l.address(ctx, "system-monitor")
}

// Join opens Bridge's form, with the server's address filled in when known.
func (l *BrowserLinks) Join(ctx context.Context, address string) string {
	if base := l.address(ctx, "vrooli-bridge"); base != "" {
		if address == "" {
			return base + "/setup"
		}
		return base + "/setup?host=" + url.QueryEscape(address)
	}
	return ""
}
