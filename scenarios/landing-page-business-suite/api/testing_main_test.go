package main

import (
	"os"
	"sync"
	"testing"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"landing-page-business-suite-api/internal/administration"
)

var testContainerShutdownOnce sync.Once

// useThrowawayCredentialStore keeps every credential this package writes in
// memory. A test that installs its own authority puts this one back after.
func useThrowawayCredentialStore() {
	authority, err := credentialauthority.NewAuthority(&providerCredentialTestStore{})
	if err != nil {
		panic(err)
	}
	administration.SetCredentialAuthorityProvider(func() (*credentialauthority.Authority, error) { return authority, nil })
}

func TestMain(m *testing.M) {
	// Tests inject configuration-shaped credential values through the test
	// process only. Production resolution is authority-only.
	_ = os.Setenv("LPBS_TEST_CREDENTIAL_FALLBACK", "1")
	// Writes go to an authority too. Without this one, a test that stores a
	// password stores it in the key store of whoever runs the tests.
	useThrowawayCredentialStore()
	code := m.Run()
	if testContainerCleanup != nil {
		testContainerShutdownOnce.Do(func() {
			testContainerCleanup()
		})
	}
	os.Exit(code)
}
