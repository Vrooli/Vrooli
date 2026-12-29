from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CapacityClaim(_message.Message):
    __slots__ = ("claim_id", "owner_kind", "owner_id", "instance_id", "resource_kind", "gpu_index", "amount_bytes", "preferred_bytes", "floor_bytes", "priority", "priority_tier", "protected", "status", "activity_state", "generation", "last_active_at", "created_at", "updated_at", "observed_bytes", "observed_peak_bytes", "yield_when_idle", "idle_reclaim_state", "rung", "basis", "declared_bytes", "sized_bytes", "sizing_note", "basis_partial")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_KIND_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_BYTES_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_BYTES_FIELD_NUMBER: _ClassVar[int]
    FLOOR_BYTES_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_TIER_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_STATE_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    LAST_ACTIVE_AT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_BYTES_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_PEAK_BYTES_FIELD_NUMBER: _ClassVar[int]
    YIELD_WHEN_IDLE_FIELD_NUMBER: _ClassVar[int]
    IDLE_RECLAIM_STATE_FIELD_NUMBER: _ClassVar[int]
    RUNG_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    DECLARED_BYTES_FIELD_NUMBER: _ClassVar[int]
    SIZED_BYTES_FIELD_NUMBER: _ClassVar[int]
    SIZING_NOTE_FIELD_NUMBER: _ClassVar[int]
    BASIS_PARTIAL_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    owner_kind: str
    owner_id: str
    instance_id: str
    resource_kind: str
    gpu_index: int
    amount_bytes: int
    preferred_bytes: int
    floor_bytes: int
    priority: int
    priority_tier: str
    protected: bool
    status: str
    activity_state: str
    generation: int
    last_active_at: str
    created_at: str
    updated_at: str
    observed_bytes: int
    observed_peak_bytes: int
    yield_when_idle: bool
    idle_reclaim_state: str
    rung: str
    basis: str
    declared_bytes: int
    sized_bytes: int
    sizing_note: str
    basis_partial: bool
    def __init__(self, claim_id: _Optional[str] = ..., owner_kind: _Optional[str] = ..., owner_id: _Optional[str] = ..., instance_id: _Optional[str] = ..., resource_kind: _Optional[str] = ..., gpu_index: _Optional[int] = ..., amount_bytes: _Optional[int] = ..., preferred_bytes: _Optional[int] = ..., floor_bytes: _Optional[int] = ..., priority: _Optional[int] = ..., priority_tier: _Optional[str] = ..., protected: _Optional[bool] = ..., status: _Optional[str] = ..., activity_state: _Optional[str] = ..., generation: _Optional[int] = ..., last_active_at: _Optional[str] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ..., observed_bytes: _Optional[int] = ..., observed_peak_bytes: _Optional[int] = ..., yield_when_idle: _Optional[bool] = ..., idle_reclaim_state: _Optional[str] = ..., rung: _Optional[str] = ..., basis: _Optional[str] = ..., declared_bytes: _Optional[int] = ..., sized_bytes: _Optional[int] = ..., sizing_note: _Optional[str] = ..., basis_partial: _Optional[bool] = ...) -> None: ...

class GpuCapacity(_message.Message):
    __slots__ = ("index", "name", "total_bytes", "used_bytes", "free_bytes", "claimed_bytes", "memory_utilization_percent")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CLAIMED_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_UTILIZATION_PERCENT_FIELD_NUMBER: _ClassVar[int]
    index: int
    name: str
    total_bytes: int
    used_bytes: int
    free_bytes: int
    claimed_bytes: int
    memory_utilization_percent: float
    def __init__(self, index: _Optional[int] = ..., name: _Optional[str] = ..., total_bytes: _Optional[int] = ..., used_bytes: _Optional[int] = ..., free_bytes: _Optional[int] = ..., claimed_bytes: _Optional[int] = ..., memory_utilization_percent: _Optional[float] = ...) -> None: ...

