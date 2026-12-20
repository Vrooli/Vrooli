//go:build !linux

package system

import (
	"context"

	platformgo "github.com/vrooli/platform-go"
)

func scanAgentMemory(context.Context) ([]memorySample, error) { return nil, platformgo.ErrUnsupported }
