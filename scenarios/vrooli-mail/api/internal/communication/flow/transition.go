package flow

import "vrooli-mail/internal/communication/flow/generated"

func TransitionSend(status generated.Status, event generated.Event) (generated.Status, error) {
	return generated.TransitionSendStatus(status, event)
}
