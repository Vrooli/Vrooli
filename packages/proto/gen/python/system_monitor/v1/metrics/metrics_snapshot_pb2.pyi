import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class MetricsResponse(_message.Message):
    __slots__ = ("cycle_id", "cpu_usage", "memory_usage", "tcp_connections", "gpu_usage", "timestamp", "cpu", "memory", "connections", "gpu", "gpu_processes", "disk", "swap_traffic", "major_faults", "fragmentation_index", "kernel_memory", "network_bandwidth_in", "network_bandwidth_out", "network_interfaces", "process_total_count", "process_zombie_count", "process_high_thread_count", "process_leak_candidate_count")
    CYCLE_ID_FIELD_NUMBER: _ClassVar[int]
    CPU_USAGE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USAGE_FIELD_NUMBER: _ClassVar[int]
    TCP_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    GPU_USAGE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    CPU_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    GPU_FIELD_NUMBER: _ClassVar[int]
    GPU_PROCESSES_FIELD_NUMBER: _ClassVar[int]
    DISK_FIELD_NUMBER: _ClassVar[int]
    SWAP_TRAFFIC_FIELD_NUMBER: _ClassVar[int]
    MAJOR_FAULTS_FIELD_NUMBER: _ClassVar[int]
    FRAGMENTATION_INDEX_FIELD_NUMBER: _ClassVar[int]
    KERNEL_MEMORY_FIELD_NUMBER: _ClassVar[int]
    NETWORK_BANDWIDTH_IN_FIELD_NUMBER: _ClassVar[int]
    NETWORK_BANDWIDTH_OUT_FIELD_NUMBER: _ClassVar[int]
    NETWORK_INTERFACES_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ZOMBIE_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_HIGH_THREAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_LEAK_CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    cycle_id: str
    cpu_usage: float
    memory_usage: float
    tcp_connections: int
    gpu_usage: float
    timestamp: _timestamp_pb2.Timestamp
    cpu: MetricValue
    memory: MetricValue
    connections: MetricValue
    gpu: MetricValue
    gpu_processes: MetricValue
    disk: MetricValue
    swap_traffic: MetricValue
    major_faults: MetricValue
    fragmentation_index: MetricValue
    kernel_memory: KernelMemoryMetrics
    network_bandwidth_in: MetricValue
    network_bandwidth_out: MetricValue
    network_interfaces: _containers.RepeatedCompositeFieldContainer[NetworkInterface]
    process_total_count: MetricValue
    process_zombie_count: MetricValue
    process_high_thread_count: MetricValue
    process_leak_candidate_count: MetricValue
    def __init__(self, cycle_id: _Optional[str] = ..., cpu_usage: _Optional[float] = ..., memory_usage: _Optional[float] = ..., tcp_connections: _Optional[int] = ..., gpu_usage: _Optional[float] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu: _Optional[_Union[MetricValue, _Mapping]] = ..., memory: _Optional[_Union[MetricValue, _Mapping]] = ..., connections: _Optional[_Union[MetricValue, _Mapping]] = ..., gpu: _Optional[_Union[MetricValue, _Mapping]] = ..., gpu_processes: _Optional[_Union[MetricValue, _Mapping]] = ..., disk: _Optional[_Union[MetricValue, _Mapping]] = ..., swap_traffic: _Optional[_Union[MetricValue, _Mapping]] = ..., major_faults: _Optional[_Union[MetricValue, _Mapping]] = ..., fragmentation_index: _Optional[_Union[MetricValue, _Mapping]] = ..., kernel_memory: _Optional[_Union[KernelMemoryMetrics, _Mapping]] = ..., network_bandwidth_in: _Optional[_Union[MetricValue, _Mapping]] = ..., network_bandwidth_out: _Optional[_Union[MetricValue, _Mapping]] = ..., network_interfaces: _Optional[_Iterable[_Union[NetworkInterface, _Mapping]]] = ..., process_total_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_zombie_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_high_thread_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_leak_candidate_count: _Optional[_Union[MetricValue, _Mapping]] = ...) -> None: ...

