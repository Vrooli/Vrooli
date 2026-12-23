package control

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// The device-control CLI verbs a node runs for a routed operation. Bridge
// qualifies each with the scenario name on the wire, and declares the `--out`
// artifact for the capture verbs so the node uploads the produced file.
const (
	remoteDeviceStateVerb = "device state"
	remoteScreenshotVerb  = "device screenshot"
	remoteRecordingVerb   = "device record"
	remoteActuationVerb   = "device actuate"
)

// RemoteCaptureOptions carries the capture intent a remote screenshot needs.
type RemoteCaptureOptions struct {
	Home bool
	Wake bool
}

// RemoteRecordingOptions carries the recording intent a remote record needs.
type RemoteRecordingOptions struct {
	Seconds int
	Home    bool
	Wake    bool
}

// deviceHostRoute reports the trusted node a device is hosted on when it is
// remote, and the cross-node identity the node resolves it by (its ADB serial,
// else its Bridge id). A local device (no host node, the literal "local", or
// this host's own node id) returns remote=false, so a caller never dispatches on
// behalf of a device it can reach itself.
func (s *Service) deviceHostRoute(deviceID string) (node, serial string, remote bool) {
	if s == nil || s.devices == nil {
		return "", "", false
	}
	record, ok := s.devices.Get(strings.TrimSpace(deviceID))
	if !ok {
		return "", "", false
	}
	node = strings.TrimSpace(record.HostNodeID)
	if node == "" || strings.EqualFold(node, "local") || node == strings.TrimSpace(s.hostNodeID) {
		return "", "", false
	}
	return node, remoteDeviceIdentity(record), true
}

// routableRemoteNode reports the host node an automatic operation should route
// to. It requires a configured Bridge dispatch, a remote host node, and a stable
// cross-node identity (a serial or a Bridge device id) the node can resolve.
// Without an identity, routing would guess, so the caller keeps the honest
// capability gap it would otherwise report.
func (s *Service) routableRemoteNode(deviceID string) (string, bool) {
	if s == nil || s.dispatch == nil || s.devices == nil {
		return "", false
	}
	record, ok := s.devices.Get(strings.TrimSpace(deviceID))
	if !ok {
		return "", false
	}
	if strings.TrimSpace(record.ADBSerialClaim()) == "" && strings.TrimSpace(record.Serial) == "" && strings.TrimSpace(record.BridgeID) == "" {
		return "", false
	}
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return "", false
	}
	return node, true
}

