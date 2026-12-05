package control

import (
	"context"
	"crypto/subtle"
	"time"

	devicedomain "device-control/internal/devices"

	"github.com/google/uuid"
)

const deviceTargetAgentActorPrefix = "web-console:device-target-agent:"

// DeviceTargetRunBinding is the exact target grant obtained from Agent Manager.
// Callers must verify the current run and decision before using it for input.
type DeviceTargetRunBinding struct {
	Owner        string
	TargetID     string
	RunID        uuid.UUID
	GrantReceipt string
	ExpiresAt    time.Time
}

func (binding DeviceTargetRunBinding) valid() bool {
	return binding.Owner != "" && binding.TargetID != "" && binding.RunID != uuid.Nil &&
		binding.GrantReceipt != "" && !binding.ExpiresAt.IsZero()
}

func (binding *DeviceTargetRunBinding) matches(other DeviceTargetRunBinding) bool {
	return binding != nil && binding.Owner == other.Owner && binding.TargetID == other.TargetID &&
		binding.RunID == other.RunID && subtle.ConstantTimeCompare([]byte(binding.GrantReceipt), []byte(other.GrantReceipt)) == 1
}

// deviceTargetTurn is metadata on the exclusive lease for a device. A transfer
// reserves admission until the old session's registered effect has drained.
// sessionMu protects the turn and its corresponding sessions.
type deviceTargetTurn struct {
	idleEpoch    uuid.UUID
	sessionID    string
	agent        *DeviceTargetRunBinding
	returnTo     *DeviceTargetRunBinding
	transferring bool
}

func (turn *deviceTargetTurn) idleControlID(owner string) string {
	return uuid.NewSHA1(turn.idleEpoch, []byte(owner)).String()
}

func (s *Service) deviceTargetTurnLocked(id string) *deviceTargetTurn {
	if s.deviceTargetTurns == nil {
		s.deviceTargetTurns = make(map[string]*deviceTargetTurn)
	}
	turn := s.deviceTargetTurns[id]
	if turn == nil {
		turn = &deviceTargetTurn{idleEpoch: uuid.New()}
		s.deviceTargetTurns[id] = turn
	}
	return turn
}

func (s *Service) readyTargetForHandoff(ctx context.Context, id string) (devicedomain.Record, error) {
	record, err := s.deviceTarget(id)
	if err != nil {
		return record, err
	}
	adapter, route := s.deviceTargetAdapter(record, true)
	probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
	defer cancel()
	if err := requireDeviceTargetScreen(probeCtx, adapter, wirelessTVTarget(record, route)); err != nil {
		return record, err
	}
	return record, s.ensureSessionTable(ctx)
}

// ShareDeviceTarget assigns an idle target or the owner's current human turn.
func (s *Service) ShareDeviceTarget(ctx context.Context, binding DeviceTargetRunBinding, humanLease, expectedControlID string) (DeviceTarget, error) {
	return s.assignDeviceTargetAgent(ctx, binding, humanLease, expectedControlID, false)
}

// ReturnDeviceTarget assigns only the run and grant suspended by TakeDeviceTarget.
func (s *Service) ReturnDeviceTarget(ctx context.Context, binding DeviceTargetRunBinding, humanLease, expectedControlID string) (DeviceTarget, error) {
	return s.assignDeviceTargetAgent(ctx, binding, humanLease, expectedControlID, true)
}

func (s *Service) assignDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, humanLease, expectedControlID string, returning bool) (DeviceTarget, error) {
	if !binding.valid() {
		return DeviceTarget{}, ErrDeviceTargetHandoff
	}
	record, err := s.readyTargetForHandoff(ctx, binding.TargetID)
	if err != nil {
		return DeviceTarget{}, err
	}
	session, err := s.transferDeviceTarget(ctx, binding.TargetID, deviceTargetAgentActorPrefix+binding.RunID.String(), &binding, nil, func(turn *deviceTargetTurn, current Session, now time.Time) error {
		if !now.Before(binding.ExpiresAt) {
			return ErrDeviceTargetLease
		}
		if current.ID == "" {
			if expectedControlID != turn.idleControlID(binding.Owner) || humanLease != "" || returning {
				return ErrDeviceTargetLease
			}
			return nil
		}
		if expectedControlID != current.ID || current.Actor != deviceTargetActorPrefix+binding.Owner ||
			current.LeaseToken != humanLease || humanLease == "" || current.State != "held" || !now.Before(current.ExpiresAt) {
			return ErrDeviceTargetLease
		}
		if returning && (turn.sessionID != current.ID || !turn.returnTo.matches(binding) || !now.Before(turn.returnTo.ExpiresAt)) {
			return ErrDeviceTargetLease
		}
		return nil
	})
	if err != nil {
		return DeviceTarget{}, err
	}
	target := s.deviceTargetView(record, binding.Owner)
	if target.ControlID != session.ID {
		return DeviceTarget{}, ErrDeviceTargetLease
	}
	return target, nil
}

