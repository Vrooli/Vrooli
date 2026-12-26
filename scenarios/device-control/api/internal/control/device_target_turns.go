package control

import (
	"context"
	"crypto/subtle"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"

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

// A request names the current Agent Manager invocation. Neither the public
// receipt nor a previous approval grants access to this or another login.
type TurnRequest struct {
	ID        string    `json:"request_id"`
	RunID     string    `json:"run_id"`
	ExpiresAt time.Time `json:"expires_at"`
	binding   DeviceTargetRunBinding
}

func NewTurnRequest(binding DeviceTargetRunBinding, deadline time.Time) *TurnRequest {
	end := time.Now().UTC().Add(2 * time.Minute)
	if binding.ExpiresAt.Before(end) {
		end = binding.ExpiresAt
	}
	if deadline.Before(end) {
		end = deadline
	}
	return &TurnRequest{ID: uuid.NewString(), RunID: binding.RunID.String(), ExpiresAt: end, binding: binding}
}
func (r *TurnRequest) RequestedBinding() DeviceTargetRunBinding { return r.binding }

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
	idleEpoch      uuid.UUID
	sessionID      string
	agent          *DeviceTargetRunBinding
	returnTo       *DeviceTargetRunBinding
	transferring   bool
	activity       surfaceactivity.Feed
	displayBlocked bool
	typing         bool
}

