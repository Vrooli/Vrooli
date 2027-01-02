package strategy

import (
	"context"
	"time"
)

// Device performance observation is the transport-neutral half of Device
// Control's performance capability. The vocabulary below is deliberately not
// Android-specific: an Android TV, a phone, a desktop session or a future
// transport all answer the same questions (how busy, how full, what is hot,
// which processes dominate) so a triage that reads one snapshot can read them
// all. The collector is device-specific; the schema and the triage are not.
//
// Every measured field is a pointer. A nil field means "not observed on this
// transport", never zero: the same rule DeviceState uses so a caller cannot
// mistake an unavailable sensor for a real reading.

// PerformanceQuery bounds one observation so a probe cannot read an unbounded
// device. The zero value is valid and selects the adapter's defaults.
type PerformanceQuery struct {
	// SampleMS is the window used to derive rate metrics (CPU busy percentage,
	// per-process CPU share). A short window is cheap and noisy; the adapter
	// clamps it to a bounded range. Zero selects the adapter default.
	SampleMS int `json:"sample_ms,omitempty"`
	// TopN is the number of resource-consuming processes to retain, ranked by
	// CPU then by memory. Zero selects the adapter default.
	TopN int `json:"top_n,omitempty"`
	// Package, when set, asks the adapter to also include that exact package's
	// frame performance when it can observe it.
	Package string `json:"package,omitempty"`
}

// PerformanceObserver is implemented by adapters that can report a bounded,
// point-in-time device performance snapshot. Observation is read-only and must
// never mutate device state, occupy an input lease, or start a long-running
// monitor.
type PerformanceObserver interface {
	ObservePerformance(context.Context, PerformanceQuery) (PerformanceSnapshot, error)
}

// PerformanceSnapshot is a coherent, point-in-time measurement of one device.
// Fields that a transport cannot observe remain nil and are named in
// Unavailable with the reason, so an absent metric is legible instead of being
// silently dropped.
type PerformanceSnapshot struct {
	ObservedAt        time.Time            `json:"observed_at"`
	StrategyID        string               `json:"strategy_id,omitempty"`
	Transport         string               `json:"transport,omitempty"`
	ForegroundPackage string               `json:"foreground_package,omitempty"`
	UptimeSeconds     *float64             `json:"uptime_seconds,omitempty"`
	CPU               *CPUPerformance      `json:"cpu,omitempty"`
	Memory            *MemoryPerformance   `json:"memory,omitempty"`
	Storage           *StoragePerformance  `json:"storage,omitempty"`
	Thermal           *ThermalPerformance  `json:"thermal,omitempty"`
	Processes         []ProcessPerformance `json:"processes,omitempty"`
	// Focus is the optional frame performance of the queried package. It reuses
	// the app-performance observation so the two do not drift.
	Focus *AppPerformance `json:"focus,omitempty"`
	// Unavailable names each metric this transport could not observe, with a
	// short reason. An empty map means every metric in the schema was observed.
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// CPUPerformance describes processor load over the sampling window.
type CPUPerformance struct {
	Cores         int      `json:"cores,omitempty"`
	SampleMS      int      `json:"sample_ms,omitempty"`
	Load1         *float64 `json:"load1,omitempty"`
	Load5         *float64 `json:"load5,omitempty"`
	Load15        *float64 `json:"load15,omitempty"`
	BusyPercent   *float64 `json:"busy_percent,omitempty"`
	UserPercent   *float64 `json:"user_percent,omitempty"`
	SystemPercent *float64 `json:"system_percent,omitempty"`
	IdlePercent   *float64 `json:"idle_percent,omitempty"`
	IOPercent     *float64 `json:"io_percent,omitempty"`
	// RunningThreads and UninterruptibleThreads explain a load average that
	// looks alarming but is not CPU starvation. A TV or embedded SoC keeps many
	// vendor driver threads in uninterruptible (D) sleep, which counts toward
	// load but consumes no CPU; a triage must not read that as saturation.
	RunningThreads         *int `json:"running_threads,omitempty"`
	UninterruptibleThreads *int `json:"uninterruptible_threads,omitempty"`
	TotalThreads           *int `json:"total_threads,omitempty"`
}

// MemoryPerformance describes physical and swap memory pressure in kilobytes.
type MemoryPerformance struct {
	TotalKB     *int64 `json:"total_kb,omitempty"`
	AvailableKB *int64 `json:"available_kb,omitempty"`
	FreeKB      *int64 `json:"free_kb,omitempty"`
	SwapTotalKB *int64 `json:"swap_total_kb,omitempty"`
	SwapFreeKB  *int64 `json:"swap_free_kb,omitempty"`
	BuffersKB   *int64 `json:"buffers_kb,omitempty"`
	CachedKB    *int64 `json:"cached_kb,omitempty"`
}

// StoragePerformance describes the writable data volume in kilobytes.
type StoragePerformance struct {
	Mount       string   `json:"mount,omitempty"`
	TotalKB     *int64   `json:"total_kb,omitempty"`
	UsedKB      *int64   `json:"used_kb,omitempty"`
	FreeKB      *int64   `json:"free_kb,omitempty"`
	UsedPercent *float64 `json:"used_percent,omitempty"`
}

// ThermalPerformance is a coarse thermal reading. A precise zone temperature is
// frequently unavailable to an unprivileged observer; the vendor thermal
// status is the portable substitute and is reported as an ordinal level.
type ThermalPerformance struct {
	StatusLevel *int               `json:"status_level,omitempty"`
	Status      string             `json:"status,omitempty"`
	Zones       map[string]float64 `json:"zones,omitempty"`
}

// ProcessPerformance is one running process's resource share. Package is the
// owning application when it can be resolved; Command is the raw process name
// so kernel and vendor threads stay legible even without a package.
type ProcessPerformance struct {
	PID        int      `json:"pid,omitempty"`
	Package    string   `json:"package,omitempty"`
	Command    string   `json:"command,omitempty"`
	CPUPercent *float64 `json:"cpu_percent,omitempty"`
	RSSKB      *int64   `json:"rss_kb,omitempty"`
}
