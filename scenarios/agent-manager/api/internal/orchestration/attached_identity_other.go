//go:build !linux

package orchestration

func attachedIdentityAlive(string) bool { return false }

func processHasRunIdentity(int, string) bool { return false }
