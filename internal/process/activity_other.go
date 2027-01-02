//go:build !linux && !darwin && !windows

package process

import (
	"context"
	"errors"
)

func readActivities(context.Context) (map[int]Activity, error) {
	return nil, errors.New("this system does not say what its processes do")
}
