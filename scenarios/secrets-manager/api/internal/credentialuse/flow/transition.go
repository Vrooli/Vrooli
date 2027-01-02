package flow

import (
	"secrets-manager-api/internal/credentialuse"
	"secrets-manager-api/internal/credentialuse/flow/generated"
)

// TransitionCredentialUse replays the formal topology against the same
// lifecycle function used by the API runtime.
func TransitionCredentialUse(status generated.Status, event generated.Event) (generated.Status, error) {
	statuses := map[generated.Status]credentialuse.Status{
		generated.BrowserLeasePreparing:   credentialuse.Preparing,
		generated.BrowserLeaseActive:      credentialuse.Active,
		generated.BrowserLeaseClosing:     credentialuse.Closing,
		generated.BrowserLeaseClosed:      credentialuse.Closed,
		generated.BrowserLeaseExpired:     credentialuse.Expired,
		generated.BrowserLeaseInvalidated: credentialuse.RecoveryInvalidated,
	}
	events := map[generated.Event]credentialuse.Event{
		generated.BrowserLeasePublish:        credentialuse.Publish,
		generated.BrowserLeaseBeginClose:     credentialuse.BeginClose,
		generated.BrowserLeaseCloseSucceeded: credentialuse.CloseSucceeded,
		generated.BrowserLeaseLeaseExpired:   credentialuse.LeaseExpired,
		generated.BrowserLeaseInvalidate:     credentialuse.InvalidateByRecovery,
	}
	current, knownStatus := statuses[status]
	transition, knownEvent := events[event]
	if !knownStatus || !knownEvent {
		return status, credentialuse.ErrIllegalTransition
	}
	next, err := credentialuse.Transition(current, transition)
	if err != nil {
		return status, err
	}
	switch next {
	case credentialuse.Preparing:
		return generated.BrowserLeasePreparing, nil
	case credentialuse.Active:
		return generated.BrowserLeaseActive, nil
	case credentialuse.Closing:
		return generated.BrowserLeaseClosing, nil
	case credentialuse.Closed:
		return generated.BrowserLeaseClosed, nil
	case credentialuse.Expired:
		return generated.BrowserLeaseExpired, nil
	default:
		return generated.BrowserLeaseInvalidated, nil
	}
}
