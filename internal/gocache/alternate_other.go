//go:build !linux

package gocache

import (
	"errors"
	"os"
)

func verifyAlternateBoundaries(string, os.FileInfo) error {
	return errors.New("lower-target alternate-cache reclaim requires Linux mount inspection")
}
