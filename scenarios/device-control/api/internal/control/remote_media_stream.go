package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/bridgemedia"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

const (
	remoteMediaStreamOpenTimeout        = 12 * time.Second
	remoteMediaStreamFirstRecordTimeout = 8 * time.Second
	remoteMediaStreamReachRefresh       = 30 * time.Second
	remoteMediaStreamPolicyRevision     = "device-media-v1"
)

// errRemoteMediaStreamUnsupported lets a viewer fall back to the bounded
// dispatch media lane when the host node does not implement the persistent
// session byte stream (for example during a rolling node upgrade).
var errRemoteMediaStreamUnsupported = errors.New("remote media byte stream is unavailable")

// RemoteMediaStreamRequest opens one persistent Bridge session carrying an
// observation lease's live media bytes. The control plane remains the lease
// authority; Bridge and the node adapter only transport the session.
type RemoteMediaStreamRequest struct {
	NodeID         string
	SessionID      string
	DeviceID       string
	DeviceIdentity string
	Actor          string
	LeaseID        string
	LeaseToken     string
	LeaseEpoch     uint64
	PolicyRevision string
	Mode           string
}

// RemoteMediaStreamConnection is the readable byte stream of one persistent
// media session. TerminalStatus reports Bridge's final close code/reason so
// callers can distinguish an unsupported node adapter from a transport fault.
type RemoteMediaStreamConnection interface {
	io.ReadCloser
	TerminalStatus() (code string, reason string)
}

// RemoteMediaStream opens persistent node media byte streams through Bridge.
type RemoteMediaStream interface {
	Open(ctx context.Context, req RemoteMediaStreamRequest) (RemoteMediaStreamConnection, error)
}

type lazyBridgeMediaStream struct {
	httpClient  *http.Client
	resolveURL  func(context.Context, string) (string, error)
	credentials BridgeCredentialConfig
}

// NewBridgeMediaStream constructs the owner-authenticated persistent media
// stream client. It uses the same Bridge session contract and owner credential
// resolution as the other control-plane Bridge clients.
func NewBridgeMediaStream(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) RemoteMediaStream {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if resolveURL == nil {
		resolveURL = discovery.ResolveScenarioURLDefault
	}
	return &lazyBridgeMediaStream{httpClient: httpClient, resolveURL: resolveURL, credentials: credentials}
}

func (l *lazyBridgeMediaStream) Open(ctx context.Context, req RemoteMediaStreamRequest) (RemoteMediaStreamConnection, error) {
	req.NodeID = strings.TrimSpace(req.NodeID)
	req.DeviceID = strings.TrimSpace(req.DeviceID)
	req.DeviceIdentity = strings.TrimSpace(req.DeviceIdentity)
	req.Actor = strings.TrimSpace(req.Actor)
	req.LeaseID = strings.TrimSpace(req.LeaseID)
	req.LeaseToken = strings.TrimSpace(req.LeaseToken)
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.NodeID == "" || req.DeviceID == "" || req.DeviceIdentity == "" || req.Actor == "" || req.LeaseID == "" || req.LeaseToken == "" {
		return nil, fmt.Errorf("remote media stream requires node, device, identity, actor, lease id and lease token")
	}
	if req.Mode != mediabundle.ModeFrames && req.Mode != mediabundle.ModeH264 {
		return nil, fmt.Errorf("media mode must be %q or %q", mediabundle.ModeFrames, mediabundle.ModeH264)
	}
	if strings.TrimSpace(req.SessionID) == "" {
		req.SessionID = "device-media-" + uuid.NewString()
	}
	epoch := req.LeaseEpoch
	if epoch == 0 {
		epoch = 1
	}
	policy := strings.TrimSpace(req.PolicyRevision)
	if policy == "" {
		policy = remoteMediaStreamPolicyRevision
	}
	client := nodereach.New(nodereach.Config{
		HTTPClient: l.httpClient,
		ResolveBridgeURL: func(callCtx context.Context) (string, error) {
			return l.resolveURL(callCtx, "vrooli-bridge")
		},
		TokenProvider: func(callCtx context.Context) (string, error) {
			scheme, token, err := resolveBridgeOwnerCredential(callCtx, l.credentials)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(scheme) + " " + strings.TrimSpace(token), nil
		},
		ReauthTokenProvider: func(callCtx context.Context) (string, error) {
			scheme, token, err := resolveBridgeOwnerCredential(callCtx, l.credentials)
			if err != nil {
				return "", err
			}
			if strings.EqualFold(strings.TrimSpace(scheme), "LocalSession") {
				return "", nil
			}
			return strings.TrimSpace(token), nil
		},
	})
	session, err := client.Open(ctx, nodereach.OpenRequest{
		NodeID:    req.NodeID,
		SessionID: req.SessionID,
		Binding: &nodereach.SessionBinding{
			SurfaceOwner: "device-control", SurfaceID: req.DeviceID, Transport: "device-media",
			LeaseID: req.LeaseID, LeaseEpoch: epoch, PolicyRevision: policy,
		},
		DropReplay: true,
	}, remoteMediaStreamOpenTimeout)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(bridgemedia.Open{
		DeviceID: req.DeviceIdentity, Actor: req.Actor, LeaseToken: req.LeaseToken, Mode: req.Mode,
	})
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	if _, err := session.WriteCommand(uuid.NewString(), payload); err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("send device media open command: %w", err)
	}
	return &bridgeMediaStreamConnection{session: session}, nil
}