// TakeDeviceTarget fences exactly the observed agent turn and admits the
// human after the provider's in-flight operation exits.
func (s *Service) TakeDeviceTarget(ctx context.Context, id, owner, expectedControlID string) (DeviceTargetClaim, error) {
	record, err := s.readyTargetForHandoff(ctx, id)
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	var interrupted DeviceTargetRunBinding
	session, err := s.transferDeviceTarget(ctx, id, deviceTargetActorPrefix+owner, nil, &interrupted, func(turn *deviceTargetTurn, current Session, now time.Time) error {
		if current.ID == "" || current.ID != expectedControlID || turn.sessionID != current.ID ||
			turn.agent == nil || turn.agent.Owner != owner || current.State != "held" || !now.Before(current.ExpiresAt) {
			return ErrDeviceTargetLease
		}
		interrupted = *turn.agent
		return nil
	})
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	target := s.deviceTargetView(record, owner)
	if target.ControlID != session.ID {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	return DeviceTargetClaim{DeviceTarget: target, LeaseToken: session.LeaseToken}, nil
}

func (s *Service) transferDeviceTarget(ctx context.Context, id, actor string, agent, returnTo *DeviceTargetRunBinding, check func(*deviceTargetTurn, Session, time.Time) error) (Session, error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Session{}, err
	}
	turn := s.deviceTargetTurnLocked(id)
	now := time.Now()
	if turn.transferring {
		return Session{}, ErrDeviceTargetBusy
	}
	current, _ := s.controllingSessionLocked(id, now)
	if err := check(turn, current, now); err != nil {
		return Session{}, err
	}
	if current.ID != "" {
		if _, err := s.finishSessionLocked(ctx, current, "released", ""); err != nil {
			return Session{}, err
		}
		turn.transferring = true
		defer func() { turn.transferring = false }()
		if done := s.sessionDrains[current.ID]; done != nil {
			s.sessionMu.Unlock()
			select {
			case <-done:
			case <-ctx.Done():
			}
			s.sessionMu.Lock()
		}
	}
	expires := time.Time{}
	if agent != nil {
		expires = agent.ExpiresAt
	}
	session, err := s.acquireSessionLocked(ctx, id, actor, deviceTargetTTL, false, expires)
	if err != nil {
		return Session{}, err
	}
	turn.sessionID, turn.agent, turn.returnTo = session.ID, agent, returnTo
	return session, nil
}

// DeviceTargetAgentTurn snapshots the grant and exact control epoch before
// external verification. Neither field authorizes a caller by itself.
func (s *Service) DeviceTargetAgentTurn(ctx context.Context, id string) (DeviceTargetRunBinding, string, error) {
	if err := ctx.Err(); err != nil {
		return DeviceTargetRunBinding{}, "", err
	}
	if _, err := s.deviceTarget(id); err != nil {
		return DeviceTargetRunBinding{}, "", err
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.agent == nil {
		return DeviceTargetRunBinding{}, "", ErrDeviceTargetLease
	}
	if _, err := s.deviceTargetAgentLeaseLocked(*turn.agent, turn.sessionID); err != nil {
		return DeviceTargetRunBinding{}, "", err
	}
	return *turn.agent, turn.sessionID, nil
}

// DeviceTargetAgentSession returns the exact attached turn and its current
// exclusive lease for owner-internal agent execution.
func (s *Service) DeviceTargetAgentSession(ctx context.Context, id string) (DeviceTargetRunBinding, Session, error) {
	if err := ctx.Err(); err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	if _, err := s.deviceTarget(id); err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.agent == nil {
		return DeviceTargetRunBinding{}, Session{}, ErrDeviceTargetLease
	}
	session, err := s.deviceTargetAgentLeaseLocked(*turn.agent, turn.sessionID)
	if err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	return *turn.agent, session, nil
}

// ReleaseDeviceTargetAgent ends the current verified agent turn.
func (s *Service) ReleaseDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string) error {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, err := s.deviceTargetAgentLeaseLocked(binding, expectedControlID)
	if err != nil {
		return err
	}
	_, err = s.finishSessionLocked(ctx, session, "released", "")
	return err
}

