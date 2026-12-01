package lifecycle

import (
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

func phaseDefined(phase scenario.Phase) bool {
	return strings.TrimSpace(phase.Description) != "" || len(phase.Steps) > 0
}