class CapacityFinding(_message.Message):
    __slots__ = ("owner_id", "owner_kind", "resource_kind", "gpu_index", "pid", "process_name", "observed_bytes", "claimed_bytes", "claim_id", "severity", "message", "pids")
    CLASS_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_KIND_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    PID_FIELD_NUMBER: _ClassVar[int]
    PROCESS_NAME_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CLAIMED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    PIDS_FIELD_NUMBER: _ClassVar[int]
    owner_id: str
    owner_kind: str
    resource_kind: str
    gpu_index: int
    pid: int
    process_name: str
    observed_bytes: int
    claimed_bytes: int
    claim_id: str
    severity: str
    message: str
    pids: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, owner_id: _Optional[str] = ..., owner_kind: _Optional[str] = ..., resource_kind: _Optional[str] = ..., gpu_index: _Optional[int] = ..., pid: _Optional[int] = ..., process_name: _Optional[str] = ..., observed_bytes: _Optional[int] = ..., claimed_bytes: _Optional[int] = ..., claim_id: _Optional[str] = ..., severity: _Optional[str] = ..., message: _Optional[str] = ..., pids: _Optional[_Iterable[int]] = ..., **kwargs) -> None: ...

class PolicyLever(_message.Message):
    __slots__ = ("key", "value")
    KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    key: str
    value: str
    def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class PoolNow(_message.Message):
    __slots__ = ("used", "firm", "held", "free", "measured")
    USED_FIELD_NUMBER: _ClassVar[int]
    FIRM_FIELD_NUMBER: _ClassVar[int]
    HELD_FIELD_NUMBER: _ClassVar[int]
    FREE_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    used: int
    firm: int
    held: int
    free: int
    measured: int
    def __init__(self, used: _Optional[int] = ..., firm: _Optional[int] = ..., held: _Optional[int] = ..., free: _Optional[int] = ..., measured: _Optional[int] = ...) -> None: ...

class UsageHour(_message.Message):
    __slots__ = ("hour", "samples", "used_peak", "used_mean", "firm_peak", "held_peak", "total")
    HOUR_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    USED_PEAK_FIELD_NUMBER: _ClassVar[int]
    USED_MEAN_FIELD_NUMBER: _ClassVar[int]
    FIRM_PEAK_FIELD_NUMBER: _ClassVar[int]
    HELD_PEAK_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    hour: str
    samples: int
    used_peak: int
    used_mean: int
    firm_peak: int
    held_peak: int
    total: int
    def __init__(self, hour: _Optional[str] = ..., samples: _Optional[int] = ..., used_peak: _Optional[int] = ..., used_mean: _Optional[int] = ..., firm_peak: _Optional[int] = ..., held_peak: _Optional[int] = ..., total: _Optional[int] = ...) -> None: ...

class WeekDay(_message.Message):
    __slots__ = ("weekday", "firm_pct")
    WEEKDAY_FIELD_NUMBER: _ClassVar[int]
    FIRM_PCT_FIELD_NUMBER: _ClassVar[int]
    weekday: int
    firm_pct: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, weekday: _Optional[int] = ..., firm_pct: _Optional[_Iterable[int]] = ...) -> None: ...

class ForecastHour(_message.Message):
    __slots__ = ("hour", "known", "firm", "room")
    HOUR_FIELD_NUMBER: _ClassVar[int]
    KNOWN_FIELD_NUMBER: _ClassVar[int]
    FIRM_FIELD_NUMBER: _ClassVar[int]
    ROOM_FIELD_NUMBER: _ClassVar[int]
    hour: str
    known: bool
    firm: int
    room: int
    def __init__(self, hour: _Optional[str] = ..., known: _Optional[bool] = ..., firm: _Optional[int] = ..., room: _Optional[int] = ...) -> None: ...

