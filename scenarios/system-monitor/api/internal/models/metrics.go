package models

import (
	"time"
)

// MetricsResponse represents the current system metrics
type MetricsResponse struct {
	CycleID                     string               `json:"cycle_id,omitempty"`
	CPUUsage                    float64              `json:"cpu_usage"`
	MemoryUsage                 float64              `json:"memory_usage"`
	TCPConnections              int                  `json:"tcp_connections"`
	GPUUsage                    *float64             `json:"gpu_usage,omitempty"`
	SwapUsage                   *float64             `json:"swap_usage,omitempty"`
	DiskUsage                   float64              `json:"disk_usage"`
	DiskReadRateState           MetricState          `json:"disk_read_rate_state"`
	DiskWriteRateState          MetricState          `json:"disk_write_rate_state"`
	CPUState                    MetricState          `json:"cpu_state"`
	CPUContextSwitchesPerSecond MetricState          `json:"cpu_context_switches_per_second"`
	CPUInterruptsPerSecond      MetricState          `json:"cpu_interrupts_per_second"`
	CPUNormalizedLoad1          MetricState          `json:"cpu_normalized_load_1"`
	CPUNormalizedLoad5          MetricState          `json:"cpu_normalized_load_5"`
	CPURunQueueDepth            MetricState          `json:"cpu_run_queue_depth"`
	CPUStallSomeAvg10           MetricState          `json:"cpu_stall_some_avg10"`
	CPUStallFullAvg10           MetricState          `json:"cpu_stall_full_avg10"`
	CPUCoreImbalanceIndex       MetricState          `json:"cpu_core_imbalance_index"`
	CPUModeIowait               MetricState          `json:"cpu_mode_iowait"`
	CPUModeSteal                MetricState          `json:"cpu_mode_steal"`
	KernelMemory                *KernelMemoryMetrics `json:"kernel_memory,omitempty"`
	MemoryState                 MetricState          `json:"memory_state"`
	ConnectionsState            MetricState          `json:"connections_state"`
	NetworkEstablishedRate      MetricState          `json:"network_established_rate"`
	NetworkTimeWaitRate         MetricState          `json:"network_time_wait_rate"`
	NetworkCloseWaitRate        MetricState          `json:"network_close_wait_rate"`
	NetworkBandwidthIn          MetricState          `json:"network_bandwidth_in"`
	NetworkBandwidthOut         MetricState          `json:"network_bandwidth_out"`
	NetworkInterfaces           []NetworkInterface   `json:"network_interfaces,omitempty"`
	ProcessTotalCount           MetricState          `json:"process_total_count"`
	ProcessZombieCount          MetricState          `json:"process_zombie_count"`
	ProcessHighThreadCount      MetricState          `json:"process_high_thread_count"`
	ProcessLeakCandidateCount   MetricState          `json:"process_leak_candidate_count"`
	GPUState                    MetricState          `json:"gpu_state"`
	GPUProcessesState           MetricState          `json:"gpu_processes_state"`
	SwapState                   MetricState          `json:"swap_state"`
	SwapTrafficState            MetricState          `json:"swap_traffic_state"`
	MajorFaultsState            MetricState          `json:"major_faults_state"`
	FragmentationIndexState     MetricState          `json:"fragmentation_index_state"`
	DiskState                   MetricState          `json:"disk_state"`
	Timestamp                   time.Time            `json:"timestamp"`
}

// MetricState is the internal representation of the API's five-state metric
// contract. Value is meaningful only for measured states.
type MetricState struct {
	Status                 string    `json:"status"`
	Value                  float64   `json:"value,omitempty"`
	Reason                 string    `json:"reason,omitempty"`
	Provenance             string    `json:"provenance,omitempty"`
	Units                  string    `json:"units,omitempty"`
	CycleID                string    `json:"cycle_id,omitempty"`
	ObservedAt             time.Time `json:"observed_at,omitempty"`
	FreshnessSeconds       float64   `json:"freshness_seconds,omitempty"`
	FreshnessBudgetSeconds float64   `json:"freshness_budget_seconds,omitempty"`
}