class MetricValue(_message.Message):
    __slots__ = ("measured", "unsupported_reason", "failed_error", "stale_reason", "not_yet_sampled_reason", "provenance", "observed_at", "cycle_id", "freshness_seconds", "units", "freshness_budget_seconds")
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_REASON_FIELD_NUMBER: _ClassVar[int]
    FAILED_ERROR_FIELD_NUMBER: _ClassVar[int]
    STALE_REASON_FIELD_NUMBER: _ClassVar[int]
    NOT_YET_SAMPLED_REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    CYCLE_ID_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_SECONDS_FIELD_NUMBER: _ClassVar[int]
    UNITS_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_BUDGET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    measured: float
    unsupported_reason: str
    failed_error: str
    stale_reason: str
    not_yet_sampled_reason: str
    provenance: str
    observed_at: _timestamp_pb2.Timestamp
    cycle_id: str
    freshness_seconds: float
    units: str
    freshness_budget_seconds: float
    def __init__(self, measured: _Optional[float] = ..., unsupported_reason: _Optional[str] = ..., failed_error: _Optional[str] = ..., stale_reason: _Optional[str] = ..., not_yet_sampled_reason: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cycle_id: _Optional[str] = ..., freshness_seconds: _Optional[float] = ..., units: _Optional[str] = ..., freshness_budget_seconds: _Optional[float] = ...) -> None: ...

