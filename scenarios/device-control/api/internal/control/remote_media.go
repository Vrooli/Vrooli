package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

const (
	remoteMediaOpenVerb       = "device media-open"
	remoteMediaPullVerb       = "device media-pull"
	remoteMediaCloseVerb      = "device media-close"
	remoteMediaPullMaxMS      = int64(1000)
	remoteMediaOpenTimeout    = int64(20)
	remoteMediaPullTimeout    = int64(25)
	remoteMediaCloseTimeout   = int64(15)
	remoteViewerLeaseTTL      = 2 * time.Minute
	remoteH264HeartbeatPeriod = 5 * time.Second
)

// remoteMediaSession is the control-plane handle for one persistent node-side
// live-media capture session. The control plane owns the observation lease; the
// node owns the continuously running capture and closes it when that lease or
// the viewer's session ends (D-072).
type remoteMediaSession struct {
	node      string
	deviceID  string
	identity  string
	sessionID string
	mode      string
	actor     string
	lease     string
}

type remoteMediaOpenReply struct {
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
	Mode      string `json:"mode"`
}

func jsonUnmarshalBounded(raw string, target any) error {
	if len(raw) > maxFleetOutputBytes {
		return fmt.Errorf("reply exceeds %d bytes", maxFleetOutputBytes)
	}
	bounded := []byte(raw)
	if err := json.Unmarshal(bounded, target); err != nil {
		return err
	}
	return nil
}

func (s *Service) remoteMediaTarget(deviceID string) (string, string, error) {
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return "", "", fmt.Errorf("device %q is not hosted on a remote node; view it locally", deviceID)
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return "", "", fmt.Errorf("device %q is hosted on a remote node but has no stable cross-node identity", deviceID)
	}
	record, ok := s.devices.Get(deviceID)
	if !ok {
		return "", "", fmt.Errorf("unknown device %q", deviceID)
	}
	identity := strings.TrimSpace(remoteDeviceIdentity(record))
	if identity == "" {
		return "", "", fmt.Errorf("remote media requires a stable cross-node device identity")
	}
	return node, identity, nil
}

func (s *Service) openRemoteMedia(ctx context.Context, deviceID, actor, leaseToken, mode string) (*remoteMediaSession, error) {
	node, identity, err := s.remoteMediaTarget(deviceID)
	if err != nil {
		return nil, err
	}
	args := []string{identity, "--lease", leaseToken, "--actor", actor, "--mode", mode, "--json"}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: node, Verb: remoteMediaOpenVerb, Args: args,
		DeviceID: deviceID, LeaseToken: leaseToken, Actor: actor, Observation: true,
		TimeoutSeconds: remoteMediaOpenTimeout,
	})
	if err != nil {
		return nil, err
	}
	if run.ExitCode != 0 {
		return nil, fmt.Errorf("remote media open on node %q failed (%s): %s", node, run.Status, strings.TrimSpace(run.Output))
	}
	var reply remoteMediaOpenReply
	if err := jsonUnmarshalBounded(run.Output, &reply); err != nil {
		return nil, fmt.Errorf("decode remote media open from node %q: %w", node, err)
	}
	if strings.TrimSpace(reply.SessionID) == "" {
		return nil, fmt.Errorf("remote media open on node %q returned no session id", node)
	}
	if reply.Mode != "" && reply.Mode != mode {
		return nil, fmt.Errorf("remote media open on node %q returned mode %q, want %q", node, reply.Mode, mode)
	}
	return &remoteMediaSession{
		node: node, deviceID: deviceID, identity: identity, sessionID: reply.SessionID,
		mode: mode, actor: actor, lease: leaseToken,
	}, nil
}

