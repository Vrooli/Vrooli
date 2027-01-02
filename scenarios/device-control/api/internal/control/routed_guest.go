package control

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	routedGuestTTL          = 30 * time.Minute
	routedGuestIdle         = 5 * time.Minute
	routedGuestMaxSessions  = 2
	routedGuestWatchPeriod  = time.Second
	routedGuestSyncPeriod   = 30 * time.Second
	routedGuestCloseTimeout = 5 * time.Second
)

// RoutedGuestInfo is the node-side handle a remote control plane receives when
// it opens a persistent isolated Android guest. The guest stays resident on the
// node between bounded Bridge operations; the reach token authorizes close and
// the control plane owns all workspace leases.
type RoutedGuestInfo struct {
	ReachID string               `json:"reach_id"`
	GuestID string               `json:"guest_id"`
	Serial  string               `json:"serial"`
	Name    string               `json:"name"`
	Model   string               `json:"model,omitempty"`
	Plan    substrate.LaunchPlan `json:"plan,omitempty"`
}

// RoutedGuestStatus is the node-side liveness answer for a routed guest. A
// missing or stopped guest is a normal structured answer (Alive=false) rather
// than an error, so the control plane can distinguish expected loss from an
// authorization failure. Reading status never refreshes the guest's idle clock.
type RoutedGuestStatus struct {
	Alive        bool   `json:"alive"`
	Reason       string `json:"reason,omitempty"`
	ReachID      string `json:"reach_id"`
	GuestID      string `json:"guest_id,omitempty"`
	Serial       string `json:"serial,omitempty"`
	Name         string `json:"name,omitempty"`
	Model        string `json:"model,omitempty"`
	LastUsedAt   string `json:"last_used_at,omitempty"`
	IdleDeadline string `json:"idle_deadline,omitempty"`
	ExpiresAt    string `json:"expires_at,omitempty"`
}