func (turn *deviceTargetTurn) clearAssignment() {
	turn.activity.Reset()
	turn.displayBlocked = false
	turn.typing = false
	turn.sessionID, turn.agent, turn.returnTo = "", nil, nil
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
	record, err := s.workspaceTarget(binding.TargetID)
	if err != nil {
		return DeviceTarget{}, err
	}
	session, err := s.transferDeviceTarget(ctx, record, deviceTargetAgentActorPrefix+binding.RunID.String(), &binding, nil, func(turn *deviceTargetTurn, current Session, now time.Time) error {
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
			!current.Accepts(humanLease) || current.State != "held" || !now.Before(current.ExpiresAt) {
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
	target := s.workspaceTargetView(ctx, record, binding.Owner)
	if target.ControlID != session.ID {
		return DeviceTarget{}, ErrDeviceTargetLease
	}
	return target, nil
}

// TakeDeviceTarget fences exactly the observed agent turn and admits the
// human after the provider's in-flight operation exits.
func (s *Service) TakeDeviceTarget(ctx context.Context, id, owner, expectedControlID string) (DeviceTargetClaim, error) {
	record, err := s.workspaceTarget(id)
	if err != nil {
		return DeviceTargetClaim{}, err
	}
	var interrupted DeviceTargetRunBinding
	session, err := s.transferDeviceTarget(ctx, record, deviceTargetActorPrefix+owner, nil, &interrupted, func(turn *deviceTargetTurn, current Session, now time.Time) error {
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
	target := s.workspaceTargetView(ctx, record, owner)
	if target.ControlID != session.ID {
		return DeviceTargetClaim{}, ErrDeviceTargetLease
	}
	return DeviceTargetClaim{DeviceTarget: target, LeaseToken: session.LeaseToken}, nil
}

func (s *Service) transferDeviceTarget(ctx context.Context, record devicedomain.Record, actor string, agent, returnTo *DeviceTargetRunBinding, check func(*deviceTargetTurn, Session, time.Time) error) (Session, error) {
	id := record.ID
	binding := attachmentOf(record)
	ctx, valid := s.pinSessionRoute(ctx)
	if !valid {
		return Session{}, ErrDeviceTargetLease
	}
	// Admit the exact epoch before probing the device, then validate it
	// again under the transition lock after that independent I/O.
	var turn *deviceTargetTurn
	var current Session
	validate := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, ok := s.pinSessionRoute(ctx); !ok || s.attachmentFor(id) != binding {
			return ErrDeviceTargetLease
		}
		turn = s.deviceTargetTurnLocked(id)
		if turn.transferring {
			return ErrDeviceTargetBusy
		}
		now := time.Now()
		var found bool
		current, found = s.controllingSessionLocked(id, now)
		if found && (!s.sessionVisible(ctx, current) || current.Bridge != binding) {
			return ErrDeviceTargetLease
		}
		return check(turn, current, now)
	}
	s.sessionMu.Lock()
	err := validate()
	s.sessionMu.Unlock()
	if err != nil {
		return Session{}, err
	}
	if s.remoteOperationTarget(id) {
		probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
		err = s.checkAttachment(probeCtx, id, binding)
		cancel()
		if err == nil {
			err = s.probeRoutedWorkspaceTarget(ctx, record)
		}
	} else {
		adapter, route := s.deviceTargetAdapter(record, true)
		probeCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
		if err = s.checkAttachment(probeCtx, id, binding); err == nil {
			if adapter == nil {
				err = ErrDeviceTargetUnavailable
			} else {
				err = requireDeviceTargetScreen(probeCtx, adapter, wirelessTVTarget(record, route))
			}
		}
		cancel()
	}
	if err != nil {
		return Session{}, err
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if err := validate(); err != nil {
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
	if s.attachmentFor(id) != binding {
		return Session{}, ErrDeviceTargetLease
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
	binding, session, err := s.DeviceTargetAgentSession(ctx, id)
	return binding, session.ID, err
}

// DeviceTargetAgentSession returns the exact attached turn and its current
// exclusive lease for owner-internal agent execution.
func (s *Service) DeviceTargetAgentSession(ctx context.Context, id string) (DeviceTargetRunBinding, Session, error) {
	if err := ctx.Err(); err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	if _, err := s.workspaceTarget(id); err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.agent == nil {
		return DeviceTargetRunBinding{}, Session{}, ErrDeviceTargetLease
	}
	session, err := s.deviceTargetAgentLeaseLocked(ctx, *turn.agent, turn.sessionID)
	if err != nil {
		return DeviceTargetRunBinding{}, Session{}, err
	}
	return *turn.agent, session, nil
}

// ReleaseDeviceTargetAgent ends the current verified agent turn.
func (s *Service) ReleaseDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string) error {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	session, err := s.deviceTargetAgentLeaseLocked(ctx, binding, expectedControlID)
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
	binding, epoch, ok := s.deviceTargetGrantForOwner(ctx, id, owner)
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

func (s *Service) deviceTargetGrantForOwner(ctx context.Context, id, owner string) (DeviceTargetRunBinding, string, bool) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurns[id]
	if turn == nil || turn.sessionID == "" {
		return DeviceTargetRunBinding{}, "", false
	}
	session := s.sessions[turn.sessionID]
	if !s.sessionVisible(ctx, session) || session.State != "held" || !time.Now().Before(session.ExpiresAt) {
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
	if !s.sessionVisible(ctx, session) || session.State != "held" {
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

func (s *Service) deviceTargetAgentLeaseLocked(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string) (Session, error) {
	now := time.Now()
	turn := s.deviceTargetTurns[binding.TargetID]
	if !binding.valid() || expectedControlID == "" || turn == nil || turn.sessionID != expectedControlID ||
		!turn.agent.matches(binding) || !now.Before(binding.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	session, ok := s.sessions[expectedControlID]
	if !ok || !s.sessionVisible(ctx, session) || session.State != "held" || !now.Before(session.ExpiresAt) {
		return Session{}, ErrDeviceTargetLease
	}
	return session, nil
}

// WithDeviceTargetAgent authorizes a bounded operation on a freshly verified
// agent turn. It shares the same cancellation fence as human input.
func (s *Service) WithDeviceTargetAgent(ctx context.Context, binding DeviceTargetRunBinding, expectedControlID string, operation func(context.Context) error) error {
	s.sessionMu.Lock()
	session, err := s.deviceTargetAgentLeaseLocked(ctx, binding, expectedControlID)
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

// ResumeDeviceTarget revalidates a suspended, server-held grant before
// restoring it. A concurrent release or takeover invalidates the epoch.
func (s *Service) ResumeDeviceTarget(ctx context.Context, id, owner, token, epoch, runID string, check func(context.Context, DeviceTargetRunBinding) (bool, error)) (DeviceTarget, error) {
	binding, current, ok := s.deviceTargetGrantForOwner(ctx, id, owner)
	if !ok || epoch != current || token == "" || binding.RunID.String() != runID || check == nil {
		return DeviceTarget{}, ErrDeviceTargetLease
	}
	active, err := check(ctx, binding)
	if err != nil {
		return DeviceTarget{}, err
	}
	if !active {
		return DeviceTarget{}, ErrDeviceTargetLease
	}
	return s.ReturnDeviceTarget(ctx, binding, token, epoch)
}
