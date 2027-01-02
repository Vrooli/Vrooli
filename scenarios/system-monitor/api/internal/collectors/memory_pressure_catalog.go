package collectors

// MemoryPressureSignalContract gives each pressure input a stable meaning and
// names the native source and capability expected on each host family.
type MemoryPressureSignalContract struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

var memoryPressureSignalCatalog = []MemoryPressureSignalContract{
	{Key: SignalPSISomeAvg10, Meaning: "Time in the last 10 seconds when at least one task stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg10 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory some avg10", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSISomeAvg60, Meaning: "Time in the last 60 seconds when at least one task stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg60 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory some avg60", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSISomeAvg300, Meaning: "Time in the last 300 seconds when at least one task stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg300 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory some avg300", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSISomeTotal, Meaning: "Cumulative microseconds with at least one task stalled for memory.", Kind: "counter", Unit: "microseconds", Freshness: "monotonic total; reset starts a new baseline", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory some total", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSIFullAvg10, Meaning: "Time in the last 10 seconds when all non-idle tasks stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg10 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory full avg10", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSIFullAvg60, Meaning: "Time in the last 60 seconds when all non-idle tasks stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg60 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory full avg60", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSIFullAvg300, Meaning: "Time in the last 300 seconds when all non-idle tasks stalled for memory.", Kind: "gauge", Unit: "percent", Freshness: "native avg300 window; at most 2 collection intervals", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory full avg300", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalPSIFullTotal, Meaning: "Cumulative microseconds with all non-idle tasks stalled for memory.", Kind: "counter", Unit: "microseconds", Freshness: "monotonic total; reset starts a new baseline", Capability: "linux.memory_pressure_stall", Linux: "/proc/pressure/memory full total", Darwin: "unsupported: PSI is Linux-specific", Windows: "unsupported: PSI is Linux-specific", Unsupported: "no PSI backend"},
	{Key: SignalSwapInBytesPerSecond, Meaning: "Bytes moved from swap files during the collection interval.", Kind: "rate", Unit: "bytes per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.swap_in_counter", Linux: "/proc/vmstat pswpin × page size", Darwin: "host_statistics64 swapins delta × page size", Windows: "unsupported: page-input counters include mapped-file reads", Unsupported: "no native swap-in counter"},
	{Key: SignalSwapOutBytesPerSecond, Meaning: "Bytes moved to swap files during the collection interval.", Kind: "rate", Unit: "bytes per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.swap_out_counter", Linux: "/proc/vmstat pswpout × page size", Darwin: "host_statistics64 swapouts delta × page size", Windows: "unsupported: no isolated pagefile-write counter", Unsupported: "no native swap-out counter"},
	{Key: SignalMajorFaultsPerSecond, Meaning: "Major page faults during the collection interval.", Kind: "rate", Unit: "per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.major_fault_counter", Linux: "/proc/vmstat pgmajfault", Darwin: "unsupported: native binding unavailable", Windows: "unsupported: no system-wide major-fault counter", Unsupported: "no major-fault counter"},
	{Key: SignalPageInsPerSecond, Meaning: "Native pages read into memory during the collection interval; this can include mapped-file reads.", Kind: "rate", Unit: "pages per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.page_in_counter", Linux: "unsupported: no equivalent isolated counter", Darwin: "host_statistics64 pageins", Windows: "PDH Memory Pages Input/sec", Unsupported: "no page-in counter"},
	{Key: SignalPageReadsPerSecond, Meaning: "Native pages read from storage during the collection interval; this can include mapped-file reads.", Kind: "rate", Unit: "pages per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.page_read_counter", Linux: "unsupported: no equivalent isolated counter", Darwin: "unsupported: no public counter in this build", Windows: "PDH Memory Pages Reads/sec", Unsupported: "no page-read counter"},
	{Key: SignalCompressionsPerSecond, Meaning: "Memory pages compressed during the collection interval.", Kind: "rate", Unit: "per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.compression_counter", Linux: "unsupported: no native counter", Darwin: "host_statistics64 pages_compressed", Windows: "unsupported: no native compression counter", Unsupported: "no compression counter"},
	{Key: SignalDecompressionsPerSec, Meaning: "Memory pages decompressed during the collection interval.", Kind: "rate", Unit: "per second", Freshness: "requires 2 valid counter samples; reset returns not_yet_sampled", Capability: "memory.decompression_counter", Linux: "unsupported: no native counter", Darwin: "host_statistics64 pages_decompressed", Windows: "unsupported: no native decompression counter", Unsupported: "no decompression counter"},
	{Key: SignalPagingFileUsagePercent, Meaning: "Current paging-file space in use.", Kind: "gauge", Unit: "percent", Freshness: "current sample; at most 2 collection intervals", Capability: "windows.paging_file_usage", Linux: "unsupported: no paging-file usage gauge", Darwin: "unsupported: vm.swapusage is surfaced by the separate memory collector", Windows: "PDH paging-file usage", Unsupported: "no paging-file usage backend"},
	{Key: SignalCommitChargePercent, Meaning: "Committed virtual memory divided by the system commit limit.", Kind: "derived_gauge", Unit: "percent", Freshness: "current sample; at most 2 collection intervals", Capability: "windows.commit_limit", Linux: "unsupported: no portable commit-limit gauge", Darwin: "unsupported: no portable commit-limit gauge", Windows: "GlobalMemoryStatusEx commit/limit", Unsupported: "no commit-limit backend"},
	{Key: SignalNativePressureLevel, Meaning: "Platform-native categorical low-memory pressure indication.", Kind: "enum", Unit: "native level", Freshness: "current sample; at most 2 collection intervals", Capability: "memory.native_pressure_level", Linux: "unsupported: derived level uses PSI and swap-in", Darwin: "kern.memorystatus_vm_pressure_level", Windows: "LowMemoryResourceNotification", Unsupported: "no native pressure-level backend"},
}

// MemoryPressureSignalNames preserves the public ordered signal vocabulary.
var MemoryPressureSignalNames = func() []string {
	names := make([]string, 0, len(memoryPressureSignalCatalog))
	for _, signal := range memoryPressureSignalCatalog {
		names = append(names, signal.Key)
	}
	return names
}()

func signalUnits(name string) string {
	for _, signal := range memoryPressureSignalCatalog {
		if signal.Key == name {
			return signal.Unit
		}
	}
	return "unknown"
}
