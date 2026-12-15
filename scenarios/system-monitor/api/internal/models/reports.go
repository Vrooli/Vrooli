package models

import (
	"time"
)

// Report represents a system report
type Report struct {
	ID          string                 `json:"id"`
	Type        string                 `json:"type"`
	GeneratedAt time.Time              `json:"generated_at"`
	TimeRange   ReportTimeRange        `json:"time_range"`
	Data        map[string]interface{} `json:"data"`
	Format      string                 `json:"format"`
}

// ReportRequest represents a request to generate a report
type ReportRequest struct {
	Type      string                 `json:"type"`
	TimeRange string                 `json:"time_range"`
	StartTime *time.Time             `json:"start_time,omitempty"`
	EndTime   *time.Time             `json:"end_time,omitempty"`
	Metrics   []string               `json:"metrics,omitempty"`
	Format    string                 `json:"format"`
	Options   map[string]interface{} `json:"options,omitempty"`
}

// DetailedSystemReport contains comprehensive system information
type DetailedSystemReport struct {
	ReportID         string             `json:"report_id"`
	ReportType       string             `json:"report_type"`
	GeneratedAt      time.Time          `json:"generated_at"`
	TimeRange        ReportTimeRange    `json:"time_range"`
	ExecutiveSummary ExecutiveSummary   `json:"executive_summary"`
	MetricsSummary   MetricsSummary     `json:"metrics_summary"`
	Anomalies        []AnomalyReport    `json:"anomalies"`
	Performance      PerformanceReport  `json:"performance"`
	Availability     AvailabilityReport `json:"availability"`
	Trends           TrendAnalysis      `json:"trends"`
	Recommendations  []string           `json:"recommendations"`
	NextSteps        []string           `json:"next_steps"`
}

// ReportTimeRange defines the time range for a report
type ReportTimeRange struct {
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	Duration  string    `json:"duration"`
}

// ExecutiveSummary provides high-level report summary
type ExecutiveSummary struct {
	OverallHealth    string             `json:"overall_health"`
	KeyMetrics       []KeyMetricSummary `json:"key_metrics"`
	CriticalIssues   int                `json:"critical_issues"`
	ResolvedIssues   int                `json:"resolved_issues"`
	Uptime           float64            `json:"uptime"`
	PerformanceScore int                `json:"performance_score"`
}

// KeyMetricSummary summarizes a key metric
type KeyMetricSummary struct {
	Name    string  `json:"name"`
	Current float64 `json:"current"`
	Average float64 `json:"average"`
	Peak    float64 `json:"peak"`
	Status  string  `json:"status"`
}

// MetricsSummary summarizes all system metrics
type MetricsSummary struct {
	CPU     MetricSummary `json:"cpu"`
	Memory  MetricSummary `json:"memory"`
	Network MetricSummary `json:"network"`
	Storage MetricSummary `json:"storage"`
}

// MetricSummary provides summary statistics for a metric
type MetricSummary struct {
	Average    float64 `json:"average"`
	Peak       float64 `json:"peak"`
	Minimum    float64 `json:"minimum"`
	Current    float64 `json:"current"`
	Violations int     `json:"violations"`
	Trend      string  `json:"trend"`
}