type routedGuestSession struct {
	reachID   string
	deviceID  string
	actor     string
	tokenHash string
	serial    string
	name      string
	model     string

	mu        sync.Mutex
	ready     bool
	guest     *IsolatedAndroid
	lastUse   time.Time
	expiresAt time.Time
	closed    bool

	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func (s *Service) deviceStrategy(deviceID string) (strategy.Strategy, bool) {
	if s == nil || strings.TrimSpace(deviceID) == "" {
		return nil, false
	}
	s.deviceStrategyMu.RLock()
	defer s.deviceStrategyMu.RUnlock()
	strategy, ok := s.deviceStrategies[deviceID]
	return strategy, ok
}

func (s *Service) setDeviceStrategy(deviceID string, adapter strategy.Strategy) {
	if s == nil || strings.TrimSpace(deviceID) == "" || adapter == nil {
		return
	}
	s.deviceStrategyMu.Lock()
	if s.deviceStrategies == nil {
		s.deviceStrategies = map[string]strategy.Strategy{}
	}
	s.deviceStrategies[deviceID] = adapter
	s.deviceStrategyMu.Unlock()
}

func (s *Service) clearDeviceStrategy(deviceID string) {
	if s == nil {
		return
	}
	s.deviceStrategyMu.Lock()
	delete(s.deviceStrategies, deviceID)
	s.deviceStrategyMu.Unlock()
}

func (s *Service) routedGuestReachID(deviceID string) string {
	if s == nil || strings.TrimSpace(deviceID) == "" {
		return ""
	}
	s.routedGuestMu.Lock()
	defer s.routedGuestMu.Unlock()
	return s.routedGuestByDevice[deviceID]
}

func (s *Service) isRoutedGuestDevice(deviceID string) bool {
	return s.routedGuestReachID(deviceID) != ""
}

func (s *Service) touchRoutedGuest(deviceID string) {
	if s == nil || strings.TrimSpace(deviceID) == "" {
		return
	}
	s.routedGuestMu.Lock()
	reachID := s.routedGuestByDevice[deviceID]
	session := s.routedGuests[reachID]
	s.routedGuestMu.Unlock()
	if session == nil {
		return
	}
	session.mu.Lock()
	if !session.closed {
		session.lastUse = time.Now().UTC()
	}
	session.mu.Unlock()
}

func (s *Service) routedGuestMap() map[string]*routedGuestSession {
	if s.routedGuests == nil {
		s.routedGuests = map[string]*routedGuestSession{}
	}
	if s.routedGuestByDevice == nil {
		s.routedGuestByDevice = map[string]string{}
	}
	return s.routedGuests
}

// RoutedGuestOpen admits a Bridge-confirmed reach token, boots a fresh isolated
// Android guest, and attaches its adapter to this node's primary service as an
// exact per-device strategy override (D-073). The guest is addressable by the
// normal node verbs until it is closed, expires, idles out or exits.
func (s *Service) RoutedGuestOpen(ctx context.Context, reachID, actor, leaseToken string) (RoutedGuestInfo, error) {
	reachID = strings.TrimSpace(reachID)
	leaseToken = strings.TrimSpace(leaseToken)
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "routed-guest"
	}
	if reachID == "" || len(reachID) > 128 || strings.ContainsAny(reachID, " \t\r\n/\\") {
		return RoutedGuestInfo{}, fmt.Errorf("routed guest reach id is invalid")
	}
	if leaseToken == "" {
		return RoutedGuestInfo{}, ErrDeviceTargetLease
	}
	if !s.routedLeaseHeld(ctx, reachID, leaseToken) {
		return RoutedGuestInfo{}, ErrDeviceTargetLease
	}
	s.routedGuestMu.Lock()
	sessionMap := s.routedGuestMap()
	_, alreadyExists := sessionMap[reachID]
	if alreadyExists || len(sessionMap) >= routedGuestMaxSessions {
		s.routedGuestMu.Unlock()
		if alreadyExists {
			return RoutedGuestInfo{}, fmt.Errorf("routed guest reach %q already has an active session", reachID)
		}
		return RoutedGuestInfo{}, ErrAndroidEmulatorBusy
	}
	now := time.Now().UTC()
	session := &routedGuestSession{
		reachID: reachID, actor: actor, tokenHash: sessions.Digest(leaseToken),
		lastUse: now, expiresAt: now.Add(routedGuestTTL), done: make(chan struct{}),
	}
	sessionMap[reachID] = session
	s.routedGuestMu.Unlock()

	boot := s.routedGuestBoot
	if boot == nil {
		boot = StartIsolatedAndroid
	}
	guest, err := boot(ctx, actor)
	if err != nil {
		s.discardRoutedGuestReservation(session)
		if errors.Is(err, ErrAndroidEmulatorBusy) || errors.Is(err, ErrAndroidEmulatorUnavailable) {
			return RoutedGuestInfo{}, err
		}
		return RoutedGuestInfo{}, fmt.Errorf("%w: %v", ErrAndroidEmulatorUnavailable, err)
	}
	if guest == nil || guest.Service == nil || guest.adapter == nil || strings.TrimSpace(guest.Target.ID) == "" {
		if guest != nil && guest.Close != nil {
			_ = guest.Close()
		}
		s.discardRoutedGuestReservation(session)
		return RoutedGuestInfo{}, ErrAndroidEmulatorUnavailable
	}
	record, found := guest.Service.devices.Get(guest.Target.ID)
	if !found {
		_ = guest.Close()
		s.discardRoutedGuestReservation(session)
		return RoutedGuestInfo{}, ErrAndroidEmulatorUnavailable
	}
	record.HostNodeID, record.BridgeID, record.BridgeKind = "", "", ""
	record.ObservedAt = time.Now().UTC()
	record = s.devices.UpsertIdentity(record)
	s.setDeviceStrategy(record.ID, guest.adapter)
	guestCtx, cancel := context.WithCancel(context.Background())
	session.mu.Lock()
	session.deviceID, session.guest, session.cancel, session.ready = record.ID, guest, cancel, true
	session.lastUse = time.Now().UTC()
	session.mu.Unlock()
	s.routedGuestMu.Lock()
	s.routedGuestByDevice[record.ID] = reachID
	s.routedGuestMu.Unlock()

	info := RoutedGuestInfo{
		ReachID: reachID, GuestID: record.ID,
		Serial: firstNonEmpty(record.ADBSerialClaim(), record.Serial, record.ID),
		Name:   firstNonEmpty(record.Name, guest.Target.Name, "Temporary Android"),
		Model:  record.Model, Plan: guest.Plan,
	}
	session.mu.Lock()
	session.serial, session.name, session.model = info.Serial, info.Name, info.Model
	session.mu.Unlock()
	go s.watchRoutedGuestSession(guestCtx, session)
	return info, nil
}

func (s *Service) discardRoutedGuestReservation(session *routedGuestSession) {
	session.mu.Lock()
	session.closed = true
	session.mu.Unlock()
	close(session.done)
	s.routedGuestMu.Lock()
	if s.routedGuests[session.reachID] == session {
		delete(s.routedGuests, session.reachID)
	}
	s.routedGuestMu.Unlock()
}

func (s *Service) watchRoutedGuestSession(ctx context.Context, session *routedGuestSession) {
	watch := time.NewTicker(routedGuestWatchPeriod)
	defer watch.Stop()
	sync := time.NewTicker(routedGuestSyncPeriod)
	defer sync.Stop()
	var guestDone <-chan struct{}
	session.mu.Lock()
	if session.guest != nil {
		guestDone = session.guest.Done
	}
	session.mu.Unlock()
	for {
		select {
		case <-session.done:
			return
		case <-guestDone:
			s.stopRoutedGuest(session)
			return
		case <-ctx.Done():
			s.stopRoutedGuest(session)
			return
		case now := <-watch.C:
			session.mu.Lock()
			closed, lastUse, expires := session.closed, session.lastUse, session.expiresAt
			session.mu.Unlock()
			if closed {
				return
			}
			if !now.Before(expires) || now.Sub(lastUse) > routedGuestIdle {
				s.stopRoutedGuest(session)
				return
			}
		case <-sync.C:
			s.refreshRoutedGuestRecord(session)
		}
	}
}

