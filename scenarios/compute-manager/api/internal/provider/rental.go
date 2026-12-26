package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// RentalBinding correlates an observed provider label with the exact local
// intent. It carries no credentials and never grants permission to mutate.
func RentalBinding(intent, owner, key string) string {
	raw, _ := json.Marshal([3]string{intent, owner, key})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}