// PressureSnapshot is the typed, low-overhead memory-pressure view. Available
// is deliberately separate from UnderPressure so consumers never mistake a
// degraded collector for an all-clear signal.
type PressureSnapshot struct {
	Available      bool                          `json:"available"`
	Memory         map[string]map[string]float64 `json:"memory,omitempty"`
	OOMKillCount   int64                         `json:"oom_kill_count,omitempty"`
	OOMCount       int64                         `json:"oom_count,omitempty"`
	DegradedReason string                        `json:"degraded_reason,omitempty"`
	Timestamp      time.Time                     `json:"timestamp"`
}

// GPUHistory is the retained GPU summary evidence for a selected time range.
// Per-process GPU facts remain available in detailed live snapshots; this
// bounded timeline provides the historical VRAM/utilization correlation.
type GPUHistory struct {
	Start       time.Time         `json:"start"`
	End         time.Time         `json:"end"`
	Utilization []GPUHistoryPoint `json:"utilization"`
	VRAMUsedMB  []GPUHistoryPoint `json:"vram_used_mb"`
}

type GPUHistoryPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// PressureHistory is the retained correlation timeline for PSI and kernel OOM
// counters. Missing points deliberately remain absent rather than fabricated.
type PressureHistory struct {
	Start        time.Time         `json:"start"`
	End          time.Time         `json:"end"`
	SomeAvg10    []GPUHistoryPoint `json:"memory_psi_some_avg10"`
	FullAvg10    []GPUHistoryPoint `json:"memory_psi_full_avg10"`
	OOMKillCount []GPUHistoryPoint `json:"oom_kill_count"`
}

// MetricTimelineSample represents a single sample in a metrics timeline.
type MetricTimelineSample struct {
	CycleID                     string               `json:"cycle_id,omitempty"`
	Timestamp                   time.Time            `json:"timestamp"`
	CPUUsage                    float64              `json:"cpu_usage"`
	MemoryUsage                 float64              `json:"memory_usage"`
	TCPConnections              int                  `json:"tcp_connections"`
	GPUUsage                    *float64             `json:"gpu_usage,omitempty"`
	SwapUsage                   *float64             `json:"swap_usage,omitempty"`
	DiskUsage                   float64              `json:"disk_usage"`
	DiskReadRateState           MetricState          `json:"disk_read_rate_state"`
	DiskWriteRateState          MetricState          `json:"disk_write_rate_state"`
	CPUState                    MetricState          `json:"cpu_state"`
	CPUContextSwitchesPerSecond MetricState          `json:"cpu_context_switches_per_second"`
	CPUInterruptsPerSecond      MetricState          `json:"cpu_interrupts_per_second"`
	CPUNormalizedLoad1          MetricState          `json:"cpu_normalized_load_1"`
	CPUNormalizedLoad5          MetricState          `json:"cpu_normalized_load_5"`
	CPURunQueueDepth            MetricState          `json:"cpu_run_queue_depth"`
	CPUStallSomeAvg10           MetricState          `json:"cpu_stall_some_avg10"`
	CPUStallFullAvg10           MetricState          `json:"cpu_stall_full_avg10"`
	CPUCoreImbalanceIndex       MetricState          `json:"cpu_core_imbalance_index"`
	CPUModeIowait               MetricState          `json:"cpu_mode_iowait"`
	CPUModeSteal                MetricState          `json:"cpu_mode_steal"`
	KernelMemory                *KernelMemoryMetrics `json:"kernel_memory,omitempty"`
	DiskUsageState              MetricState          `json:"disk_usage_state"`
	MemoryState                 MetricState          `json:"memory_state"`
	ConnectionsState            MetricState          `json:"connections_state"`
	GPUState                    MetricState          `json:"gpu_state"`
	SwapState                   MetricState          `json:"swap_state"`
	SwapTrafficState            MetricState          `json:"swap_traffic_state"`
	MajorFaultsState            MetricState          `json:"major_faults_state"`
	FragmentationIndexState     MetricState          `json:"fragmentation_index_state"`
	NetworkEstablishedRate      MetricState          `json:"network_established_rate"`
	NetworkTimeWaitRate         MetricState          `json:"network_time_wait_rate"`
	NetworkCloseWaitRate        MetricState          `json:"network_close_wait_rate"`
	NetworkBandwidthIn          MetricState          `json:"network_bandwidth_in"`
	NetworkBandwidthOut         MetricState          `json:"network_bandwidth_out"`
	NetworkInterfaces           []NetworkInterface   `json:"network_interfaces,omitempty"`
	ProcessTotalCount           MetricState          `json:"process_total_count"`
	ProcessZombieCount          MetricState          `json:"process_zombie_count"`
	ProcessHighThreadCount      MetricState          `json:"process_high_thread_count"`
	ProcessLeakCandidateCount   MetricState          `json:"process_leak_candidate_count"`
}