type bridgeMediaStreamConnection struct {
	session *nodereach.Session
}

func (c *bridgeMediaStreamConnection) Read(p []byte) (int, error) {
	if c == nil || c.session == nil {
		return 0, io.EOF
	}
	return c.session.Read(p)
}

func (c *bridgeMediaStreamConnection) Close() error {
	if c == nil || c.session == nil {
		return nil
	}
	return c.session.Close()
}

func (c *bridgeMediaStreamConnection) TerminalStatus() (string, string) {
	if c == nil || c.session == nil {
		return "", ""
	}
	status, ok := c.session.TerminalStatus()
	if !ok {
		return "", ""
	}
	return status.Code, status.Reason
}

type remoteMediaStreamRuntime struct {
	streamCtx context.Context
	conn      RemoteMediaStreamConnection
	closeOnce func()
}

func (r *remoteMediaStreamRuntime) Close() {
	if r != nil && r.closeOnce != nil {
		r.closeOnce()
	}
}

func (r *remoteMediaStreamRuntime) Context() context.Context {
	if r == nil {
		return context.Background()
	}
	return r.streamCtx
}

func (s *Service) startRemoteMediaStream(ctx context.Context, deviceID, mode string) (*remoteMediaStreamRuntime, error) {
	if s == nil || s.mediaStream == nil {
		return nil, errRemoteMediaStreamUnsupported
	}
	node, identity, err := s.remoteMediaTarget(deviceID)
	if err != nil {
		return nil, err
	}
	actor := "device-viewer@" + node
	lease, err := s.AcquireObservationContext(ctx, deviceID, actor, remoteViewerLeaseTTL)
	if err != nil {
		return nil, err
	}
	releaseLease := func() {
		_, _ = s.ReleaseContext(context.Background(), lease.ID)
	}
	releaseReach, reachID, err := s.registerDeviceReach(ctx, FleetJob{
		DeviceID: deviceID, LeaseToken: lease.LeaseToken, Actor: actor, Observation: true,
	})
	if err != nil {
		releaseLease()
		return nil, err
	}
	streamCtx, cancel := context.WithCancelCause(ctx)
	conn, err := s.mediaStream.Open(streamCtx, RemoteMediaStreamRequest{
		NodeID: node, SessionID: "device-media-" + uuid.NewString(), DeviceID: deviceID,
		DeviceIdentity: identity, Actor: actor, LeaseID: lease.ID, LeaseToken: lease.LeaseToken,
		LeaseEpoch: 1, PolicyRevision: remoteMediaStreamPolicyRevision, Mode: mode,
	})
	if err != nil {
		cancel(err)
		releaseReach()
		releaseLease()
		return nil, err
	}
	runtime := &remoteMediaStreamRuntime{streamCtx: streamCtx, conn: conn}
	runtime.closeOnce = func() {
		// The stream must be closed before the Bridge reach and observation
		// lease are released so the node closes its local capture under the
		// authority that created it.
		_ = conn.Close()
		cancel(nil)
		releaseReach()
		releaseLease()
	}
	go s.refreshRemoteMediaStream(streamCtx, lease, actor, reachID, cancel)
	return runtime, nil
}

func (s *Service) refreshRemoteMediaStream(ctx context.Context, lease Session, actor, reachID string, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(remoteMediaStreamReachRefresh)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		refreshCtx, stop := context.WithTimeout(ctx, 10*time.Second)
		_, renewErr := s.renewObservationLease(refreshCtx, lease, remoteViewerLeaseTTL)
		if renewErr == nil && s.leases != nil {
			renewErr = s.leases.Hold(refreshCtx, reachID, lease.LeaseToken, actor, deviceReachTTL)
		}
		stop()
		if renewErr != nil {
			if ctx.Err() == nil {
				cancel(renewErr)
			}
			return
		}
	}
}

type remoteMediaStreamRecord struct {
	bundle mediabundle.Bundle
	err    error
}

