package flow

import (
	"testing"

	"vrooli-mail/internal/mailbox/flow/generated"
)

func TestSyncFormalReplay(t *testing.T) {
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		return TransitionSync(status, event)
	})
}
