import datetime

from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from system_monitor.v1.metrics import metrics_snapshot_pb2 as _metrics_snapshot_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DetailedMetrics(_message.Message):
    __slots__ = ("cpu_details", "memory_details", "network_details", "gpu_details", "system_details", "timestamp")
    CPU_DETAILS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_DETAILS_FIELD_NUMBER: _ClassVar[int]
    NETWORK_DETAILS_FIELD_NUMBER: _ClassVar[int]
    GPU_DETAILS_FIELD_NUMBER: _ClassVar[int]
    SYSTEM_DETAILS_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    cpu_details: CPUMetrics
    memory_details: MemoryMetrics
    network_details: NetworkMetrics
    gpu_details: GPUMetrics
    system_details: SystemHealth
    timestamp: _timestamp_pb2.Timestamp
    def __init__(self, cpu_details: _Optional[_Union[CPUMetrics, _Mapping]] = ..., memory_details: _Optional[_Union[MemoryMetrics, _Mapping]] = ..., network_details: _Optional[_Union[NetworkMetrics, _Mapping]] = ..., gpu_details: _Optional[_Union[GPUMetrics, _Mapping]] = ..., system_details: _Optional[_Union[SystemHealth, _Mapping]] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CPUMetrics(_message.Message):
    __slots__ = ("usage", "top_processes", "load_average", "usage_state", "context_switches_per_second", "interrupts_per_second", "load_average_state", "normalized_load_1", "normalized_load_5", "run_queue_depth", "cpu_psi_some_avg10", "cpu_psi_full_avg10", "mode_breakdown", "per_core_utilization", "core_imbalance_index", "quota_throttling", "frequency_derate_ratio", "thermal_throttle_evidence", "fork_rate", "thermal_trip_point_celsius", "top_cpu_seconds_processes", "historical_cpu_attribution", "thermal_temperature_celsius")
    class ModeBreakdownEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _metrics_snapshot_pb2.MetricValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...
    class PerCoreUtilizationEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _metrics_snapshot_pb2.MetricValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...
    USAGE_FIELD_NUMBER: _ClassVar[int]
    TOP_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    LOAD_AVERAGE_FIELD_NUMBER: _ClassVar[int]
    USAGE_STATE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_SWITCHES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    INTERRUPTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    LOAD_AVERAGE_STATE_FIELD_NUMBER: _ClassVar[int]
    NORMALIZED_LOAD_1_FIELD_NUMBER: _ClassVar[int]
    NORMALIZED_LOAD_5_FIELD_NUMBER: _ClassVar[int]
    RUN_QUEUE_DEPTH_FIELD_NUMBER: _ClassVar[int]
    CPU_PSI_SOME_AVG10_FIELD_NUMBER: _ClassVar[int]
    CPU_PSI_FULL_AVG10_FIELD_NUMBER: _ClassVar[int]
    MODE_BREAKDOWN_FIELD_NUMBER: _ClassVar[int]
    PER_CORE_UTILIZATION_FIELD_NUMBER: _ClassVar[int]
    CORE_IMBALANCE_INDEX_FIELD_NUMBER: _ClassVar[int]
    QUOTA_THROTTLING_FIELD_NUMBER: _ClassVar[int]
    FREQUENCY_DERATE_RATIO_FIELD_NUMBER: _ClassVar[int]
    THERMAL_THROTTLE_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    FORK_RATE_FIELD_NUMBER: _ClassVar[int]
    THERMAL_TRIP_POINT_CELSIUS_FIELD_NUMBER: _ClassVar[int]
    TOP_CPU_SECONDS_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    HISTORICAL_CPU_ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    THERMAL_TEMPERATURE_CELSIUS_FIELD_NUMBER: _ClassVar[int]
    usage: float
    top_processes: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    load_average: _containers.RepeatedScalarFieldContainer[float]
    usage_state: _metrics_snapshot_pb2.MetricValue
    context_switches_per_second: _metrics_snapshot_pb2.MetricValue
    interrupts_per_second: _metrics_snapshot_pb2.MetricValue
    load_average_state: _metrics_snapshot_pb2.MetricValue
    normalized_load_1: _metrics_snapshot_pb2.MetricValue
    normalized_load_5: _metrics_snapshot_pb2.MetricValue
    run_queue_depth: _metrics_snapshot_pb2.MetricValue
    cpu_psi_some_avg10: _metrics_snapshot_pb2.MetricValue
    cpu_psi_full_avg10: _metrics_snapshot_pb2.MetricValue
    mode_breakdown: _containers.MessageMap[str, _metrics_snapshot_pb2.MetricValue]
    per_core_utilization: _containers.MessageMap[str, _metrics_snapshot_pb2.MetricValue]
    core_imbalance_index: _metrics_snapshot_pb2.MetricValue
    quota_throttling: _metrics_snapshot_pb2.MetricValue
    frequency_derate_ratio: _metrics_snapshot_pb2.MetricValue
    thermal_throttle_evidence: _metrics_snapshot_pb2.MetricValue
    fork_rate: _metrics_snapshot_pb2.MetricValue
    thermal_trip_point_celsius: _metrics_snapshot_pb2.MetricValue
    top_cpu_seconds_processes: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    historical_cpu_attribution: ProcessTimelineResponse
    thermal_temperature_celsius: _metrics_snapshot_pb2.MetricValue
    def __init__(self, usage: _Optional[float] = ..., top_processes: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., load_average: _Optional[_Iterable[float]] = ..., usage_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., context_switches_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., interrupts_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., load_average_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., normalized_load_1: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., normalized_load_5: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., run_queue_depth: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., cpu_psi_some_avg10: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., cpu_psi_full_avg10: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., mode_breakdown: _Optional[_Mapping[str, _metrics_snapshot_pb2.MetricValue]] = ..., per_core_utilization: _Optional[_Mapping[str, _metrics_snapshot_pb2.MetricValue]] = ..., core_imbalance_index: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., quota_throttling: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., frequency_derate_ratio: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., thermal_throttle_evidence: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., fork_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., thermal_trip_point_celsius: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., top_cpu_seconds_processes: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., historical_cpu_attribution: _Optional[_Union[ProcessTimelineResponse, _Mapping]] = ..., thermal_temperature_celsius: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class MemoryMetrics(_message.Message):
    __slots__ = ("usage", "top_processes", "swap_usage", "disk_usage", "paging", "fragmentation", "top_paging_processes", "memory_pressure", "kernel_memory", "usage_state")
    USAGE_FIELD_NUMBER: _ClassVar[int]
    TOP_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    SWAP_USAGE_FIELD_NUMBER: _ClassVar[int]
    DISK_USAGE_FIELD_NUMBER: _ClassVar[int]
    PAGING_FIELD_NUMBER: _ClassVar[int]
    FRAGMENTATION_FIELD_NUMBER: _ClassVar[int]
    TOP_PAGING_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_PRESSURE_FIELD_NUMBER: _ClassVar[int]
    KERNEL_MEMORY_FIELD_NUMBER: _ClassVar[int]
    USAGE_STATE_FIELD_NUMBER: _ClassVar[int]
    usage: float
    top_processes: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    swap_usage: SwapInfo
    disk_usage: DiskInfo
    paging: PagingMetrics
    fragmentation: FragmentationMetrics
    top_paging_processes: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    memory_pressure: MemoryPressureReading
    kernel_memory: _metrics_snapshot_pb2.KernelMemoryMetrics
    usage_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, usage: _Optional[float] = ..., top_processes: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., swap_usage: _Optional[_Union[SwapInfo, _Mapping]] = ..., disk_usage: _Optional[_Union[DiskInfo, _Mapping]] = ..., paging: _Optional[_Union[PagingMetrics, _Mapping]] = ..., fragmentation: _Optional[_Union[FragmentationMetrics, _Mapping]] = ..., top_paging_processes: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., memory_pressure: _Optional[_Union[MemoryPressureReading, _Mapping]] = ..., kernel_memory: _Optional[_Union[_metrics_snapshot_pb2.KernelMemoryMetrics, _Mapping]] = ..., usage_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class MemoryPressureReading(_message.Message):
    __slots__ = ("level", "level_source", "level_reason", "signals", "contributors", "contributors_status", "contributors_reason", "observed_at", "platform")
    class SignalsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _metrics_snapshot_pb2.MetricValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    LEVEL_SOURCE_FIELD_NUMBER: _ClassVar[int]
    LEVEL_REASON_FIELD_NUMBER: _ClassVar[int]
    SIGNALS_FIELD_NUMBER: _ClassVar[int]
    CONTRIBUTORS_FIELD_NUMBER: _ClassVar[int]
    CONTRIBUTORS_STATUS_FIELD_NUMBER: _ClassVar[int]
    CONTRIBUTORS_REASON_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    level: str
    level_source: str
    level_reason: str
    signals: _containers.MessageMap[str, _metrics_snapshot_pb2.MetricValue]
    contributors: _containers.RepeatedCompositeFieldContainer[MemoryPressureContributor]
    contributors_status: str
    contributors_reason: str
    observed_at: _timestamp_pb2.Timestamp
    platform: str
    def __init__(self, level: _Optional[str] = ..., level_source: _Optional[str] = ..., level_reason: _Optional[str] = ..., signals: _Optional[_Mapping[str, _metrics_snapshot_pb2.MetricValue]] = ..., contributors: _Optional[_Iterable[_Union[MemoryPressureContributor, _Mapping]]] = ..., contributors_status: _Optional[str] = ..., contributors_reason: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., platform: _Optional[str] = ...) -> None: ...

class MemoryPressureContributor(_message.Message):
    __slots__ = ("pid", "name", "owner", "major_faults_per_second", "fault_status", "fault_counter", "swap_kb", "swap_status", "rss_kb")
    PID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    MAJOR_FAULTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    FAULT_STATUS_FIELD_NUMBER: _ClassVar[int]
    FAULT_COUNTER_FIELD_NUMBER: _ClassVar[int]
    SWAP_KB_FIELD_NUMBER: _ClassVar[int]
    SWAP_STATUS_FIELD_NUMBER: _ClassVar[int]
    RSS_KB_FIELD_NUMBER: _ClassVar[int]
    pid: int
    name: str
    owner: str
    major_faults_per_second: float
    fault_status: str
    fault_counter: str
    swap_kb: int
    swap_status: str
    rss_kb: int
    def __init__(self, pid: _Optional[int] = ..., name: _Optional[str] = ..., owner: _Optional[str] = ..., major_faults_per_second: _Optional[float] = ..., fault_status: _Optional[str] = ..., fault_counter: _Optional[str] = ..., swap_kb: _Optional[int] = ..., swap_status: _Optional[str] = ..., rss_kb: _Optional[int] = ...) -> None: ...

class NetworkMetrics(_message.Message):
    __slots__ = ("tcp_states", "port_usage", "network_stats", "bandwidth_in", "bandwidth_out", "connection_pools", "established_rate", "time_wait_rate", "close_wait_rate", "connections_opened_rate", "connections_closed_rate", "interfaces", "ownership", "endpoints", "capabilities", "verdict")
    TCP_STATES_FIELD_NUMBER: _ClassVar[int]
    PORT_USAGE_FIELD_NUMBER: _ClassVar[int]
    NETWORK_STATS_FIELD_NUMBER: _ClassVar[int]
    BANDWIDTH_IN_FIELD_NUMBER: _ClassVar[int]
    BANDWIDTH_OUT_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_POOLS_FIELD_NUMBER: _ClassVar[int]
    ESTABLISHED_RATE_FIELD_NUMBER: _ClassVar[int]
    TIME_WAIT_RATE_FIELD_NUMBER: _ClassVar[int]
    CLOSE_WAIT_RATE_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_OPENED_RATE_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_CLOSED_RATE_FIELD_NUMBER: _ClassVar[int]
    INTERFACES_FIELD_NUMBER: _ClassVar[int]
    OWNERSHIP_FIELD_NUMBER: _ClassVar[int]
    ENDPOINTS_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    tcp_states: TCPConnectionStates
    port_usage: PortUsageInfo
    network_stats: NetworkStatistics
    bandwidth_in: _metrics_snapshot_pb2.MetricValue
    bandwidth_out: _metrics_snapshot_pb2.MetricValue
    connection_pools: _containers.RepeatedCompositeFieldContainer[ConnectionPool]
    established_rate: _metrics_snapshot_pb2.MetricValue
    time_wait_rate: _metrics_snapshot_pb2.MetricValue
    close_wait_rate: _metrics_snapshot_pb2.MetricValue
    connections_opened_rate: _metrics_snapshot_pb2.MetricValue
    connections_closed_rate: _metrics_snapshot_pb2.MetricValue
    interfaces: _containers.RepeatedCompositeFieldContainer[_metrics_snapshot_pb2.NetworkInterface]
    ownership: NetworkOwnership
    endpoints: _containers.RepeatedCompositeFieldContainer[NetworkEndpoint]
    capabilities: NetworkCapabilities
    verdict: NetworkVerdict
    def __init__(self, tcp_states: _Optional[_Union[TCPConnectionStates, _Mapping]] = ..., port_usage: _Optional[_Union[PortUsageInfo, _Mapping]] = ..., network_stats: _Optional[_Union[NetworkStatistics, _Mapping]] = ..., bandwidth_in: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., bandwidth_out: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., connection_pools: _Optional[_Iterable[_Union[ConnectionPool, _Mapping]]] = ..., established_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., time_wait_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., close_wait_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., connections_opened_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., connections_closed_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., interfaces: _Optional[_Iterable[_Union[_metrics_snapshot_pb2.NetworkInterface, _Mapping]]] = ..., ownership: _Optional[_Union[NetworkOwnership, _Mapping]] = ..., endpoints: _Optional[_Iterable[_Union[NetworkEndpoint, _Mapping]]] = ..., capabilities: _Optional[_Union[NetworkCapabilities, _Mapping]] = ..., verdict: _Optional[_Union[NetworkVerdict, _Mapping]] = ...) -> None: ...

class NetworkOwnership(_message.Message):
    __slots__ = ("owners", "total_connections", "attributed_connections", "attribution_coverage_percent", "truncated", "reason", "provenance")
    OWNERS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTED_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_COVERAGE_PERCENT_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    owners: _containers.RepeatedCompositeFieldContainer[NetworkOwner]
    total_connections: int
    attributed_connections: int
    attribution_coverage_percent: float
    truncated: bool
    reason: str
    provenance: str
    def __init__(self, owners: _Optional[_Iterable[_Union[NetworkOwner, _Mapping]]] = ..., total_connections: _Optional[int] = ..., attributed_connections: _Optional[int] = ..., attribution_coverage_percent: _Optional[float] = ..., truncated: _Optional[bool] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ...) -> None: ...

class NetworkOwner(_message.Message):
    __slots__ = ("pid", "process_name", "service_name", "connections")
    PID_FIELD_NUMBER: _ClassVar[int]
    PROCESS_NAME_FIELD_NUMBER: _ClassVar[int]
    SERVICE_NAME_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    pid: int
    process_name: str
    service_name: str
    connections: int
    def __init__(self, pid: _Optional[int] = ..., process_name: _Optional[str] = ..., service_name: _Optional[str] = ..., connections: _Optional[int] = ...) -> None: ...

class NetworkEndpoint(_message.Message):
    __slots__ = ("scope", "direction", "port", "connections", "age_seconds", "redacted_address")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    PORT_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REDACTED_ADDRESS_FIELD_NUMBER: _ClassVar[int]
    scope: str
    direction: str
    port: int
    connections: int
    age_seconds: _metrics_snapshot_pb2.MetricValue
    redacted_address: str
    def __init__(self, scope: _Optional[str] = ..., direction: _Optional[str] = ..., port: _Optional[int] = ..., connections: _Optional[int] = ..., age_seconds: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., redacted_address: _Optional[str] = ...) -> None: ...

class NetworkCapabilities(_message.Message):
    __slots__ = ("tcp_states", "interface_counters", "transport_counters", "ownership", "endpoints")
    TCP_STATES_FIELD_NUMBER: _ClassVar[int]
    INTERFACE_COUNTERS_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_COUNTERS_FIELD_NUMBER: _ClassVar[int]
    OWNERSHIP_FIELD_NUMBER: _ClassVar[int]
    ENDPOINTS_FIELD_NUMBER: _ClassVar[int]
    tcp_states: _metrics_snapshot_pb2.MetricValue
    interface_counters: _metrics_snapshot_pb2.MetricValue
    transport_counters: _metrics_snapshot_pb2.MetricValue
    ownership: _metrics_snapshot_pb2.MetricValue
    endpoints: _metrics_snapshot_pb2.MetricValue
    def __init__(self, tcp_states: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., interface_counters: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., transport_counters: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., ownership: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., endpoints: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class NetworkVerdict(_message.Message):
    __slots__ = ("state", "summary", "reasons")
    STATE_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    state: str
    summary: str
    reasons: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, state: _Optional[str] = ..., summary: _Optional[str] = ..., reasons: _Optional[_Iterable[str]] = ...) -> None: ...

class SystemHealth(_message.Message):
    __slots__ = ("file_descriptors", "service_dependencies", "certificates", "inotify_watchers", "api_process_goroutines")
    FILE_DESCRIPTORS_FIELD_NUMBER: _ClassVar[int]
    SERVICE_DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    CERTIFICATES_FIELD_NUMBER: _ClassVar[int]
    INOTIFY_WATCHERS_FIELD_NUMBER: _ClassVar[int]
    API_PROCESS_GOROUTINES_FIELD_NUMBER: _ClassVar[int]
    file_descriptors: FileDescriptorInfo
    service_dependencies: _containers.RepeatedCompositeFieldContainer[ServiceHealth]
    certificates: _containers.RepeatedCompositeFieldContainer[CertificateInfo]
    inotify_watchers: InotifyWatcherInfo
    api_process_goroutines: int
    def __init__(self, file_descriptors: _Optional[_Union[FileDescriptorInfo, _Mapping]] = ..., service_dependencies: _Optional[_Iterable[_Union[ServiceHealth, _Mapping]]] = ..., certificates: _Optional[_Iterable[_Union[CertificateInfo, _Mapping]]] = ..., inotify_watchers: _Optional[_Union[InotifyWatcherInfo, _Mapping]] = ..., api_process_goroutines: _Optional[int] = ...) -> None: ...

class GPUMetrics(_message.Message):
    __slots__ = ("summary", "devices", "errors", "driver_version", "primary_model", "utilization_state", "temperature_state", "memory_used_state", "memory_total_state")
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DEVICES_FIELD_NUMBER: _ClassVar[int]
    ERRORS_FIELD_NUMBER: _ClassVar[int]
    DRIVER_VERSION_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_MODEL_FIELD_NUMBER: _ClassVar[int]
    UTILIZATION_STATE_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_STATE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USED_STATE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TOTAL_STATE_FIELD_NUMBER: _ClassVar[int]
    summary: GPUSummary
    devices: _containers.RepeatedCompositeFieldContainer[GPUDeviceMetrics]
    errors: _containers.RepeatedScalarFieldContainer[str]
    driver_version: str
    primary_model: str
    utilization_state: _metrics_snapshot_pb2.MetricValue
    temperature_state: _metrics_snapshot_pb2.MetricValue
    memory_used_state: _metrics_snapshot_pb2.MetricValue
    memory_total_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, summary: _Optional[_Union[GPUSummary, _Mapping]] = ..., devices: _Optional[_Iterable[_Union[GPUDeviceMetrics, _Mapping]]] = ..., errors: _Optional[_Iterable[str]] = ..., driver_version: _Optional[str] = ..., primary_model: _Optional[str] = ..., utilization_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., temperature_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., memory_used_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., memory_total_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class GPUSummary(_message.Message):
    __slots__ = ("total_utilization_percent", "average_utilization_percent", "total_memory_mb", "used_memory_mb", "average_temperature_c", "device_count")
    TOTAL_UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    AVERAGE_UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MEMORY_MB_FIELD_NUMBER: _ClassVar[int]
    USED_MEMORY_MB_FIELD_NUMBER: _ClassVar[int]
    AVERAGE_TEMPERATURE_C_FIELD_NUMBER: _ClassVar[int]
    DEVICE_COUNT_FIELD_NUMBER: _ClassVar[int]
    total_utilization_percent: float
    average_utilization_percent: float
    total_memory_mb: float
    used_memory_mb: float
    average_temperature_c: float
    device_count: int
    def __init__(self, total_utilization_percent: _Optional[float] = ..., average_utilization_percent: _Optional[float] = ..., total_memory_mb: _Optional[float] = ..., used_memory_mb: _Optional[float] = ..., average_temperature_c: _Optional[float] = ..., device_count: _Optional[int] = ...) -> None: ...

class GPUDeviceMetrics(_message.Message):
    __slots__ = ("index", "uuid", "name", "utilization_percent", "memory_utilization_percent", "memory_used_mb", "memory_total_mb", "temperature_c", "fan_speed_percent", "power_draw_w", "power_limit_w", "sm_clock_mhz", "memory_clock_mhz", "processes")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    UUID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USED_MB_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TOTAL_MB_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_C_FIELD_NUMBER: _ClassVar[int]
    FAN_SPEED_PERCENT_FIELD_NUMBER: _ClassVar[int]
    POWER_DRAW_W_FIELD_NUMBER: _ClassVar[int]
    POWER_LIMIT_W_FIELD_NUMBER: _ClassVar[int]
    SM_CLOCK_MHZ_FIELD_NUMBER: _ClassVar[int]
    MEMORY_CLOCK_MHZ_FIELD_NUMBER: _ClassVar[int]
    PROCESSES_FIELD_NUMBER: _ClassVar[int]
    index: int
    uuid: str
    name: str
    utilization_percent: float
    memory_utilization_percent: float
    memory_used_mb: float
    memory_total_mb: float
    temperature_c: float
    fan_speed_percent: float
    power_draw_w: float
    power_limit_w: float
    sm_clock_mhz: float
    memory_clock_mhz: float
    processes: _containers.RepeatedCompositeFieldContainer[GPUProcessInfo]
    def __init__(self, index: _Optional[int] = ..., uuid: _Optional[str] = ..., name: _Optional[str] = ..., utilization_percent: _Optional[float] = ..., memory_utilization_percent: _Optional[float] = ..., memory_used_mb: _Optional[float] = ..., memory_total_mb: _Optional[float] = ..., temperature_c: _Optional[float] = ..., fan_speed_percent: _Optional[float] = ..., power_draw_w: _Optional[float] = ..., power_limit_w: _Optional[float] = ..., sm_clock_mhz: _Optional[float] = ..., memory_clock_mhz: _Optional[float] = ..., processes: _Optional[_Iterable[_Union[GPUProcessInfo, _Mapping]]] = ...) -> None: ...

class GPUProcessInfo(_message.Message):
    __slots__ = ("pid", "process_name", "memory_used_mb", "sm_utilization_percent", "gpu_instance_id")
    PID_FIELD_NUMBER: _ClassVar[int]
    PROCESS_NAME_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USED_MB_FIELD_NUMBER: _ClassVar[int]
    SM_UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    GPU_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    pid: int
    process_name: str
    memory_used_mb: float
    sm_utilization_percent: float
    gpu_instance_id: str
    def __init__(self, pid: _Optional[int] = ..., process_name: _Optional[str] = ..., memory_used_mb: _Optional[float] = ..., sm_utilization_percent: _Optional[float] = ..., gpu_instance_id: _Optional[str] = ...) -> None: ...

class ProcessInfo(_message.Message):
    __slots__ = ("pid", "name", "cpu_percent", "memory_mb", "connections", "threads", "file_descriptors", "status", "goroutines", "swap_kb", "major_faults_per_second", "cpu_seconds", "cpu_seconds_state")
    PID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    CPU_PERCENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_MB_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    THREADS_FIELD_NUMBER: _ClassVar[int]
    FILE_DESCRIPTORS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    GOROUTINES_FIELD_NUMBER: _ClassVar[int]
    SWAP_KB_FIELD_NUMBER: _ClassVar[int]
    MAJOR_FAULTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    CPU_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CPU_SECONDS_STATE_FIELD_NUMBER: _ClassVar[int]
    pid: int
    name: str
    cpu_percent: float
    memory_mb: float
    connections: int
    threads: int
    file_descriptors: int
    status: str
    goroutines: int
    swap_kb: int
    major_faults_per_second: float
    cpu_seconds: float
    cpu_seconds_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, pid: _Optional[int] = ..., name: _Optional[str] = ..., cpu_percent: _Optional[float] = ..., memory_mb: _Optional[float] = ..., connections: _Optional[int] = ..., threads: _Optional[int] = ..., file_descriptors: _Optional[int] = ..., status: _Optional[str] = ..., goroutines: _Optional[int] = ..., swap_kb: _Optional[int] = ..., major_faults_per_second: _Optional[float] = ..., cpu_seconds: _Optional[float] = ..., cpu_seconds_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class PagingMetrics(_message.Message):
    __slots__ = ("swap_in_per_second", "swap_out_per_second", "swap_traffic_pages_per_second", "major_faults_per_second", "page_faults_per_second")
    SWAP_IN_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    SWAP_OUT_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    SWAP_TRAFFIC_PAGES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    MAJOR_FAULTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    PAGE_FAULTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    swap_in_per_second: _metrics_snapshot_pb2.MetricValue
    swap_out_per_second: _metrics_snapshot_pb2.MetricValue
    swap_traffic_pages_per_second: _metrics_snapshot_pb2.MetricValue
    major_faults_per_second: _metrics_snapshot_pb2.MetricValue
    page_faults_per_second: _metrics_snapshot_pb2.MetricValue
    def __init__(self, swap_in_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., swap_out_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., swap_traffic_pages_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., major_faults_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., page_faults_per_second: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class FragmentationMetrics(_message.Message):
    __slots__ = ("max_free_order", "low_order_share", "compaction_failure_ratio", "compaction_rates", "buddyinfo")
    class CompactionRatesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _metrics_snapshot_pb2.MetricValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...
    class BuddyinfoEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    MAX_FREE_ORDER_FIELD_NUMBER: _ClassVar[int]
    LOW_ORDER_SHARE_FIELD_NUMBER: _ClassVar[int]
    COMPACTION_FAILURE_RATIO_FIELD_NUMBER: _ClassVar[int]
    COMPACTION_RATES_FIELD_NUMBER: _ClassVar[int]
    BUDDYINFO_FIELD_NUMBER: _ClassVar[int]
    max_free_order: _metrics_snapshot_pb2.MetricValue
    low_order_share: _metrics_snapshot_pb2.MetricValue
    compaction_failure_ratio: _metrics_snapshot_pb2.MetricValue
    compaction_rates: _containers.MessageMap[str, _metrics_snapshot_pb2.MetricValue]
    buddyinfo: _containers.ScalarMap[str, str]
    def __init__(self, max_free_order: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., low_order_share: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., compaction_failure_ratio: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., compaction_rates: _Optional[_Mapping[str, _metrics_snapshot_pb2.MetricValue]] = ..., buddyinfo: _Optional[_Mapping[str, str]] = ...) -> None: ...

class TCPConnectionStates(_message.Message):
    __slots__ = ("established", "time_wait", "close_wait", "fin_wait1", "fin_wait2", "syn_sent", "syn_recv", "closing", "last_ack", "listen", "total", "new_syn_recv")
    ESTABLISHED_FIELD_NUMBER: _ClassVar[int]
    TIME_WAIT_FIELD_NUMBER: _ClassVar[int]
    CLOSE_WAIT_FIELD_NUMBER: _ClassVar[int]
    FIN_WAIT1_FIELD_NUMBER: _ClassVar[int]
    FIN_WAIT2_FIELD_NUMBER: _ClassVar[int]
    SYN_SENT_FIELD_NUMBER: _ClassVar[int]
    SYN_RECV_FIELD_NUMBER: _ClassVar[int]
    CLOSING_FIELD_NUMBER: _ClassVar[int]
    LAST_ACK_FIELD_NUMBER: _ClassVar[int]
    LISTEN_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    NEW_SYN_RECV_FIELD_NUMBER: _ClassVar[int]
    established: int
    time_wait: int
    close_wait: int
    fin_wait1: int
    fin_wait2: int
    syn_sent: int
    syn_recv: int
    closing: int
    last_ack: int
    listen: int
    total: int
    new_syn_recv: int
    def __init__(self, established: _Optional[int] = ..., time_wait: _Optional[int] = ..., close_wait: _Optional[int] = ..., fin_wait1: _Optional[int] = ..., fin_wait2: _Optional[int] = ..., syn_sent: _Optional[int] = ..., syn_recv: _Optional[int] = ..., closing: _Optional[int] = ..., last_ack: _Optional[int] = ..., listen: _Optional[int] = ..., total: _Optional[int] = ..., new_syn_recv: _Optional[int] = ...) -> None: ...

class ConnectionPool(_message.Message):
    __slots__ = ("name", "active", "idle", "max_size", "waiting", "healthy", "leak_risk")
    NAME_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    IDLE_FIELD_NUMBER: _ClassVar[int]
    MAX_SIZE_FIELD_NUMBER: _ClassVar[int]
    WAITING_FIELD_NUMBER: _ClassVar[int]
    HEALTHY_FIELD_NUMBER: _ClassVar[int]
    LEAK_RISK_FIELD_NUMBER: _ClassVar[int]
    name: str
    active: int
    idle: int
    max_size: int
    waiting: int
    healthy: bool
    leak_risk: str
    def __init__(self, name: _Optional[str] = ..., active: _Optional[int] = ..., idle: _Optional[int] = ..., max_size: _Optional[int] = ..., waiting: _Optional[int] = ..., healthy: _Optional[bool] = ..., leak_risk: _Optional[str] = ...) -> None: ...

class NetworkStatistics(_message.Message):
    __slots__ = ("bandwidth_in_mbps", "bandwidth_out_mbps", "packet_loss", "dns_success_rate", "dns_latency_ms")
    BANDWIDTH_IN_MBPS_FIELD_NUMBER: _ClassVar[int]
    BANDWIDTH_OUT_MBPS_FIELD_NUMBER: _ClassVar[int]
    PACKET_LOSS_FIELD_NUMBER: _ClassVar[int]
    DNS_SUCCESS_RATE_FIELD_NUMBER: _ClassVar[int]
    DNS_LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    bandwidth_in_mbps: float
    bandwidth_out_mbps: float
    packet_loss: float
    dns_success_rate: float
    dns_latency_ms: float
    def __init__(self, bandwidth_in_mbps: _Optional[float] = ..., bandwidth_out_mbps: _Optional[float] = ..., packet_loss: _Optional[float] = ..., dns_success_rate: _Optional[float] = ..., dns_latency_ms: _Optional[float] = ...) -> None: ...

class ServiceHealth(_message.Message):
    __slots__ = ("name", "status", "latency_ms", "last_check", "endpoint")
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    LAST_CHECK_FIELD_NUMBER: _ClassVar[int]
    ENDPOINT_FIELD_NUMBER: _ClassVar[int]
    name: str
    status: str
    latency_ms: float
    last_check: _timestamp_pb2.Timestamp
    endpoint: str
    def __init__(self, name: _Optional[str] = ..., status: _Optional[str] = ..., latency_ms: _Optional[float] = ..., last_check: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., endpoint: _Optional[str] = ...) -> None: ...

class CertificateInfo(_message.Message):
    __slots__ = ("domain", "days_to_expiry", "status")
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    DAYS_TO_EXPIRY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    domain: str
    days_to_expiry: int
    status: str
    def __init__(self, domain: _Optional[str] = ..., days_to_expiry: _Optional[int] = ..., status: _Optional[str] = ...) -> None: ...

class SwapInfo(_message.Message):
    __slots__ = ("used", "total", "percent", "state")
    USED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PERCENT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    used: int
    total: int
    percent: float
    state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, used: _Optional[int] = ..., total: _Optional[int] = ..., percent: _Optional[float] = ..., state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class DiskInfo(_message.Message):
    __slots__ = ("used", "total", "percent", "available", "status", "reason", "provenance", "observed_at", "freshness_budget_seconds")
    USED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PERCENT_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_BUDGET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    used: int
    total: int
    percent: float
    available: int
    status: str
    reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    freshness_budget_seconds: float
    def __init__(self, used: _Optional[int] = ..., total: _Optional[int] = ..., percent: _Optional[float] = ..., available: _Optional[int] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., freshness_budget_seconds: _Optional[float] = ...) -> None: ...

class DiskPartitionInfo(_message.Message):
    __slots__ = ("device", "mount_point", "size_bytes", "size_human", "used_bytes", "used_human", "available_bytes", "available_human", "use_percent", "status", "reason", "provenance", "observed_at", "filesystem_type", "freshness_budget_seconds")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    MOUNT_POINT_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SIZE_HUMAN_FIELD_NUMBER: _ClassVar[int]
    USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    USED_HUMAN_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_HUMAN_FIELD_NUMBER: _ClassVar[int]
    USE_PERCENT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    FILESYSTEM_TYPE_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_BUDGET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    device: str
    mount_point: str
    size_bytes: int
    size_human: str
    used_bytes: int
    used_human: str
    available_bytes: int
    available_human: str
    use_percent: float
    status: str
    reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    filesystem_type: str
    freshness_budget_seconds: float
    def __init__(self, device: _Optional[str] = ..., mount_point: _Optional[str] = ..., size_bytes: _Optional[int] = ..., size_human: _Optional[str] = ..., used_bytes: _Optional[int] = ..., used_human: _Optional[str] = ..., available_bytes: _Optional[int] = ..., available_human: _Optional[str] = ..., use_percent: _Optional[float] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., filesystem_type: _Optional[str] = ..., freshness_budget_seconds: _Optional[float] = ...) -> None: ...

class DiskUsageEntry(_message.Message):
    __slots__ = ("path", "size_bytes", "size_human", "category")
    PATH_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SIZE_HUMAN_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    path: str
    size_bytes: int
    size_human: str
    category: str
    def __init__(self, path: _Optional[str] = ..., size_bytes: _Optional[int] = ..., size_human: _Optional[str] = ..., category: _Optional[str] = ...) -> None: ...

class DiskDetailResponse(_message.Message):
    __slots__ = ("partitions", "active_mount", "depth", "top_directories", "largest_files", "notes", "timestamp")
    PARTITIONS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_MOUNT_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    TOP_DIRECTORIES_FIELD_NUMBER: _ClassVar[int]
    LARGEST_FILES_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    partitions: _containers.RepeatedCompositeFieldContainer[DiskPartitionInfo]
    active_mount: str
    depth: int
    top_directories: _containers.RepeatedCompositeFieldContainer[DiskUsageEntry]
    largest_files: _containers.RepeatedCompositeFieldContainer[DiskUsageEntry]
    notes: _containers.RepeatedScalarFieldContainer[str]
    timestamp: _timestamp_pb2.Timestamp
    def __init__(self, partitions: _Optional[_Iterable[_Union[DiskPartitionInfo, _Mapping]]] = ..., active_mount: _Optional[str] = ..., depth: _Optional[int] = ..., top_directories: _Optional[_Iterable[_Union[DiskUsageEntry, _Mapping]]] = ..., largest_files: _Optional[_Iterable[_Union[DiskUsageEntry, _Mapping]]] = ..., notes: _Optional[_Iterable[str]] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class PortUsageInfo(_message.Message):
    __slots__ = ("used", "total", "status", "reason", "provenance", "observed_at")
    USED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    used: int
    total: int
    status: str
    reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, used: _Optional[int] = ..., total: _Optional[int] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class FileDescriptorInfo(_message.Message):
    __slots__ = ("used", "max", "percent", "status", "reason", "provenance", "observed_at")
    USED_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    PERCENT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    used: int
    max: int
    percent: float
    status: str
    reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, used: _Optional[int] = ..., max: _Optional[int] = ..., percent: _Optional[float] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class InotifyWatcherInfo(_message.Message):
    __slots__ = ("supported", "watches_used", "watches_max", "watches_percent", "instances_used", "instances_max", "instances_percent", "status", "reason", "provenance", "observed_at")
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    WATCHES_USED_FIELD_NUMBER: _ClassVar[int]
    WATCHES_MAX_FIELD_NUMBER: _ClassVar[int]
    WATCHES_PERCENT_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_USED_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_MAX_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_PERCENT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    supported: bool
    watches_used: int
    watches_max: int
    watches_percent: float
    instances_used: int
    instances_max: int
    instances_percent: float
    status: str
    reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, supported: _Optional[bool] = ..., watches_used: _Optional[int] = ..., watches_max: _Optional[int] = ..., watches_percent: _Optional[float] = ..., instances_used: _Optional[int] = ..., instances_max: _Optional[int] = ..., instances_percent: _Optional[float] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ProcessMonitorData(_message.Message):
    __slots__ = ("process_health", "resource_matrix", "timestamp")
    PROCESS_HEALTH_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_MATRIX_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    process_health: ProcessHealthInfo
    resource_matrix: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    timestamp: _timestamp_pb2.Timestamp
    def __init__(self, process_health: _Optional[_Union[ProcessHealthInfo, _Mapping]] = ..., resource_matrix: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ProcessTimelineEntry(_message.Message):
    __slots__ = ("owner", "comm", "pid", "aggregated", "cpu_pct", "rss_kb", "sample_count", "first_seen", "last_seen", "cpu_seconds", "max_cpu_pct", "swap_kb", "swap_measured_samples", "swap_unknown_samples", "swap_coverage_start", "swap_coverage_end")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    COMM_FIELD_NUMBER: _ClassVar[int]
    PID_FIELD_NUMBER: _ClassVar[int]
    AGGREGATED_FIELD_NUMBER: _ClassVar[int]
    CPU_PCT_FIELD_NUMBER: _ClassVar[int]
    RSS_KB_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    FIRST_SEEN_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_FIELD_NUMBER: _ClassVar[int]
    CPU_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MAX_CPU_PCT_FIELD_NUMBER: _ClassVar[int]
    SWAP_KB_FIELD_NUMBER: _ClassVar[int]
    SWAP_MEASURED_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SWAP_UNKNOWN_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SWAP_COVERAGE_START_FIELD_NUMBER: _ClassVar[int]
    SWAP_COVERAGE_END_FIELD_NUMBER: _ClassVar[int]
    owner: str
    comm: str
    pid: int
    aggregated: bool
    cpu_pct: float
    rss_kb: int
    sample_count: int
    first_seen: _timestamp_pb2.Timestamp
    last_seen: _timestamp_pb2.Timestamp
    cpu_seconds: float
    max_cpu_pct: float
    swap_kb: int
    swap_measured_samples: int
    swap_unknown_samples: int
    swap_coverage_start: _timestamp_pb2.Timestamp
    swap_coverage_end: _timestamp_pb2.Timestamp
    def __init__(self, owner: _Optional[str] = ..., comm: _Optional[str] = ..., pid: _Optional[int] = ..., aggregated: _Optional[bool] = ..., cpu_pct: _Optional[float] = ..., rss_kb: _Optional[int] = ..., sample_count: _Optional[int] = ..., first_seen: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_seen: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu_seconds: _Optional[float] = ..., max_cpu_pct: _Optional[float] = ..., swap_kb: _Optional[int] = ..., swap_measured_samples: _Optional[int] = ..., swap_unknown_samples: _Optional[int] = ..., swap_coverage_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., swap_coverage_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ProcessTimelineResponse(_message.Message):
    __slots__ = ("window_seconds", "owner", "top", "count", "entries", "covered_start", "covered_end", "rank", "start_utc", "end_utc")
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TOP_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    COVERED_START_FIELD_NUMBER: _ClassVar[int]
    COVERED_END_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    START_UTC_FIELD_NUMBER: _ClassVar[int]
    END_UTC_FIELD_NUMBER: _ClassVar[int]
    window_seconds: int
    owner: str
    top: int
    count: int
    entries: _containers.RepeatedCompositeFieldContainer[ProcessTimelineEntry]
    covered_start: _timestamp_pb2.Timestamp
    covered_end: _timestamp_pb2.Timestamp
    rank: str
    start_utc: _timestamp_pb2.Timestamp
    end_utc: _timestamp_pb2.Timestamp
    def __init__(self, window_seconds: _Optional[int] = ..., owner: _Optional[str] = ..., top: _Optional[int] = ..., count: _Optional[int] = ..., entries: _Optional[_Iterable[_Union[ProcessTimelineEntry, _Mapping]]] = ..., covered_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., covered_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., rank: _Optional[str] = ..., start_utc: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., end_utc: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ProcessHealthInfo(_message.Message):
    __slots__ = ("total_processes", "zombie_processes", "high_thread_count", "leak_candidates", "zombie_count", "leak_candidate_count", "total_process_count", "high_thread_process_count")
    TOTAL_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    ZOMBIE_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    HIGH_THREAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    LEAK_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    ZOMBIE_COUNT_FIELD_NUMBER: _ClassVar[int]
    LEAK_CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_PROCESS_COUNT_FIELD_NUMBER: _ClassVar[int]
    HIGH_THREAD_PROCESS_COUNT_FIELD_NUMBER: _ClassVar[int]
    total_processes: int
    zombie_processes: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    high_thread_count: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    leak_candidates: _containers.RepeatedCompositeFieldContainer[ProcessInfo]
    zombie_count: _metrics_snapshot_pb2.MetricValue
    leak_candidate_count: _metrics_snapshot_pb2.MetricValue
    total_process_count: _metrics_snapshot_pb2.MetricValue
    high_thread_process_count: _metrics_snapshot_pb2.MetricValue
    def __init__(self, total_processes: _Optional[int] = ..., zombie_processes: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., high_thread_count: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., leak_candidates: _Optional[_Iterable[_Union[ProcessInfo, _Mapping]]] = ..., zombie_count: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., leak_candidate_count: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., total_process_count: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., high_thread_process_count: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class InfrastructureMonitorData(_message.Message):
    __slots__ = ("database_pools", "http_client_pools", "message_queues", "storage_io", "timestamp")
    DATABASE_POOLS_FIELD_NUMBER: _ClassVar[int]
    HTTP_CLIENT_POOLS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_QUEUES_FIELD_NUMBER: _ClassVar[int]
    STORAGE_IO_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    database_pools: _containers.RepeatedCompositeFieldContainer[ConnectionPool]
    http_client_pools: _containers.RepeatedCompositeFieldContainer[ConnectionPool]
    message_queues: MessageQueueInfo
    storage_io: StorageIOInfo
    timestamp: _timestamp_pb2.Timestamp
    def __init__(self, database_pools: _Optional[_Iterable[_Union[ConnectionPool, _Mapping]]] = ..., http_client_pools: _Optional[_Iterable[_Union[ConnectionPool, _Mapping]]] = ..., message_queues: _Optional[_Union[MessageQueueInfo, _Mapping]] = ..., storage_io: _Optional[_Union[StorageIOInfo, _Mapping]] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class MessageQueueInfo(_message.Message):
    __slots__ = ("redis_pubsub", "background_jobs")
    REDIS_PUBSUB_FIELD_NUMBER: _ClassVar[int]
    BACKGROUND_JOBS_FIELD_NUMBER: _ClassVar[int]
    redis_pubsub: RedisPubSubInfo
    background_jobs: BackgroundJobsInfo
    def __init__(self, redis_pubsub: _Optional[_Union[RedisPubSubInfo, _Mapping]] = ..., background_jobs: _Optional[_Union[BackgroundJobsInfo, _Mapping]] = ...) -> None: ...

class RedisPubSubInfo(_message.Message):
    __slots__ = ("subscribers", "channels", "subscribers_state", "channels_state")
    SUBSCRIBERS_FIELD_NUMBER: _ClassVar[int]
    CHANNELS_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIBERS_STATE_FIELD_NUMBER: _ClassVar[int]
    CHANNELS_STATE_FIELD_NUMBER: _ClassVar[int]
    subscribers: int
    channels: int
    subscribers_state: _metrics_snapshot_pb2.MetricValue
    channels_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, subscribers: _Optional[int] = ..., channels: _Optional[int] = ..., subscribers_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., channels_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class BackgroundJobsInfo(_message.Message):
    __slots__ = ("pending", "active", "failed", "pending_state", "active_state", "failed_state")
    PENDING_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    PENDING_STATE_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STATE_FIELD_NUMBER: _ClassVar[int]
    FAILED_STATE_FIELD_NUMBER: _ClassVar[int]
    pending: int
    active: int
    failed: int
    pending_state: _metrics_snapshot_pb2.MetricValue
    active_state: _metrics_snapshot_pb2.MetricValue
    failed_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, pending: _Optional[int] = ..., active: _Optional[int] = ..., failed: _Optional[int] = ..., pending_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., active_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., failed_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class StorageIOInfo(_message.Message):
    __slots__ = ("disk_queue_depth", "io_wait_percent", "read_mb_per_sec", "write_mb_per_sec", "read_rate", "write_rate", "disk_queue_depth_state", "io_wait_state")
    DISK_QUEUE_DEPTH_FIELD_NUMBER: _ClassVar[int]
    IO_WAIT_PERCENT_FIELD_NUMBER: _ClassVar[int]
    READ_MB_PER_SEC_FIELD_NUMBER: _ClassVar[int]
    WRITE_MB_PER_SEC_FIELD_NUMBER: _ClassVar[int]
    READ_RATE_FIELD_NUMBER: _ClassVar[int]
    WRITE_RATE_FIELD_NUMBER: _ClassVar[int]
    DISK_QUEUE_DEPTH_STATE_FIELD_NUMBER: _ClassVar[int]
    IO_WAIT_STATE_FIELD_NUMBER: _ClassVar[int]
    disk_queue_depth: float
    io_wait_percent: float
    read_mb_per_sec: float
    write_mb_per_sec: float
    read_rate: _metrics_snapshot_pb2.MetricValue
    write_rate: _metrics_snapshot_pb2.MetricValue
    disk_queue_depth_state: _metrics_snapshot_pb2.MetricValue
    io_wait_state: _metrics_snapshot_pb2.MetricValue
    def __init__(self, disk_queue_depth: _Optional[float] = ..., io_wait_percent: _Optional[float] = ..., read_mb_per_sec: _Optional[float] = ..., write_mb_per_sec: _Optional[float] = ..., read_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., write_rate: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., disk_queue_depth_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ..., io_wait_state: _Optional[_Union[_metrics_snapshot_pb2.MetricValue, _Mapping]] = ...) -> None: ...

class GetCurrentMetricsRequest(_message.Message):
    __slots__ = ("fresh",)
    FRESH_FIELD_NUMBER: _ClassVar[int]
    fresh: bool
    def __init__(self, fresh: _Optional[bool] = ...) -> None: ...

class GetCurrentMetricsResponse(_message.Message):
    __slots__ = ("metrics",)
    METRICS_FIELD_NUMBER: _ClassVar[int]
    metrics: _metrics_snapshot_pb2.MetricsResponse
    def __init__(self, metrics: _Optional[_Union[_metrics_snapshot_pb2.MetricsResponse, _Mapping]] = ...) -> None: ...

class GetDetailedMetricsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetDetailedMetricsResponse(_message.Message):
    __slots__ = ("metrics",)
    METRICS_FIELD_NUMBER: _ClassVar[int]
    metrics: DetailedMetrics
    def __init__(self, metrics: _Optional[_Union[DetailedMetrics, _Mapping]] = ...) -> None: ...

class GetNetworkDiagnosticRequest(_message.Message):
    __slots__ = ("top_n", "max_duration_ms", "include_addresses")
    TOP_N_FIELD_NUMBER: _ClassVar[int]
    MAX_DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_ADDRESSES_FIELD_NUMBER: _ClassVar[int]
    top_n: int
    max_duration_ms: int
    include_addresses: bool
    def __init__(self, top_n: _Optional[int] = ..., max_duration_ms: _Optional[int] = ..., include_addresses: _Optional[bool] = ...) -> None: ...

class GetNetworkDiagnosticResponse(_message.Message):
    __slots__ = ("snapshot",)
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    snapshot: NetworkDiagnosticSnapshot
    def __init__(self, snapshot: _Optional[_Union[NetworkDiagnosticSnapshot, _Mapping]] = ...) -> None: ...

class NetworkDiagnosticSnapshot(_message.Message):
    __slots__ = ("ownership", "endpoints", "inventory_connections", "truncated", "duration_ms", "failure_reason")
    OWNERSHIP_FIELD_NUMBER: _ClassVar[int]
    ENDPOINTS_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    ownership: NetworkOwnership
    endpoints: _containers.RepeatedCompositeFieldContainer[NetworkEndpoint]
    inventory_connections: int
    truncated: bool
    duration_ms: int
    failure_reason: str
    def __init__(self, ownership: _Optional[_Union[NetworkOwnership, _Mapping]] = ..., endpoints: _Optional[_Iterable[_Union[NetworkEndpoint, _Mapping]]] = ..., inventory_connections: _Optional[int] = ..., truncated: _Optional[bool] = ..., duration_ms: _Optional[int] = ..., failure_reason: _Optional[str] = ...) -> None: ...

class GetProcessMonitorRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetProcessMonitorResponse(_message.Message):
    __slots__ = ("data",)
    DATA_FIELD_NUMBER: _ClassVar[int]
    data: ProcessMonitorData
    def __init__(self, data: _Optional[_Union[ProcessMonitorData, _Mapping]] = ...) -> None: ...

class GetProcessTimelineRequest(_message.Message):
    __slots__ = ("window_seconds", "owner", "top", "rank", "start_utc", "end_utc")
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TOP_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    START_UTC_FIELD_NUMBER: _ClassVar[int]
    END_UTC_FIELD_NUMBER: _ClassVar[int]
    window_seconds: int
    owner: str
    top: int
    rank: str
    start_utc: _timestamp_pb2.Timestamp
    end_utc: _timestamp_pb2.Timestamp
    def __init__(self, window_seconds: _Optional[int] = ..., owner: _Optional[str] = ..., top: _Optional[int] = ..., rank: _Optional[str] = ..., start_utc: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., end_utc: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetProcessTimelineResponse(_message.Message):
    __slots__ = ("timeline",)
    TIMELINE_FIELD_NUMBER: _ClassVar[int]
    timeline: ProcessTimelineResponse
    def __init__(self, timeline: _Optional[_Union[ProcessTimelineResponse, _Mapping]] = ...) -> None: ...

class GetInfrastructureMonitorRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetInfrastructureMonitorResponse(_message.Message):
    __slots__ = ("data",)
    DATA_FIELD_NUMBER: _ClassVar[int]
    data: InfrastructureMonitorData
    def __init__(self, data: _Optional[_Union[InfrastructureMonitorData, _Mapping]] = ...) -> None: ...

class GetMetricsTimelineRequest(_message.Message):
    __slots__ = ("window_seconds", "sample_interval_seconds", "fleet_summary", "chart_summary", "include_interface_rates")
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_INTERVAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FLEET_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    CHART_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_INTERFACE_RATES_FIELD_NUMBER: _ClassVar[int]
    window_seconds: int
    sample_interval_seconds: int
    fleet_summary: bool
    chart_summary: bool
    include_interface_rates: bool
    def __init__(self, window_seconds: _Optional[int] = ..., sample_interval_seconds: _Optional[int] = ..., fleet_summary: _Optional[bool] = ..., chart_summary: _Optional[bool] = ..., include_interface_rates: _Optional[bool] = ...) -> None: ...

class GetMetricsTimelineResponse(_message.Message):
    __slots__ = ("timeline",)
    TIMELINE_FIELD_NUMBER: _ClassVar[int]
    timeline: _metrics_snapshot_pb2.MetricsTimelineResponse
    def __init__(self, timeline: _Optional[_Union[_metrics_snapshot_pb2.MetricsTimelineResponse, _Mapping]] = ...) -> None: ...

class GetDiskDetailRequest(_message.Message):
    __slots__ = ("mount", "depth", "limit", "include_files", "volumes_only")
    MOUNT_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_FILES_FIELD_NUMBER: _ClassVar[int]
    VOLUMES_ONLY_FIELD_NUMBER: _ClassVar[int]
    mount: str
    depth: int
    limit: int
    include_files: bool
    volumes_only: bool
    def __init__(self, mount: _Optional[str] = ..., depth: _Optional[int] = ..., limit: _Optional[int] = ..., include_files: _Optional[bool] = ..., volumes_only: _Optional[bool] = ...) -> None: ...

class GetDiskDetailResponse(_message.Message):
    __slots__ = ("data",)
    DATA_FIELD_NUMBER: _ClassVar[int]
    data: DiskDetailResponse
    def __init__(self, data: _Optional[_Union[DiskDetailResponse, _Mapping]] = ...) -> None: ...

class DiskReadActivityRow(_message.Message):
    __slots__ = ("pid", "name", "owner", "returned_bytes_per_second", "storage_bytes_per_second", "interval_seconds", "observed_child_exits")
    PID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    RETURNED_BYTES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    STORAGE_BYTES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_CHILD_EXITS_FIELD_NUMBER: _ClassVar[int]
    pid: int
    name: str
    owner: str
    returned_bytes_per_second: float
    storage_bytes_per_second: float
    interval_seconds: float
    observed_child_exits: int
    def __init__(self, pid: _Optional[int] = ..., name: _Optional[str] = ..., owner: _Optional[str] = ..., returned_bytes_per_second: _Optional[float] = ..., storage_bytes_per_second: _Optional[float] = ..., interval_seconds: _Optional[float] = ..., observed_child_exits: _Optional[int] = ...) -> None: ...

class DiskReadActivity(_message.Message):
    __slots__ = ("status", "reason", "platform", "window_seconds", "first_observed_at", "last_observed_at", "first_enumerated", "last_enumerated", "unreadable_observations", "permission_denied_observations", "disappeared_observations", "unmatched", "truncated", "matched", "active", "rows_truncated", "rows", "storage_rows", "semantics")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FIRST_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    FIRST_ENUMERATED_FIELD_NUMBER: _ClassVar[int]
    LAST_ENUMERATED_FIELD_NUMBER: _ClassVar[int]
    UNREADABLE_OBSERVATIONS_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_DENIED_OBSERVATIONS_FIELD_NUMBER: _ClassVar[int]
    DISAPPEARED_OBSERVATIONS_FIELD_NUMBER: _ClassVar[int]
    UNMATCHED_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    MATCHED_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    ROWS_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    STORAGE_ROWS_FIELD_NUMBER: _ClassVar[int]
    SEMANTICS_FIELD_NUMBER: _ClassVar[int]
    status: str
    reason: str
    platform: str
    window_seconds: float
    first_observed_at: _timestamp_pb2.Timestamp
    last_observed_at: _timestamp_pb2.Timestamp
    first_enumerated: int
    last_enumerated: int
    unreadable_observations: int
    permission_denied_observations: int
    disappeared_observations: int
    unmatched: int
    truncated: bool
    matched: int
    active: int
    rows_truncated: bool
    rows: _containers.RepeatedCompositeFieldContainer[DiskReadActivityRow]
    storage_rows: _containers.RepeatedCompositeFieldContainer[DiskReadActivityRow]
    semantics: str
    def __init__(self, status: _Optional[str] = ..., reason: _Optional[str] = ..., platform: _Optional[str] = ..., window_seconds: _Optional[float] = ..., first_observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., first_enumerated: _Optional[int] = ..., last_enumerated: _Optional[int] = ..., unreadable_observations: _Optional[int] = ..., permission_denied_observations: _Optional[int] = ..., disappeared_observations: _Optional[int] = ..., unmatched: _Optional[int] = ..., truncated: _Optional[bool] = ..., matched: _Optional[int] = ..., active: _Optional[int] = ..., rows_truncated: _Optional[bool] = ..., rows: _Optional[_Iterable[_Union[DiskReadActivityRow, _Mapping]]] = ..., storage_rows: _Optional[_Iterable[_Union[DiskReadActivityRow, _Mapping]]] = ..., semantics: _Optional[str] = ...) -> None: ...

class GetDiskReadActivityRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetDiskReadActivityResponse(_message.Message):
    __slots__ = ("activity",)
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    activity: DiskReadActivity
    def __init__(self, activity: _Optional[_Union[DiskReadActivity, _Mapping]] = ...) -> None: ...