// RemoteDeviceState reads a device's live state from the node that hosts it. It
// is the reference for operation-level routing: a device reachable only through
// a trusted node is read there, under the lease Device Control holds, instead of
// locally. The device's cross-node identity (its ADB serial, else its Bridge id)
// names it on the node; the lease token authorizes the read and the node returns
// the state as JSON, which this method decodes.
//
// It is read-only and moves no bytes: the state is bounded structured text, so
// it rides the dispatch run's output rather than an artifact reference.
func (s *Service) RemoteDeviceState(ctx context.Context, deviceID, actor, leaseToken string) (strategy.DeviceState, error) {
	node, serial, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return strategy.DeviceState{}, fmt.Errorf("device %q is not hosted on a remote node; read it locally", deviceID)
	}
	token := strings.TrimSpace(leaseToken)
	if token == "" {
		return strategy.DeviceState{}, fmt.Errorf("a held lease token is required to read a remote device")
	}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: node, Verb: remoteDeviceStateVerb, Args: []string{serial, "--json"},
		DeviceID: deviceID, LeaseToken: token, Actor: actor, Observation: true,
	})
	if err != nil {
		return strategy.DeviceState{}, err
	}
	if run.ExitCode != 0 || strings.TrimSpace(run.Output) == "" {
		return strategy.DeviceState{}, fmt.Errorf("remote device state on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	var state strategy.DeviceState
	if err := json.Unmarshal([]byte(run.Output), &state); err != nil {
		return strategy.DeviceState{}, fmt.Errorf("decode remote device state from node %q: %w", node, err)
	}
	return state, nil
}

// remoteStateRun reads a remote device's state under a short observation lease,
// so `device state` routes without the caller holding a lease itself.
func (s *Service) remoteStateRun(ctx context.Context, deviceID, node string) (strategy.DeviceState, error) {
	actor := "device-state@" + node
	lease, err := s.AcquireObservationContext(ctx, deviceID, actor, time.Minute)
	if err != nil {
		return strategy.DeviceState{}, err
	}
	defer func() { _, _ = s.ReleaseContext(ctx, lease.ID) }()
	return s.RemoteDeviceState(ctx, deviceID, actor, lease.LeaseToken)
}

// RemoteScreenshot captures a screenshot on the node that hosts the device and
// returns its bytes. The node writes the PNG to the `--out` path Bridge declares
// as the verb's artifact and uploads it under the run; Device Control fetches
// the bytes back by reference. A capture with no produced artifact is refused
// rather than returning an empty frame.
func (s *Service) RemoteScreenshot(ctx context.Context, deviceID, actor, leaseToken string, opts RemoteCaptureOptions) (FleetArtifact, error) {
	args, err := s.remoteCaptureArgs(deviceID, opts.Home, opts.Wake, 0)
	if err != nil {
		return FleetArtifact{}, err
	}
	return s.remoteCaptureArtifact(ctx, deviceID, actor, leaseToken, remoteScreenshotVerb, args)
}

// RemoteRecording records the screen on the node that hosts the device and
// returns its bytes. As with a screenshot, the node writes the MP4 to the
// declared `--out` path and uploads it under the run.
func (s *Service) RemoteRecording(ctx context.Context, deviceID, actor, leaseToken string, opts RemoteRecordingOptions) (FleetArtifact, error) {
	args, err := s.remoteCaptureArgs(deviceID, opts.Home, opts.Wake, opts.Seconds)
	if err != nil {
		return FleetArtifact{}, err
	}
	return s.remoteCaptureArtifact(ctx, deviceID, actor, leaseToken, remoteRecordingVerb, args)
}

// remoteCaptureArtifact dispatches one capture verb to the device's host node and
// returns the produced artifact's bytes.
func (s *Service) remoteCaptureArtifact(ctx context.Context, deviceID, actor, leaseToken, verb string, args []string) (FleetArtifact, error) {
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return FleetArtifact{}, fmt.Errorf("device %q is not hosted on a remote node; capture it locally", deviceID)
	}
	token := strings.TrimSpace(leaseToken)
	if token == "" {
		return FleetArtifact{}, fmt.Errorf("a held lease token is required to capture a remote device")
	}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: node, Verb: verb, Args: args,
		DeviceID: deviceID, LeaseToken: token, Actor: actor, Observation: true,
	})
	if err != nil {
		return FleetArtifact{}, err
	}
	if run.ExitCode != 0 {
		return FleetArtifact{}, fmt.Errorf("remote %s on node %q failed (%s): %s", verb, node, run.Status, strings.TrimSpace(run.Output))
	}
	if len(run.ArtifactRefs) == 0 {
		return FleetArtifact{}, fmt.Errorf("remote %s on node %q produced no artifact", verb, node)
	}
	return s.FetchFleetArtifact(ctx, run.ArtifactRefs[0])
}

// remoteCaptureArgs builds the args for a capture verb: the device's cross-node
// identity, the recording duration when one is given, and the wake/home intent.
func (s *Service) remoteCaptureArgs(deviceID string, home, wake bool, seconds int) ([]string, error) {
	_, serial, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return nil, fmt.Errorf("device %q is not hosted on a remote node; capture it locally", deviceID)
	}
	args := []string{serial}
	if seconds > 0 {
		if seconds > maxCaptureRecordingSeconds {
			seconds = maxCaptureRecordingSeconds
		}
		args = append(args, "--seconds", strconv.Itoa(seconds))
	}
	switch {
	case home:
		args = append(args, "--home")
	case !wake:
		args = append(args, "--no-wake")
	}
	return args, nil
}

