//go:build !windows

package channel

func newCompanionWindow(string) *companionWindow { return nil }
