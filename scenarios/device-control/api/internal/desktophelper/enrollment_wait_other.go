//go:build !linux

package desktophelper

import (
	"context"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

func waitForEnrollment(ctx context.Context, _ string, _ environment.Reader) (environment.Reader, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
