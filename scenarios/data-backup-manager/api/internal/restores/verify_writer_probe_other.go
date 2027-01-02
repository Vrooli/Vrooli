//go:build !linux

package restores

import (
	"context"
	"fmt"
)

func verifyWriters(context.Context, string) ([]int, error) {
	return nil, fmt.Errorf("host process observation for scratch writers is unsupported on this platform")
}
