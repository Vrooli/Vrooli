//go:build !linux

package restores

import (
	"context"
	"fmt"
)

type legacyWriter struct{}

func cancelLegacyScratchWriter(context.Context, int, string, string, string, string, string, string, func(context.Context) (bool, error)) (legacyWriter, bool, error) {
	return legacyWriter{}, false, fmt.Errorf("legacy process cancellation bridge is only supported on Linux")
}
