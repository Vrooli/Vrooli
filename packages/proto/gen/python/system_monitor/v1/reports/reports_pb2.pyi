import datetime

from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SystemReport(_message.Message):
    __slots__ = ("id", "type", "generated_at", "period_start", "period_end", "summary", "metrics", "alerts", "recommendations")
    ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    PERIOD_START_FIELD_NUMBER: _ClassVar[int]
    PERIOD_END_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    ALERTS_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    type: str
    generated_at: _timestamp_pb2.Timestamp
    period_start: _timestamp_pb2.Timestamp
    period_end: _timestamp_pb2.Timestamp
    summary: ReportSummary
    metrics: ReportMetrics
    alerts: _containers.RepeatedCompositeFieldContainer[ReportAlert]
    recommendations: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., type: _Optional[str] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., period_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., period_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., summary: _Optional[_Union[ReportSummary, _Mapping]] = ..., metrics: _Optional[_Union[ReportMetrics, _Mapping]] = ..., alerts: _Optional[_Iterable[_Union[ReportAlert, _Mapping]]] = ..., recommendations: _Optional[_Iterable[str]] = ...) -> None: ...

class ReportSummary(_message.Message):
    __slots__ = ("total_alerts", "avg_cpu_usage", "avg_memory_usage", "max_tcp_connections", "uptime_percentage")
    TOTAL_ALERTS_FIELD_NUMBER: _ClassVar[int]
    AVG_CPU_USAGE_FIELD_NUMBER: _ClassVar[int]
    AVG_MEMORY_USAGE_FIELD_NUMBER: _ClassVar[int]
    MAX_TCP_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    UPTIME_PERCENTAGE_FIELD_NUMBER: _ClassVar[int]
    total_alerts: int
    avg_cpu_usage: float
    avg_memory_usage: float
    max_tcp_connections: int
    uptime_percentage: float
    def __init__(self, total_alerts: _Optional[int] = ..., avg_cpu_usage: _Optional[float] = ..., avg_memory_usage: _Optional[float] = ..., max_tcp_connections: _Optional[int] = ..., uptime_percentage: _Optional[float] = ...) -> None: ...

class ReportMetrics(_message.Message):
    __slots__ = ("cpu_trend", "memory_trend", "network_trend", "timestamps")
    CPU_TREND_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TREND_FIELD_NUMBER: _ClassVar[int]
    NETWORK_TREND_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMPS_FIELD_NUMBER: _ClassVar[int]
    cpu_trend: _containers.RepeatedScalarFieldContainer[float]
    memory_trend: _containers.RepeatedScalarFieldContainer[float]
    network_trend: _containers.RepeatedScalarFieldContainer[float]
    timestamps: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, cpu_trend: _Optional[_Iterable[float]] = ..., memory_trend: _Optional[_Iterable[float]] = ..., network_trend: _Optional[_Iterable[float]] = ..., timestamps: _Optional[_Iterable[str]] = ...) -> None: ...

class ReportAlert(_message.Message):
    __slots__ = ("timestamp", "severity", "category", "message", "resolved")
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_FIELD_NUMBER: _ClassVar[int]
    timestamp: _timestamp_pb2.Timestamp
    severity: str
    category: str
    message: str
    resolved: bool
    def __init__(self, timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., severity: _Optional[str] = ..., category: _Optional[str] = ..., message: _Optional[str] = ..., resolved: _Optional[bool] = ...) -> None: ...

