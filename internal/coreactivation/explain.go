package coreactivation

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ExplainRollbackRefusal appends the store-level explanation to a refusal.
//
// The versioned manifest is the only authority, so the explanation comes from
// it. An unqualified image cannot answer with a manifest at all, so its own
// probe error is appended instead; a refusal is never reduced to a bare digest
// pair.
func ExplainRollbackRefusal(ctx context.Context, err error, servingImage, candidateImage string) error {
	if errors.Is(err, ErrUnqualifiedStateContract) {
		image := candidateImage
		if strings.Contains(err.Error(), "the serving image") {
			image = servingImage
		}
		if _, probeErr := ProbeStateFormat(ctx, image); probeErr != nil {
			return fmt.Errorf("%w (%s)", err, probeErr.Error())
		}
		return err
	}
	if !errors.Is(err, ErrStateContractChanged) {
		return err
	}
	changes := ExplainStateFormatChange(ctx, servingImage, candidateImage)
	if len(changes) == 0 {
		changes = []string{"the two images report different state formats but neither explains the difference"}
	}
	return fmt.Errorf("%w:\n  - %s", err, strings.Join(changes, "\n  - "))
}
