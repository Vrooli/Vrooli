//go:build !linux

package orchestration

func attachedIdentityAlive(string) bool { return false }
