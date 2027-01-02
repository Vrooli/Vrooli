package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// ProfileRevision identifies the persisted profile, including local overrides.
// Profiles contain only JSON-serializable values; encoding/json orders map keys.
func ProfileRevision(profile *AgentProfile) string {
	if profile == nil {
		return ""
	}
	data, err := json.Marshal(profile)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