func (s *Service) pullRemoteMedia(ctx context.Context, view *remoteMediaSession, after uint64, maxMS int64) (mediabundle.Bundle, error) {
	args := []string{
		view.identity, "--session", view.sessionID, "--lease", view.lease, "--actor", view.actor,
		"--after", strconv.FormatUint(after, 10), "--max-ms", strconv.FormatInt(maxMS, 10), "--json",
	}
	run, err := s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: view.node, Verb: remoteMediaPullVerb, Args: args,
		DeviceID: view.deviceID, LeaseToken: view.lease, Actor: view.actor, Observation: true,
		TimeoutSeconds: remoteMediaPullTimeout,
	})
	if err != nil {
		return mediabundle.Bundle{}, err
	}
	if run.ExitCode != 0 {
		return mediabundle.Bundle{}, fmt.Errorf("remote media pull on node %q failed (%s): %s", view.node, run.Status, strings.TrimSpace(run.Output))
	}
	if len(run.ArtifactRefs) != 1 {
		return mediabundle.Bundle{}, fmt.Errorf("remote media pull on node %q returned %d media bundles; expected one", view.node, len(run.ArtifactRefs))
	}
	artifact, err := s.FetchFleetArtifact(ctx, run.ArtifactRefs[0])
	if err != nil {
		return mediabundle.Bundle{}, err
	}
	bundle, err := mediabundle.Read(bytes.NewReader(artifact.Data))
	if err != nil {
		return mediabundle.Bundle{}, fmt.Errorf("decode media bundle from node %q: %w", view.node, err)
	}
	if bundle.SessionID != view.sessionID {
		return mediabundle.Bundle{}, fmt.Errorf("media bundle from node %q belongs to another session", view.node)
	}
	if bundle.Mode != view.mode {
		return mediabundle.Bundle{}, fmt.Errorf("media bundle from node %q has mode %q, want %q", view.node, bundle.Mode, view.mode)
	}
	return bundle, nil
}

func (s *Service) closeRemoteMedia(view *remoteMediaSession) {
	if view == nil || view.sessionID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(remoteMediaCloseTimeout)*time.Second)
	defer cancel()
	args := []string{view.identity, "--session", view.sessionID, "--lease", view.lease, "--actor", view.actor, "--json"}
	_, _ = s.DispatchDeviceVerb(ctx, FleetJob{
		NodeID: view.node, Verb: remoteMediaCloseVerb, Args: args,
		DeviceID: view.deviceID, LeaseToken: view.lease, Actor: view.actor, Observation: true,
		TimeoutSeconds: remoteMediaCloseTimeout,
	})
}

// watchRemoteDeviceTargetFrames owns one remote live viewer through a
// persistent node-side frame session: the node captures continuously between
// bounded latest-frame pulls, while the control plane renews the observation
// lease and closes the session on viewer exit or authority loss (D-072).
func (s *Service) watchRemoteDeviceTargetFrames(ctx context.Context, deviceID string, publish func(strategy.Frame)) error {
	if publish == nil {
		return ErrDeviceTargetUnavailable
	}
	if s.mediaStream != nil {
		err := s.watchRemoteDeviceTargetFramesStream(ctx, deviceID, publish)
		if !errors.Is(err, errRemoteMediaStreamUnsupported) {
			return err
		}
	}
	node, _, remote := s.deviceHostRoute(deviceID)
	if !remote {
		return ErrDeviceTargetUnknown
	}
	if _, routable := s.routableRemoteNode(deviceID); !routable {
		return ErrDeviceTargetUnavailable
	}
	actor := "device-viewer@" + node
	lease, err := s.AcquireObservationContext(ctx, deviceID, actor, remoteViewerLeaseTTL)
	if err != nil {
		return err
	}
	defer func() { _, _ = s.ReleaseContext(context.Background(), lease.ID) }()
	view, err := s.openRemoteMedia(ctx, deviceID, actor, lease.LeaseToken, mediabundle.ModeFrames)
	if err != nil {
		return err
	}
	defer s.closeRemoteMedia(view)
	var after uint64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		lease, err = s.renewObservationLease(ctx, lease, remoteViewerLeaseTTL)
		if err != nil {
			return err
		}
		bundle, pullErr := s.pullRemoteMedia(ctx, view, after, remoteMediaPullMaxMS)
		if pullErr != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			return pullErr
		}
		switch bundle.Status {
		case mediabundle.StatusIdle:
			continue
		case mediabundle.StatusFrames:
			for _, item := range bundle.Frames {
				if item.Seq <= after {
					continue
				}
				after = item.Seq
				captured := item.CapturedAt
				if captured.IsZero() {
					captured = time.Now().UTC()
				}
				publish(strategy.Frame{
					Width: item.Width, Height: item.Height, MediaType: strings.ToLower(item.MediaType),
					Timestamp: captured, Bytes: append([]byte(nil), item.Bytes...),
				})
			}
		default:
			return fmt.Errorf("%w: unexpected remote frame bundle status %q", ErrDeviceTargetUnavailable, bundle.Status)
		}
	}
}

