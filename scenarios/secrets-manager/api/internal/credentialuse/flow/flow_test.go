package flow

import (
	"testing"

	"secrets-manager-api/internal/credentialuse/flow/generated"
)

func TestBrowserCredentialLeaseFormalReplay(t *testing.T) {
	generated.RunReplay(t, TransitionCredentialUse)
}
