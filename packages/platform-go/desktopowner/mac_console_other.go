//go:build !darwin

package desktopowner

func CheckMacConsole() MacSessionIssue { return MacConsoleUnverified }