// remoteCaptureRun routes a capture for a device reachable only through a
// trusted node: it acquires a short observation lease, captures on the node,
// fetches the bytes, and persists them as local evidence so the existing
// evidence-download surface serves them unchanged. It returns a RunResult shaped
// like the local capture so callers cannot tell where the pixels came from.
func (s *Service) remoteCaptureRun(ctx context.Context, device Device, request CaptureRequest, node, kind string) (RunResult, error) {
	actor := firstNonEmpty(strings.TrimSpace(request.Actor), "device-capture")
	lease, err := s.AcquireObservationContext(ctx, device.ID, actor, time.Minute)
	if err != nil {
		return RunResult{}, err
	}
	defer func() { _, _ = s.ReleaseContext(ctx, lease.ID) }()

	ref, err := s.persistRemoteCapture(ctx, device.ID, node, actor, lease, kind, request)
	if err != nil {
		return RunResult{
			Disposition: "failed",
			Binding:     RunBinding{DeviceID: device.ID, LeaseID: lease.ID},
			Chapters:    []Chapter{{ID: "capture", Title: kind, Disposition: "failed", Message: err.Error()}},
		}, err
	}
	return RunResult{
		RunID:       uuid.NewString(),
		Disposition: "passed",
		Binding:     RunBinding{DeviceID: device.ID, Transport: "remote", LeaseID: lease.ID},
		Chapters:    []Chapter{{ID: "capture", Title: kind, Disposition: "passed", Message: "captured on node " + node}},
		Resolutions: []Resolution{},
		Evidence:    []evidence.Reference{ref},
	}, nil
}

// persistRemoteCapture runs the capture verb on the node under the lease and
// persists the produced bytes as evidence.
func (s *Service) persistRemoteCapture(ctx context.Context, deviceID, node, actor string, lease Session, kind string, request CaptureRequest) (evidence.Reference, error) {
	switch kind {
	case "screenshot":
		artifact, err := s.RemoteScreenshot(ctx, deviceID, actor, lease.LeaseToken, RemoteCaptureOptions{Home: request.Home, Wake: request.Wake})
		if err != nil {
			return evidence.Reference{}, err
		}
		evidenceID := uuid.NewString()
		if err := s.persistArtifact(ctx, evidenceID, artifact.Data, "image"); err != nil {
			return evidence.Reference{}, err
		}
		redaction, err := evidence.CaptureWithPolicy(artifact.Data, artifact.MediaType, evidence.DefaultPolicy, false, false, actor, nil)
		if err != nil {
			return evidence.Reference{}, err
		}
		ref, err := evidence.NewReference(evidenceID, artifact.Data, redaction)
		if err != nil {
			return evidence.Reference{}, err
		}
		ref.Producer = "device-control@" + node
		return ref, nil
	case "recording":
		artifact, err := s.RemoteRecording(ctx, deviceID, actor, lease.LeaseToken, RemoteRecordingOptions{Seconds: request.Seconds, Home: request.Home, Wake: request.Wake})
		if err != nil {
			return evidence.Reference{}, err
		}
		ref, err := s.persistRecordingEvidence(ctx, strategy.RecordingArtifact{Bytes: artifact.Data, Method: "native"}, actor, deviceID, lease.ID, "remote", "device-control@"+node, evidence.ClaimTransition, time.Now().UTC(), false, false)
		if err != nil {
			return evidence.Reference{}, err
		}
		ref.Producer = "device-control@" + node
		return ref, nil
	default:
		return evidence.Reference{}, fmt.Errorf("capture kind %q is not routable", kind)
	}
}

// remoteDeviceIdentity is the cross-node identity a node resolves the device by:
// its ADB serial when known (stable across nodes), else its Bridge id, else the
// local id.
func remoteDeviceIdentity(record devicedomain.Record) string {
	if serial := strings.TrimSpace(record.ADBSerialClaim()); serial != "" {
		return serial
	}
	if serial := strings.TrimSpace(record.Serial); serial != "" {
		return serial
	}
	if bridgeID := strings.TrimSpace(record.BridgeID); bridgeID != "" {
		return bridgeID
	}
	return record.ID
}

