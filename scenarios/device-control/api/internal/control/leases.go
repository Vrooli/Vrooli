package control

import (
	"context"

	"crypto/subtle"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

func (s *Service) loadSessions() error {
	if s.db == nil {
		return nil
	}
	// Agent, Prepare and signed desktop grants belong to this process.
	if _, err := s.db.ExecContext(context.Background(), `UPDATE device_control_sessions SET state = 'expired', lease_digest = '',
 bridge_device_id='', bridge_host_id='', bridge_kind='', bridge_serial='' WHERE state = 'held' AND (lease_digest='' OR julianday(expires_at)<=julianday('now') OR actor GLOB ? OR actor GLOB ? OR actor GLOB ?)`, deviceTargetAgentActorPrefix+"*", deviceTargetPrepareActorPrefix+"*", desktopOwnerActorPrefix+"*"); err != nil {
		return fmt.Errorf("expire transient device target sessions: %w", err)
	}
	rows, err := s.db.QueryContext(context.Background(), `SELECT id, device_id, actor, state, lease_digest, kill_reason, expires_at, created_at, observation_only,
 bridge_device_id, bridge_host_id, bridge_kind, bridge_serial
 FROM device_control_sessions WHERE state='held'`)
	if err != nil {
		return fmt.Errorf("load device sessions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var session Session
		var expires, created string
		if err := rows.Scan(&session.ID, &session.DeviceID, &session.Actor, &session.State, &session.Verifier, &session.KillReason, &expires, &created, &session.ObservationOnly,
			&session.Bridge.ID, &session.Bridge.HostNodeID, &session.Bridge.Kind, &session.Bridge.Serial); err != nil {
			return fmt.Errorf("read device session: %w", err)
		}
		session.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return fmt.Errorf("parse device session expiry: %w", err)
		}
		session.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return fmt.Errorf("parse device session creation: %w", err)
		}
		s.sessions[session.ID] = session
	}
	return rows.Err()
}

// registerSessionOperation atomically fences one bounded operation against
// lease release and other operations using the same lease.
func (s *Service) registerSessionOperation(ctx context.Context, session Session, deviceID string, duration time.Duration) (context.Context, func(), error) {
	s.sessionMu.Lock()
	ctx, current, held := s.operationLeaseLocked(ctx, session, deviceID)
	if !held {
		s.sessionMu.Unlock()
		return nil, nil, fmt.Errorf("lease is no longer held")
	}
	if _, active := s.activeCancels[session.ID]; active {
		s.sessionMu.Unlock()
		return nil, nil, fmt.Errorf("lease already has an active run")
	}
	deadline := time.Now().Add(duration)
	if current.ExpiresAt.Before(deadline) {
		deadline = current.ExpiresAt
	}
	operationCtx, cancel := context.WithDeadline(ctx, deadline)
	s.activeCancels[session.ID] = cancel
	if s.sessionDrains == nil {
		s.sessionDrains = make(map[string]chan struct{})
	}
	done := make(chan struct{})
	s.sessionDrains[session.ID] = done
	s.sessionMu.Unlock()
	var cleanupOnce sync.Once
	cleanup := func() {
		cleanupOnce.Do(func() {
			cancel()
			s.sessionMu.Lock()
			delete(s.activeCancels, session.ID)
			delete(s.sessionDrains, session.ID)
			if s.sessions[session.ID].State != "held" {
				delete(s.sessions, session.ID)
			}
			close(done)
			s.sessionMu.Unlock()
		})
	}
	if err := s.checkLeaseAttachment(operationCtx, current); err != nil {
		cleanup()
		return nil, nil, err
	}
	return operationCtx, cleanup, nil
}

func (s *Service) Acquire(deviceID, actor string, ttl time.Duration) (Session, error) {
	return s.AcquireContext(context.Background(), deviceID, actor, ttl)
}

func (s *Service) AcquireContext(ctx context.Context, deviceID, actor string, ttl time.Duration) (Session, error) {
	if isDeviceTargetActor(actor) || strings.HasPrefix(actor, desktopOwnerActorPrefix) {
		return Session{}, fmt.Errorf("actor name is reserved for a private control session")
	}
	return s.acquireSession(ctx, deviceID, actor, ttl, false)
}