// MetricsTimelineResponse contains a windowed series of metric samples.
type MetricsTimelineResponse struct {
	WindowStart           time.Time              `json:"window_start"`
	WindowEnd             time.Time              `json:"window_end"`
	WindowSeconds         int                    `json:"window_seconds"`
	SampleIntervalSeconds int                    `json:"sample_interval_seconds"`
	Samples               []MetricTimelineSample `json:"samples"`
}

// DetailedMetrics contains comprehensive system metrics
type DetailedMetrics struct {
	CPUDetails     CPUMetrics     `json:"cpu_details"`
	MemoryDetails  MemoryMetrics  `json:"memory_details"`
	NetworkDetails NetworkMetrics `json:"network_details"`
	GPUDetails     *GPUMetrics    `json:"gpu_details,omitempty"`
	SystemDetails  SystemHealth   `json:"system_details"`
	Timestamp      time.Time      `json:"timestamp"`
}

// GPUMetrics contains GPU-related metrics
type GPUMetrics struct {
	Summary          GPUSummary         `json:"summary"`
	Devices          []GPUDeviceMetrics `json:"devices"`
	Errors           []string           `json:"errors,omitempty"`
	Driver           string             `json:"driver_version,omitempty"`
	Model            string             `json:"primary_model,omitempty"`
	UtilizationState MetricState        `json:"utilization_state"`
	TemperatureState MetricState        `json:"temperature_state"`
	MemoryUsedState  MetricState        `json:"memory_used_state"`
	MemoryTotalState MetricState        `json:"memory_total_state"`
}

// GPUSummary aggregates metrics across all devices
type GPUSummary struct {
	TotalUtilizationPercent   float64 `json:"total_utilization_percent"`
	AverageUtilizationPercent float64 `json:"average_utilization_percent"`
	TotalMemoryMB             float64 `json:"total_memory_mb"`
	UsedMemoryMB              float64 `json:"used_memory_mb"`
	AverageTemperatureC       float64 `json:"average_temperature_c"`
	DeviceCount               int     `json:"device_count"`
}

// GPUDeviceMetrics contains metrics for an individual GPU
type GPUDeviceMetrics struct {
	Index             int              `json:"index"`
	UUID              string           `json:"uuid"`
	Name              string           `json:"name"`
	Utilization       float64          `json:"utilization_percent"`
	MemoryUtilization float64          `json:"memory_utilization_percent"`
	MemoryUsedMB      float64          `json:"memory_used_mb"`
	MemoryTotalMB     float64          `json:"memory_total_mb"`
	TemperatureC      *float64         `json:"temperature_c,omitempty"`
	FanSpeedPercent   *float64         `json:"fan_speed_percent,omitempty"`
	PowerDrawW        *float64         `json:"power_draw_w,omitempty"`
	PowerLimitW       *float64         `json:"power_limit_w,omitempty"`
	SMClockMHz        *float64         `json:"sm_clock_mhz,omitempty"`
	MemoryClockMHz    *float64         `json:"memory_clock_mhz,omitempty"`
	Processes         []GPUProcessInfo `json:"processes,omitempty"`
}

// GPUProcessInfo describes a process consuming GPU resources
type GPUProcessInfo struct {
	PID           int      `json:"pid"`
	ProcessName   string   `json:"process_name"`
	MemoryUsedMB  float64  `json:"memory_used_mb"`
	SMUtilization *float64 `json:"sm_utilization_percent,omitempty"`
	GPUInstanceID string   `json:"gpu_instance_id,omitempty"`
}

