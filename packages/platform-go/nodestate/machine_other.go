//go:build !linux && !darwin && !windows

package nodestate

func systemMachineID() string { return "" }