class PoolUsage(_message.Message):
    __slots__ = ("pool", "resource_kind", "gpu_index", "total", "now", "hours", "last_hour", "week", "ahead", "peak_used_pct", "mean_used_pct", "recent_hours")
    POOL_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    NOW_FIELD_NUMBER: _ClassVar[int]
    HOURS_FIELD_NUMBER: _ClassVar[int]
    LAST_HOUR_FIELD_NUMBER: _ClassVar[int]
    WEEK_FIELD_NUMBER: _ClassVar[int]
    AHEAD_FIELD_NUMBER: _ClassVar[int]
    PEAK_USED_PCT_FIELD_NUMBER: _ClassVar[int]
    MEAN_USED_PCT_FIELD_NUMBER: _ClassVar[int]
    RECENT_HOURS_FIELD_NUMBER: _ClassVar[int]
    pool: str
    resource_kind: str
    gpu_index: int
    total: int
    now: PoolNow
    hours: int
    last_hour: UsageHour
    week: _containers.RepeatedCompositeFieldContainer[WeekDay]
    ahead: _containers.RepeatedCompositeFieldContainer[ForecastHour]
    peak_used_pct: int
    mean_used_pct: int
    recent_hours: _containers.RepeatedCompositeFieldContainer[UsageHour]
    def __init__(self, pool: _Optional[str] = ..., resource_kind: _Optional[str] = ..., gpu_index: _Optional[int] = ..., total: _Optional[int] = ..., now: _Optional[_Union[PoolNow, _Mapping]] = ..., hours: _Optional[int] = ..., last_hour: _Optional[_Union[UsageHour, _Mapping]] = ..., week: _Optional[_Iterable[_Union[WeekDay, _Mapping]]] = ..., ahead: _Optional[_Iterable[_Union[ForecastHour, _Mapping]]] = ..., peak_used_pct: _Optional[int] = ..., mean_used_pct: _Optional[int] = ..., recent_hours: _Optional[_Iterable[_Union[UsageHour, _Mapping]]] = ...) -> None: ...

class AdmissionUsage(_message.Message):
    __slots__ = ("owner", "pool", "tier", "granted", "queued", "denied", "denied_by", "amount_sum")
    class DeniedByEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    OWNER_FIELD_NUMBER: _ClassVar[int]
    POOL_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    GRANTED_FIELD_NUMBER: _ClassVar[int]
    QUEUED_FIELD_NUMBER: _ClassVar[int]
    DENIED_FIELD_NUMBER: _ClassVar[int]
    DENIED_BY_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_SUM_FIELD_NUMBER: _ClassVar[int]
    owner: str
    pool: str
    tier: str
    granted: int
    queued: int
    denied: int
    denied_by: _containers.ScalarMap[str, int]
    amount_sum: int
    def __init__(self, owner: _Optional[str] = ..., pool: _Optional[str] = ..., tier: _Optional[str] = ..., granted: _Optional[int] = ..., queued: _Optional[int] = ..., denied: _Optional[int] = ..., denied_by: _Optional[_Mapping[str, int]] = ..., amount_sum: _Optional[int] = ...) -> None: ...

class DeferredDemand(_message.Message):
    __slots__ = ("ram_bytes", "cpu_milli", "vram_bytes", "gpu_uuid")
    RAM_BYTES_FIELD_NUMBER: _ClassVar[int]
    CPU_MILLI_FIELD_NUMBER: _ClassVar[int]
    VRAM_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_UUID_FIELD_NUMBER: _ClassVar[int]
    ram_bytes: int
    cpu_milli: int
    vram_bytes: int
    gpu_uuid: str
    def __init__(self, ram_bytes: _Optional[int] = ..., cpu_milli: _Optional[int] = ..., vram_bytes: _Optional[int] = ..., gpu_uuid: _Optional[str] = ...) -> None: ...

class DeferredJob(_message.Message):
    __slots__ = ("id", "owner", "series", "kind", "tier", "state", "hold", "reason", "due", "deadline", "attempts", "max_attempts", "demand", "self_admits", "run_seconds", "measured", "command", "started_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    HOLD_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DUE_FIELD_NUMBER: _ClassVar[int]
    DEADLINE_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    MAX_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    DEMAND_FIELD_NUMBER: _ClassVar[int]
    SELF_ADMITS_FIELD_NUMBER: _ClassVar[int]
    RUN_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    series: str
    kind: str
    tier: str
    state: str
    hold: str
    reason: str
    due: str
    deadline: str
    attempts: int
    max_attempts: int
    demand: DeferredDemand
    self_admits: bool
    run_seconds: float
    measured: bool
    command: _containers.RepeatedScalarFieldContainer[str]
    started_at: str
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., series: _Optional[str] = ..., kind: _Optional[str] = ..., tier: _Optional[str] = ..., state: _Optional[str] = ..., hold: _Optional[str] = ..., reason: _Optional[str] = ..., due: _Optional[str] = ..., deadline: _Optional[str] = ..., attempts: _Optional[int] = ..., max_attempts: _Optional[int] = ..., demand: _Optional[_Union[DeferredDemand, _Mapping]] = ..., self_admits: _Optional[bool] = ..., run_seconds: _Optional[float] = ..., measured: _Optional[bool] = ..., command: _Optional[_Iterable[str]] = ..., started_at: _Optional[str] = ...) -> None: ...

