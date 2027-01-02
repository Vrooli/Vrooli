//go:build !windows

package windowsguest

import "fmt"

type unsupportedHost struct{}

func DefaultHost() Host { return unsupportedHost{} }

func (unsupportedHost) Platform() (string, string) { return "unsupported", "unsupported" }
func (unsupportedHost) CheckHost(ApprovedCase) error {
	return fmt.Errorf("Windows guest orchestration requires the native windows/amd64 CLI")
}
func (unsupportedHost) Interactive() (bool, error)           { return false, nil }
func (unsupportedHost) Elevated() (bool, error)              { return false, nil }
func (unsupportedHost) SecurityPromptVisible() (bool, error) { return false, nil }
func (unsupportedHost) FileIdentity(string) (string, int64, error) {
	return "", 0, fmt.Errorf("unsupported host")
}
func (unsupportedHost) PersonalInstallPresent(string) (bool, error) { return false, nil }
func (unsupportedHost) DirectoryFootprint(string) (int64, error)    { return 0, nil }
func (unsupportedHost) DiskFree(string) (int64, error)              { return 0, nil }
func (unsupportedHost) Associations([]string) (string, error) {
	return "", fmt.Errorf("unsupported host")
}
func (unsupportedHost) PathSetDigest([]string) (string, error) {
	return "", fmt.Errorf("unsupported host")
}
func (unsupportedHost) RunRecorder(RecorderRequest) error { return fmt.Errorf("unsupported host") }
