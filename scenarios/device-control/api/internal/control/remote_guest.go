package control

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/platform-go/substrate"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	remoteGuestOpenVerb         = "guest open"
	remoteGuestCloseVerb        = "guest close"
	remoteGuestStatusVerb       = "guest status"
	remoteGuestOpenTimeout      = int64(175)
	remoteGuestCloseTimeout     = int64(15)
	remoteGuestStatusTimeout    = int64(10)
	remoteGuestHoldTTL          = 3 * time.Minute
	remoteGuestStatusHoldTTL    = 30 * time.Second
	remoteGuestStatusPollPeriod = 5 * time.Second
	remoteGuestStatusFailures   = 3
)

type remoteGuestOpenReply struct {
	ReachID string `json:"reach_id"`
	GuestID string `json:"guest_id"`
	Serial  string `json:"serial"`
	Name    string `json:"name"`
	Model   string `json:"model"`
}

type remoteGuestStatusReply struct {
	Alive        bool   `json:"alive"`
	Reason       string `json:"reason"`
	ReachID      string `json:"reach_id"`
	GuestID      string `json:"guest_id"`
	Serial       string `json:"serial"`
	Name         string `json:"name"`
	Model        string `json:"model"`
	LastUsedAt   string `json:"last_used_at"`
	IdleDeadline string `json:"idle_deadline"`
	ExpiresAt    string `json:"expires_at"`
}

// GuestStartRequest carries the durable identity a caller assigns to a guest.
// PoolKey and Studio are optional; when present they let a restored routed
// guest reclaim its existing Studio boot id or Agent run slot (D-078).
type GuestStartRequest struct {
	Owner   string
	PoolKey string
	Studio  bool
}

// RestoredRoutedGuest is one synthetic remote guest reinstated from durable
// metadata after a control-plane restart. Callers such as GuestPool use the
// stored pool identity to reattach their in-memory session.
type RestoredRoutedGuest struct {
	Guest     *IsolatedAndroid
	ReachID   string
	NodeID    string
	Owner     string
	PoolKey   string
	Studio    bool
	ExpiresAt time.Time
	Binding   *DeviceTargetRunBinding
}

type remoteGuestOpenData struct {
	NodeID    string
	ReachID   string
	Actor     string
	Token     string
	Owner     string
	PoolKey   string
	Studio    bool
	Serial    string
	Name      string
	Model     string
	Plan      substrate.LaunchPlan
	ExpiresAt time.Time
}

type remoteGuestRuntime struct {
	guest      *IsolatedAndroid
	finish     func()
	startWatch func()
}

// StartGuest opens an isolated Android guest on the first placement candidate
// that can host it: the local provider when this host offers a usable guest
// substrate, otherwise a trusted fleet node through Bridge (D-073). The
// returned IsolatedAndroid always carries a working control service for its
// workspace target, even when the guest runs on another node.
func (s *Service) StartGuest(ctx context.Context, owner string) (*IsolatedAndroid, error) {
	return s.StartGuestRequest(ctx, GuestStartRequest{Owner: owner})
}

