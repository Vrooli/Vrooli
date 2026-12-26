package main

import (
	"os"
	"testing"

	"github.com/vrooli/api-core/storage/storagetest"
	"golang.org/x/crypto/bcrypt"
)

const fixturePassphrase = "an invented test passphrase"

// TestMain isolates storage: database and report paths resolve under the
// scenario's storage root, which would otherwise be the operator's live one.
func TestMain(m *testing.M) {
	hash, err := bcrypt.GenerateFromPassword([]byte(fixturePassphrase), bcrypt.MinCost)
	if err != nil {
		panic(err)
	}
	if err = os.Setenv(proofHashEnv, string(hash)); err != nil {
		panic(err)
	}
	os.Exit(storagetest.RunWithIsolatedStorage(m))
}
