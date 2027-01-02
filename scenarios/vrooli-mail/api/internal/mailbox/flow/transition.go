package flow

import (
	"vrooli-mail/internal/mailbox/flow/generated"
)

// TransitionSync is the hand-authored wrapper around the
// generated state machine for the mail.sync.lifecycle flow.
func TransitionSync(status generated.Status, event generated.Event) (generated.Status, error) {
	return generated.TransitionSyncStatus(status, event)
}