// AcquireObservationContext creates bounded read authority without occupying the
// exclusive input lease. No existing actuation token validator accepts it.
func (s *Service) AcquireObservationContext(ctx context.Context, deviceID, actor string, ttl time.Duration) (Session, error) {
	if isDeviceTargetActor(actor) || strings.HasPrefix(actor, desktopOwnerActorPrefix) {
		return Session{}, fmt.Errorf("actor name is reserved for a private control session")
	}
	if ttl <= 0 || ttl > 10*time.Minute {
		return Session{}, fmt.Errorf("invalid observation lifetime")
	}
	return s.acquireSession(ctx, deviceID, actor, ttl, true)
}

func (s *Service) acquireSession(ctx context.Context, deviceID, actor string, ttl time.Duration, observationOnly bool) (Session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if s.deviceTargetTurns[deviceID] != nil && s.deviceTargetTurns[deviceID].transferring {
		return Session{}, ErrDeviceTargetBusy
	}
	return s.acquireSessionLocked(ctx, deviceID, actor, ttl, observationOnly, time.Time{})
}

func (s *Service) acquireSessionLocked(ctx context.Context, deviceID, actor string, ttl time.Duration, observationOnly bool, grantExpires time.Time) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	now := time.Now().UTC()
	if !grantExpires.IsZero() && !now.Before(grantExpires) {
		return Session{}, ErrDeviceTargetLease
	}
	ctx, valid := s.pinSessionRoute(ctx)
	pool := coredb.ContextPartition(ctx)
	if !valid {
		return Session{}, ErrDeviceTargetLease
	}
	for _, old := range s.sessions {
		if old.State != "held" {
			continue
		}
		switch {
		case old.Partition.Retired():
			// Its database has gone away. Never persist this cleanup through
			// the replacement pool. The drain still blocks a competing input.
			old.State = "expired"
			old.Verifier = ""
			s.retireSessionLocked(old)
		case old.Partition == pool && !now.Before(old.ExpiresAt):
			if _, err := s.finishSessionLocked(ctx, old, "expired", ""); err != nil {
				return Session{}, err
			}
		}
	}
	if !observationOnly {
		if old, found := s.controllingSessionLocked(deviceID, now); found {
			if old.Partition != pool {
				return Session{}, ErrDeviceTargetBusy
			}
			return Session{}, fmt.Errorf("%w: device %s already has a held lease owned by %q until %s", ErrDeviceTargetBusy, deviceID, old.Actor, old.ExpiresAt.Format(time.RFC3339))
		}
	}
	if observationOnly {
		count := 0
		for _, old := range s.sessions {
			if old.DeviceID == deviceID && old.State == "held" && old.ObservationOnly && now.Before(old.ExpiresAt) {
				count++
			}
		}
		if count >= 64 {
			return Session{}, fmt.Errorf("observation session limit reached")
		}
	}
	if _, ok := s.strategyForDevice(deviceID); !ok {
		return Session{}, fmt.Errorf("unknown device %q", deviceID)
	}
	if ttl <= 0 || ttl > 30*time.Minute {
		ttl = 10 * time.Minute
	}
	expires := now.Add(ttl)
	if !grantExpires.IsZero() {
		expires = grantExpires.UTC()
	}
	sess := Session{Bridge: s.attachmentFor(deviceID), ObservationOnly: observationOnly, ID: uuid.NewString(), DeviceID: deviceID, Actor: actor, State: "held", LeaseToken: uuid.NewString(), Partition: pool, ExpiresAt: expires, CreatedAt: now}
	sess.Verifier = sessions.Digest(sess.LeaseToken)
	if s.db != nil {
		// Persist the original binding. A later inventory refresh must not
		// upgrade a previously local lease when this service reopens storage.
		if _, err := s.db.ExecContext(ctx, `INSERT INTO device_control_sessions
 (id, device_id, actor, state, lease_digest, kill_reason, expires_at, created_at, observation_only,
  bridge_device_id, bridge_host_id, bridge_kind, bridge_serial)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sess.ID, sess.DeviceID, sess.Actor, sess.State, sess.Verifier, sess.KillReason, sess.ExpiresAt.Format(time.RFC3339Nano), sess.CreatedAt.Format(time.RFC3339Nano), sess.ObservationOnly,
			sess.Bridge.ID, sess.Bridge.HostNodeID, sess.Bridge.Kind, sess.Bridge.Serial); err != nil {
			return Session{}, fmt.Errorf("persist lease: %w", err)
		}
	}
	s.sessions[sess.ID] = sess.WithoutToken()
	if isDeviceTargetActor(sess.Actor) {
		if s.targetTokens == nil {
			s.targetTokens = make(map[string]string)
		}
		s.targetTokens[sess.ID] = sess.LeaseToken
	}
	if !observationOnly {
		if turn := s.deviceTargetTurns[deviceID]; turn != nil {
			turn.idleEpoch = uuid.New()
			turn.clearAssignment()
		}
	}
	return sess, nil
}

// Pin the exact database generation before reading cached authority or
// persisting a transition. Another pool can reuse a lease name. Device
// exclusivity, by contrast, is global to the hardware.
func (s *Service) pinSessionRoute(ctx context.Context) (context.Context, bool) {
	if !coredb.IsTestMode(ctx) {
		return ctx, true
	}
	db, ok := s.db.(interface {
		ActiveLeaseID() string
		PinTestPool(context.Context, string) (context.Context, error)
	})
	if !ok {
		return ctx, false
	}
	pinned, err := db.PinTestPool(ctx, db.ActiveLeaseID())
	if err != nil {
		return ctx, false
	}
	return pinned, true
}

func (s *Service) sessionVisible(ctx context.Context, session Session) bool {
	pinned, ok := s.pinSessionRoute(ctx)
	return ok && session.Partition == coredb.ContextPartition(pinned)
}

// Call with sessionMu held. A snapshot returned by admission cannot be
// reused on another device, a newer lease or a different test route.
func (s *Service) operationLeaseLocked(ctx context.Context, prior Session, deviceID string) (context.Context, Session, bool) {
	ctx, valid := s.pinSessionRoute(ctx)
	current, held := s.sessions[prior.ID]
	return ctx, current, valid && held && current.State == "held" && current.DeviceID == deviceID &&
		current.Verifier == prior.Verifier && current.Partition == prior.Partition && current.Bridge == prior.Bridge &&
		time.Now().Before(current.ExpiresAt) && current.Partition == coredb.ContextPartition(ctx)
}

func (s *Service) ListLiveSessions() []Session {
	return s.ListLiveSessionsContext(context.Background())
}

func (s *Service) ListLiveSessionsContext(ctx context.Context) []Session {
	ctx, ok := s.pinSessionRoute(ctx)
	pool := coredb.ContextPartition(ctx)
	if !ok {
		return []Session{}
	}
	now := time.Now()
	live := make([]Session, 0)
	s.sessionMu.Lock()
	for _, v := range s.sessions {
		if v.Partition == pool && v.State == "held" && now.Before(v.ExpiresAt) {
			v.Verifier = ""
			live = append(live, v.WithoutToken())
		}
	}
	s.sessionMu.Unlock()
	sort.Slice(live, func(i, j int) bool { return live[i].CreatedAt.After(live[j].CreatedAt) })
	return live
}

func (s *Service) Kill(id, reason string) (Session, error) {
	return s.KillContext(context.Background(), id, reason)
}

func (s *Service) KillContext(ctx context.Context, id, reason string) (Session, error) {
	return s.finishContext(ctx, id, "killed", reason)
}

func (s *Service) Release(id string) (Session, error) {
	return s.ReleaseContext(context.Background(), id)
}

// ReleaseContext cleans up an acquired turn, including after a cancelled
// command. A concurrent kill or expiry may already have finished it. Public
// requests use EndPublicSession, which still requires a known public session.
func (s *Service) ReleaseContext(ctx context.Context, id string) (Session, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return s.finishContext(cleanup, id, "released", "")
}

func (s *Service) sessionForLease(ctx context.Context, deviceID, token string) (Session, error) {
	return s.sessionForAccess(ctx, deviceID, token, false)
}

func (s *Service) sessionForAccess(ctx context.Context, deviceID, token string, observation bool) (Session, error) {
	session, err := s.sessionToken(ctx, deviceID, token, observation)
	if err != nil {
		return Session{}, err
	}
	if err := s.checkLeaseAttachment(ctx, session); err != nil {
		return Session{}, err
	}
	return session, nil
}

// sessionToken performs only local admission. Callers dispatching operations
// validate the binding once in registerSessionOperation, under its deadline.
func (s *Service) sessionToken(ctx context.Context, deviceID, token string, observation bool) (Session, error) {
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	now := time.Now().UTC()
	ctx, valid := s.pinSessionRoute(ctx)
	pool := coredb.ContextPartition(ctx)
	if !valid || token == "" {
		return Session{}, ErrDeviceTargetLease
	}
	verifier := sessions.Digest(token)
	for _, session := range s.sessions {
		if session.Partition == pool && subtle.ConstantTimeCompare([]byte(session.Verifier), []byte(verifier)) == 1 {
			if isDeviceTargetActor(session.Actor) {
				return Session{}, fmt.Errorf("lease token is invalid for this operation")
			}
			if session.DeviceID != deviceID {
				return Session{}, fmt.Errorf("lease token is bound to device %q", session.DeviceID)
			}
			if session.State != "held" {
				return Session{}, fmt.Errorf("lease is %s", session.State)
			}
			if !now.Before(session.ExpiresAt) {
				return Session{}, fmt.Errorf("lease expired at %s", session.ExpiresAt.Format(time.RFC3339))
			}
			if session.ObservationOnly && !observation {
				return Session{}, fmt.Errorf("observation session cannot authorize input")
			}
			session.LeaseToken = token
			return session, nil
		}
	}
	return Session{}, fmt.Errorf("lease token is invalid or no longer held")
}

// ValidateLease is the narrow public validation seam for long-running
// delivery ramps. It deliberately returns no session or token material.
func (s *Service) ValidateLease(ctx context.Context, deviceID, token string) error {
	_, err := s.sessionForLease(ctx, deviceID, token)
	return err
}

// EndPublicSession prevents the unscoped session API from terminating
// a workspace turn by its visible control ID. Those callers must release
// through the exact owner lease or use the trusted revocation path.
func (s *Service) EndPublicSession(ctx context.Context, id string, kill bool) (Session, error) {
	s.sessionMu.Lock()
	v, ok := s.sessions[id]
	if !ok || isDeviceTargetActor(v.Actor) || strings.HasPrefix(v.Actor, desktopOwnerActorPrefix) {
		s.sessionMu.Unlock()
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	state, reason := "released", ""
	if kill {
		state, reason = "killed", "operator requested kill"
	}
	finished, err := s.finishSessionLocked(ctx, v, state, reason)
	s.sessionMu.Unlock()
	if err == nil {
		s.retirePendingWebView(ctx, id)
	}
	return finished, err
}

func (s *Service) finishContext(ctx context.Context, id, state, reason string) (Session, error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	v, ok := s.sessions[id]
	if state == "released" && (!ok || v.State != "held") {
		return Session{}, nil
	}
	if !ok {
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	return s.finishSessionLocked(ctx, v, state, reason)
}

func (s *Service) finishSessionLocked(ctx context.Context, v Session, state, reason string) (Session, error) {
	ctx, valid := s.pinSessionRoute(ctx)
	if !valid || v.Partition != coredb.ContextPartition(ctx) {
		return Session{}, ErrDeviceTargetLease
	}
	v.State = state
	v.Verifier = ""
	v.KillReason = reason
	v.LeaseToken = ""
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_sessions SET state = ?, kill_reason = ?, lease_digest = ?,
 bridge_device_id='', bridge_host_id='', bridge_kind='', bridge_serial='' WHERE id = ?`, v.State, v.KillReason, v.Verifier, v.ID); err != nil {
			return Session{}, fmt.Errorf("persist session state: %w", err)
		}
	}
	s.retireSessionLocked(v)
	return v, nil
}