class EnhancedSystemReport(_message.Message):
    __slots__ = ("report_id", "report_type", "generated_at", "time_range", "actual_duration", "date_range_display", "executive_summary", "performance", "trends", "recommendations", "highlights", "metrics_count", "alerts_count", "investigations_count", "owner_resources", "current_vram", "host_resources", "signal_coverage", "alerts", "active_alerts_count", "warnings")
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    REPORT_TYPE_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    TIME_RANGE_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_DURATION_FIELD_NUMBER: _ClassVar[int]
    DATE_RANGE_DISPLAY_FIELD_NUMBER: _ClassVar[int]
    EXECUTIVE_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PERFORMANCE_FIELD_NUMBER: _ClassVar[int]
    TRENDS_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATIONS_FIELD_NUMBER: _ClassVar[int]
    HIGHLIGHTS_FIELD_NUMBER: _ClassVar[int]
    METRICS_COUNT_FIELD_NUMBER: _ClassVar[int]
    ALERTS_COUNT_FIELD_NUMBER: _ClassVar[int]
    INVESTIGATIONS_COUNT_FIELD_NUMBER: _ClassVar[int]
    OWNER_RESOURCES_FIELD_NUMBER: _ClassVar[int]
    CURRENT_VRAM_FIELD_NUMBER: _ClassVar[int]
    HOST_RESOURCES_FIELD_NUMBER: _ClassVar[int]
    SIGNAL_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    ALERTS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_ALERTS_COUNT_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    report_type: str
    generated_at: _timestamp_pb2.Timestamp
    time_range: ReportTimeRange
    actual_duration: str
    date_range_display: str
    executive_summary: EnhancedExecutiveSummary
    performance: PerformanceAnalysis
    trends: _containers.RepeatedCompositeFieldContainer[Trend]
    recommendations: _containers.RepeatedScalarFieldContainer[str]
    highlights: _containers.RepeatedScalarFieldContainer[str]
    metrics_count: int
    alerts_count: int
    investigations_count: int
    owner_resources: OwnerResourceReport
    current_vram: CurrentVRAMSnapshot
    host_resources: HostResourceWindow
    signal_coverage: _containers.RepeatedCompositeFieldContainer[ReportSignalCoverage]
    alerts: _containers.RepeatedCompositeFieldContainer[ReportAlertEvidence]
    active_alerts_count: int
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, report_id: _Optional[str] = ..., report_type: _Optional[str] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., time_range: _Optional[_Union[ReportTimeRange, _Mapping]] = ..., actual_duration: _Optional[str] = ..., date_range_display: _Optional[str] = ..., executive_summary: _Optional[_Union[EnhancedExecutiveSummary, _Mapping]] = ..., performance: _Optional[_Union[PerformanceAnalysis, _Mapping]] = ..., trends: _Optional[_Iterable[_Union[Trend, _Mapping]]] = ..., recommendations: _Optional[_Iterable[str]] = ..., highlights: _Optional[_Iterable[str]] = ..., metrics_count: _Optional[int] = ..., alerts_count: _Optional[int] = ..., investigations_count: _Optional[int] = ..., owner_resources: _Optional[_Union[OwnerResourceReport, _Mapping]] = ..., current_vram: _Optional[_Union[CurrentVRAMSnapshot, _Mapping]] = ..., host_resources: _Optional[_Union[HostResourceWindow, _Mapping]] = ..., signal_coverage: _Optional[_Iterable[_Union[ReportSignalCoverage, _Mapping]]] = ..., alerts: _Optional[_Iterable[_Union[ReportAlertEvidence, _Mapping]]] = ..., active_alerts_count: _Optional[int] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...

class ReportSignalCoverage(_message.Message):
    __slots__ = ("signal", "units", "total_samples", "measured_samples", "unavailable_samples", "invalid_measured_samples", "state_counts", "sources", "first_observed_at", "last_observed_at", "timestamp_fallback_samples")
    class StateCountsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    SIGNAL_FIELD_NUMBER: _ClassVar[int]
    UNITS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    MEASURED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    INVALID_MEASURED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    STATE_COUNTS_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    FIRST_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FALLBACK_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    signal: str
    units: str
    total_samples: int
    measured_samples: int
    unavailable_samples: int
    invalid_measured_samples: int
    state_counts: _containers.ScalarMap[str, int]
    sources: _containers.RepeatedScalarFieldContainer[str]
    first_observed_at: _timestamp_pb2.Timestamp
    last_observed_at: _timestamp_pb2.Timestamp
    timestamp_fallback_samples: int
    def __init__(self, signal: _Optional[str] = ..., units: _Optional[str] = ..., total_samples: _Optional[int] = ..., measured_samples: _Optional[int] = ..., unavailable_samples: _Optional[int] = ..., invalid_measured_samples: _Optional[int] = ..., state_counts: _Optional[_Mapping[str, int]] = ..., sources: _Optional[_Iterable[str]] = ..., first_observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., timestamp_fallback_samples: _Optional[int] = ...) -> None: ...

