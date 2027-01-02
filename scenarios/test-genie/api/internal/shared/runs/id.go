// Package runs owns the append-only run index and the canonical run-ID format
// that keys all of test-genie's artifact storage under coverage/runs/<runID>/.
package runs

import (
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

var runIDPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{8}$`)

// NewRunID mints a sortable, collision-resistant run identifier of the form
// YYYYmmdd-HHMMSS-<uuid8>. It is the single source of truth for run IDs; the
// orchestrator and any standalone runners (e.g. UI smoke) must use it so every
// run is addressable in the run index.
func NewRunID() string {
	return fmt.Sprintf("%s-%s", time.Now().UTC().Format("20060102-150405"), uuid.NewString()[:8])
}

// ValidRunID reports whether id uses the canonical run artifact key format.
func ValidRunID(id string) bool { return runIDPattern.MatchString(id) }
