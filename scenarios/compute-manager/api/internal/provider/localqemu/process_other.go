//go:build !linux

package localqemu

import "errors"

func verifyQEMUProcess(int, string) (bool, error) {
	return false, errors.New("local-QEMU process verification is supported only on Linux")
}

func findQEMUProcessPID(string) (int, error) {
	return 0, errors.New("local-QEMU process discovery is supported only on Linux")
}
