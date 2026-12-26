package control

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

const (
	remoteFramesVerb           = "device frames"
	remoteFrameStillMaxMS      = int64(5000)
	remoteFrameDispatchTimeout = int64(20)
)

// remoteFramesBatch dispatches one bounded frame batch to the node hosting the
// device and decodes the returned frame bundle artifact (D-069).
func (s *Service) remoteFramesBatch(ctx context.Context, deviceID, actor, leaseToken string, count int, maxMS int64) ([]strategy.Frame, error) {
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return nil, fmt.Errorf("device %q is not hosted on a remote node; capture it locally", deviceID)
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return nil, fmt.Errorf("device %q is hosted on a remote node but has no stable cross-node identity", deviceID)
	}
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return nil, fmt.Errorf("unknown device %q", deviceID)
	}
	identity := strings.TrimSpace(remoteDeviceIdentity(record))
	if identity == "" {
		return nil, fmt.Errorf("remote frames require a stable cross-node device identity")
	}
	args := []string{
		identity,
		"--lease", leaseToken,
		"--actor", actor,
		"--count", strconv.Itoa(count),
		"--max-ms", strconv.FormatInt(maxMS, 10),
	}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: node, Verb: remoteFramesVerb, Args: args,
		DeviceID: deviceID, LeaseToken: leaseToken, Actor: actor, Observation: true,
		TimeoutSeconds: remoteFrameDispatchTimeout,
	})
	if err != nil {
		return nil, err
	}
	if run.ExitCode != 0 {
		return nil, fmt.Errorf("remote frames on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	if len(run.ArtifactRefs) != 1 {
		return nil, fmt.Errorf("remote frames on node %q returned %d frame bundles; expected one", node, len(run.ArtifactRefs))
	}
	artifact, err := s.FetchFleetArtifact(ctx, run.ArtifactRefs[0])
	if err != nil {
		return nil, err
	}
	batch, err := framebundle.Read(bytes.NewReader(artifact.Data))
	if err != nil {
		return nil, fmt.Errorf("decode frame bundle from node %q: %w", node, err)
	}
	frames := make([]strategy.Frame, 0, len(batch))
	for _, frame := range batch {
		captured := frame.CapturedAt
		if captured.IsZero() {
			captured = time.Now().UTC()
		}
		frames = append(frames, strategy.Frame{
			Width: frame.Width, Height: frame.Height, MediaType: strings.ToLower(frame.MediaType),
			Timestamp: captured, Bytes: append([]byte(nil), frame.Bytes...),
		})
	}
	return frames, nil
}

// remoteObserveDeviceTarget reads one still frame from the node that hosts the
// device under a short observation lease. The returned frame is normalized to
// PNG like the local workspace observation path.
func (s *Service) remoteObserveDeviceTarget(ctx context.Context, deviceID string) (strategy.Frame, error) {
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return strategy.Frame{}, ErrDeviceTargetUnknown
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	actor := "device-frame@" + node
	lease, err := s.AcquireObservationContext(ctx, deviceID, actor, time.Minute)
	if err != nil {
		return strategy.Frame{}, err
	}
	defer func() { _, _ = s.ReleaseContext(context.Background(), lease.ID) }()
	frames, err := s.remoteFramesBatch(ctx, deviceID, actor, lease.LeaseToken, 1, remoteFrameStillMaxMS)
	if err != nil {
		return strategy.Frame{}, err
	}
	if len(frames) == 0 {
		return strategy.Frame{}, ErrDeviceTargetUnavailable
	}
	frame, err := normalizeTargetPNG(frames[0])
	if err != nil {
		return strategy.Frame{}, err
	}
	if frame.Timestamp.IsZero() {
		frame.Timestamp = time.Now().UTC()
	}
	return frame, nil
}