class FinishedJob(_message.Message):
    __slots__ = ("id", "owner", "series", "state", "reason", "completed_at", "attempts", "ran", "estimated_seconds", "actual_seconds")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    RAN_FIELD_NUMBER: _ClassVar[int]
    ESTIMATED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    series: str
    state: str
    reason: str
    completed_at: str
    attempts: int
    ran: bool
    estimated_seconds: float
    actual_seconds: float
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., series: _Optional[str] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., completed_at: _Optional[str] = ..., attempts: _Optional[int] = ..., ran: _Optional[bool] = ..., estimated_seconds: _Optional[float] = ..., actual_seconds: _Optional[float] = ...) -> None: ...

class GetCapacityOverviewRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetCapacityOverviewResponse(_message.Message):
    __slots__ = ("success", "gpus", "claims", "sensing_available", "warnings", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    GPUS_FIELD_NUMBER: _ClassVar[int]
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    SENSING_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    gpus: _containers.RepeatedCompositeFieldContainer[GpuCapacity]
    claims: _containers.RepeatedCompositeFieldContainer[CapacityClaim]
    sensing_available: bool
    warnings: _containers.RepeatedScalarFieldContainer[str]
    error: str
    def __init__(self, success: _Optional[bool] = ..., gpus: _Optional[_Iterable[_Union[GpuCapacity, _Mapping]]] = ..., claims: _Optional[_Iterable[_Union[CapacityClaim, _Mapping]]] = ..., sensing_available: _Optional[bool] = ..., warnings: _Optional[_Iterable[str]] = ..., error: _Optional[str] = ...) -> None: ...

class ListCapacityClaimsRequest(_message.Message):
    __slots__ = ("owner_id", "active_only")
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_ONLY_FIELD_NUMBER: _ClassVar[int]
    owner_id: str
    active_only: bool
    def __init__(self, owner_id: _Optional[str] = ..., active_only: _Optional[bool] = ...) -> None: ...

class ListCapacityClaimsResponse(_message.Message):
    __slots__ = ("success", "claims", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    claims: _containers.RepeatedCompositeFieldContainer[CapacityClaim]
    error: str
    def __init__(self, success: _Optional[bool] = ..., claims: _Optional[_Iterable[_Union[CapacityClaim, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class ReconcileCapacityRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReconcileCapacityResponse(_message.Message):
    __slots__ = ("success", "findings", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    findings: _containers.RepeatedCompositeFieldContainer[CapacityFinding]
    error: str
    def __init__(self, success: _Optional[bool] = ..., findings: _Optional[_Iterable[_Union[CapacityFinding, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class CheckJobFitRequest(_message.Message):
    __slots__ = ("cpu_millis", "memory_mib", "gpu_memory_mib", "gpu_index", "duration_minutes")
    CPU_MILLIS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_MIB_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_MIB_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    cpu_millis: int
    memory_mib: int
    gpu_memory_mib: int
    gpu_index: int
    duration_minutes: int
    def __init__(self, cpu_millis: _Optional[int] = ..., memory_mib: _Optional[int] = ..., gpu_memory_mib: _Optional[int] = ..., gpu_index: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class CheckRemoteJobFitRequest(_message.Message):
    __slots__ = ("node_id", "demand", "binding")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    DEMAND_FIELD_NUMBER: _ClassVar[int]
    BINDING_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    demand: CheckJobFitRequest
    binding: str
    def __init__(self, node_id: _Optional[str] = ..., demand: _Optional[_Union[CheckJobFitRequest, _Mapping]] = ..., binding: _Optional[str] = ...) -> None: ...

class JobWindow(_message.Message):
    __slots__ = ("start", "end", "outlook", "limiting_pools", "missing_pools")
    START_FIELD_NUMBER: _ClassVar[int]
    END_FIELD_NUMBER: _ClassVar[int]
    OUTLOOK_FIELD_NUMBER: _ClassVar[int]
    LIMITING_POOLS_FIELD_NUMBER: _ClassVar[int]
    MISSING_POOLS_FIELD_NUMBER: _ClassVar[int]
    start: str
    end: str
    outlook: str
    limiting_pools: _containers.RepeatedScalarFieldContainer[str]
    missing_pools: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, start: _Optional[str] = ..., end: _Optional[str] = ..., outlook: _Optional[str] = ..., limiting_pools: _Optional[_Iterable[str]] = ..., missing_pools: _Optional[_Iterable[str]] = ...) -> None: ...

class JobPoolDecision(_message.Message):
    __slots__ = ("resource_kind", "verdict", "refusal", "reason", "warnings", "needs", "free", "total")
    RESOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    REFUSAL_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    NEEDS_FIELD_NUMBER: _ClassVar[int]
    FREE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    resource_kind: str
    verdict: str
    refusal: str
    reason: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    needs: int
    free: int
    total: int
    def __init__(self, resource_kind: _Optional[str] = ..., verdict: _Optional[str] = ..., refusal: _Optional[str] = ..., reason: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ..., needs: _Optional[int] = ..., free: _Optional[int] = ..., total: _Optional[int] = ...) -> None: ...

class CheckJobFitResponse(_message.Message):
    __slots__ = ("observed_at", "fits", "decisions", "demand", "windows", "forecast_warning", "node_id")
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    FITS_FIELD_NUMBER: _ClassVar[int]
    DECISIONS_FIELD_NUMBER: _ClassVar[int]
    DEMAND_FIELD_NUMBER: _ClassVar[int]
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    FORECAST_WARNING_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    observed_at: str
    fits: bool
    decisions: _containers.RepeatedCompositeFieldContainer[JobPoolDecision]
    demand: CheckJobFitRequest
    windows: _containers.RepeatedCompositeFieldContainer[JobWindow]
    forecast_warning: str
    node_id: str
    def __init__(self, observed_at: _Optional[str] = ..., fits: _Optional[bool] = ..., decisions: _Optional[_Iterable[_Union[JobPoolDecision, _Mapping]]] = ..., demand: _Optional[_Union[CheckJobFitRequest, _Mapping]] = ..., windows: _Optional[_Iterable[_Union[JobWindow, _Mapping]]] = ..., forecast_warning: _Optional[str] = ..., node_id: _Optional[str] = ...) -> None: ...

class GetCapacityUsageRequest(_message.Message):
    __slots__ = ("pool", "days", "include_recent")
    POOL_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_RECENT_FIELD_NUMBER: _ClassVar[int]
    pool: str
    days: int
    include_recent: bool
    def __init__(self, pool: _Optional[str] = ..., days: _Optional[int] = ..., include_recent: _Optional[bool] = ...) -> None: ...

class GetCapacityUsageResponse(_message.Message):
    __slots__ = ("success", "observed_at", "since", "quiet_hours", "pools", "admissions", "error", "zone", "utc_offset_seconds")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    QUIET_HOURS_FIELD_NUMBER: _ClassVar[int]
    POOLS_FIELD_NUMBER: _ClassVar[int]
    ADMISSIONS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    ZONE_FIELD_NUMBER: _ClassVar[int]
    UTC_OFFSET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    observed_at: str
    since: str
    quiet_hours: str
    pools: _containers.RepeatedCompositeFieldContainer[PoolUsage]
    admissions: _containers.RepeatedCompositeFieldContainer[AdmissionUsage]
    error: str
    zone: str
    utc_offset_seconds: int
    def __init__(self, success: _Optional[bool] = ..., observed_at: _Optional[str] = ..., since: _Optional[str] = ..., quiet_hours: _Optional[str] = ..., pools: _Optional[_Iterable[_Union[PoolUsage, _Mapping]]] = ..., admissions: _Optional[_Iterable[_Union[AdmissionUsage, _Mapping]]] = ..., error: _Optional[str] = ..., zone: _Optional[str] = ..., utc_offset_seconds: _Optional[int] = ...) -> None: ...

class QueuedJob(_message.Message):
    __slots__ = ("id", "owner", "series", "state", "hold", "reason", "demand", "run_seconds", "measured", "due", "started_at", "completed_at", "limit_seconds", "failure_kind", "exit_code", "peak", "created", "output_tail")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    HOLD_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DEMAND_FIELD_NUMBER: _ClassVar[int]
    RUN_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    DUE_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    LIMIT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_KIND_FIELD_NUMBER: _ClassVar[int]
    EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    PEAK_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    series: str
    state: str
    hold: str
    reason: str
    demand: DeferredDemand
    run_seconds: float
    measured: bool
    due: str
    started_at: str
    completed_at: str
    limit_seconds: float
    failure_kind: str
    exit_code: int
    peak: DeferredDemand
    created: bool
    output_tail: str
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., series: _Optional[str] = ..., state: _Optional[str] = ..., hold: _Optional[str] = ..., reason: _Optional[str] = ..., demand: _Optional[_Union[DeferredDemand, _Mapping]] = ..., run_seconds: _Optional[float] = ..., measured: _Optional[bool] = ..., due: _Optional[str] = ..., started_at: _Optional[str] = ..., completed_at: _Optional[str] = ..., limit_seconds: _Optional[float] = ..., failure_kind: _Optional[str] = ..., exit_code: _Optional[int] = ..., peak: _Optional[_Union[DeferredDemand, _Mapping]] = ..., created: _Optional[bool] = ..., output_tail: _Optional[str] = ...) -> None: ...

class QueueJobRequest(_message.Message):
    __slots__ = ("id", "owner", "series", "command", "dir", "demand", "run_seconds", "start", "not_before", "limit_seconds", "asked_by_kind", "asked_by")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    DIR_FIELD_NUMBER: _ClassVar[int]
    DEMAND_FIELD_NUMBER: _ClassVar[int]
    RUN_SECONDS_FIELD_NUMBER: _ClassVar[int]
    START_FIELD_NUMBER: _ClassVar[int]
    NOT_BEFORE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_KIND_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    series: str
    command: _containers.RepeatedScalarFieldContainer[str]
    dir: str
    demand: DeferredDemand
    run_seconds: float
    start: str
    not_before: str
    limit_seconds: float
    asked_by_kind: str
    asked_by: str
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., series: _Optional[str] = ..., command: _Optional[_Iterable[str]] = ..., dir: _Optional[str] = ..., demand: _Optional[_Union[DeferredDemand, _Mapping]] = ..., run_seconds: _Optional[float] = ..., start: _Optional[str] = ..., not_before: _Optional[str] = ..., limit_seconds: _Optional[float] = ..., asked_by_kind: _Optional[str] = ..., asked_by: _Optional[str] = ...) -> None: ...

class QueueJobResponse(_message.Message):
    __slots__ = ("job",)
    JOB_FIELD_NUMBER: _ClassVar[int]
    job: QueuedJob
    def __init__(self, job: _Optional[_Union[QueuedJob, _Mapping]] = ...) -> None: ...

class QueueKindJobRequest(_message.Message):
    __slots__ = ("job", "kind_id", "inputs")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    JOB_FIELD_NUMBER: _ClassVar[int]
    KIND_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    job: QueueJobRequest
    kind_id: str
    inputs: _containers.ScalarMap[str, str]
    def __init__(self, job: _Optional[_Union[QueueJobRequest, _Mapping]] = ..., kind_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, str]] = ...) -> None: ...

class QueueKindJobResponse(_message.Message):
    __slots__ = ("job",)
    JOB_FIELD_NUMBER: _ClassVar[int]
    job: QueuedJob
    def __init__(self, job: _Optional[_Union[QueuedJob, _Mapping]] = ...) -> None: ...

class ControlJobRequest(_message.Message):
    __slots__ = ("id", "action", "not_before", "limit_seconds", "start")
    ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    NOT_BEFORE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    START_FIELD_NUMBER: _ClassVar[int]
    id: str
    action: str
    not_before: str
    limit_seconds: float
    start: str
    def __init__(self, id: _Optional[str] = ..., action: _Optional[str] = ..., not_before: _Optional[str] = ..., limit_seconds: _Optional[float] = ..., start: _Optional[str] = ...) -> None: ...

class ControlJobResponse(_message.Message):
    __slots__ = ("job",)
    JOB_FIELD_NUMBER: _ClassVar[int]
    job: QueuedJob
    def __init__(self, job: _Optional[_Union[QueuedJob, _Mapping]] = ...) -> None: ...

class GetCapacityQueueRequest(_message.Message):
    __slots__ = ("ids",)
    IDS_FIELD_NUMBER: _ClassVar[int]
    ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GetCapacityQueueResponse(_message.Message):
    __slots__ = ("success", "observed_at", "waiting", "running", "finished", "error", "jobs")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    WAITING_FIELD_NUMBER: _ClassVar[int]
    RUNNING_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    JOBS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    observed_at: str
    waiting: _containers.RepeatedCompositeFieldContainer[DeferredJob]
    running: _containers.RepeatedCompositeFieldContainer[DeferredJob]
    finished: _containers.RepeatedCompositeFieldContainer[FinishedJob]
    error: str
    jobs: _containers.RepeatedCompositeFieldContainer[QueuedJob]
    def __init__(self, success: _Optional[bool] = ..., observed_at: _Optional[str] = ..., waiting: _Optional[_Iterable[_Union[DeferredJob, _Mapping]]] = ..., running: _Optional[_Iterable[_Union[DeferredJob, _Mapping]]] = ..., finished: _Optional[_Iterable[_Union[FinishedJob, _Mapping]]] = ..., error: _Optional[str] = ..., jobs: _Optional[_Iterable[_Union[QueuedJob, _Mapping]]] = ...) -> None: ...

class GetCapacityPolicyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetCapacityPolicyResponse(_message.Message):
    __slots__ = ("success", "levers", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    LEVERS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    levers: _containers.RepeatedCompositeFieldContainer[PolicyLever]
    error: str
    def __init__(self, success: _Optional[bool] = ..., levers: _Optional[_Iterable[_Union[PolicyLever, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class SetCapacityPolicyRequest(_message.Message):
    __slots__ = ("key", "value")
    KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    key: str
    value: str
    def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class SetCapacityPolicyResponse(_message.Message):
    __slots__ = ("success", "levers", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    LEVERS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    levers: _containers.RepeatedCompositeFieldContainer[PolicyLever]
    error: str
    def __init__(self, success: _Optional[bool] = ..., levers: _Optional[_Iterable[_Union[PolicyLever, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class CapacityFootprint(_message.Message):
    __slots__ = ("resource", "rung", "tunables_key", "gpu_index", "peak_bytes", "samples", "first_seen_at", "last_seen_at", "source", "seed_equal", "partial")
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    RUNG_FIELD_NUMBER: _ClassVar[int]
    TUNABLES_KEY_FIELD_NUMBER: _ClassVar[int]
    GPU_INDEX_FIELD_NUMBER: _ClassVar[int]
    PEAK_BYTES_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    FIRST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SEED_EQUAL_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_FIELD_NUMBER: _ClassVar[int]
    resource: str
    rung: str
    tunables_key: str
    gpu_index: int
    peak_bytes: int
    samples: int
    first_seen_at: str
    last_seen_at: str
    source: str
    seed_equal: bool
    partial: bool
    def __init__(self, resource: _Optional[str] = ..., rung: _Optional[str] = ..., tunables_key: _Optional[str] = ..., gpu_index: _Optional[int] = ..., peak_bytes: _Optional[int] = ..., samples: _Optional[int] = ..., first_seen_at: _Optional[str] = ..., last_seen_at: _Optional[str] = ..., source: _Optional[str] = ..., seed_equal: _Optional[bool] = ..., partial: _Optional[bool] = ...) -> None: ...

class GetCapacityFootprintsRequest(_message.Message):
    __slots__ = ("resource",)
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    resource: str
    def __init__(self, resource: _Optional[str] = ...) -> None: ...

class GetCapacityFootprintsResponse(_message.Message):
    __slots__ = ("success", "footprints", "error")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    FOOTPRINTS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    success: bool
    footprints: _containers.RepeatedCompositeFieldContainer[CapacityFootprint]
    error: str
    def __init__(self, success: _Optional[bool] = ..., footprints: _Optional[_Iterable[_Union[CapacityFootprint, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class CapacityConsumer(_message.Message):
    __slots__ = ("scope", "kind", "name", "instance", "tasks", "memory_bytes", "cache_bytes", "swap_bytes", "cpu_millis", "claims", "claimed")
    class ClaimedEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    TASKS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    CACHE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SWAP_BYTES_FIELD_NUMBER: _ClassVar[int]
    CPU_MILLIS_FIELD_NUMBER: _ClassVar[int]
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    CLAIMED_FIELD_NUMBER: _ClassVar[int]
    scope: str
    kind: str
    name: str
    instance: str
    tasks: int
    memory_bytes: int
    cache_bytes: int
    swap_bytes: int
    cpu_millis: int
    claims: int
    claimed: _containers.ScalarMap[str, int]
    def __init__(self, scope: _Optional[str] = ..., kind: _Optional[str] = ..., name: _Optional[str] = ..., instance: _Optional[str] = ..., tasks: _Optional[int] = ..., memory_bytes: _Optional[int] = ..., cache_bytes: _Optional[int] = ..., swap_bytes: _Optional[int] = ..., cpu_millis: _Optional[int] = ..., claims: _Optional[int] = ..., claimed: _Optional[_Mapping[str, int]] = ...) -> None: ...

class GetCapacityConsumersRequest(_message.Message):
    __slots__ = ("sort", "limit", "include_rankings")
    SORT_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_RANKINGS_FIELD_NUMBER: _ClassVar[int]
    sort: str
    limit: int
    include_rankings: bool
    def __init__(self, sort: _Optional[str] = ..., limit: _Optional[int] = ..., include_rankings: _Optional[bool] = ...) -> None: ...

class GetCapacityConsumersResponse(_message.Message):
    __slots__ = ("success", "observed_at", "window_seconds", "sort", "units", "claiming", "most_cpu", "most_tasks", "total_memory_bytes", "total_cpu_millis", "total_tasks", "consumers", "error", "rankings")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    WINDOW_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SORT_FIELD_NUMBER: _ClassVar[int]
    UNITS_FIELD_NUMBER: _ClassVar[int]
    CLAIMING_FIELD_NUMBER: _ClassVar[int]
    MOST_CPU_FIELD_NUMBER: _ClassVar[int]
    MOST_TASKS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_CPU_MILLIS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_TASKS_FIELD_NUMBER: _ClassVar[int]
    CONSUMERS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    RANKINGS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    observed_at: str
    window_seconds: float
    sort: str
    units: int
    claiming: int
    most_cpu: CapacityConsumer
    most_tasks: CapacityConsumer
    total_memory_bytes: int
    total_cpu_millis: int
    total_tasks: int
    consumers: _containers.RepeatedCompositeFieldContainer[CapacityConsumer]
    error: str
    rankings: _containers.RepeatedCompositeFieldContainer[CapacityConsumerRanking]
    def __init__(self, success: _Optional[bool] = ..., observed_at: _Optional[str] = ..., window_seconds: _Optional[float] = ..., sort: _Optional[str] = ..., units: _Optional[int] = ..., claiming: _Optional[int] = ..., most_cpu: _Optional[_Union[CapacityConsumer, _Mapping]] = ..., most_tasks: _Optional[_Union[CapacityConsumer, _Mapping]] = ..., total_memory_bytes: _Optional[int] = ..., total_cpu_millis: _Optional[int] = ..., total_tasks: _Optional[int] = ..., consumers: _Optional[_Iterable[_Union[CapacityConsumer, _Mapping]]] = ..., error: _Optional[str] = ..., rankings: _Optional[_Iterable[_Union[CapacityConsumerRanking, _Mapping]]] = ...) -> None: ...

class CapacityConsumerRanking(_message.Message):
    __slots__ = ("sort", "consumers")
    SORT_FIELD_NUMBER: _ClassVar[int]
    CONSUMERS_FIELD_NUMBER: _ClassVar[int]
    sort: str
    consumers: _containers.RepeatedCompositeFieldContainer[CapacityConsumer]
    def __init__(self, sort: _Optional[str] = ..., consumers: _Optional[_Iterable[_Union[CapacityConsumer, _Mapping]]] = ...) -> None: ...
