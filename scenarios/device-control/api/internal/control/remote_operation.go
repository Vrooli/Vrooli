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
