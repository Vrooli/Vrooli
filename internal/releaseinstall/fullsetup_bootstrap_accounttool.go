package releaseinstall

import (
	"context"

	"github.com/vrooli/vrooli/internal/accounttool"
)

// fullSetupAccountToolReview asks the approved account tool owner whether the
// expected tool is an exact byte-verified owned installation.
func fullSetupAccountToolReview(ctx context.Context, home, name string) (string, string, error) {
	plan, err := accounttool.Review(ctx, home, name)
	if err != nil {
		return "", "", err
	}
	return plan.Name, plan.Action, nil
}