// ReconcileDeviceTargetAgent applies a definitive Agent Manager revocation to
// the observed turn. It retains the assignment when authority is unavailable
// and leaves newer turns untouched if the check overlaps a handoff.
func (s *Service) ReconcileDeviceTargetAgent(ctx context.Context, id, owner string, checkActive func(context.Context, DeviceTargetRunBinding) (bool, error)) error {
	binding, epoch, ok := s.deviceTargetGrantForOwner(id, owner)
	if !ok {
		return nil
	}
	active, err := checkActive(ctx, binding)
	if err != nil || active {
		return err
	}
	err = s.RevokeDeviceTargetAgent(ctx, binding, epoch)
	if err == ErrDeviceTargetLease {
		return nil
	}
	return err
}

func (s *Service) deviceTargetGrantForOwner(id, owner string) (DeviceTargetRunBinding, string, bool) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.sessionID == "" {
		return DeviceTargetRunBinding{}, "", false
	}
	session := s.sessions[turn.sessionID]
	if session.State != "held" || !time.Now().Before(session.ExpiresAt) {
		return DeviceTargetRunBinding{}, "", false
	}
	binding := turn.agent
	if binding == nil {
		binding = turn.returnTo
	}
	if binding == nil || binding.Owner != owner || !time.Now().Before(binding.ExpiresAt) {
		return DeviceTargetRunBinding{}, "", false
	}
	return *binding, turn.sessionID, true
}

// RevokeDeviceTargetAgent fences the exact active or suspended agent turn.
// The grant owner may revoke even when its decision has already expired.
func (s *Service) RevokeDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string) error {
	if !binding.valid() || expectedControlID == "" {
		return ErrDeviceTargetLease
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[binding.TargetID]
	if turn == nil || turn.sessionID != expectedControlID {
		return ErrDeviceTargetLease
	}
	session := s.sessions[expectedControlID]
	if session.State != "held" {
		return ErrDeviceTargetLease
	}
	if turn.agent.matches(binding) {
		_, err := s.finishSessionLocked(ctx, session, "released", "grant no longer authorizes input")
		return err
	}
	if !turn.returnTo.matches(binding) {
		return ErrDeviceTargetLease
	}
	turn.returnTo = nil
	return nil
}

func (s *Service) deviceTargetAgentLeaseLocked(binding DeviceTargetRunBinding, expectedControlID string) (Session, error) {
	now := time.Now()
	turn := s.deviceTargetTurns[binding.TargetID]
	if !binding.valid() || expectedControlID == "" || turn == nil || turn.sessionID != expectedControlID ||
		!turn.agent.matches(binding) || !now.Before(binding.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	session, ok := s.sessions[expectedControlID]
	if !ok || session.State != "held" || !now.Before(session.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	return session, nil
}

// WithDeviceTargetAgent authorizes a bounded operation on a freshly verified
// agent turn. It shares the same cancellation fence as human input.
func (s *Service) WithDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string, operation func(context.Context) error) error {
	s.sessionMu.Lock()
	session, err := s.deviceTargetAgentLeaseLocked(binding, expectedControlID)
	s.sessionMu.Unlock()
	if err != nil {
		return err
	}
	opCtx, finish, err := s.registerSessionOperation(ctx, session, binding.TargetID, min(deviceTargetIOTimeout, time.Until(binding.ExpiresAt)))
	if err != nil {
		return ErrDeviceTargetLease
	}
	defer finish()
	if err := opCtx.Err(); err != nil {
		return ErrDeviceTargetLease
	}
	return operation(opCtx)
}
