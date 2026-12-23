package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"

	"github.com/vrooli/platform-go/substrate"
)

// ErrFleetDispatchUnavailable means no Bridge dispatch client is configured, so
// a remote device verb cannot be run. It is never silently run locally.
var ErrFleetDispatchUnavailable = errors.New("fleet dispatch is unavailable")

// FleetDispatch runs a typed device-control verb on a trusted node through the
// Bridge dispatch gate, then blocks once for the durable run's terminal result.
//
// Bridge owns node trust, the verb allowlist and the node's granted scopes; the
// job is carried as {scenario, verb, args} typed tokens and is never joined into
// a shell string. A device-scoped verb also carries the device id and the
// short-lived lease token, so the node can fence the operation against the
// lease Device Control holds — Device Control stays the authority for lease
// semantics (D-008), Bridge only stores the short-lived reach record.
type FleetDispatch interface {
	Dispatch(ctx context.Context, job FleetJob) (FleetRun, error)
}

// FleetJob is one typed device-control verb to run on a node.
type FleetJob struct {
	NodeID     string
	Verb       string
	Args       []string
	DeviceID   string
	LeaseToken string
	// Actor names who holds the lease, for the Bridge reach record only.
	Actor string
	// Observation marks a read-only job: the lease it carries may be an
	// observation lease rather than an input lease. An input job (the default)
	// requires an input lease.
	Observation bool
	// WorkspaceOwner marks a job authorized by a private workspace target lease
	// owned by WorkspaceOwner instead of a public device lease.
	WorkspaceOwner string
	// WorkspaceActor is the exact workspace session actor that holds the lease
	// (for example a human owner or an agent run) when it differs from the
	// human owner prefix. Empty derives the human actor from WorkspaceOwner.
	WorkspaceActor string
	// TimeoutSeconds bounds both the dispatch budget and the block-once wait.
	// Zero uses the Bridge defaults.
	TimeoutSeconds int64
	// RequestID is a stable idempotency key; reusing it for an identical job
	// returns the earlier durable run instead of dispatching twice.
	RequestID string
}

// FleetRun is the outcome of a dispatched job. A dry run never creates a run;
// a timed-out wait carries the latest non-terminal status.
type FleetRun struct {
	ID string
	// NodeID is the node the job ran on, resolved from the request or from the
	// device's host when the caller named only a device.
	NodeID string
	Status string
	// Output is the run's bounded text output (its log chunks). Binary evidence
	// is returned as ArtifactRefs, never inline.
	Output       string
	ArtifactRefs []string
	ExitCode     int32
	TimedOut     bool
	DryRun       bool
	Queued       bool
	Replayed     bool
}

// maxFleetOutputBytes bounds the text output a dispatch returns, so a chatty
// verb cannot stream an unbounded log back through the operator surface.
const maxFleetOutputBytes = 64 * 1024

// fleetDispatchScenario is the scenario whose CLI the node runs. Bridge
// validates the verb against this scenario's CLI manifest allowlist.
const fleetDispatchScenario = "device-control"

// qualifyDeviceVerb normalizes a device-control verb to the qualified form
// Bridge's manifest vocabulary and device-scope detection require:
// "device-control <command>". A caller may pass the command alone ("device
// state"), the qualified form, or surrounding whitespace; all normalize to the
// same typed token. The node strips exactly one leading scenario token before
// running its own CLI.
func qualifyDeviceVerb(verb string) string {
	verb = strings.TrimSpace(verb)
	if verb == "" {
		return ""
	}
	if verb == fleetDispatchScenario || strings.HasPrefix(verb, fleetDispatchScenario+" ") {
		return verb
	}
	return fleetDispatchScenario + " " + verb
}

