//go:build !windows

package windowsprior

import "runtime"

type unsupportedHost struct{}

// DefaultHost is the non-Windows boundary. The preflight requires the native
// Windows host adapter and never falls back to shell commands.
func DefaultHost() Host { return unsupportedHost{} }

func (unsupportedHost) Platform() (string, string) { return runtime.GOOS, runtime.GOARCH }
func (unsupportedHost) ReadFile(string, int64) ([]byte, error) {
	return nil, ErrUnsupportedHost
}
func (unsupportedHost) DigestFile(string, int64) (FileDigest, error) {
	return FileDigest{}, ErrUnsupportedHost
}
func (unsupportedHost) ScanTree(string, int, int64) ([]TreeEntry, error) {
	return nil, ErrUnsupportedHost
}
func (unsupportedHost) Registration(string, string) ([]RegistryObservation, error) {
	return nil, ErrUnsupportedHost
}
func (unsupportedHost) SafetyBoundaries() (protected, forbidden []string) { return nil, nil }
