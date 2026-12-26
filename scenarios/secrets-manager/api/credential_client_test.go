//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

// TestVaultCredentialResolvesThroughTheProjectCredentialsSystem proves the
// vault's own key is read through the shared credential boundary: the process
// environment is the first source, and the logical identity is the authority
// address that the project credentials system owns.
// [REQ:SEC-CRED-001]
func TestVaultCredentialResolvesThroughTheProjectCredentialsSystem(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	encoded := base64.RawStdEncoding.EncodeToString(raw)
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", encoded)

	value, err := resolveSecretsManagerCredential("SECRETS_MANAGER_VAULT_KEY", "vrooli/secrets-manager/vault", "encryption-key")
	if err != nil {
		t.Fatalf("resolve vault credential from environment: %v", err)
	}
	if value != encoded {
		t.Fatalf("resolved value = %q, want the configured environment value", value)
	}
	key, err := configuredVaultKey(nil)
	if err != nil {
		t.Fatalf("configuredVaultKey: %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("vault key length = %d, want 32", len(key))
	}
}

// [REQ:SEC-CRED-001]
func TestCredentialResolutionRejectsAMalformedAuthorityAddress(t *testing.T) {
	// No environment value, so resolution reaches the authority address parser.
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", "")
	_, err := resolveSecretsManagerCredential("SECRETS_MANAGER_VAULT_KEY", "not a valid address", "encryption-key")
	if err == nil || !strings.Contains(err.Error(), "credential identity") {
		t.Fatalf("malformed address error = %v, want an identity parse error", err)
	}
}