// CPUMetrics contains CPU-related metrics
type CPUMetrics struct {
	Usage                     float64                `json:"usage"`
	TopProcesses              []ProcessInfo          `json:"top_processes"`
	TopCPUSecondsProcesses    []ProcessInfo          `json:"top_cpu_seconds_processes"`
	LoadAverage               []float64              `json:"load_average"`
	ContextSwitches           int64                  `json:"context_switches"`
	UsageState                MetricState            `json:"usage_state"`
	ContextSwitchesPerSecond  MetricState            `json:"context_switches_per_second"`
	InterruptsPerSecond       MetricState            `json:"interrupts_per_second"`
	LoadAverageState          MetricState            `json:"load_average_state"`
	NormalizedLoad1           MetricState            `json:"normalized_load_1"`
	NormalizedLoad5           MetricState            `json:"normalized_load_5"`
	RunQueueDepth             MetricState            `json:"run_queue_depth"`
	StallSomeAvg10            MetricState            `json:"stall_some_avg10"`
	StallFullAvg10            MetricState            `json:"stall_full_avg10"`
	ModeBreakdown             map[string]MetricState `json:"mode_breakdown,omitempty"`
	PerCoreUtilization        map[string]MetricState `json:"per_core_utilization,omitempty"`
	CoreImbalanceIndex        MetricState            `json:"core_imbalance_index"`
	QuotaThrottling           MetricState            `json:"quota_throttling"`
	FrequencyDerateRatio      MetricState            `json:"frequency_derate_ratio"`
	ThermalThrottleEvidence   MetricState            `json:"thermal_throttle_evidence"`
	ThermalTripPointCelsius   MetricState            `json:"thermal_trip_point_celsius"`
	ThermalTemperatureCelsius MetricState            `json:"thermal_temperature_celsius"`
	ForkRate                  MetricState            `json:"fork_rate"`
}

// MemoryMetrics contains memory-related metrics
type MemoryMetrics struct {
	Usage              float64              `json:"usage"`
	UsageState         MetricState          `json:"usage_state"`
	TopProcesses       []ProcessInfo        `json:"top_processes"`
	TopPagingProcesses []ProcessInfo        `json:"top_paging_processes"`
	SwapUsage          SwapInfo             `json:"swap_usage"`
	DiskUsage          DiskInfo             `json:"disk_usage"`
	Paging             PagingMetrics        `json:"paging"`
	Fragmentation      FragmentationMetrics `json:"fragmentation"`
	MemoryPressure     *MemoryPressure      `json:"memory_pressure,omitempty"`
	KernelMemory       *KernelMemoryMetrics `json:"kernel_memory,omitempty"`
}

// KernelMemoryMetrics reports Linux slab accounting separately from pressure.
// A large allocation is an observation, not a leak diagnosis.
type KernelMemoryMetrics struct {
	SlabBytes          MetricState `json:"slab_bytes"`
	ReclaimableBytes   MetricState `json:"reclaimable_bytes"`
	UnreclaimableBytes MetricState `json:"unreclaimable_bytes"`
	HostTotalBytes     MetricState `json:"host_total_bytes"`
}

// MemoryPressure is the platform-neutral memory-pressure verdict with its raw
// signals and, when the level is elevated or critical, the processes doing
// the paging. Level "unknown" means no supported signal produced a verdict.
type MemoryPressure struct {
	Level              string                      `json:"level"`
	LevelSource        string                      `json:"level_source"`
	LevelReason        string                      `json:"level_reason"`
	Platform           string                      `json:"platform"`
	Signals            map[string]MetricState      `json:"signals"`
	Contributors       []MemoryPressureContributor `json:"contributors,omitempty"`
	ContributorsStatus string                      `json:"contributors_status"`
	ContributorsReason string                      `json:"contributors_reason,omitempty"`
	ObservedAt         time.Time                   `json:"observed_at"`
}

// MemoryPressureContributor is one process ranked by paging activity.
type MemoryPressureContributor struct {
	PID                  int     `json:"pid"`
	Name                 string  `json:"name"`
	Owner                string  `json:"owner"`
	MajorFaultsPerSecond float64 `json:"major_faults_per_second"`
	FaultStatus          string  `json:"fault_status"`
	FaultCounter         string  `json:"fault_counter"`
	SwapKB               int64   `json:"swap_kb"`
	SwapStatus           string  `json:"swap_status"`
	RSSKB                int64   `json:"rss_kb"`
}

type PagingMetrics struct {
	SwapInPerSecond           MetricState `json:"swap_in_per_second"`
	SwapOutPerSecond          MetricState `json:"swap_out_per_second"`
	SwapTrafficPagesPerSecond MetricState `json:"swap_traffic_pages_per_second"`
	MajorFaultsPerSecond      MetricState `json:"major_faults_per_second"`
	PageFaultsPerSecond       MetricState `json:"page_faults_per_second"`
}

