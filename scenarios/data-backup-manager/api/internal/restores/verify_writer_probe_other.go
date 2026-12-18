//go:build !linux

package restores

import (
	"context"
	"fmt"
)

func defaultVerifyWriterActive(context.Context, string) (bool, error) {
	return false, fmt.Errorf("host process observation for legacy scratch writers is unsupported on this platform")
}
