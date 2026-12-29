package config

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// Serialize credential mutations across config service instances in this API
// process. External authority writers are checked again before refresh commits.
var credentialMutationMu sync.Mutex

const rotationIntentField = "cloudflare-connector-rotation-intent"

type rotationIntent struct {
	AccountID      string `json:"account_id"`
	TunnelID       string `json:"tunnel_id"`
	PreviousDigest string `json:"previous_digest"`
	Secret         string `json:"secret"`
}

func connectorDigest(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// Cloudflared's token wire format carries the account, tunnel, and base64
// secret as fields a, t, and s. Never include decoded content in errors.
func connectorMatchesIntent(token string, intent rotationIntent) bool {
	candidates := []string{strings.TrimSpace(token)}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) >= 2 {
		candidates = append(candidates, parts[1])
	}
	for _, candidate := range candidates {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			raw, err := enc.DecodeString(candidate)
			if err != nil {
				continue
			}
			var payload struct {
				Account string `json:"a"`
				Tunnel  string `json:"t"`
				Secret  string `json:"s"`
			}
			if json.Unmarshal(raw, &payload) == nil && strings.EqualFold(payload.Account, intent.AccountID) && strings.EqualFold(payload.Tunnel, intent.TunnelID) && payload.Secret == intent.Secret {
				return true
			}
		}
	}
	return false
}

func (s *service) pendingRotation() (bool, error) {
	if s.deps.BootstrapAuthority == nil {
		return false, nil
	}
	identity, err := cloudflareIdentity()
	if err != nil {
		return false, err
	}
	_, err = s.deps.BootstrapAuthority.Resolve(identity, rotationIntentField)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, credentialauthority.ErrUnconfigured) {
		return false, fmt.Errorf("read connector rotation intent: %w", err)
	}
	return false, nil
}

func (s *service) requireNoPendingRotation() error {
	pending, err := s.pendingRotation()
	if err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("connector rotation is pending; refresh configured credentials before changing them")
	}
	return nil
}