// StartGuestRequest is StartGuest with the durable caller identity used to
// restore a routed guest after a control-plane restart.
func (s *Service) StartGuestRequest(ctx context.Context, request GuestStartRequest) (*IsolatedAndroid, error) {
	if s == nil {
		return nil, ErrAndroidEmulatorUnavailable
	}
	verdict := s.GuestPlacement(ctx)
	var lastErr error
	for _, candidate := range verdict.Candidates {
		switch candidate.Transport {
		case "local":
			guest, err := StartIsolatedAndroid(ctx, request.Owner)
			if err == nil {
				return guest, nil
			}
			lastErr = err
		case "bridge":
			if strings.TrimSpace(candidate.NodeID) == "" {
				continue
			}
			guest, err := s.startRemoteIsolatedAndroidForRequest(ctx, candidate.NodeID, request)
			if err == nil {
				return guest, nil
			}
			lastErr = err
		default:
			// A rented/cloud guest requires explicit cost approval; do not
			// auto-select it from a generic guest request.
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ErrAndroidEmulatorUnavailable
}

// GuestReadiness answers whether any placement candidate can currently host a
// guest, preferring a verified local provider and falling back to a reachable
// trusted fleet node when the local host cannot.
func (s *Service) GuestReadiness(ctx context.Context) (bool, string) {
	localReason := (AndroidEmulators{}).GuestUnavailable(ctx)
	if localReason == "" {
		return true, ""
	}
	if s != nil {
		verdict := s.GuestPlacement(ctx)
		for _, candidate := range verdict.Candidates {
			if candidate.Transport == "bridge" && strings.TrimSpace(candidate.NodeID) != "" {
				return true, ""
			}
		}
	}
	return false, localReason
}

func (s *Service) startRemoteIsolatedAndroid(ctx context.Context, nodeID, owner string) (*IsolatedAndroid, error) {
	return s.startRemoteIsolatedAndroidForRequest(ctx, nodeID, GuestStartRequest{Owner: owner})
}

func (s *Service) startRemoteIsolatedAndroidForRequest(ctx context.Context, nodeID string, request GuestStartRequest) (*IsolatedAndroid, error) {
	if s.dispatch == nil || s.leases == nil {
		return nil, ErrAndroidEmulatorUnavailable
	}
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return nil, ErrAndroidEmulatorUnavailable
	}
	owner := strings.TrimSpace(request.Owner)
	reachID := "guest-" + uuid.NewString()
	token := uuid.NewString()
	actor := "device-control-guest"
	host := strings.TrimSpace(s.hostNodeID)
	if host != "" {
		actor = "device-control-guest@" + host
	}
	if err := s.leases.Hold(ctx, reachID, token, actor, remoteGuestHoldTTL); err != nil {
		return nil, fmt.Errorf("%w: hold guest reach: %v", ErrAndroidEmulatorUnavailable, err)
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.leases.Release(releaseCtx, reachID, token)
	}()
	run, err := s.dispatch.Dispatch(ctx, FleetJob{
		NodeID: nodeID, Verb: remoteGuestOpenVerb,
		Args:     []string{reachID, "--lease", token, "--actor", actor, "--json"},
		DeviceID: reachID, LeaseToken: token, Actor: actor, Observation: true,
		TimeoutSeconds: remoteGuestOpenTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAndroidEmulatorUnavailable, err)
	}
	if run.ExitCode != 0 {
		if strings.Contains(strings.ToLower(run.Output), "emulator_busy") || strings.Contains(run.Output, "another Android emulator") {
			return nil, ErrAndroidEmulatorBusy
		}
		return nil, fmt.Errorf("%w: %s", ErrAndroidEmulatorUnavailable, strings.TrimSpace(run.Output))
	}
	var reply remoteGuestOpenReply
	if err := json.Unmarshal([]byte(run.Output), &reply); err != nil {
		return nil, fmt.Errorf("%w: decode guest open reply: %v", ErrAndroidEmulatorUnavailable, err)
	}
	if reply.GuestID == "" || reply.Serial == "" {
		return nil, ErrAndroidEmulatorUnavailable
	}

	now := time.Now().UTC()
	runtime, err := s.newRemoteGuestRuntime(ctx, remoteGuestOpenData{
		NodeID: nodeID, ReachID: reachID, Actor: actor, Token: token, Owner: owner,
		PoolKey: strings.TrimSpace(request.PoolKey), Studio: request.Studio,
		Serial: reply.Serial, Name: firstNonEmpty(reply.Name, "Temporary Android"),
		Model: reply.Model, Plan: guestPlanFromReply(run.Output), ExpiresAt: now.Add(routedGuestTTL),
	}, false)
	if err != nil {
		return nil, err
	}
	if err := s.persistRemoteGuest(ctx, storedRoutedGuest{
		ReachID: reachID, NodeID: nodeID, Actor: actor, Serial: reply.Serial,
		Name: firstNonEmpty(reply.Name, "Temporary Android"), Model: reply.Model,
		Owner: owner, PoolKey: strings.TrimSpace(request.PoolKey), Studio: request.Studio,
		ExpiresAt: now.Add(routedGuestTTL), Plan: runtime.guest.Plan, CreatedAt: now,
	}, token); err != nil {
		// Persistence is best-effort so a host without a credential authority
		// keeps its existing ephemeral routed-guest behavior. A persisted
		// metadata row is never written without its authority-held token.
		// #nosec G104 -- non-fatal fallback; the guest remains live and owned.
		log.Printf("persist routed guest %s: %v", reachID, err)
	}
	runtime.startWatch()
	return runtime.guest, nil
}

func (s *Service) newRemoteGuestRuntime(ctx context.Context, data remoteGuestOpenData, allowOffline bool) (*remoteGuestRuntime, error) {
	remote := New(s.registry)
	remote.dispatch = s.dispatch
	remote.leases = s.leases
	remote.artifacts = s.artifacts
	remote.hostNodeID = s.hostNodeID
	remote.hostOS = s.hostOS
	now := time.Now().UTC()
	remote.devices.UpsertIdentity(devicedomain.Record{
		ID: data.ReachID, Name: firstNonEmpty(data.Name, "Temporary Android"), Kind: "emulator",
		Serial: data.Serial, Model: data.Model, StrategyID: "android-adb", Transport: "usb",
		TransportKind: strategy.TransportKindADB, Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		HostNodeID: data.NodeID, ObservedAt: now,
	})
	target, err := remote.GetDeviceTarget(ctx, data.ReachID, data.Owner)
	if err != nil {
		if !allowOffline {
			_ = s.closeRemoteGuest(data.NodeID, data.ReachID, data.Token, data.Actor)
			remote.devices.Forget(data.ReachID)
			return nil, fmt.Errorf("%w: %v", ErrAndroidEmulatorUnavailable, err)
		}
		target = DeviceTarget{ID: data.ReachID, Kind: "emulator", Name: firstNonEmpty(data.Name, "Temporary Android"), Availability: "offline", Driver: "idle"}
	}

	var closeOnce sync.Once
	var finishOnce sync.Once
	var closeErr error
	done := make(chan struct{})
	finish := func() {
		finishOnce.Do(func() {
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = remote.QuiesceObservers(shutdown)
			cancel()
			remote.devices.Forget(data.ReachID)
			s.clearRemoteGuestActive(data.ReachID)
			s.deleteStoredRemoteGuest(context.Background(), data.ReachID)
			close(done)
		})
	}
	closeFn := func() error {
		closeOnce.Do(func() {
			closeErr = s.closeRemoteGuest(data.NodeID, data.ReachID, data.Token, data.Actor)
			finish()
		})
		return closeErr
	}
	guest := &IsolatedAndroid{
		Service: remote, Target: target, Done: done, Close: closeFn, Plan: data.Plan,
		recordBinding: func(recordCtx context.Context, binding DeviceTargetRunBinding) error {
			return s.persistRemoteGuestBinding(recordCtx, data.ReachID, binding)
		},
	}
	s.markRemoteGuestActive(data.ReachID)
	return &remoteGuestRuntime{
		guest: guest, finish: finish,
		startWatch: func() {
			go s.watchRemoteGuest(data.NodeID, data.ReachID, data.Token, data.Actor, finish, done)
		},
	}, nil
}

// watchRemoteGuest keeps a synthetic remote guest honest: the node owns the
// guest's real lifetime (exit, idle or age), so the control plane periodically
// asks whether it is still alive. Expected loss closes the synthetic target's
// Done channel promptly without waiting for a close dispatch; a bounded run of
// transport failures is treated the same way so an unreachable node cannot keep
// a dead target visible forever. The status probe never refreshes node idle
// time (D-074).
func (s *Service) watchRemoteGuest(nodeID, reachID, token, actor string, finish func(), done <-chan struct{}) {
	interval := s.remoteGuestPollInterval
	if interval <= 0 {
		interval = remoteGuestStatusPollPeriod
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(remoteGuestStatusTimeout+1)*time.Second)
		status, err := s.probeRemoteGuestStatus(ctx, nodeID, reachID, token, actor)
		cancel()
		if err != nil {
			failures++
			if failures >= remoteGuestStatusFailures {
				finish()
				return
			}
			continue
		}
		failures = 0
		if !status.Alive {
			finish()
			return
		}
	}
}