class MetricTimelineSample(_message.Message):
    __slots__ = ("cycle_id", "timestamp", "cpu_usage", "memory_usage", "tcp_connections", "gpu_usage", "swap_usage", "cpu", "memory", "connections", "gpu", "swap", "swap_traffic", "major_faults", "fragmentation_index", "cpu_context_switches_per_second", "cpu_interrupts_per_second", "cpu_normalized_load_1", "cpu_normalized_load_5", "cpu_run_queue_depth", "cpu_stall_some_avg10", "cpu_stall_full_avg10", "cpu_core_imbalance_index", "cpu_mode_iowait", "cpu_mode_steal", "network_established_rate", "network_time_wait_rate", "network_close_wait_rate", "kernel_memory", "disk_usage", "disk_read_rate", "disk_write_rate", "network_bandwidth_in", "network_bandwidth_out", "network_interfaces", "process_total_count", "process_zombie_count", "process_high_thread_count", "process_leak_candidate_count")
    CYCLE_ID_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    CPU_USAGE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USAGE_FIELD_NUMBER: _ClassVar[int]
    TCP_CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    GPU_USAGE_FIELD_NUMBER: _ClassVar[int]
    SWAP_USAGE_FIELD_NUMBER: _ClassVar[int]
    CPU_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    CONNECTIONS_FIELD_NUMBER: _ClassVar[int]
    GPU_FIELD_NUMBER: _ClassVar[int]
    SWAP_FIELD_NUMBER: _ClassVar[int]
    SWAP_TRAFFIC_FIELD_NUMBER: _ClassVar[int]
    MAJOR_FAULTS_FIELD_NUMBER: _ClassVar[int]
    FRAGMENTATION_INDEX_FIELD_NUMBER: _ClassVar[int]
    CPU_CONTEXT_SWITCHES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    CPU_INTERRUPTS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    CPU_NORMALIZED_LOAD_1_FIELD_NUMBER: _ClassVar[int]
    CPU_NORMALIZED_LOAD_5_FIELD_NUMBER: _ClassVar[int]
    CPU_RUN_QUEUE_DEPTH_FIELD_NUMBER: _ClassVar[int]
    CPU_STALL_SOME_AVG10_FIELD_NUMBER: _ClassVar[int]
    CPU_STALL_FULL_AVG10_FIELD_NUMBER: _ClassVar[int]
    CPU_CORE_IMBALANCE_INDEX_FIELD_NUMBER: _ClassVar[int]
    CPU_MODE_IOWAIT_FIELD_NUMBER: _ClassVar[int]
    CPU_MODE_STEAL_FIELD_NUMBER: _ClassVar[int]
    NETWORK_ESTABLISHED_RATE_FIELD_NUMBER: _ClassVar[int]
    NETWORK_TIME_WAIT_RATE_FIELD_NUMBER: _ClassVar[int]
    NETWORK_CLOSE_WAIT_RATE_FIELD_NUMBER: _ClassVar[int]
    KERNEL_MEMORY_FIELD_NUMBER: _ClassVar[int]
    DISK_USAGE_FIELD_NUMBER: _ClassVar[int]
    DISK_READ_RATE_FIELD_NUMBER: _ClassVar[int]
    DISK_WRITE_RATE_FIELD_NUMBER: _ClassVar[int]
    NETWORK_BANDWIDTH_IN_FIELD_NUMBER: _ClassVar[int]
    NETWORK_BANDWIDTH_OUT_FIELD_NUMBER: _ClassVar[int]
    NETWORK_INTERFACES_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ZOMBIE_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_HIGH_THREAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_LEAK_CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    cycle_id: str
    timestamp: _timestamp_pb2.Timestamp
    cpu_usage: float
    memory_usage: float
    tcp_connections: int
    gpu_usage: float
    swap_usage: float
    cpu: MetricValue
    memory: MetricValue
    connections: MetricValue
    gpu: MetricValue
    swap: MetricValue
    swap_traffic: MetricValue
    major_faults: MetricValue
    fragmentation_index: MetricValue
    cpu_context_switches_per_second: MetricValue
    cpu_interrupts_per_second: MetricValue
    cpu_normalized_load_1: MetricValue
    cpu_normalized_load_5: MetricValue
    cpu_run_queue_depth: MetricValue
    cpu_stall_some_avg10: MetricValue
    cpu_stall_full_avg10: MetricValue
    cpu_core_imbalance_index: MetricValue
    cpu_mode_iowait: MetricValue
    cpu_mode_steal: MetricValue
    network_established_rate: MetricValue
    network_time_wait_rate: MetricValue
    network_close_wait_rate: MetricValue
    kernel_memory: KernelMemoryMetrics
    disk_usage: MetricValue
    disk_read_rate: MetricValue
    disk_write_rate: MetricValue
    network_bandwidth_in: MetricValue
    network_bandwidth_out: MetricValue
    network_interfaces: _containers.RepeatedCompositeFieldContainer[NetworkInterface]
    process_total_count: MetricValue
    process_zombie_count: MetricValue
    process_high_thread_count: MetricValue
    process_leak_candidate_count: MetricValue
    def __init__(self, cycle_id: _Optional[str] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu_usage: _Optional[float] = ..., memory_usage: _Optional[float] = ..., tcp_connections: _Optional[int] = ..., gpu_usage: _Optional[float] = ..., swap_usage: _Optional[float] = ..., cpu: _Optional[_Union[MetricValue, _Mapping]] = ..., memory: _Optional[_Union[MetricValue, _Mapping]] = ..., connections: _Optional[_Union[MetricValue, _Mapping]] = ..., gpu: _Optional[_Union[MetricValue, _Mapping]] = ..., swap: _Optional[_Union[MetricValue, _Mapping]] = ..., swap_traffic: _Optional[_Union[MetricValue, _Mapping]] = ..., major_faults: _Optional[_Union[MetricValue, _Mapping]] = ..., fragmentation_index: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_context_switches_per_second: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_interrupts_per_second: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_normalized_load_1: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_normalized_load_5: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_run_queue_depth: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_stall_some_avg10: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_stall_full_avg10: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_core_imbalance_index: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_mode_iowait: _Optional[_Union[MetricValue, _Mapping]] = ..., cpu_mode_steal: _Optional[_Union[MetricValue, _Mapping]] = ..., network_established_rate: _Optional[_Union[MetricValue, _Mapping]] = ..., network_time_wait_rate: _Optional[_Union[MetricValue, _Mapping]] = ..., network_close_wait_rate: _Optional[_Union[MetricValue, _Mapping]] = ..., kernel_memory: _Optional[_Union[KernelMemoryMetrics, _Mapping]] = ..., disk_usage: _Optional[_Union[MetricValue, _Mapping]] = ..., disk_read_rate: _Optional[_Union[MetricValue, _Mapping]] = ..., disk_write_rate: _Optional[_Union[MetricValue, _Mapping]] = ..., network_bandwidth_in: _Optional[_Union[MetricValue, _Mapping]] = ..., network_bandwidth_out: _Optional[_Union[MetricValue, _Mapping]] = ..., network_interfaces: _Optional[_Iterable[_Union[NetworkInterface, _Mapping]]] = ..., process_total_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_zombie_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_high_thread_count: _Optional[_Union[MetricValue, _Mapping]] = ..., process_leak_candidate_count: _Optional[_Union[MetricValue, _Mapping]] = ...) -> None: ...

