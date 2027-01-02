package nodestate

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// MachineID identifies the computer itself, so one that lost its node key can
// join again as the same node. It is a digest: the operating system's own id
// never leaves the computer. Empty when the system gives none.
func MachineID() string { return digestMachineID(systemMachineID()) }

func digestMachineID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("vrooli-node:" + raw))
	return hex.EncodeToString(sum[:])
}