func (s *Service) probeRemoteGuestStatus(ctx context.Context, nodeID, reachID, token, actor string) (remoteGuestStatusReply, error) {
	if s.dispatch == nil || s.leases == nil {
		return remoteGuestStatusReply{}, ErrAndroidEmulatorUnavailable
	}
	if err := s.leases.Hold(ctx, reachID, token, actor, remoteGuestStatusHoldTTL); err != nil {
		return remoteGuestStatusReply{}, fmt.Errorf("hold guest status reach: %w", err)
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.leases.Release(releaseCtx, reachID, token)
	}()
	run, err := s.dispatch.Dispatch(ctx, FleetJob{
		NodeID: nodeID, Verb: remoteGuestStatusVerb,
		Args:     []string{reachID, "--lease", token, "--actor", actor, "--json"},
		DeviceID: reachID, LeaseToken: token, Actor: actor, Observation: true,
		TimeoutSeconds: remoteGuestStatusTimeout,
	})
	if err != nil {
		return remoteGuestStatusReply{}, err
	}
	if run.ExitCode != 0 {
		return remoteGuestStatusReply{}, fmt.Errorf("guest status on node %q failed (%s): %s", nodeID, run.Status, strings.TrimSpace(run.Output))
	}
	var reply remoteGuestStatusReply
	if err := jsonUnmarshalBounded(run.Output, &reply); err != nil {
		return remoteGuestStatusReply{}, fmt.Errorf("decode guest status from node %q: %w", nodeID, err)
	}
	if reply.ReachID != "" && reply.ReachID != reachID {
		return remoteGuestStatusReply{}, fmt.Errorf("guest status from node %q belongs to another reach", nodeID)
	}
	return reply, nil
}

