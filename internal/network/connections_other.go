//go:build !linux && !darwin && !windows

package network

import (
	"context"
	"errors"
)

func captureConnections(context.Context) ([]Connection, error) {
	return nil, errors.New("this system does not say who is connected")
}
