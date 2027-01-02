//go:build !windows

package readings

// mainVolume is the root filesystem. On macOS its volume shares one container
// with the data volume, so its figures cover both.
func mainVolume() string { return "/" }