func NewBridgeFleetDispatch(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) FleetDispatch {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if resolveURL == nil {
		resolveURL = discovery.ResolveScenarioURLDefault
	}
	return &lazyBridgeFleetDispatch{
		httpClient: &ownerSessionHTTPClient{
			base: httpClient,
			resolveCredential: func(ctx context.Context) (string, string, error) {
				return resolveBridgeOwnerCredential(ctx, credentials)
			},
		},
		resolveURL: resolveURL,
	}
}

type lazyBridgeFleetDispatch struct {
	httpClient connect.HTTPClient
	resolveURL func(context.Context, string) (string, error)
}

func (d *lazyBridgeFleetDispatch) Dispatch(ctx context.Context, job FleetJob) (FleetRun, error) {
	nodeID := strings.TrimSpace(job.NodeID)
	if nodeID == "" {
		return FleetRun{}, fmt.Errorf("fleet dispatch requires a target node")
	}
	verb := qualifyDeviceVerb(job.Verb)
	if verb == "" {
		return FleetRun{}, fmt.Errorf("fleet dispatch requires a verb")
	}
	base, err := d.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return FleetRun{}, err
	}
	base = strings.TrimRight(base, "/")

	dispatchClient := dispatchconnect.NewDispatchServiceClient(d.httpClient, base)
	dispatched, err := dispatchClient.DispatchJob(ctx, connect.NewRequest(&dispatchv1.DispatchJobRequest{
		NodeId:         nodeID,
		Scenario:       fleetDispatchScenario,
		Verb:           verb,
		Args:           append([]string(nil), job.Args...),
		TimeoutSeconds: job.TimeoutSeconds,
		DeviceId:       strings.TrimSpace(job.DeviceID),
		LeaseToken:     strings.TrimSpace(job.LeaseToken),
		RequestId:      strings.TrimSpace(job.RequestID),
	}))
	if err != nil {
		return FleetRun{}, fmt.Errorf("dispatch device job to node %q: %w", nodeID, err)
	}
	message := dispatched.Msg
	run := FleetRun{
		ID:       message.GetRunId(),
		NodeID:   nodeID,
		DryRun:   message.GetDryRun(),
		Queued:   message.GetQueued(),
		Replayed: message.GetReplayed(),
	}
	if run.DryRun || run.ID == "" {
		// A dry run validates and stops; nothing to wait on.
		return run, nil
	}

	runsClient := runsconnect.NewRunsServiceClient(d.httpClient, base)
	waited, err := runsClient.WaitRun(ctx, connect.NewRequest(&runsv1.WaitRunRequest{Id: run.ID, TimeoutSeconds: job.TimeoutSeconds}))
	if err != nil {
		// The run exists and is re-attachable; surface the id so a caller can
		// inspect it rather than losing the dispatch.
		return run, fmt.Errorf("wait for dispatched run %q: %w", run.ID, err)
	}
	if waited.Msg != nil {
		run.TimedOut = waited.Msg.GetTimedOut()
		if terminal := waited.Msg.GetRun(); terminal != nil {
			run.Status = terminal.GetStatus().String()
			run.ExitCode = terminal.GetExitCode()
		}
	}
	// Collect the run's persisted text output and artifact refs. A read-only
	// verb's result is its stdout; binary evidence stays as refs, never inline.
	if output, refs, collectErr := d.collectOutput(ctx, runsClient, run.ID); collectErr == nil {
		run.Output = output
		run.ArtifactRefs = refs
	}
	return run, nil
}

// collectOutput reads a run's persisted events and returns its bounded text
// output and artifact refs. Log chunks are concatenated up to
// maxFleetOutputBytes; artifact refs are returned verbatim so a caller can
// fetch binary evidence separately.
func (d *lazyBridgeFleetDispatch) collectOutput(ctx context.Context, runsClient runsconnect.RunsServiceClient, runID string) (string, []string, error) {
	got, err := runsClient.GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: runID}))
	if err != nil {
		return "", nil, err
	}
	if got.Msg == nil {
		return "", nil, nil
	}
	var output strings.Builder
	var refs []string
	for _, event := range got.Msg.GetEvents() {
		switch event.GetKind() {
		case sharedv1.RunEventKind_RUN_EVENT_KIND_LOG:
			if output.Len() < maxFleetOutputBytes {
				output.WriteString(event.GetLogChunk())
			}
		case sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF:
			if ref := strings.TrimSpace(event.GetArtifactRef()); ref != "" {
				refs = append(refs, ref)
			}
		}
	}
	text := output.String()
	if len(text) > maxFleetOutputBytes {
		text = text[:maxFleetOutputBytes]
	}
	return text, refs, nil
}

