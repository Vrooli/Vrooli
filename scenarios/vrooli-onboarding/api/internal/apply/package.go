package apply

import (
	"encoding/json"
	"fmt"

	"github.com/vrooli/vrooli/internal/appinstall"
)

// AgreedPackage is what a person said yes to for one package: the whole wish, and
// the digest of the installer's plan for it. The installer gets exactly this.
type AgreedPackage struct {
	Wish   appinstall.Wish `json:"wish"`
	Digest string          `json:"digest"`
	// SourceReview is an opaque short-lived local handle that resolves a
	// private package locator when the approved step runs. The locator itself
	// is never written to the change journal.
	SourceReview string `json:"source_review,omitempty"`
}

// Value is how a step carries it.
func (a AgreedPackage) Value() (string, error) {
	data, err := json.Marshal(a)
	return string(data), err
}

// ReadAgreedPackage reads the value of a step.
func ReadAgreedPackage(value string) (AgreedPackage, error) {
	var agreed AgreedPackage
	if err := json.Unmarshal([]byte(value), &agreed); err != nil {
		return AgreedPackage{}, fmt.Errorf("read what was agreed: %w", err)
	}
	return agreed, nil
}