class ReportAlertEvidence(_message.Message):
    __slots__ = ("id", "type", "severity", "message", "metric_name", "metric_value", "timestamp", "acked_at", "resolved_at", "observation_source", "observation_units", "observation_cycle_id", "observation_at", "details_json")
    ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    METRIC_NAME_FIELD_NUMBER: _ClassVar[int]
    METRIC_VALUE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    ACKED_AT_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_AT_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_SOURCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_UNITS_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_CYCLE_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_AT_FIELD_NUMBER: _ClassVar[int]
    DETAILS_JSON_FIELD_NUMBER: _ClassVar[int]
    id: str
    type: str
    severity: str
    message: str
    metric_name: str
    metric_value: float
    timestamp: _timestamp_pb2.Timestamp
    acked_at: _timestamp_pb2.Timestamp
    resolved_at: _timestamp_pb2.Timestamp
    observation_source: str
    observation_units: str
    observation_cycle_id: str
    observation_at: _timestamp_pb2.Timestamp
    details_json: str
    def __init__(self, id: _Optional[str] = ..., type: _Optional[str] = ..., severity: _Optional[str] = ..., message: _Optional[str] = ..., metric_name: _Optional[str] = ..., metric_value: _Optional[float] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., acked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., resolved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., observation_source: _Optional[str] = ..., observation_units: _Optional[str] = ..., observation_cycle_id: _Optional[str] = ..., observation_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., details_json: _Optional[str] = ...) -> None: ...

class OwnerResourceReport(_message.Message):
    __slots__ = ("window_start", "window_end", "complete", "attribution_complete", "returned_process_groups", "owners", "sample_coverage_start", "sample_coverage_end", "swap_coverage_complete", "swap_measured_samples", "swap_unknown_samples", "swap_coverage_start", "swap_coverage_end", "rankings", "unknown_owner_breakdown", "owner_count", "owners_truncated", "inventory_hint", "selection_method", "ranking_attribution_policy")
    WINDOW_START_FIELD_NUMBER: _ClassVar[int]
    WINDOW_END_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_COMPLETE_FIELD_NUMBER: _ClassVar[int]
    RETURNED_PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    OWNERS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COVERAGE_START_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COVERAGE_END_FIELD_NUMBER: _ClassVar[int]
    SWAP_COVERAGE_COMPLETE_FIELD_NUMBER: _ClassVar[int]
    SWAP_MEASURED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SWAP_UNKNOWN_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SWAP_COVERAGE_START_FIELD_NUMBER: _ClassVar[int]
    SWAP_COVERAGE_END_FIELD_NUMBER: _ClassVar[int]
    RANKINGS_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_OWNER_BREAKDOWN_FIELD_NUMBER: _ClassVar[int]
    OWNER_COUNT_FIELD_NUMBER: _ClassVar[int]
    OWNERS_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_HINT_FIELD_NUMBER: _ClassVar[int]
    SELECTION_METHOD_FIELD_NUMBER: _ClassVar[int]
    RANKING_ATTRIBUTION_POLICY_FIELD_NUMBER: _ClassVar[int]
    window_start: _timestamp_pb2.Timestamp
    window_end: _timestamp_pb2.Timestamp
    complete: bool
    attribution_complete: bool
    returned_process_groups: int
    owners: _containers.RepeatedCompositeFieldContainer[OwnerResourceSummary]
    sample_coverage_start: _timestamp_pb2.Timestamp
    sample_coverage_end: _timestamp_pb2.Timestamp
    swap_coverage_complete: bool
    swap_measured_samples: int
    swap_unknown_samples: int
    swap_coverage_start: _timestamp_pb2.Timestamp
    swap_coverage_end: _timestamp_pb2.Timestamp
    rankings: OwnerResourceRankings
    unknown_owner_breakdown: UnattributedBreakdown
    owner_count: int
    owners_truncated: bool
    inventory_hint: str
    selection_method: str
    ranking_attribution_policy: str
    def __init__(self, window_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., window_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., complete: _Optional[bool] = ..., attribution_complete: _Optional[bool] = ..., returned_process_groups: _Optional[int] = ..., owners: _Optional[_Iterable[_Union[OwnerResourceSummary, _Mapping]]] = ..., sample_coverage_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., sample_coverage_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., swap_coverage_complete: _Optional[bool] = ..., swap_measured_samples: _Optional[int] = ..., swap_unknown_samples: _Optional[int] = ..., swap_coverage_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., swap_coverage_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., rankings: _Optional[_Union[OwnerResourceRankings, _Mapping]] = ..., unknown_owner_breakdown: _Optional[_Union[UnattributedBreakdown, _Mapping]] = ..., owner_count: _Optional[int] = ..., owners_truncated: _Optional[bool] = ..., inventory_hint: _Optional[str] = ..., selection_method: _Optional[str] = ..., ranking_attribution_policy: _Optional[str] = ...) -> None: ...