func (s *Service) retireSessionLocked(v Session) {
	delete(s.targetTokens, v.ID)
	if s.activeCancels[v.ID] != nil {
		s.sessions[v.ID] = v
	} else {
		delete(s.sessions, v.ID)
	}
	if turn := s.deviceTargetTurns[v.DeviceID]; turn != nil && turn.sessionID == v.ID {
		turn.clearAssignment()
	}
	if cancel := s.activeCancels[v.ID]; cancel != nil {
		cancel()
	}
	s.closeLeaseEffectAdapterLocked(v.ID)
}

// An expired or released controller still excludes new input until its
// registered operation exits. Read-only observation sessions never exclude.
func (s *Service) controllingSessionLocked(deviceID string, now time.Time) (Session, bool) {
	for _, session := range s.sessions {
		if session.DeviceID != deviceID || session.ObservationOnly {
			continue
		}
		if (session.State == "held" && now.Before(session.ExpiresAt)) || s.activeCancels[session.ID] != nil {
			return session, true
		}
	}
	return Session{}, false
}

// ValidateObservationLease accepts current observation or control authority;
// it cannot be used as the input admission validator.
func (s *Service) ValidateObservationLease(ctx context.Context, deviceID, token string) error {
	_, err := s.sessionForAccess(ctx, deviceID, token, true)
	return err
}

