//go:build windows

package benchmarks

import "fmt"

func processAlive(pid int) bool {
	return false
}

func terminateLocalVLMProcess(pid int, force bool) error {
	return fmt.Errorf("local vlm server lifecycle is supported on Unix hosts")
}
