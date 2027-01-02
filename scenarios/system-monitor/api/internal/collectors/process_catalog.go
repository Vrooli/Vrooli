package collectors

// ProcessSignal is the executable counterpart of the process summary contract.
// These snapshot signals are persisted with their collection cycle so their
// measured and unavailable states remain available to timeline and reports.
type ProcessSignal struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

const ProcessSignalSource = "system-monitor/process"
const ProcessLeakUnsupportedReason = "resource leak candidate detection is not implemented"

var processSignalCatalog = []ProcessSignal{
	{Key: "total_process_count", Meaning: "Number of process entries in one native process-table snapshot.", Kind: "gauge", Unit: "processes", Freshness: "snapshot time; UI hides after 2 detailed refresh intervals (120 seconds)", Capability: "process.snapshot", Linux: "/proc process table", Darwin: "KERN_PROC process table", Windows: "Toolhelp process snapshot", Unsupported: "native process sampler unavailable"},
	{Key: "zombie_count", Meaning: "Number of process-table entries in zombie state; detail rows are bounded to 10.", Kind: "gauge", Unit: "processes", Freshness: "same process snapshot as total_process_count", Capability: "process.snapshot.state", Linux: "/proc/<pid>/stat", Darwin: "KERN_PROC P_stat zombie state", Windows: "unsupported: Toolhelp has no zombie process state", Unsupported: "native process state unavailable"},
	{Key: "high_thread_processes", Meaning: "Process rows with more than 20 threads; the list is bounded to 5.", Kind: "derived_snapshot", Unit: "processes and threads", Freshness: "same process snapshot as total_process_count", Capability: "process.snapshot.threads", Linux: "/proc/<pid>/status Threads", Darwin: "proc_pidinfo PROC_PIDTASKINFO thread count", Windows: "native process thread count", Unsupported: "native process thread counts unavailable"},
	{Key: "high_thread_process_count", Meaning: "Number of process rows with more than 20 threads.", Kind: "derived_gauge", Unit: "processes", Freshness: "same process snapshot as total_process_count", Capability: "process.snapshot.threads", Linux: "/proc/<pid>/status Threads", Darwin: "proc_pidinfo PROC_PIDTASKINFO thread count", Windows: "native process thread count", Unsupported: "native process thread counts unavailable"},
	{Key: "leak_candidate_count", Meaning: "Count from a supported resource-leak candidate detector; no detector is implemented in this build.", Kind: "gauge", Unit: "processes", Freshness: "unsupported until a detector is implemented", Capability: "process.leak_detector", Linux: "unsupported: no leak detector", Darwin: "unsupported: no leak detector", Windows: "unsupported: no leak detector", Unsupported: ProcessLeakUnsupportedReason},
}

// ProcessSignals returns the canonical process signal definitions.
func ProcessSignals() []ProcessSignal {
	return append([]ProcessSignal(nil), processSignalCatalog...)
}