type FragmentationMetrics struct {
	MaxFreeOrder           MetricState            `json:"max_free_order"`
	LowOrderShare          MetricState            `json:"low_order_share"`
	CompactionFailureRatio MetricState            `json:"compaction_failure_ratio"`
	CompactionRates        map[string]MetricState `json:"compaction_rates,omitempty"`
	Buddyinfo              map[string]string      `json:"buddyinfo,omitempty"`
}

// NetworkMetrics contains network-related metrics
type NetworkMetrics struct {
	TCPStates             TCPConnectionStates `json:"tcp_states"`
	PortUsage             PortUsageInfo       `json:"port_usage"`
	NetworkStats          NetworkStatistics   `json:"network_stats"`
	BandwidthIn           MetricState         `json:"bandwidth_in"`
	BandwidthOut          MetricState         `json:"bandwidth_out"`
	ConnectionPools       []ConnectionPool    `json:"connection_pools"`
	SocketOwners          *SocketOwnership    `json:"socket_owners,omitempty"`
	EstablishedRate       MetricState         `json:"established_rate"`
	TimeWaitRate          MetricState         `json:"time_wait_rate"`
	CloseWaitRate         MetricState         `json:"close_wait_rate"`
	ConnectionsOpenedRate MetricState         `json:"connections_opened_rate"`
	ConnectionsClosedRate MetricState         `json:"connections_closed_rate"`
	Interfaces            []NetworkInterface  `json:"interfaces,omitempty"`
	Ownership             *NetworkOwnership   `json:"ownership,omitempty"`
	Endpoints             []NetworkEndpoint   `json:"endpoints,omitempty"`
	Capabilities          NetworkCapabilities `json:"capabilities"`
	Verdict               NetworkVerdict      `json:"verdict"`
}

type NetworkInterface struct {
	Name                     string      `json:"name"`
	HardwareAddress          string      `json:"hardware_address,omitempty"`
	Up                       bool        `json:"up"`
	ReceivedBytes            MetricState `json:"received_bytes"`
	TransmittedBytes         MetricState `json:"transmitted_bytes"`
	ReceivedPackets          MetricState `json:"received_packets"`
	TransmittedPackets       MetricState `json:"transmitted_packets"`
	ReceiveErrors            MetricState `json:"receive_errors"`
	TransmitErrors           MetricState `json:"transmit_errors"`
	ReceiveDrops             MetricState `json:"receive_drops"`
	TransmitDrops            MetricState `json:"transmit_drops"`
	ReceiveBytesPerSecond    MetricState `json:"receive_bytes_per_second"`
	TransmitBytesPerSecond   MetricState `json:"transmit_bytes_per_second"`
	ReceivePacketsPerSecond  MetricState `json:"receive_packets_per_second"`
	TransmitPacketsPerSecond MetricState `json:"transmit_packets_per_second"`
}

type NetworkOwnership struct {
	Owners                     []NetworkOwner `json:"owners,omitempty"`
	TotalConnections           int            `json:"total_connections"`
	AttributedConnections      int            `json:"attributed_connections"`
	AttributionCoveragePercent float64        `json:"attribution_coverage_percent"`
	Truncated                  bool           `json:"truncated"`
	Reason                     string         `json:"reason,omitempty"`
	Provenance                 string         `json:"provenance,omitempty"`
}

type NetworkOwner struct {
	PID         int    `json:"pid"`
	ProcessName string `json:"process_name"`
	ServiceName string `json:"service_name,omitempty"`
	Connections int    `json:"connections"`
}

type NetworkEndpoint struct {
	Scope           string      `json:"scope"`
	Direction       string      `json:"direction"`
	Port            int         `json:"port"`
	Connections     int         `json:"connections"`
	AgeSeconds      MetricState `json:"age_seconds"`
	RedactedAddress string      `json:"redacted_address,omitempty"`
}

type NetworkCapabilities struct {
	TCPStates         MetricState `json:"tcp_states"`
	InterfaceCounters MetricState `json:"interface_counters"`
	TransportCounters MetricState `json:"transport_counters"`
	Ownership         MetricState `json:"ownership"`
	Endpoints         MetricState `json:"endpoints"`
}