func consumeRemoteMediaStream(ctx context.Context, conn RemoteMediaStreamConnection, firstTimeout time.Duration, deliver func(mediabundle.Bundle) error) (bool, error) {
	readCtx, stopRead := context.WithCancel(ctx)
	defer stopRead()
	records := make(chan remoteMediaStreamRecord, 1)
	go func() {
		for {
			bundle, err := mediabundle.ReadRecord(conn)
			select {
			case records <- remoteMediaStreamRecord{bundle: bundle, err: err}:
			case <-readCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	first := time.NewTimer(firstTimeout)
	defer first.Stop()
	firstPending := true
	received := false
	for {
		if err := ctx.Err(); err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return received, cause
			}
			return received, err
		}
		var firstC <-chan time.Time
		if firstPending {
			firstC = first.C
		}
		select {
		case <-ctx.Done():
			err := context.Cause(ctx)
			if err == nil {
				err = ctx.Err()
			}
			return received, err
		case <-firstC:
			_ = conn.Close()
			return received, errRemoteMediaStreamUnsupported
		case record := <-records:
			if record.err != nil {
				code, reason := conn.TerminalStatus()
				if !received && (code == "device_media_unavailable" || errors.Is(record.err, errRemoteMediaStreamUnsupported)) {
					return false, errRemoteMediaStreamUnsupported
				}
				if ctx.Err() != nil {
					if cause := context.Cause(ctx); cause != nil {
						return received, cause
					}
					return received, ctx.Err()
				}
				if errors.Is(record.err, io.EOF) {
					if strings.TrimSpace(reason) == "" {
						reason = "stream ended"
					}
					return received, fmt.Errorf("%w: remote media stream ended: %s", ErrDeviceTargetUnavailable, reason)
				}
				return received, fmt.Errorf("%w: remote media stream failed: %v", ErrDeviceTargetUnavailable, record.err)
			}
			if firstPending {
				firstPending = false
				first.Stop()
			}
			received = true
			if err := deliver(record.bundle); err != nil {
				return received, err
			}
		}
	}
}

func validateRemoteMediaStreamBundle(bundle mediabundle.Bundle, mode string, sessionID *string) error {
	if err := bundle.Validate(); err != nil {
		return fmt.Errorf("%w: invalid remote media bundle: %v", ErrDeviceTargetUnavailable, err)
	}
	if bundle.Mode != mode {
		return fmt.Errorf("%w: remote media stream mode %q does not match %q", ErrDeviceTargetUnavailable, bundle.Mode, mode)
	}
	if *sessionID == "" {
		*sessionID = bundle.SessionID
	} else if bundle.SessionID != *sessionID {
		return fmt.Errorf("%w: remote media stream session changed", ErrDeviceTargetUnavailable)
	}
	return nil
}

func (s *Service) watchRemoteDeviceTargetFramesStream(ctx context.Context, deviceID string, publish func(strategy.Frame)) error {
	runtime, err := s.startRemoteMediaStream(ctx, deviceID, mediabundle.ModeFrames)
	if err != nil {
		return err
	}
	defer runtime.Close()
	var sessionID string
	var after uint64
	_, err = consumeRemoteMediaStream(runtime.Context(), runtime.conn, remoteMediaStreamFirstRecordTimeout, func(bundle mediabundle.Bundle) error {
		if err := validateRemoteMediaStreamBundle(bundle, mediabundle.ModeFrames, &sessionID); err != nil {
			return err
		}
		switch bundle.Status {
		case mediabundle.StatusIdle:
			return nil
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
			return nil
		default:
			return fmt.Errorf("%w: unexpected remote frame bundle status %q", ErrDeviceTargetUnavailable, bundle.Status)
		}
	})
	if err != nil {
		return err
	}
	return nil
}

func (s *Service) watchRemoteDeviceTargetH264Stream(ctx context.Context, id string, publish func(strategy.WorkspaceH264Picture) error) error {
	runtime, err := s.startRemoteMediaStream(ctx, id, mediabundle.ModeH264)
	if err != nil {
		return err
	}
	defer runtime.Close()
	var sessionID string
	var after uint64
	started := false
	lastHeartbeat := time.Now()
	_, err = consumeRemoteMediaStream(runtime.Context(), runtime.conn, remoteMediaStreamFirstRecordTimeout, func(bundle mediabundle.Bundle) error {
		if err := validateRemoteMediaStreamBundle(bundle, mediabundle.ModeH264, &sessionID); err != nil {
			return err
		}
		switch bundle.Status {
		case mediabundle.StatusIdle:
			if started && time.Since(lastHeartbeat) >= remoteH264HeartbeatPeriod {
				if err := publish(strategy.WorkspaceH264Picture{Heartbeat: true}); err != nil {
					return err
				}
				lastHeartbeat = time.Now()
			}
			return nil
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
			return nil
		case mediabundle.StatusStale:
			return fmt.Errorf("%w: remote H.264 continuation is stale; restart from a keyframe", ErrDeviceTargetUnavailable)
		default:
			return fmt.Errorf("%w: unexpected remote H.264 bundle status %q", ErrDeviceTargetUnavailable, bundle.Status)
		}
	})
	if err != nil {
		return err
	}
	return nil
}
