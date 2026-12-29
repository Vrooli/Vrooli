package permissions

import (
	"github.com/vrooli/api-core/authn"
	"notification-hub/internal/hub"
	"notification-hub/internal/permissionpolicy"
)

func HandlerForTest(store *permissionpolicy.Store, service *hub.Service, verifier authn.TokenVerifier) *handler {
	return &handler{store: store, asks: service, senders: verifier, recipient: service.ResolveRecipient}
}

var ApplyAnswerForTest = applyAnswer