type NetworkVerdict struct {
	State   string   `json:"state"`
	Summary string   `json:"summary"`
	Reasons []string `json:"reasons,omitempty"`
}

type NetworkDiagnosticSnapshot struct {
	Ownership            *NetworkOwnership `json:"ownership,omitempty"`
	Endpoints            []NetworkEndpoint `json:"endpoints,omitempty"`
	InventoryConnections int               `json:"inventory_connections"`
	Truncated            bool              `json:"truncated"`
	DurationMilliseconds int64             `json:"duration_ms"`
	FailureReason        string            `json:"failure_reason,omitempty"`
}

// SocketOwnership names the processes holding the host's established TCP
// sockets. It is populated only once the connection count is already alarming,
// because the /proc walk it requires is proportional to host-wide file
// descriptors. Absent means "not worth attributing", not "nobody owns them".
type SocketOwnership struct {
	Owners []SocketOwnerInfo `json:"owners"`
	// Attributed is how many sockets were successfully traced to a process, and
	// is normally below Total: /proc/<pid>/fd is unreadable for other users'
	// processes. Reporting both keeps a partial answer from reading as complete.
	Attributed int    `json:"attributed"`
	Total      int    `json:"total"`
	Supported  bool   `json:"supported"`
	Reason     string `json:"reason,omitempty"`
}

// SocketOwnerInfo is one process's share of the host's established sockets.
type SocketOwnerInfo struct {
	PID         int    `json:"pid"`
	Name        string `json:"name"`
	Connections int    `json:"connections"`
}

// SystemHealth contains overall system health information
type SystemHealth struct {
	FileDescriptors      FileDescriptorInfo  `json:"file_descriptors"`
	ServiceDependencies  []ServiceHealth     `json:"service_dependencies"`
	Certificates         []CertificateInfo   `json:"certificates"`
	InotifyWatchers      *InotifyWatcherInfo `json:"inotify_watchers,omitempty"`
	APIProcessGoroutines int                 `json:"api_process_goroutines,omitempty"`
}

// InotifyWatcherInfo captures inotify watcher and instance utilisation
type InotifyWatcherInfo struct {
	Supported        bool      `json:"supported"`
	Status           string    `json:"status"`
	Reason           string    `json:"reason,omitempty"`
	Provenance       string    `json:"provenance,omitempty"`
	ObservedAt       time.Time `json:"observed_at,omitempty"`
	WatchesUsed      int       `json:"watches_used"`
	WatchesMax       int       `json:"watches_max"`
	WatchesPercent   float64   `json:"watches_percent"`
	InstancesUsed    int       `json:"instances_used"`
	InstancesMax     int       `json:"instances_max"`
	InstancesPercent float64   `json:"instances_percent"`
}

// DiskPartitionInfo provides usage data for a mounted volume
type DiskPartitionInfo struct {
	Device                 string    `json:"device"`
	MountPoint             string    `json:"mount_point"`
	FilesystemType         string    `json:"filesystem_type,omitempty"`
	SizeBytes              int64     `json:"size_bytes"`
	SizeHuman              string    `json:"size_human"`
	UsedBytes              int64     `json:"used_bytes"`
	UsedHuman              string    `json:"used_human"`
	AvailableBytes         int64     `json:"available_bytes"`
	AvailableHuman         string    `json:"available_human"`
	UsePercent             float64   `json:"use_percent"`
	Status                 string    `json:"status"`
	Reason                 string    `json:"reason,omitempty"`
	Provenance             string    `json:"provenance,omitempty"`
	ObservedAt             time.Time `json:"observed_at,omitempty"`
	FreshnessBudgetSeconds float64   `json:"freshness_budget_seconds,omitempty"`
}

// DiskUsageEntry represents a directory or file contributing to disk usage
type DiskUsageEntry struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
	Category  string `json:"category,omitempty"`
}

// DiskDetailRequest selects either a volume snapshot or bounded attribution.
// VolumesOnly takes precedence over every scan option, including IncludeFiles.
type DiskDetailRequest struct {
	Mount        string
	Depth        int
	Limit        int
	IncludeFiles bool
	VolumesOnly  bool
}

