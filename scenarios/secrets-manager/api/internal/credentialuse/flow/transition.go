package flow

import (
	"secrets-manager-api/internal/credentialuse"
	"secrets-manager-api/internal/credentialuse/flow/generated"
)

// TransitionCredentialUse replays the formal topology against the same
// lifecycle function used by the API runtime.
func TransitionCredentialUse(status generated.Status, event generated.Event) (generated.Status, error) {
	statuses := map[generated.Status]credentialuse.Status{
		generated.CredentialUsePreparing:   credentialuse.Preparing,
		generated.CredentialUseActive:      credentialuse.Active,
		generated.CredentialUseClosing:     credentialuse.Closing,
		generated.CredentialUseClosed:      credentialuse.Closed,
		generated.CredentialUseExpired:     credentialuse.Expired,
		generated.CredentialUseInvalidated: credentialuse.RecoveryInvalidated,
	}
	events := map[generated.Event]credentialuse.Event{
		generated.CredentialUsePublish:        credentialuse.Publish,
		generated.CredentialUseBeginClose:     credentialuse.BeginClose,
		generated.CredentialUseCloseSucceeded: credentialuse.CloseSucceeded,
		generated.CredentialUseLeaseExpired:   credentialuse.LeaseExpired,
		generated.CredentialUseInvalidate:     credentialuse.InvalidateByRecovery,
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
		return generated.CredentialUsePreparing, nil
	case credentialuse.Active:
		return generated.CredentialUseActive, nil
	case credentialuse.Closing:
		return generated.CredentialUseClosing, nil
	case credentialuse.Closed:
		return generated.CredentialUseClosed, nil
	case credentialuse.Expired:
		return generated.CredentialUseExpired, nil
	default:
		return generated.CredentialUseInvalidated, nil
	}
}
