// Package credentialuse owns the state transitions for short-lived credential
// use handles. Authorization and target policy remain with Secrets Manager.
package credentialuse

import "fmt"

type (
	Status string
	Event  string
)

const (
	Preparing           Status = "preparing"
	Active              Status = "active"
	Closing             Status = "closing"
	Closed              Status = "closed"
	Expired             Status = "expired"
	RecoveryInvalidated Status = "recovery_invalidated"
	VaultLocked         Status = "vault_locked"
	GrantRevoked        Status = "grant_revoked"
	RunTerminal         Status = "run_terminal"
)

const (
	Publish              Event = "publish"
	BeginClose           Event = "begin_close"
	CloseSucceeded       Event = "close_succeeded"
	LeaseExpired         Event = "lease_expired"
	InvalidateByRecovery Event = "invalidate_by_recovery"
	InvalidateByVault    Event = "invalidate_by_vault"
	InvalidateByGrant    Event = "invalidate_by_grant"
	InvalidateByRun      Event = "invalidate_by_run"
)

var ErrIllegalTransition = fmt.Errorf("illegal credential-use lifecycle transition")

// Transition is the bounded state contract used by the runtime and formal
// replay. Rejected events preserve the current status.
func Transition(status Status, event Event) (Status, error) {
	switch event {
	case Publish:
		if status == Preparing {
			return Active, nil
		}
	case BeginClose:
		if status == Active || status == Closing {
			return Closing, nil
		}
	case CloseSucceeded:
		if status == Closing {
			return Closed, nil
		}
	case LeaseExpired:
		if status == Active || status == Closing {
			return Expired, nil
		}
	case InvalidateByRecovery:
		if IsOpen(status) {
			return RecoveryInvalidated, nil
		}
	case InvalidateByVault:
		if IsOpen(status) {
			return VaultLocked, nil
		}
	case InvalidateByGrant:
		if IsOpen(status) {
			return GrantRevoked, nil
		}
	case InvalidateByRun:
		if IsOpen(status) {
			return RunTerminal, nil
		}
	}
	return status, fmt.Errorf("%w: %s / %s", ErrIllegalTransition, status, event)
}

func IsOpen(status Status) bool { return status == Preparing || status == Active || status == Closing }