// DiskDetailResponse aggregates disk usage insights for the UI
type DiskDetailResponse struct {
	Partitions     []DiskPartitionInfo `json:"partitions"`
	ActiveMount    string              `json:"active_mount"`
	Depth          int                 `json:"depth"`
	TopDirectories []DiskUsageEntry    `json:"top_directories"`
	LargestFiles   []DiskUsageEntry    `json:"largest_files"`
	Notes          []string            `json:"notes,omitempty"`
	Timestamp      time.Time           `json:"timestamp"`
}

// ProcessInfo represents information about a system process
type ProcessInfo struct {
	PID                  int         `json:"pid"`
	Name                 string      `json:"name"`
	CPUPercent           float64     `json:"cpu_percent"`
	MemoryMB             float64     `json:"memory_mb"`
	Connections          int         `json:"connections"`
	Threads              int         `json:"threads"`
	FDs                  int         `json:"file_descriptors"`
	Status               string      `json:"status"`
	Goroutines           int         `json:"goroutines,omitempty"`
	SwapKB               int64       `json:"swap_kb,omitempty"`
	MajorFaultsPerSecond float64     `json:"major_faults_per_second,omitempty"`
	CPUSeconds           float64     `json:"cpu_seconds,omitempty"`
	CPUSecondsState      MetricState `json:"cpu_seconds_state"`
}

// TCPConnectionStates tracks TCP connection states
type TCPConnectionStates struct {
	Established int `json:"established"`
	TimeWait    int `json:"time_wait"`
	CloseWait   int `json:"close_wait"`
	FinWait1    int `json:"fin_wait1"`
	FinWait2    int `json:"fin_wait2"`
	SynSent     int `json:"syn_sent"`
	SynRecv     int `json:"syn_recv"`
	Closing     int `json:"closing"`
	LastAck     int `json:"last_ack"`
	NewSynRecv  int `json:"new_syn_recv"`
	Listen      int `json:"listen"`
	Total       int `json:"total"`
}

// ConnectionPool represents a connection pool's status
type ConnectionPool struct {
	Name     string `json:"name"`
	Active   int    `json:"active"`
	Idle     int    `json:"idle"`
	MaxSize  int    `json:"max_size"`
	Waiting  int    `json:"waiting"`
	Healthy  bool   `json:"healthy"`
	LeakRisk string `json:"leak_risk"`
}

// NetworkStatistics contains network performance metrics
type NetworkStatistics struct {
	BandwidthInMbps  float64 `json:"bandwidth_in_mbps"`
	BandwidthOutMbps float64 `json:"bandwidth_out_mbps"`
	PacketLoss       float64 `json:"packet_loss"`
	DNSSuccessRate   float64 `json:"dns_success_rate"`
	DNSLatencyMs     float64 `json:"dns_latency_ms"`
}

// ServiceHealth represents the health status of a service
type ServiceHealth struct {
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	LatencyMs float64   `json:"latency_ms"`
	LastCheck time.Time `json:"last_check"`
	Endpoint  string    `json:"endpoint"`
}

// CertificateInfo contains SSL certificate information
type CertificateInfo struct {
	Domain       string `json:"domain"`
	DaysToExpiry int    `json:"days_to_expiry"`
	Status       string `json:"status"`
}

// SwapInfo contains swap memory information
type SwapInfo struct {
	Used    int64       `json:"used"`
	Total   int64       `json:"total"`
	Percent float64     `json:"percent"`
	State   MetricState `json:"state"`
}

// DiskInfo contains disk usage information
type DiskInfo struct {
	Used                   int64     `json:"used"`
	Total                  int64     `json:"total"`
	Percent                float64   `json:"percent"`
	Available              *int64    `json:"available,omitempty"`
	Status                 string    `json:"status"`
	Reason                 string    `json:"reason,omitempty"`
	Provenance             string    `json:"provenance,omitempty"`
	ObservedAt             time.Time `json:"observed_at,omitempty"`
	FreshnessBudgetSeconds float64   `json:"freshness_budget_seconds,omitempty"`
}