// watchRemoteDeviceTargetH264Pictures streams encoded H.264 pictures from the
// node's persistent capture session. It requires a keyframe for the first
// picture and refuses a stale continuation rather than skipping dependent
// pictures; a motionless display receives heartbeats after the first picture.
func (s *Service) watchRemoteDeviceTargetH264Pictures(ctx context.Context, id string, publish func(strategy.WorkspaceH264Picture) error) error {
	if publish == nil {
		return ErrDeviceTargetUnavailable
	}
	if s.mediaStream != nil {
		err := s.watchRemoteDeviceTargetH264Stream(ctx, id, publish)
		if !errors.Is(err, errRemoteMediaStreamUnsupported) {
			return err
		}
	}
	node, _, remote := s.deviceHostRoute(id)
	if !remote {
		return ErrDeviceTargetUnknown
	}
	if _, routable := s.routableRemoteNode(id); !routable {
		return ErrDeviceTargetUnavailable
	}
	actor := "device-viewer@" + node
	lease, err := s.AcquireObservationContext(ctx, id, actor, remoteViewerLeaseTTL)
	if err != nil {
		return err
	}
	defer func() { _, _ = s.ReleaseContext(context.Background(), lease.ID) }()
	view, err := s.openRemoteMedia(ctx, id, actor, lease.LeaseToken, mediabundle.ModeH264)
	if err != nil {
		return err
	}
	defer s.closeRemoteMedia(view)
	var after uint64
	started := false
	lastHeartbeat := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		lease, err = s.renewObservationLease(ctx, lease, remoteViewerLeaseTTL)
		if err != nil {
			return err
		}
		bundle, pullErr := s.pullRemoteMedia(ctx, view, after, remoteMediaPullMaxMS)
		if pullErr != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			return pullErr
		}
		switch bundle.Status {
		case mediabundle.StatusIdle:
			if started && time.Since(lastHeartbeat) >= remoteH264HeartbeatPeriod {
				if err := publish(strategy.WorkspaceH264Picture{Heartbeat: true}); err != nil {
					return err
				}
				lastHeartbeat = time.Now()
			}
		case mediabundle.StatusPictures:
			for index, picture := range bundle.Pictures {
				if picture.Seq <= after {
					continue
				}
				if after > 0 && picture.Seq != after+1 {
					return fmt.Errorf("%w: remote H.264 picture sequence gap", ErrDeviceTargetUnavailable)
				}
				if !started && index == 0 && !picture.Keyframe {
					return fmt.Errorf("%w: remote H.264 stream did not begin with a keyframe", ErrDeviceTargetUnavailable)
				}
				after = picture.Seq
				captured := picture.CapturedAt
				if captured.IsZero() {
					captured = time.Now().UTC()
				}
				if err := publish(strategy.WorkspaceH264Picture{
					AnnexB: append([]byte(nil), picture.AnnexB...), Keyframe: picture.Keyframe,
					ReceivedAt: captured, Width: picture.Width, Height: picture.Height,
				}); err != nil {
					return err
				}
				started = true
				lastHeartbeat = time.Now()
			}
		case mediabundle.StatusStale:
			return fmt.Errorf("%w: remote H.264 continuation is stale; restart from a keyframe", ErrDeviceTargetUnavailable)
		default:
			return fmt.Errorf("%w: unexpected remote H.264 bundle status %q", ErrDeviceTargetUnavailable, bundle.Status)
		}
	}
}