// AnomalyReport summarizes anomalies for reporting
type AnomalyReport struct {
	Type      string    `json:"type"`
	Severity  string    `json:"severity"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Resolved  int       `json:"resolved"`
	Status    string    `json:"status"`
}

// PerformanceReport contains performance metrics
type PerformanceReport struct {
	ResponseTime MetricSummary `json:"response_time"`
	Throughput   MetricSummary `json:"throughput"`
	ErrorRate    MetricSummary `json:"error_rate"`
	SLA          SLAReport     `json:"sla"`
}

// AvailabilityReport contains availability metrics
type AvailabilityReport struct {
	Uptime    float64           `json:"uptime"`
	Downtime  string            `json:"downtime"`
	Incidents []IncidentSummary `json:"incidents"`
	MTTR      string            `json:"mttr"` // Mean Time To Recovery
	MTBF      string            `json:"mtbf"` // Mean Time Between Failures
}

// SLAReport tracks SLA compliance
type SLAReport struct {
	Target   float64 `json:"target"`
	Actual   float64 `json:"actual"`
	Status   string  `json:"status"`
	Breaches int     `json:"breaches"`
}

// IncidentSummary summarizes an incident
type IncidentSummary struct {
	ID          string     `json:"id"`
	Severity    string     `json:"severity"`
	StartTime   time.Time  `json:"start_time"`
	EndTime     *time.Time `json:"end_time,omitempty"`
	Duration    string     `json:"duration"`
	Status      string     `json:"status"`
	Description string     `json:"description"`
}

// TrendAnalysis analyzes metric trends
type TrendAnalysis struct {
	CPU     TrendData `json:"cpu"`
	Memory  TrendData `json:"memory"`
	Network TrendData `json:"network"`
	Storage TrendData `json:"storage"`
}

// TrendData contains trend analysis for a metric
type TrendData struct {
	Direction  string  `json:"direction"` // increasing, decreasing, stable
	Slope      float64 `json:"slope"`
	Confidence float64 `json:"confidence"`
	Forecast   float64 `json:"forecast"` // predicted value for next period
	Alert      bool    `json:"alert"`    // if trend indicates potential issues
}

// Additional models needed for the new report service

// TimeRange represents a time range (compatible with repository.TimeRange)
type TimeRange struct {
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
}

// PerformanceAnalysis provides detailed performance statistics
type PerformanceAnalysis struct {
	CPU       MetricStats `json:"cpu"`
	Memory    MetricStats `json:"memory"`
	TimeRange string      `json:"time_range"`
}

// MetricStats contains statistical analysis of a metric
type MetricStats struct {
	Status          string    `json:"status"`
	Samples         int       `json:"samples"`
	ExpectedSamples int       `json:"expected_samples"`
	Average         float64   `json:"average"`
	Min             float64   `json:"min"`
	Max             float64   `json:"max"`
	StdDev          float64   `json:"std_dev"`
	PeakValue       float64   `json:"peak_value"`
	PeakTime        time.Time `json:"peak_time"`
	MinTime         time.Time `json:"min_time"`
}

// Trend represents a trend in metrics
type Trend struct {
	Name          string  `json:"name"`
	Direction     string  `json:"direction"`
	Change        float64 `json:"change"`
	ChangePercent float64 `json:"change_percent"`
}

// Update DetailedSystemReport to include new fields needed by ReportService
type EnhancedSystemReport struct {
	ReportID            string                   `json:"report_id"`
	ReportType          string                   `json:"report_type"`
	GeneratedAt         time.Time                `json:"generated_at"`
	TimeRange           TimeRange                `json:"time_range"`
	ActualDuration      string                   `json:"actual_duration"`
	DateRangeDisplay    string                   `json:"date_range_display"`
	ExecutiveSummary    EnhancedExecutiveSummary `json:"executive_summary"`
	Performance         PerformanceAnalysis      `json:"performance"`
	Trends              []Trend                  `json:"trends"`
	Recommendations     []string                 `json:"recommendations"`
	Highlights          []string                 `json:"highlights"`
	MetricsCount        int                      `json:"metrics_count"`
	AlertsCount         int                      `json:"alerts_count"`
	ActiveAlertsCount   int                      `json:"active_alerts_count"`
	InvestigationsCount int                      `json:"investigations_count"`
	Warnings            []string                 `json:"warnings,omitempty"`
	OwnerResources      OwnerResourceReport      `json:"owner_resources"`
	CurrentVRAM         CurrentVRAMSnapshot      `json:"current_vram"`
	HostResources       HostResourceWindow       `json:"host_resources"`
	SignalCoverage      []ReportSignalCoverage   `json:"signal_coverage"`
	Alerts              []ReportAlertEvidence    `json:"alerts"`
}

// ReportSignalCoverage summarizes whether each principal signal remained
// observable throughout the report window and which native sources supplied it.
type ReportSignalCoverage struct {
	Signal                   string         `json:"signal"`
	Units                    string         `json:"units"`
	TotalSamples             int            `json:"total_samples"`
	MeasuredSamples          int            `json:"measured_samples"`
	UnavailableSamples       int            `json:"unavailable_samples"`
	InvalidMeasuredSamples   int            `json:"invalid_measured_samples"`
	StateCounts              map[string]int `json:"state_counts"`
	Sources                  []string       `json:"sources,omitempty"`
	FirstObservedAt          *time.Time     `json:"first_observed_at,omitempty"`
	LastObservedAt           *time.Time     `json:"last_observed_at,omitempty"`
	TimestampFallbackSamples int            `json:"timestamp_fallback_samples"`
}

// ReportAlertEvidence retains the alert lifecycle and the signal witness that
// opened or updated the alert inside a generated report.
type ReportAlertEvidence struct {
	ID                 string                 `json:"id"`
	Type               string                 `json:"type"`
	Severity           string                 `json:"severity"`
	Message            string                 `json:"message"`
	MetricName         string                 `json:"metric_name"`
	MetricValue        float64                `json:"metric_value"`
	Timestamp          time.Time              `json:"timestamp"`
	AckedAt            *time.Time             `json:"acked_at,omitempty"`
	ResolvedAt         *time.Time             `json:"resolved_at,omitempty"`
	ObservationSource  string                 `json:"observation_source,omitempty"`
	ObservationUnits   string                 `json:"observation_units,omitempty"`
	ObservationCycleID string                 `json:"observation_cycle_id,omitempty"`
	ObservationAt      *time.Time             `json:"observation_at,omitempty"`
	Details            map[string]interface{} `json:"details,omitempty"`
}

// OwnerResourceReport summarizes measured process CPU, RSS, swap and GPU
// residency by owner over a report window. Memory columns sum process-group
// sample means; they are not a simultaneous host snapshot.
type OwnerResourceReport struct {
	WindowStart              time.Time              `json:"window_start"`
	WindowEnd                time.Time              `json:"window_end"`
	SampleCoverageStart      time.Time              `json:"sample_coverage_start"`
	SampleCoverageEnd        time.Time              `json:"sample_coverage_end"`
	SwapCoverageStart        time.Time              `json:"swap_coverage_start"`
	SwapCoverageEnd          time.Time              `json:"swap_coverage_end"`
	Complete                 bool                   `json:"complete"`
	AttributionComplete      bool                   `json:"attribution_complete"`
	SwapCoverageComplete     bool                   `json:"swap_coverage_complete"`
	ReturnedProcessGroups    int                    `json:"returned_process_groups"`
	SwapMeasuredSamples      int64                  `json:"swap_measured_samples"`
	SwapUnknownSamples       int64                  `json:"swap_unknown_samples"`
	Owners                   []OwnerResourceSummary `json:"owners"`
	OwnerCount               int                    `json:"owner_count"`
	OwnersTruncated          bool                   `json:"owners_truncated"`
	InventoryHint            string                 `json:"inventory_hint"`
	SelectionMethod          string                 `json:"selection_method"`
	RankingAttributionPolicy string                 `json:"ranking_attribution_policy"`
	Rankings                 OwnerResourceRankings  `json:"rankings"`
	UnknownOwnerBreakdown    UnattributedBreakdown  `json:"unknown_owner_breakdown"`
}

// OwnerResourceRankings are independent top-ten views over the bounded
// process-group selection. Memory values are sums of group sample means.
type OwnerResourceRankings struct {
	CoreHours              []OwnerResourceSummary `json:"core_hours"`
	RSSGiB                 []OwnerResourceSummary `json:"rss_gib"`
	SwapGiB                []OwnerResourceSummary `json:"swap_gib"`
	CoreHoursProcessGroups int                    `json:"core_hours_process_groups"`
	RSSProcessGroups       int                    `json:"rss_process_groups"`
	SwapProcessGroups      int                    `json:"swap_process_groups"`
	CoreHoursCapped        bool                   `json:"core_hours_capped"`
	RSSCapped              bool                   `json:"rss_capped"`
	SwapCapped             bool                   `json:"swap_capped"`
	SelectedProcessGroups  int                    `json:"selected_process_groups"`
}

// UnattributedBreakdown separates unknown rows last seen during the final
// fifteen minutes from older rows. Both cohorts still belong to the report's
// bounded source selection.
type UnattributedBreakdown struct {
	RecentCutoff    time.Time `json:"recent_cutoff"`
	RecentGroups    int       `json:"recent_groups"`
	RecentSamples   int64     `json:"recent_samples"`
	RecentCoreHours float64   `json:"recent_core_hours"`
	RecentRSSGiB    float64   `json:"recent_rss_gib_process_sum"`
	RecentSwapGiB   float64   `json:"recent_swap_gib_process_sum"`
	OlderGroups     int       `json:"older_groups"`
	OlderSamples    int64     `json:"older_samples"`
	OlderCoreHours  float64   `json:"older_core_hours"`
	OlderRSSGiB     float64   `json:"older_rss_gib_process_sum"`
	OlderSwapGiB    float64   `json:"older_swap_gib_process_sum"`
}

type OwnerResourceSummary struct {
	Owner                     string  `json:"owner"`
	ProcessGroups             int     `json:"process_groups"`
	Samples                   int64   `json:"samples"`
	CoreHours                 float64 `json:"core_hours"`
	MeanRSSGiBProcessSum      float64 `json:"mean_rss_gib_process_sum"`
	MeanSwapGiBProcessSum     float64 `json:"mean_swap_gib_process_sum"`
	PeakSingleProcessVRAMGiB  float64 `json:"peak_single_process_vram_gib"`
	SwapMeasuredSamples       int64   `json:"swap_measured_samples"`
	SwapUnknownSamples        int64   `json:"swap_unknown_samples"`
	CPUMetricState            string  `json:"cpu_metric_state"`
	RSSMetricState            string  `json:"rss_metric_state"`
	SwapMetricState           string  `json:"swap_metric_state"`
	HistoricalVRAMMetricState string  `json:"historical_vram_metric_state"`
}

// HostResourceWindow summarizes host-wide RAM headroom and swap using the
// same retained memory-observation cycles, with actual coverage stated.
type HostResourceWindow struct {
	Status                     string    `json:"status"`
	Sampled                    bool      `json:"sampled"`
	CoverageStart              time.Time `json:"coverage_start"`
	CoverageEnd                time.Time `json:"coverage_end"`
	SampleCount                int       `json:"sample_count"`
	CompatibleWithReportWindow bool      `json:"compatible_with_report_window"`
	MemoryStatus               string    `json:"memory_status"`
	TotalRAMStartGiB           float64   `json:"total_ram_start_gib"`
	TotalRAMEndGiB             float64   `json:"total_ram_end_gib"`
	AvailableRAMStartGiB       float64   `json:"available_ram_start_gib"`
	AvailableRAMEndGiB         float64   `json:"available_ram_end_gib"`
	AvailableRAMMinGiB         float64   `json:"available_ram_min_gib"`
	AvailableRAMMaxGiB         float64   `json:"available_ram_max_gib"`
	AvailableRAMChangeGiB      float64   `json:"available_ram_change_gib"`
	SwapStatus                 string    `json:"swap_status"`
	SwapTotalStartGiB          float64   `json:"swap_total_start_gib"`
	SwapTotalEndGiB            float64   `json:"swap_total_end_gib"`
	SwapUsedStartGiB           float64   `json:"swap_used_start_gib"`
	SwapUsedEndGiB             float64   `json:"swap_used_end_gib"`
	SwapUsedMinGiB             float64   `json:"swap_used_min_gib"`
	SwapUsedMaxGiB             float64   `json:"swap_used_max_gib"`
	SwapUsedChangeGiB          float64   `json:"swap_used_change_gib"`
	SwapTrend                  string    `json:"swap_trend"`
}

// CurrentVRAMSnapshot distinguishes observed device usage from active capacity
// claims, which are reservations and may differ from measured use.
type CurrentVRAMSnapshot struct {
	Status           string              `json:"status"`
	ObservedAt       time.Time           `json:"observed_at"`
	SensingAvailable bool                `json:"sensing_available"`
	Interpretation   string              `json:"interpretation"`
	Warnings         []string            `json:"warnings,omitempty"`
	Devices          []CurrentVRAMDevice `json:"devices,omitempty"`
	Claims           []CurrentVRAMClaim  `json:"claims,omitempty"`
}

type CurrentVRAMDevice struct {
	Index        int    `json:"index"`
	Name         string `json:"name"`
	TotalBytes   *int64 `json:"total_bytes,omitempty"`
	UsedBytes    *int64 `json:"used_bytes,omitempty"`
	FreeBytes    *int64 `json:"free_bytes,omitempty"`
	ClaimedBytes *int64 `json:"claimed_bytes,omitempty"`
}

type CurrentVRAMClaim struct {
	OwnerKind     string `json:"owner_kind"`
	OwnerID       string `json:"owner_id"`
	AmountBytes   int64  `json:"amount_bytes"`
	GPUIndex      int    `json:"gpu_index"`
	GPUIndexKnown bool   `json:"gpu_index_known"`
	Status        string `json:"status"`
	ActivityState string `json:"activity_state"`
}

// Update ExecutiveSummary to include new fields
type EnhancedExecutiveSummary struct {
	OverallHealth   string   `json:"overall_health"`
	KeyFindings     []string `json:"key_findings"`
	TimeDescription string   `json:"time_description"`
	MetricsAnalyzed int      `json:"metrics_analyzed"`
}

// HealthResponse represents the health check response
type HealthResponse struct {
	Status    string                 `json:"status"`
	Service   string                 `json:"service"`
	Timestamp int64                  `json:"timestamp"`
	Uptime    float64                `json:"uptime"`
	Checks    map[string]interface{} `json:"checks"`
	Version   string                 `json:"version"`
}

// LogEntry represents a log entry for debugging
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	Source    string    `json:"source"`
}
