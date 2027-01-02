package components

import (
	"context"

	"github.com/vrooli/vrooli/internal/applist"
)

// VerifiedApplicationFiles returns the closed set of application catalog
// inputs to stage. Use the same reader, signatures, platform checks and
// archive verifier as the app installer. Verification executes no package.
func VerifiedApplicationFiles(ctx context.Context, directory, sha256, system, arch string) ([]string, error) {
	checked, err := applist.CheckDesktop(ctx, directory, sha256, system, arch)
	if err != nil {
		return nil, err
	}
	return checked.Files(), nil
}
