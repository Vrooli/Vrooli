//go:build !linux

package process

import "errors"

func currentLinuxBootID() (string, error) {
	return "", errors.New("boot identity is supported only on Linux")
}
