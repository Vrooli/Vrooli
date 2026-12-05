//go:build !linux

package resources

// companionExecutableReplaced cannot compare a running image with the
// installed file outside Linux; the running process is kept.
func companionExecutableReplaced(int, string) bool { return false }