// ValidateWorkspaceLease verifies an owner-scoped workspace turn exactly as
// InputDeviceTarget/ActuateNativeSurface do. It is the workspace authority
// that a dispatched remote input registers with Bridge.
func (s *Service) ValidateWorkspaceLease(ctx context.Context, deviceID, owner, token string) error {
	owner = strings.TrimSpace(owner)
	if owner == "" || strings.TrimSpace(token) == "" {
		return ErrDeviceTargetLease
	}
	return s.ValidateWorkspaceActorLease(ctx, deviceID, deviceTargetActorPrefix+owner, token)
}

// ValidateWorkspaceActorLease verifies a private workspace turn by its exact
// actor, so a human owner and an agent run can both authorize a routed flow
// under their own session without widening the other's authority.
func (s *Service) ValidateWorkspaceActorLease(ctx context.Context, deviceID, actor, token string) error {
	actor = strings.TrimSpace(actor)
	if actor == "" || !isDeviceTargetActor(actor) || strings.TrimSpace(token) == "" {
		return ErrDeviceTargetLease
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	_, err := s.targetLeaseLocked(ctx, deviceID, actor, token)
	return err
}

// renewObservationLease extends a currently held observation-only session
// without changing its token or occupying the exclusive input lane. A released,
// expired, killed or mismatched session is refused so a long-lived remote
// viewer notices lost authority before its next batch (D-069).
func (s *Service) renewObservationLease(ctx context.Context, session Session, ttl time.Duration) (Session, error) {
	if ttl <= 0 || ttl > 10*time.Minute {
		return Session{}, fmt.Errorf("invalid observation lifetime")
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	current, ok := s.sessions[session.ID]
	now := time.Now().UTC()
	if !ok || !current.ObservationOnly || current.State != "held" || current.DeviceID != session.DeviceID ||
		!current.Accepts(session.LeaseToken) || !s.sessionVisible(ctx, current) || !now.Before(current.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	current.ExpiresAt = now.Add(ttl)
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_sessions SET expires_at = ? WHERE id = ?`, current.ExpiresAt.Format(time.RFC3339Nano), current.ID); err != nil {
			return Session{}, err
		}
	}
	s.sessions[current.ID] = current.WithoutToken()
	renewed := session
	renewed.ExpiresAt = current.ExpiresAt
	return renewed, nil
}

// workspaceDispatchToken returns a bearer the control plane can present when
// registering a routed reach record for this private workspace session. Human
// callers already present their token; an agent turn has no external bearer, so
// the control plane uses the session's private dispatch token (or mints one for
// a restored session). The token never leaves the control plane except on the
// Bridge-confirmed dispatch.
func (s *Service) workspaceDispatchToken(ctx context.Context, session Session) (string, error) {
	if token := strings.TrimSpace(session.LeaseToken); token != "" {
		return token, nil
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	ctx, valid := s.pinSessionRoute(ctx)
	if !valid {
		return "", ErrDeviceTargetLease
	}
	current, ok := s.sessions[session.ID]
	if !ok || current.State != "held" || current.DeviceID != session.DeviceID || !s.sessionVisible(ctx, current) || !time.Now().Before(current.ExpiresAt) {
		return "", ErrDeviceTargetLease
	}
	if token := s.targetTokens[session.ID]; token != "" && current.Accepts(token) {
		return token, nil
	}
	token := uuid.NewString()
	current.Verifier = sessions.Digest(token)
	if s.db != nil {
		if _, err := s.db.ExecContext(ctx, `UPDATE device_control_sessions SET lease_digest = ? WHERE id = ?`, current.Verifier, current.ID); err != nil {
			return "", err
		}
	}
	s.sessions[current.ID] = current.WithoutToken()
	if s.targetTokens == nil {
		s.targetTokens = make(map[string]string)
	}
	s.targetTokens[current.ID] = token
	return token, nil
}
