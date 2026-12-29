//go:build !linux

package inputcapture

// Without a process table to read, the producer's lock and the copy's age are
// the proof that nobody uses it.
func inUse(string) bool { return false }
