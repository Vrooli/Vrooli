//go:build !windows

package hostreqkit

// refreshProcessPath is a no-op on POSIX hosts, where package installs use
// directories already on the process PATH.
func refreshProcessPath() string {
	return getProcessPath()
}
