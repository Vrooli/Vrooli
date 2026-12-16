//go:build !linux && !darwin

package infrastructure

const diskCounterProvenance = "physical disk counters"

const diskQueueUnavailableReason = "physical disk counter backend does not expose queue depth"

func readPhysicalDiskCounters() (diskCounters, error) {
	return diskCounters{}, errDiskUnsupported
}
