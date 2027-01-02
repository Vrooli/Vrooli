package mocks

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
)

// TestEnrollmentKeys supplies a stable, distinct public identity for each
// synthetic node. It cannot sign requests.
type TestEnrollmentKeys struct{}

func (TestEnrollmentKeys) ActivePublicKey(_ context.Context, id string) (ed25519.PublicKey, bool, error) {
	key := sha256.Sum256([]byte(id))
	return key[:], true, nil
}