// DispatchDeviceVerb runs a typed device-control verb on a trusted node. A
// remote request is refused when no dispatch client is configured rather than
// falling back to local execution, so a caller never mistakes a remote intent
// for a local run.
//
// A device-scoped job (one carrying a device id and lease token) first records
// the short-lived reach record Bridge checks the dispatch against: Device
// Control validates the lease it holds, registers the device's cross-node reach
// key with Bridge, dispatches, then releases the record. A node-scoped job (for
// example a device inventory) registers nothing.
func (s *Service) DispatchDeviceVerb(ctx context.Context, job FleetJob) (FleetRun, error) {
	if s == nil || s.dispatch == nil {
		return FleetRun{}, ErrFleetDispatchUnavailable
	}
	release, reachID, err := s.registerDeviceReach(ctx, job)
	if err != nil {
		return FleetRun{}, err
	}
	defer release()
	if reachID != "" {
		job.DeviceID = reachID
	}
	return s.dispatch.Dispatch(ctx, job)
}

// deviceReachTTL bounds the Bridge reach record. It only has to outlive the
// dispatch admission, so a short window is enough; the record is released as
// soon as the dispatch returns.
const deviceReachTTL = 2 * time.Minute

// registerDeviceReach records the reach record a device-scoped dispatch is
// checked against and returns a best-effort release. It rewrites the job's
// device id to the device's cross-node reach key (the Bridge device id when the
// device is Bridge-attached), so the record and the dispatch agree. A
// node-scoped job (no device scope) registers nothing.
func (s *Service) registerDeviceReach(ctx context.Context, job FleetJob) (func(), string, error) {
	noop := func() {}
	localID := strings.TrimSpace(job.DeviceID)
	token := strings.TrimSpace(job.LeaseToken)
	if localID == "" || token == "" {
		return noop, "", nil
	}
	if s.leases == nil {
		return noop, "", fmt.Errorf("bridge device leases are unavailable; a device-scoped remote verb cannot be authorized")
	}
	// Device Control is the authority for lease semantics: only a lease it
	// currently holds may be registered with Bridge. A read-only job accepts an
	// observation lease; an input job requires an input lease.
	if job.WorkspaceOwner != "" || job.WorkspaceActor != "" {
		actor := strings.TrimSpace(job.WorkspaceActor)
		if actor == "" {
			actor = deviceTargetActorPrefix + strings.TrimSpace(job.WorkspaceOwner)
		}
		if err := s.ValidateWorkspaceActorLease(ctx, localID, actor, token); err != nil {
			return noop, "", err
		}
	} else if job.Observation {
		if err := s.ValidateObservationLease(ctx, localID, token); err != nil {
			return noop, "", err
		}
	} else if err := s.ValidateLease(ctx, localID, token); err != nil {
		return noop, "", err
	}
	reachID := s.deviceReachID(localID)
	if err := s.leases.Hold(ctx, reachID, token, job.Actor, deviceReachTTL); err != nil {
		return noop, "", err
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = s.leases.Release(releaseCtx, reachID, token)
	}, reachID, nil
}