class MetricsTimelineResponse(_message.Message):
    __slots__ = ("window_seconds", "sample_interval_seconds", "samples", "window_start", "window_end")
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_INTERVAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    WINDOW_START_FIELD_NUMBER: _ClassVar[int]
    WINDOW_END_FIELD_NUMBER: _ClassVar[int]
    window_seconds: int
    sample_interval_seconds: int
    samples: _containers.RepeatedCompositeFieldContainer[MetricTimelineSample]
    window_start: _timestamp_pb2.Timestamp
    window_end: _timestamp_pb2.Timestamp
    def __init__(self, window_seconds: _Optional[int] = ..., sample_interval_seconds: _Optional[int] = ..., samples: _Optional[_Iterable[_Union[MetricTimelineSample, _Mapping]]] = ..., window_start: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., window_end: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class KernelMemoryMetrics(_message.Message):
    __slots__ = ("slab_bytes", "reclaimable_bytes", "unreclaimable_bytes", "host_total_bytes")
    SLAB_BYTES_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    UNRECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    HOST_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    slab_bytes: MetricValue
    reclaimable_bytes: MetricValue
    unreclaimable_bytes: MetricValue
    host_total_bytes: MetricValue
    def __init__(self, slab_bytes: _Optional[_Union[MetricValue, _Mapping]] = ..., reclaimable_bytes: _Optional[_Union[MetricValue, _Mapping]] = ..., unreclaimable_bytes: _Optional[_Union[MetricValue, _Mapping]] = ..., host_total_bytes: _Optional[_Union[MetricValue, _Mapping]] = ...) -> None: ...

class NetworkInterface(_message.Message):
    __slots__ = ("name", "hardware_address", "up", "received_bytes", "transmitted_bytes", "received_packets", "transmitted_packets", "receive_errors", "transmit_errors", "receive_drops", "transmit_drops", "receive_bytes_per_second", "transmit_bytes_per_second", "receive_packets_per_second", "transmit_packets_per_second")
    NAME_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_ADDRESS_FIELD_NUMBER: _ClassVar[int]
    UP_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_BYTES_FIELD_NUMBER: _ClassVar[int]
    TRANSMITTED_BYTES_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_PACKETS_FIELD_NUMBER: _ClassVar[int]
    TRANSMITTED_PACKETS_FIELD_NUMBER: _ClassVar[int]
    RECEIVE_ERRORS_FIELD_NUMBER: _ClassVar[int]
    TRANSMIT_ERRORS_FIELD_NUMBER: _ClassVar[int]
    RECEIVE_DROPS_FIELD_NUMBER: _ClassVar[int]
    TRANSMIT_DROPS_FIELD_NUMBER: _ClassVar[int]
    RECEIVE_BYTES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    TRANSMIT_BYTES_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    RECEIVE_PACKETS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    TRANSMIT_PACKETS_PER_SECOND_FIELD_NUMBER: _ClassVar[int]
    name: str
    hardware_address: str
    up: bool
    received_bytes: MetricValue
    transmitted_bytes: MetricValue
    received_packets: MetricValue
    transmitted_packets: MetricValue
    receive_errors: MetricValue
    transmit_errors: MetricValue
    receive_drops: MetricValue
    transmit_drops: MetricValue
    receive_bytes_per_second: MetricValue
    transmit_bytes_per_second: MetricValue
    receive_packets_per_second: MetricValue
    transmit_packets_per_second: MetricValue
    def __init__(self, name: _Optional[str] = ..., hardware_address: _Optional[str] = ..., up: _Optional[bool] = ..., received_bytes: _Optional[_Union[MetricValue, _Mapping]] = ..., transmitted_bytes: _Optional[_Union[MetricValue, _Mapping]] = ..., received_packets: _Optional[_Union[MetricValue, _Mapping]] = ..., transmitted_packets: _Optional[_Union[MetricValue, _Mapping]] = ..., receive_errors: _Optional[_Union[MetricValue, _Mapping]] = ..., transmit_errors: _Optional[_Union[MetricValue, _Mapping]] = ..., receive_drops: _Optional[_Union[MetricValue, _Mapping]] = ..., transmit_drops: _Optional[_Union[MetricValue, _Mapping]] = ..., receive_bytes_per_second: _Optional[_Union[MetricValue, _Mapping]] = ..., transmit_bytes_per_second: _Optional[_Union[MetricValue, _Mapping]] = ..., receive_packets_per_second: _Optional[_Union[MetricValue, _Mapping]] = ..., transmit_packets_per_second: _Optional[_Union[MetricValue, _Mapping]] = ...) -> None: ...
