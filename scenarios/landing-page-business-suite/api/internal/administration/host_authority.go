package administration

import (
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// openHostAuthority opens this machine's credential store. It is the only place
// the website does so, and a test binary is refused: a test that stores a
// password would store it in the store of whoever runs the tests. The refusal
// does not depend on how the tests are started.
func openHostAuthority() (*credentialauthority.Authority, error) {
	if testing.Testing() {
		panic("a test opened the real credential store: give it one with administration.SetCredentialAuthorityProvider")
	}
	return credentialauthority.Default()
}