// deviceReachID is the cross-node identity a device-scoped dispatch is keyed by:
// the Bridge device id when the device is Bridge-attached, else the local id (a
// purely local device has no Bridge record).
func (s *Service) deviceReachID(deviceID string) string {
	if s != nil {
		if reachID := s.routedGuestReachID(deviceID); reachID != "" {
			return reachID
		}
	}
	if s != nil && s.devices != nil {
		if record, ok := s.devices.Get(deviceID); ok {
			if bridgeID := strings.TrimSpace(record.BridgeID); bridgeID != "" {
				return bridgeID
			}
		}
	}
	return deviceID
}

// DeviceHostNode returns the trusted node a device is reachable through, when
// the device is an attached device whose host node owns its route. A purely
// local device returns false: it has no remote host, so a remote verb would be
// the wrong placement and must not be dispatched on its behalf.
func (s *Service) DeviceHostNode(deviceID string) (string, bool) {
	if s == nil || s.devices == nil {
		return "", false
	}
	record, ok := s.devices.Get(strings.TrimSpace(deviceID))
	if !ok {
		return "", false
	}
	node := strings.TrimSpace(record.HostNodeID)
	if node == "" {
		return "", false
	}
	return node, true
}

// fleetDeviceListVerb is the qualified device-control verb a node runs to list
// its devices. It is node-scoped (no device target), so Bridge admits it without
// a device lease; it is still gated by the manifest allowlist and the node's
// granted scopes.
const fleetDeviceListVerb = "device-control device list"

// FleetNodeDevices is one node's device inventory as reported by its own
// device-control. The local node is read directly; a fleet node is read by
// dispatching a read-only device-list verb through the dispatch lane.
type FleetNodeDevices struct {
	NodeID string `json:"node_id"`
	Kind   string `json:"kind"`
	// Status is "ok" for a clean read, otherwise the run's terminal status or
	// "unavailable"/"failed".
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// Output is the node's device list as JSON text. It is the node's own
	// projection, returned verbatim so this service never reinterprets it.
	Output string `json:"output,omitempty"`
}

// FleetDevices aggregates each node's device inventory in one call: the local
// host's devices directly and every trusted fleet node's devices through the
// dispatch lane, fanned out concurrently. A node that cannot be read is
// reported unavailable rather than dropped, so a broken edge never hides behind
// a healthy one.
func (s *Service) FleetDevices(ctx context.Context) []FleetNodeDevices {
	if s == nil {
		return nil
	}
	inventory := s.PlacementInventory(ctx)
	results := make([]FleetNodeDevices, len(inventory.Nodes))
	var wait sync.WaitGroup
	limit := make(chan struct{}, 4)
	for index, node := range inventory.Nodes {
		wait.Add(1)
		go func(index int, node substrate.Node) {
			defer wait.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-ctx.Done():
				results[index] = FleetNodeDevices{NodeID: node.ID, Kind: string(node.Kind), Status: "unavailable", Error: ctx.Err().Error()}
				return
			}
			results[index] = s.fleetNodeDevices(ctx, node)
		}(index, node)
	}
	wait.Wait()
	return results
}

func (s *Service) fleetNodeDevices(ctx context.Context, node substrate.Node) FleetNodeDevices {
	entry := FleetNodeDevices{NodeID: node.ID, Kind: string(node.Kind)}
	if node.Kind == substrate.LocalNode {
		encoded, err := json.Marshal(s.CachedDevices())
		if err != nil {
			entry.Status, entry.Error = "unavailable", err.Error()
			return entry
		}
		entry.Status, entry.Output = "ok", string(encoded)
		return entry
	}
	if s.dispatch == nil {
		entry.Status, entry.Error = "unavailable", ErrFleetDispatchUnavailable.Error()
		return entry
	}
	run, err := s.dispatch.Dispatch(ctx, FleetJob{NodeID: node.ID, Verb: fleetDeviceListVerb, Args: []string{"--json"}})
	if err != nil {
		entry.Status, entry.Error = "unavailable", err.Error()
		return entry
	}
	entry.Status, entry.Output = run.Status, run.Output
	if run.ExitCode != 0 {
		entry.Status = "failed"
	}
	return entry
}
