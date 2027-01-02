//go:build !linux

package execution

import "errors"

func producerOutputFDPath(uintptr, string) (string, error) {
	return "", errors.New("evidence producer output publication is supported only on Linux")
}
