//go:build !linux

// Package chromesandbox locates a system-installed Linux Chrome sandbox helper.
package chromesandbox

// Helper returns an empty string on platforms without the Linux helper.
func Helper() string { return "" }
