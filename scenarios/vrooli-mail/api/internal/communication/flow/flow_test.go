package flow

import (
	"testing"

	"vrooli-mail/internal/communication/flow/generated"
)

func TestSendFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionSend)
}
