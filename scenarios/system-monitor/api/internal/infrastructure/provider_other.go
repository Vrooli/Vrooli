//go:build !linux

package infrastructure

func readPhysicalDiskCounters() (diskCounters, error) {
	return diskCounters{}, errDiskUnsupported
}