class OwnerResourceRankings(_message.Message):
    __slots__ = ("core_hours", "rss_gib", "swap_gib", "core_hours_process_groups", "rss_process_groups", "swap_process_groups", "core_hours_capped", "rss_capped", "swap_capped", "selected_process_groups")
    CORE_HOURS_FIELD_NUMBER: _ClassVar[int]
    RSS_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_GIB_FIELD_NUMBER: _ClassVar[int]
    CORE_HOURS_PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    RSS_PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    SWAP_PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    CORE_HOURS_CAPPED_FIELD_NUMBER: _ClassVar[int]
    RSS_CAPPED_FIELD_NUMBER: _ClassVar[int]
    SWAP_CAPPED_FIELD_NUMBER: _ClassVar[int]
    SELECTED_PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    core_hours: _containers.RepeatedCompositeFieldContainer[OwnerResourceSummary]
    rss_gib: _containers.RepeatedCompositeFieldContainer[OwnerResourceSummary]
    swap_gib: _containers.RepeatedCompositeFieldContainer[OwnerResourceSummary]
    core_hours_process_groups: int
    rss_process_groups: int
    swap_process_groups: int
    core_hours_capped: bool
    rss_capped: bool
    swap_capped: bool
    selected_process_groups: int
    def __init__(self, core_hours: _Optional[_Iterable[_Union[OwnerResourceSummary, _Mapping]]] = ..., rss_gib: _Optional[_Iterable[_Union[OwnerResourceSummary, _Mapping]]] = ..., swap_gib: _Optional[_Iterable[_Union[OwnerResourceSummary, _Mapping]]] = ..., core_hours_process_groups: _Optional[int] = ..., rss_process_groups: _Optional[int] = ..., swap_process_groups: _Optional[int] = ..., core_hours_capped: _Optional[bool] = ..., rss_capped: _Optional[bool] = ..., swap_capped: _Optional[bool] = ..., selected_process_groups: _Optional[int] = ...) -> None: ...

class UnattributedBreakdown(_message.Message):
    __slots__ = ("recent_cutoff", "recent_groups", "recent_samples", "recent_core_hours", "recent_rss_gib_process_sum", "recent_swap_gib_process_sum", "older_groups", "older_samples", "older_core_hours", "older_rss_gib_process_sum", "older_swap_gib_process_sum")
    RECENT_CUTOFF_FIELD_NUMBER: _ClassVar[int]
    RECENT_GROUPS_FIELD_NUMBER: _ClassVar[int]
    RECENT_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    RECENT_CORE_HOURS_FIELD_NUMBER: _ClassVar[int]
    RECENT_RSS_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    RECENT_SWAP_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    OLDER_GROUPS_FIELD_NUMBER: _ClassVar[int]
    OLDER_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    OLDER_CORE_HOURS_FIELD_NUMBER: _ClassVar[int]
    OLDER_RSS_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    OLDER_SWAP_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    recent_cutoff: _timestamp_pb2.Timestamp
    recent_groups: int
    recent_samples: int
    recent_core_hours: float
    recent_rss_gib_process_sum: float
    recent_swap_gib_process_sum: float
    older_groups: int
    older_samples: int
    older_core_hours: float
    older_rss_gib_process_sum: float
    older_swap_gib_process_sum: float
    def __init__(self, recent_cutoff: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., recent_groups: _Optional[int] = ..., recent_samples: _Optional[int] = ..., recent_core_hours: _Optional[float] = ..., recent_rss_gib_process_sum: _Optional[float] = ..., recent_swap_gib_process_sum: _Optional[float] = ..., older_groups: _Optional[int] = ..., older_samples: _Optional[int] = ..., older_core_hours: _Optional[float] = ..., older_rss_gib_process_sum: _Optional[float] = ..., older_swap_gib_process_sum: _Optional[float] = ...) -> None: ...

