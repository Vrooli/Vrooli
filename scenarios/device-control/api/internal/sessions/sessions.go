package sessions

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"

	coredb "github.com/vrooli/api-core/database"
)

// BridgeAttachment pins the exact physical identity seen when the lease began.
// Transport selection is independent. An address may change while a device stays paired.
type BridgeAttachment struct {
	ID, HostNodeID, Kind, Serial string
}

type Session struct {
	Bridge          BridgeAttachment `json:"-"`
	ObservationOnly bool             `json:"observation_only,omitempty"`
	ID              string           `json:"id"`
	DeviceID        string           `json:"device_id"`
	Actor           string           `json:"actor"`
	State           string           `json:"state"`
	LeaseToken      string           `json:"lease_token,omitempty"`
	KillReason      string           `json:"kill_reason,omitempty"`
	ExpiresAt       time.Time        `json:"expires_at"`
	CreatedAt       time.Time        `json:"created_at"`

	Verifier  string                  `json:"-"`
	Partition coredb.RoutingPartition `json:"-"`
}

// Digest is for high-entropy random capabilities. Never use it for passwords.
func Digest(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s Session) Accepts(token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(s.Verifier), []byte(Digest(token))) == 1
}

// The issuer and the presenting caller are the only parties that see a bearer.
func (s Session) WithoutToken() Session {
	s.LeaseToken = ""
	return s
}
