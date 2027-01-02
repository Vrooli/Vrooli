package collectors

// MemorySignal describes an operator-facing memory signal and the native
// capability required to produce it. Keep this catalog aligned with
// docs/internal/METRIC_CONTRACT.md and the status/provenance fields emitted by
// MemoryCollector.
type MemorySignal struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

var memorySignalCatalog = []MemorySignal{
	{
		Key:         "usage_percent",
		Meaning:     "Physical memory in use, calculated as total physical bytes minus currently available physical bytes.",
		Kind:        "gauge",
		Unit:        "percent",
		Freshness:   "source observation time; stale after 2 memory collection intervals (20 seconds)",
		Capability:  "memory.physical_total_and_available",
		Linux:       "/proc/meminfo MemTotal and MemAvailable",
		Darwin:      "hw.memsize plus host_statistics64 free/inactive pages",
		Windows:     "GlobalMemoryStatusEx TotalPhys and AvailPhys",
		Unsupported: "no native physical-memory capacity backend",
	},
	{
		Key:         "swap_used_percent",
		Meaning:     "Bytes used as a percentage of native swap capacity; this stock does not establish current paging pressure without a flow signal.",
		Kind:        "gauge",
		Unit:        "percent",
		Freshness:   "source observation time; stale after 2 memory collection intervals (20 seconds)",
		Capability:  "memory.swap_capacity",
		Linux:       "/proc/meminfo SwapTotal and SwapFree",
		Darwin:      "vm.swapusage total and available",
		Windows:     "unsupported: GlobalMemoryStatusEx pagefile values are commit limits, not isolated swap capacity",
		Unsupported: "no native swap-capacity source",
	},
}
