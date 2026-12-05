//go:build !windows

package resources

import (
	"context"

	platform "github.com/vrooli/platform-go"
)

//nolint:unused // used by the darwin/windows native runner
func prepareOpenRGBNativeWrapperCustody(ctx context.Context, _ platform.ServiceIntent) error {
	return ctx.Err()
}
