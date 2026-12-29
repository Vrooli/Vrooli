//go:build !linux

package capture

import (
	"context"
	"errors"
)

func CaptureCPU(context.Context, string, string, string) (any, error) {
	return nil, errors.New("isolated CPU capture requires Linux and RootlessKit")
}