class OwnerResourceSummary(_message.Message):
    __slots__ = ("owner", "process_groups", "samples", "core_hours", "mean_rss_gib_process_sum", "mean_swap_gib_process_sum", "peak_single_process_vram_gib", "swap_measured_samples", "swap_unknown_samples", "cpu_metric_state", "rss_metric_state", "swap_metric_state", "historical_vram_metric_state")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    PROCESS_GROUPS_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    CORE_HOURS_FIELD_NUMBER: _ClassVar[int]
    MEAN_RSS_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    MEAN_SWAP_GIB_PROCESS_SUM_FIELD_NUMBER: _ClassVar[int]
    PEAK_SINGLE_PROCESS_VRAM_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_MEASURED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SWAP_UNKNOWN_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    CPU_METRIC_STATE_FIELD_NUMBER: _ClassVar[int]
    RSS_METRIC_STATE_FIELD_NUMBER: _ClassVar[int]
    SWAP_METRIC_STATE_FIELD_NUMBER: _ClassVar[int]
    HISTORICAL_VRAM_METRIC_STATE_FIELD_NUMBER: _ClassVar[int]
    owner: str
    process_groups: int
    samples: int
    core_hours: float
    mean_rss_gib_process_sum: float
    mean_swap_gib_process_sum: float
    peak_single_process_vram_gib: float
    swap_measured_samples: int
    swap_unknown_samples: int
    cpu_metric_state: str
    rss_metric_state: str
    swap_metric_state: str
    historical_vram_metric_state: str
    def __init__(self, owner: _Optional[str] = ..., process_groups: _Optional[int] = ..., samples: _Optional[int] = ..., core_hours: _Optional[float] = ..., mean_rss_gib_process_sum: _Optional[float] = ..., mean_swap_gib_process_sum: _Optional[float] = ..., peak_single_process_vram_gib: _Optional[float] = ..., swap_measured_samples: _Optional[int] = ..., swap_unknown_samples: _Optional[int] = ..., cpu_metric_state: _Optional[str] = ..., rss_metric_state: _Optional[str] = ..., swap_metric_state: _Optional[str] = ..., historical_vram_metric_state: _Optional[str] = ...) -> None: ...

class HostResourceWindow(_message.Message):
    __slots__ = ("status", "coverage_start", "coverage_end", "sample_count", "compatible_with_report_window", "memory_status", "total_ram_start_gib", "total_ram_end_gib", "available_ram_start_gib", "available_ram_end_gib", "available_ram_min_gib", "available_ram_max_gib", "available_ram_change_gib", "swap_status", "swap_total_start_gib", "swap_total_end_gib", "swap_used_start_gib", "swap_used_end_gib", "swap_used_min_gib", "swap_used_max_gib", "swap_used_change_gib", "swap_trend")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_START_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_END_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    COMPATIBLE_WITH_REPORT_WINDOW_FIELD_NUMBER: _ClassVar[int]
    MEMORY_STATUS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_RAM_START_GIB_FIELD_NUMBER: _ClassVar[int]
    TOTAL_RAM_END_GIB_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_RAM_START_GIB_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_RAM_END_GIB_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_RAM_MIN_GIB_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_RAM_MAX_GIB_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_RAM_CHANGE_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_STATUS_FIELD_NUMBER: _ClassVar[int]
    SWAP_TOTAL_START_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_TOTAL_END_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_USED_START_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_USED_END_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_USED_MIN_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_USED_MAX_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_USED_CHANGE_GIB_FIELD_NUMBER: _ClassVar[int]
    SWAP_TREND_FIELD_NUMBER: _ClassVar[int]
    status: str
    coverage_start: _timestamp_pb2.Timestamp
    coverage_end: _timestamp_pb2.Timestamp
    sample_count: int
    compatible_with_report_window: bool
    memory_status: str
    total_ram_start_gib: float
    total_ram_end_gib: float
    available_ram_start_gib: float
    available_ram_end_gib: float
    available_ram_min_gib: float
    available_ram_max_gib: float
    available_ram_change_gib: float
    swap_status: str
    swap_total_start_gib: float
    swap_total_end_gib: float
    swap_used_start_gib: float
    swap_used_end_gib: float
    swap_used_min_gib: float
    swap_used_max_gib: float
    swap_used_change_gib: float
    swap_trend: str
    def __init__(self, status: _Optional[str] = ..., coverage_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., coverage_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., sample_count: _Optional[int] = ..., compatible_with_report_window: _Optional[bool] = ..., memory_status: _Optional[str] = ..., total_ram_start_gib: _Optional[float] = ..., total_ram_end_gib: _Optional[float] = ..., available_ram_start_gib: _Optional[float] = ..., available_ram_end_gib: _Optional[float] = ..., available_ram_min_gib: _Optional[float] = ..., available_ram_max_gib: _Optional[float] = ..., available_ram_change_gib: _Optional[float] = ..., swap_status: _Optional[str] = ..., swap_total_start_gib: _Optional[float] = ..., swap_total_end_gib: _Optional[float] = ..., swap_used_start_gib: _Optional[float] = ..., swap_used_end_gib: _Optional[float] = ..., swap_used_min_gib: _Optional[float] = ..., swap_used_max_gib: _Optional[float] = ..., swap_used_change_gib: _Optional[float] = ..., swap_trend: _Optional[str] = ...) -> None: ...

