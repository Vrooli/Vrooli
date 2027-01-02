//go:build !linux

package accel

import "errors"

func readProcessMaps(int) (string, error) {
	return "", errors.New("process mappings are only available on Linux")
}