func (s *Service) refreshRoutedGuestRecord(session *routedGuestSession) {
	session.mu.Lock()
	guest := session.guest
	closed := session.closed
	session.mu.Unlock()
	if closed || guest == nil || guest.Service == nil {
		return
	}
	record, found := guest.Service.devices.Get(session.deviceID)
	if !found {
		return
	}
	record.HostNodeID, record.BridgeID, record.BridgeKind = "", "", ""
	s.devices.UpsertIdentity(record)
}

func (s *Service) stopRoutedGuest(session *routedGuestSession) {
	if session == nil {
		return
	}
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		<-session.done
		return
	}
	session.closed = true
	guest := session.guest
	deviceID := session.deviceID
	cancel := session.cancel
	session.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.clearDeviceStrategy(deviceID)
	s.routedGuestMu.Lock()
	if s.routedGuests[session.reachID] == session {
		delete(s.routedGuests, session.reachID)
	}
	if s.routedGuestByDevice[deviceID] == session.reachID {
		delete(s.routedGuestByDevice, deviceID)
	}
	s.routedGuestMu.Unlock()
	if deviceID != "" {
		s.devices.Forget(deviceID)
	}
	if guest != nil && guest.Close != nil {
		done := make(chan struct{})
		go func() {
			_ = guest.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(routedGuestCloseTimeout):
		}
	}
	close(session.done)
}

// RoutedGuestStatus reports whether the routed guest for reachID is still
// alive. The token must match the session opened with that reach and the reach
// must still be confirmed with Bridge; an absent session is a normal
// Alive=false answer so the control plane can close its synthetic target. Status
// is observational and deliberately does not extend the idle deadline (D-074).
func (s *Service) RoutedGuestStatus(ctx context.Context, reachID, leaseToken string) (RoutedGuestStatus, error) {
	reachID = strings.TrimSpace(reachID)
	leaseToken = strings.TrimSpace(leaseToken)
	if reachID == "" {
		return RoutedGuestStatus{}, fmt.Errorf("routed guest reach id is required")
	}
	if leaseToken == "" || !s.routedLeaseHeld(ctx, reachID, leaseToken) {
		return RoutedGuestStatus{}, ErrDeviceTargetLease
	}
	s.routedGuestMu.Lock()
	session := s.routedGuestMap()[reachID]
	s.routedGuestMu.Unlock()
	if session == nil {
		return RoutedGuestStatus{ReachID: reachID, Alive: false, Reason: "not_found"}, nil
	}
	if subtle.ConstantTimeCompare([]byte(session.tokenHash), []byte(sessions.Digest(leaseToken))) != 1 {
		return RoutedGuestStatus{}, ErrDeviceTargetLease
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	status := RoutedGuestStatus{
		ReachID: reachID, Alive: true, GuestID: session.deviceID,
		Serial: session.serial, Name: session.name, Model: session.model,
	}
	if session.closed {
		status.Alive, status.Reason = false, "closed"
		return status, nil
	}
	if !session.ready {
		status.Alive, status.Reason = false, "starting"
		return status, nil
	}
	if session.guest != nil && session.guest.Done != nil {
		select {
		case <-session.guest.Done:
			status.Alive, status.Reason = false, "exited"
			return status, nil
		default:
		}
	}
	status.LastUsedAt = session.lastUse.UTC().Format(time.RFC3339Nano)
	status.IdleDeadline = session.lastUse.Add(routedGuestIdle).UTC().Format(time.RFC3339Nano)
	status.ExpiresAt = session.expiresAt.UTC().Format(time.RFC3339Nano)
	return status, nil
}

// RoutedGuestClose stops the exact routed guest session opened with the same
// reach token. Close is idempotent for a session that already ended.
func (s *Service) RoutedGuestClose(ctx context.Context, reachID, actor, leaseToken string) error {
	reachID = strings.TrimSpace(reachID)
	leaseToken = strings.TrimSpace(leaseToken)
	if reachID == "" {
		return fmt.Errorf("routed guest reach id is required")
	}
	s.routedGuestMu.Lock()
	session := s.routedGuestMap()[reachID]
	s.routedGuestMu.Unlock()
	if session == nil {
		return nil
	}
	if leaseToken == "" || subtle.ConstantTimeCompare([]byte(session.tokenHash), []byte(sessions.Digest(leaseToken))) != 1 {
		return ErrDeviceTargetLease
	}
	s.stopRoutedGuest(session)
	return nil
}