class ReportTimeRange(_message.Message):
    __slots__ = ("start_time", "end_time")
    START_TIME_FIELD_NUMBER: _ClassVar[int]
    END_TIME_FIELD_NUMBER: _ClassVar[int]
    start_time: _timestamp_pb2.Timestamp
    end_time: _timestamp_pb2.Timestamp
    def __init__(self, start_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., end_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class EnhancedExecutiveSummary(_message.Message):
    __slots__ = ("overall_health", "key_findings", "time_description", "metrics_analyzed")
    OVERALL_HEALTH_FIELD_NUMBER: _ClassVar[int]
    KEY_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    TIME_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    METRICS_ANALYZED_FIELD_NUMBER: _ClassVar[int]
    overall_health: str
    key_findings: _containers.RepeatedScalarFieldContainer[str]
    time_description: str
    metrics_analyzed: int
    def __init__(self, overall_health: _Optional[str] = ..., key_findings: _Optional[_Iterable[str]] = ..., time_description: _Optional[str] = ..., metrics_analyzed: _Optional[int] = ...) -> None: ...

class CurrentVRAMSnapshot(_message.Message):
    __slots__ = ("status", "observed_at", "sensing_available", "warnings", "devices", "claims", "interpretation")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    SENSING_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    DEVICES_FIELD_NUMBER: _ClassVar[int]
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    INTERPRETATION_FIELD_NUMBER: _ClassVar[int]
    status: str
    observed_at: _timestamp_pb2.Timestamp
    sensing_available: bool
    warnings: _containers.RepeatedScalarFieldContainer[str]
    devices: _containers.RepeatedCompositeFieldContainer[CurrentVRAMDevice]
    claims: _containers.RepeatedCompositeFieldContainer[CurrentVRAMClaim]
    interpretation: str
    def __init__(self, status: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., sensing_available: _Optional[bool] = ..., warnings: _Optional[_Iterable[str]] = ..., devices: _Optional[_Iterable[_Union[CurrentVRAMDevice, _Mapping]]] = ..., claims: _Optional[_Iterable[_Union[CurrentVRAMClaim, _Mapping]]] = ..., interpretation: _Optional[str] = ...) -> None: ...

class CurrentVRAMDevice(_message.Message):
    __slots__ = ("index", "name", "total_bytes", "used_bytes", "free_bytes", "claimed_bytes")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CLAIMED_BYTES_FIELD_NUMBER: _ClassVar[int]
    index: int
    name: str
    total_bytes: int
    used_bytes: int
    free_bytes: int
    claimed_bytes: int
    def __init__(self, index: _Optional[int] = ..., name: _Optional[str] = ..., total_bytes: _Optional[int] = ..., used_bytes: _Optional[int] = ..., free_bytes: _Optional[int] = ..., claimed_bytes: _Optional[int] = ...) -> None: ...

class CurrentVRAMClaim(_message.Message):
    __slots__ = ("owner_kind", "owner_id", "amount_bytes", "gpu_index", "gpu_index_known", "status", "activity_state")
    OWNER_KIND_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_KNOWN_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_STATE_FIELD_NUMBER: _ClassVar[int]
    owner_kind: str
    owner_id: str
    amount_bytes: int
    gpu_index: int
    gpu_index_known: bool
    status: str
    activity_state: str
    def __init__(self, owner_kind: _Optional[str] = ..., owner_id: _Optional[str] = ..., amount_bytes: _Optional[int] = ..., gpu_index: _Optional[int] = ..., gpu_index_known: _Optional[bool] = ..., status: _Optional[str] = ..., activity_state: _Optional[str] = ...) -> None: ...

class PerformanceAnalysis(_message.Message):
    __slots__ = ("cpu", "memory", "time_range")
    CPU_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    TIME_RANGE_FIELD_NUMBER: _ClassVar[int]
    cpu: MetricStats
    memory: MetricStats
    time_range: str
    def __init__(self, cpu: _Optional[_Union[MetricStats, _Mapping]] = ..., memory: _Optional[_Union[MetricStats, _Mapping]] = ..., time_range: _Optional[str] = ...) -> None: ...

class MetricStats(_message.Message):
    __slots__ = ("status", "samples", "expected_samples", "average", "min", "max", "std_dev", "peak_value", "peak_time", "min_time")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    AVERAGE_FIELD_NUMBER: _ClassVar[int]
    MIN_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    STD_DEV_FIELD_NUMBER: _ClassVar[int]
    PEAK_VALUE_FIELD_NUMBER: _ClassVar[int]
    PEAK_TIME_FIELD_NUMBER: _ClassVar[int]
    MIN_TIME_FIELD_NUMBER: _ClassVar[int]
    status: str
    samples: int
    expected_samples: int
    average: float
    min: float
    max: float
    std_dev: float
    peak_value: float
    peak_time: _timestamp_pb2.Timestamp
    min_time: _timestamp_pb2.Timestamp
    def __init__(self, status: _Optional[str] = ..., samples: _Optional[int] = ..., expected_samples: _Optional[int] = ..., average: _Optional[float] = ..., min: _Optional[float] = ..., max: _Optional[float] = ..., std_dev: _Optional[float] = ..., peak_value: _Optional[float] = ..., peak_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., min_time: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Trend(_message.Message):
    __slots__ = ("name", "direction", "change", "change_percent")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    CHANGE_PERCENT_FIELD_NUMBER: _ClassVar[int]
    name: str
    direction: str
    change: float
    change_percent: float
    def __init__(self, name: _Optional[str] = ..., direction: _Optional[str] = ..., change: _Optional[float] = ..., change_percent: _Optional[float] = ...) -> None: ...

class GenerateReportRequest(_message.Message):
    __slots__ = ("type",)
    TYPE_FIELD_NUMBER: _ClassVar[int]
    type: str
    def __init__(self, type: _Optional[str] = ...) -> None: ...

class GenerateReportResponse(_message.Message):
    __slots__ = ("report",)
    REPORT_FIELD_NUMBER: _ClassVar[int]
    report: EnhancedSystemReport
    def __init__(self, report: _Optional[_Union[EnhancedSystemReport, _Mapping]] = ...) -> None: ...

class ListReportsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListReportsResponse(_message.Message):
    __slots__ = ("reports", "count")
    REPORTS_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    reports: _containers.RepeatedCompositeFieldContainer[EnhancedSystemReport]
    count: int
    def __init__(self, reports: _Optional[_Iterable[_Union[EnhancedSystemReport, _Mapping]]] = ..., count: _Optional[int] = ...) -> None: ...

class GetReportRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetReportResponse(_message.Message):
    __slots__ = ("report",)
    REPORT_FIELD_NUMBER: _ClassVar[int]
    report: EnhancedSystemReport
    def __init__(self, report: _Optional[_Union[EnhancedSystemReport, _Mapping]] = ...) -> None: ...