// PortUsageInfo tracks port usage
type PortUsageInfo struct {
	Used       int       `json:"used"`
	Total      int       `json:"total"`
	Status     string    `json:"status"`
	Reason     string    `json:"reason,omitempty"`
	Provenance string    `json:"provenance,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
}

// FileDescriptorInfo tracks file descriptor usage
type FileDescriptorInfo struct {
	Status     string    `json:"status"`
	Reason     string    `json:"reason,omitempty"`
	Provenance string    `json:"provenance,omitempty"`
	ObservedAt time.Time `json:"observed_at,omitempty"`
	Used       int       `json:"used"`
	Max        int       `json:"max"`
	Percent    float64   `json:"percent"`
}

// ProcessMonitorData contains process monitoring information
type ProcessMonitorData struct {
	ProcessHealth  *ProcessHealthInfo `json:"process_health,omitempty"`
	ResourceMatrix []ProcessInfo      `json:"resource_matrix"`
	Timestamp      time.Time          `json:"timestamp"`
}

// ProcessHealthInfo summarizes process health
type ProcessHealthInfo struct {
	TotalProcesses         int           `json:"total_processes"`
	TotalProcessCount      MetricState   `json:"total_process_count"`
	HighThreadCount        []ProcessInfo `json:"high_thread_count"`
	HighThreadProcessCount MetricState   `json:"high_thread_process_count"`
	ZombieCount            MetricState   `json:"zombie_count"`
	ZombieProcesses        []ProcessInfo `json:"zombie_processes"`
	LeakCandidateCount     MetricState   `json:"leak_candidate_count"`
	LeakCandidates         []ProcessInfo `json:"leak_candidates"`
	ForkRate               *ForkRateInfo `json:"fork_rate,omitempty"`
}

// ForkRateInfo reports host process-creation rate. A fork storm is invisible in
// TotalProcesses because the processes are short-lived: the population stays
// flat while the host burns its CPU in the kernel creating and reaping them.
type ForkRateInfo struct {
	ForksPerSecond float64 `json:"forks_per_second"`
	ForksTotal     uint64  `json:"forks_total"`
	// Pending is true on the first cycle after start, when a cumulative counter
	// has been read but no interval exists yet. Distinct from a measured zero.
	Pending   bool   `json:"pending"`
	Supported bool   `json:"supported"`
	Source    string `json:"source,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// InfrastructureMonitorData contains infrastructure metrics
type InfrastructureMonitorData struct {
	DatabasePools   []ConnectionPool `json:"database_pools"`
	HTTPClientPools []ConnectionPool `json:"http_client_pools"`
	MessageQueues   MessageQueueInfo `json:"message_queues"`
	StorageIO       StorageIOInfo    `json:"storage_io"`
	Timestamp       time.Time        `json:"timestamp"`
}

// MessageQueueInfo contains message queue metrics
type MessageQueueInfo struct {
	RedisPubSub    RedisPubSubInfo    `json:"redis_pubsub"`
	BackgroundJobs BackgroundJobsInfo `json:"background_jobs"`
}

// RedisPubSubInfo contains Redis pub/sub metrics
type RedisPubSubInfo struct {
	Subscribers      int         `json:"subscribers"`
	Channels         int         `json:"channels"`
	SubscribersState MetricState `json:"subscribers_state"`
	ChannelsState    MetricState `json:"channels_state"`
}

// BackgroundJobsInfo contains background job metrics
type BackgroundJobsInfo struct {
	Pending      int         `json:"pending"`
	Active       int         `json:"active"`
	Failed       int         `json:"failed"`
	PendingState MetricState `json:"pending_state"`
	ActiveState  MetricState `json:"active_state"`
	FailedState  MetricState `json:"failed_state"`
}

// StorageIOInfo contains storage I/O metrics
type StorageIOInfo struct {
	ReadRate        MetricState `json:"read_rate"`
	WriteRate       MetricState `json:"write_rate"`
	QueueDepthState MetricState `json:"queue_depth_state"`
	IOWaitState     MetricState `json:"io_wait_state"`
	DiskQueueDepth  float64     `json:"disk_queue_depth"`
	IOWaitPercent   float64     `json:"io_wait_percent"`
	ReadMBPerSec    float64     `json:"read_mb_per_sec"`
	WriteMBPerSec   float64     `json:"write_mb_per_sec"`
}

// TimelineView selects an opt-in history projection. The zero value preserves
// the full response used by existing clients and reports.
type TimelineView string

const (
	TimelineFull    TimelineView = ""
	TimelineFleet   TimelineView = "fleet"
	TimelineChart   TimelineView = "chart"
	TimelineNetwork TimelineView = "network"
)
