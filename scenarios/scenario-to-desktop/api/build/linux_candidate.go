package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"scenario-to-desktop-api/signing"
	"scenario-to-desktop-api/signing/types"
)

// SignLinuxCandidate signs only finalized bytes. In particular, no scripts
// from the source snapshot run with access to managed signing material.
func SignLinuxCandidate(ctx context.Context, config *signing.SigningConfig, path string) ([]byte, error) {
	if config == nil || !config.Enabled || config.Linux == nil || config.Linux.ManagedKey == nil || strings.TrimSpace(config.Linux.GPGKeyID) == "" {
		return nil, errors.New("managed Linux signing configuration is required")
	}
	env, cleanup, err := managedSigningEnv(ctx, config)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	phrase, err := os.Open(env[types.DefaultManagedPassphraseFileEnv])
	if err != nil {
		return nil, fmt.Errorf("open managed signing input: %w", err)
	}
	defer phrase.Close()
	key := strings.TrimSpace(config.Linux.GPGKeyID)
	common := []string{"--no-options", "--batch", "--homedir", env[types.DefaultManagedHomedirEnv]}
	sign := exec.CommandContext(ctx, "gpg", append(common, "--pinentry-mode", "loopback", "--passphrase-fd", "0", "--local-user", key, "--armor", "--detach-sign", "--output", "-", "--", path)...)
	sign.Stdin = phrase
	signature, err := sign.Output()
	if err != nil || len(signature) == 0 {
		return nil, errors.New("managed Linux signer could not sign the candidate")
	}
	verify := exec.CommandContext(ctx, "gpg", append(common, "--status-fd", "1", "--verify", "-", path)...)
	verify.Stdin = bytes.NewReader(signature)
	status, err := verify.Output()
	if err != nil || !verifiedLinuxSigner(string(status), key) {
		return nil, errors.New("candidate signature did not verify against the managed Linux fingerprint")
	}
	return signature, nil
}

// VALIDSIG identifies the signing key and, for a signing subkey, its primary
// fingerprint. Only one verified signature for the configured key is valid.
func verifiedLinuxSigner(status, key string) bool {
	matches := 0
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "[GNUPG:]" || fields[1] != "VALIDSIG" {
			continue
		}
		if len(fields) < 11 || !(strings.EqualFold(fields[2], key) || len(fields) >= 12 && strings.EqualFold(fields[11], key)) {
			return false
		}
		matches++
	}
	return matches == 1
}