func guestPlanFromReply(raw string) (plan substrate.LaunchPlan) {
	// The node's JSON carries a launch plan; decode it best-effort without
	// making the open fail when a fixture omits it.
	var wrapper struct {
		Plan substrate.LaunchPlan `json:"plan"`
	}
	_ = json.Unmarshal([]byte(raw), &wrapper)
	return wrapper.Plan
}

func (s *Service) closeRemoteGuest(nodeID, reachID, token, actor string) error {
	if s.dispatch == nil {
		return ErrAndroidEmulatorUnavailable
	}
	holdCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err := s.leases.Hold(holdCtx, reachID, token, actor, deviceReachTTL)
	cancel()
	if err != nil {
		return fmt.Errorf("%w: hold guest close reach: %v", ErrAndroidEmulatorUnavailable, err)
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.leases.Release(releaseCtx, reachID, token)
	}()
	closeCtx, cancelClose := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelClose()
	run, err := s.dispatch.Dispatch(closeCtx, FleetJob{
		NodeID: nodeID, Verb: remoteGuestCloseVerb,
		Args:     []string{reachID, "--lease", token, "--actor", actor, "--json"},
		DeviceID: reachID, LeaseToken: token, Actor: actor, Observation: true,
		TimeoutSeconds: remoteGuestCloseTimeout,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAndroidEmulatorUnavailable, err)
	}
	if run.ExitCode != 0 {
		return fmt.Errorf("%w: %s", ErrAndroidEmulatorUnavailable, strings.TrimSpace(run.Output))
	}
	return nil
}
