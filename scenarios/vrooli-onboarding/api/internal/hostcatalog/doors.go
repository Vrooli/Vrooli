package hostcatalog

import (
	"context"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
)

func doorsResourceHealth(ctx context.Context) (map[string]controlplane.ResourceHealth, error) {
	return doors.ResourceHealth(ctx)
}