// RemoteActuate sends one direct actuation to the node that hosts the device.
// The control plane validates the lease it holds and registers the short-lived
// Bridge reach record before dispatch; the node resolves the cross-node
// identity, confirms the reach record with Bridge, and applies the input under
// its own bounded session (D-034).
func (s *Service) RemoteActuate(ctx context.Context, deviceID, actor, leaseToken string, request DirectActuation) (Audit, error) {
	if s == nil || s.dispatch == nil {
		return Audit{}, ErrFleetDispatchUnavailable
	}
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return Audit{}, fmt.Errorf("device %q is not hosted on a remote node; actuate it locally", deviceID)
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return Audit{}, fmt.Errorf("device %q is hosted on a remote node but has no stable cross-node identity", deviceID)
	}
	token := strings.TrimSpace(leaseToken)
	if token == "" {
		return Audit{}, fmt.Errorf("a held lease token is required to actuate a remote device")
	}
	if err := validateDirectActuationRequest(request); err != nil {
		return Audit{}, err
	}
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return Audit{}, fmt.Errorf("unknown device %q", deviceID)
	}
	args, err := remoteActuationArgs(record, actor, token, request)
	if err != nil {
		return Audit{}, err
	}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: node, Verb: remoteActuationVerb, Args: args,
		DeviceID: deviceID, LeaseToken: token, Actor: actor,
	})
	if err != nil {
		return Audit{}, err
	}
	if run.ExitCode != 0 {
		return Audit{}, fmt.Errorf("remote actuation on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	var envelope struct {
		Audit Audit `json:"audit"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(run.Output)), &envelope); err != nil {
		return Audit{}, fmt.Errorf("decode remote actuation audit from node %q: %w", node, err)
	}
	if envelope.Audit.ID == "" {
		return Audit{}, fmt.Errorf("remote actuation on node %q returned no audit receipt", node)
	}
	envelope.Audit.DeviceID = deviceID
	return envelope.Audit, nil
}

func remoteActuationArgs(record devicedomain.Record, actor, leaseToken string, request DirectActuation) ([]string, error) {
	identity := strings.TrimSpace(remoteDeviceIdentity(record))
	if identity == "" {
		return nil, fmt.Errorf("remote actuation requires a stable cross-node device identity")
	}
	args := []string{identity}
	add := func(flag, value string) {
		if value != "" {
			args = append(args, "--"+flag, value)
		}
	}
	if key := strings.TrimSpace(request.Key); key != "" {
		add("key", key)
	}
	if request.Text != "" {
		add("text", request.Text)
	}
	if media := strings.TrimSpace(request.Media); media != "" {
		add("media", media)
	} else if action := strings.TrimSpace(request.Action); action != "" {
		add("media", action)
	}
	if property := strings.TrimSpace(request.Property); property != "" {
		add("property", property)
	}
	if request.Value != nil {
		encoded, err := json.Marshal(request.Value)
		if err != nil {
			return nil, fmt.Errorf("encode remote actuation value: %w", err)
		}
		add("value-json", string(encoded))
	}
	if transport := strings.TrimSpace(request.Transport); transport != "" {
		add("transport", transport)
	}
	if repeat := request.Repeat; repeat > 0 {
		add("repeat", strconv.Itoa(repeat))
	}
	add("actor", actor)
	add("lease", leaseToken)
	args = append(args, "--json")
	return args, nil
}

// validateDirectActuationRequest mirrors the local direct-actuation contract so
// a malformed remote request fails before dispatch instead of producing a
// node-side attempt.
func validateDirectActuationRequest(request DirectActuation) error {
	inputRequested := request.Key != "" || request.Text != ""
	mediaAction := strings.TrimSpace(request.Media)
	if mediaAction == "" {
		mediaAction = strings.TrimSpace(request.Action)
	}
	requested := 0
	if inputRequested {
		requested++
	}
	if request.Property != "" {
		requested++
	}
	if mediaAction != "" {
		requested++
	}
	if requested != 1 {
		return fmt.Errorf("direct actuation requires exactly one of key/text, media, or property")
	}
	if request.Key != "" && request.Text != "" {
		return fmt.Errorf("direct actuation key and text cannot be combined")
	}
	repeat := request.Repeat
	if repeat == 0 {
		repeat = 1
	}
	if repeat < 1 || repeat > maxDirectActuationRepeat {
		return fmt.Errorf("repeat must be between 1 and %d", maxDirectActuationRepeat)
	}
	if request.Key == "" && repeat != 1 {
		return fmt.Errorf("repeat is supported only for key actuation")
	}
	return nil
}

// remoteOperationTarget reports whether a device should use the remote lane for
// direct actuation. A device hosted on this control plane's own node, or a
// Bridge attachment that also has a current local transport, stays local; a
// remote-only device dispatches to its host node. Local routes always win so a
// node never forwards its own attached hardware back through Bridge.
func (s *Service) remoteOperationTarget(deviceID string) bool {
	if s == nil || s.devices == nil || s.dispatch == nil {
		return false
	}
	if _, _, remote := s.deviceHostRoute(deviceID); !remote {
		return false
	}
	record, found := s.devices.Get(deviceID)
	if !found {
		return true
	}
	if !localDeviceRoute(record) {
		return true
	}
	for _, profile := range record.Transports {
		if profileAvailable(profile) {
			return false
		}
	}
	return true
}
