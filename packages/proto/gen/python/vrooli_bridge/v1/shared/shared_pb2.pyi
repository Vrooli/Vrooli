import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_bridge.v1.session import session_pb2 as _session_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CompatibilityStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    COMPATIBILITY_STATUS_UNSPECIFIED: _ClassVar[CompatibilityStatus]
    COMPATIBILITY_STATUS_OK: _ClassVar[CompatibilityStatus]
    COMPATIBILITY_STATUS_NEEDS_UPDATE: _ClassVar[CompatibilityStatus]
    COMPATIBILITY_STATUS_INCOMPATIBLE: _ClassVar[CompatibilityStatus]

class RunEventKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RUN_EVENT_KIND_UNSPECIFIED: _ClassVar[RunEventKind]
    RUN_EVENT_KIND_LOG: _ClassVar[RunEventKind]
    RUN_EVENT_KIND_STATUS: _ClassVar[RunEventKind]
    RUN_EVENT_KIND_EXIT: _ClassVar[RunEventKind]
    RUN_EVENT_KIND_ARTIFACT_REF: _ClassVar[RunEventKind]

class CapabilityObservationState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CAPABILITY_OBSERVATION_STATE_UNSPECIFIED: _ClassVar[CapabilityObservationState]
    CAPABILITY_OBSERVATION_STATE_READY: _ClassVar[CapabilityObservationState]
    CAPABILITY_OBSERVATION_STATE_MISSING: _ClassVar[CapabilityObservationState]
    CAPABILITY_OBSERVATION_STATE_NOT_APPLICABLE: _ClassVar[CapabilityObservationState]
    CAPABILITY_OBSERVATION_STATE_UNKNOWN: _ClassVar[CapabilityObservationState]

class RelayResponseKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RELAY_RESPONSE_KIND_UNSPECIFIED: _ClassVar[RelayResponseKind]
    RELAY_RESPONSE_KIND_ACCEPTED: _ClassVar[RelayResponseKind]
    RELAY_RESPONSE_KIND_DATA: _ClassVar[RelayResponseKind]
    RELAY_RESPONSE_KIND_COMPLETED: _ClassVar[RelayResponseKind]
    RELAY_RESPONSE_KIND_FAILED: _ClassVar[RelayResponseKind]
    RELAY_RESPONSE_KIND_TERMINATED: _ClassVar[RelayResponseKind]
COMPATIBILITY_STATUS_UNSPECIFIED: CompatibilityStatus
COMPATIBILITY_STATUS_OK: CompatibilityStatus
COMPATIBILITY_STATUS_NEEDS_UPDATE: CompatibilityStatus
COMPATIBILITY_STATUS_INCOMPATIBLE: CompatibilityStatus
RUN_EVENT_KIND_UNSPECIFIED: RunEventKind
RUN_EVENT_KIND_LOG: RunEventKind
RUN_EVENT_KIND_STATUS: RunEventKind
RUN_EVENT_KIND_EXIT: RunEventKind
RUN_EVENT_KIND_ARTIFACT_REF: RunEventKind
CAPABILITY_OBSERVATION_STATE_UNSPECIFIED: CapabilityObservationState
CAPABILITY_OBSERVATION_STATE_READY: CapabilityObservationState
CAPABILITY_OBSERVATION_STATE_MISSING: CapabilityObservationState
CAPABILITY_OBSERVATION_STATE_NOT_APPLICABLE: CapabilityObservationState
CAPABILITY_OBSERVATION_STATE_UNKNOWN: CapabilityObservationState
RELAY_RESPONSE_KIND_UNSPECIFIED: RelayResponseKind
RELAY_RESPONSE_KIND_ACCEPTED: RelayResponseKind
RELAY_RESPONSE_KIND_DATA: RelayResponseKind
RELAY_RESPONSE_KIND_COMPLETED: RelayResponseKind
RELAY_RESPONSE_KIND_FAILED: RelayResponseKind
RELAY_RESPONSE_KIND_TERMINATED: RelayResponseKind

class HealthSnapshot(_message.Message):
    __slots__ = ("toolchain_present", "disk_headroom_bytes", "container_runtime_up", "details", "reported_at", "capabilities", "readings_only", "own_limit")
    class DetailsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TOOLCHAIN_PRESENT_FIELD_NUMBER: _ClassVar[int]
    DISK_HEADROOM_BYTES_FIELD_NUMBER: _ClassVar[int]
    CONTAINER_RUNTIME_UP_FIELD_NUMBER: _ClassVar[int]
    DETAILS_FIELD_NUMBER: _ClassVar[int]
    REPORTED_AT_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    READINGS_ONLY_FIELD_NUMBER: _ClassVar[int]
    OWN_LIMIT_FIELD_NUMBER: _ClassVar[int]
    toolchain_present: bool
    disk_headroom_bytes: int
    container_runtime_up: bool
    details: _containers.ScalarMap[str, str]
    reported_at: _timestamp_pb2.Timestamp
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilityObservation]
    readings_only: bool
    own_limit: str
    def __init__(self, toolchain_present: _Optional[bool] = ..., disk_headroom_bytes: _Optional[int] = ..., container_runtime_up: _Optional[bool] = ..., details: _Optional[_Mapping[str, str]] = ..., reported_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., capabilities: _Optional[_Iterable[_Union[CapabilityObservation, _Mapping]]] = ..., readings_only: _Optional[bool] = ..., own_limit: _Optional[str] = ...) -> None: ...

class CapabilityObservation(_message.Message):
    __slots__ = ("capability", "id", "label", "state", "path", "version", "probed_at", "detail")
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PROBED_AT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    capability: str
    id: str
    label: str
    state: CapabilityObservationState
    path: str
    version: str
    probed_at: _timestamp_pb2.Timestamp
    detail: str
    def __init__(self, capability: _Optional[str] = ..., id: _Optional[str] = ..., label: _Optional[str] = ..., state: _Optional[_Union[CapabilityObservationState, str]] = ..., path: _Optional[str] = ..., version: _Optional[str] = ..., probed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., detail: _Optional[str] = ...) -> None: ...

class Heartbeat(_message.Message):
    __slots__ = ("node_id", "sequence", "health", "sent_at", "rejected_credential_pushes", "reading")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    SENT_AT_FIELD_NUMBER: _ClassVar[int]
    REJECTED_CREDENTIAL_PUSHES_FIELD_NUMBER: _ClassVar[int]
    READING_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    sequence: int
    health: HealthSnapshot
    sent_at: _timestamp_pb2.Timestamp
    rejected_credential_pushes: int
    reading: BasicReading
    def __init__(self, node_id: _Optional[str] = ..., sequence: _Optional[int] = ..., health: _Optional[_Union[HealthSnapshot, _Mapping]] = ..., sent_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., rejected_credential_pushes: _Optional[int] = ..., reading: _Optional[_Union[BasicReading, _Mapping]] = ...) -> None: ...

class BasicReading(_message.Message):
    __slots__ = ("taken_at", "cpu_percent", "memory_used_bytes", "gpu_memory_used_bytes", "disk_used_bytes", "cpu_cores", "memory_total_bytes", "gpu_memory_total_bytes", "disk_total_bytes", "gpu_name")
    TAKEN_AT_FIELD_NUMBER: _ClassVar[int]
    CPU_PERCENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    DISK_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CPU_CORES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    DISK_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_NAME_FIELD_NUMBER: _ClassVar[int]
    taken_at: _timestamp_pb2.Timestamp
    cpu_percent: float
    memory_used_bytes: int
    gpu_memory_used_bytes: int
    disk_used_bytes: int
    cpu_cores: float
    memory_total_bytes: int
    gpu_memory_total_bytes: int
    disk_total_bytes: int
    gpu_name: str
    def __init__(self, taken_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu_percent: _Optional[float] = ..., memory_used_bytes: _Optional[int] = ..., gpu_memory_used_bytes: _Optional[int] = ..., disk_used_bytes: _Optional[int] = ..., cpu_cores: _Optional[float] = ..., memory_total_bytes: _Optional[int] = ..., gpu_memory_total_bytes: _Optional[int] = ..., disk_total_bytes: _Optional[int] = ..., gpu_name: _Optional[str] = ...) -> None: ...

class RunEvent(_message.Message):
    __slots__ = ("run_id", "kind", "sequence", "log_chunk", "status", "exit_code", "artifact_ref", "emitted_at")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LOG_CHUNK_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_REF_FIELD_NUMBER: _ClassVar[int]
    EMITTED_AT_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    kind: RunEventKind
    sequence: int
    log_chunk: str
    status: str
    exit_code: int
    artifact_ref: str
    emitted_at: _timestamp_pb2.Timestamp
    def __init__(self, run_id: _Optional[str] = ..., kind: _Optional[_Union[RunEventKind, str]] = ..., sequence: _Optional[int] = ..., log_chunk: _Optional[str] = ..., status: _Optional[str] = ..., exit_code: _Optional[int] = ..., artifact_ref: _Optional[str] = ..., emitted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DeliveryAck(_message.Message):
    __slots__ = ("frame_id", "run_id", "op_id", "received_at")
    FRAME_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    OP_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_AT_FIELD_NUMBER: _ClassVar[int]
    frame_id: str
    run_id: str
    op_id: str
    received_at: _timestamp_pb2.Timestamp
    def __init__(self, frame_id: _Optional[str] = ..., run_id: _Optional[str] = ..., op_id: _Optional[str] = ..., received_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ArtifactReceipt(_message.Message):
    __slots__ = ("distribution_id", "node_id", "item_id", "destination_path", "accepted", "reason", "sha256", "size_bytes")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PATH_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    node_id: str
    item_id: str
    destination_path: str
    accepted: bool
    reason: str
    sha256: str
    size_bytes: int
    def __init__(self, distribution_id: _Optional[str] = ..., node_id: _Optional[str] = ..., item_id: _Optional[str] = ..., destination_path: _Optional[str] = ..., accepted: _Optional[bool] = ..., reason: _Optional[str] = ..., sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class ScenarioResponse(_message.Message):
    __slots__ = ("correlation_id", "response", "error", "timed_out", "truncated")
    CORRELATION_ID_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    TIMED_OUT_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    correlation_id: str
    response: bytes
    error: str
    timed_out: bool
    truncated: bool
    def __init__(self, correlation_id: _Optional[str] = ..., response: _Optional[bytes] = ..., error: _Optional[str] = ..., timed_out: _Optional[bool] = ..., truncated: _Optional[bool] = ...) -> None: ...

class RelayResponse(_message.Message):
    __slots__ = ("correlation_id", "kind", "sequence", "data", "reason", "exit_code", "total_bytes")
    CORRELATION_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    correlation_id: str
    kind: RelayResponseKind
    sequence: int
    data: bytes
    reason: str
    exit_code: int
    total_bytes: int
    def __init__(self, correlation_id: _Optional[str] = ..., kind: _Optional[_Union[RelayResponseKind, str]] = ..., sequence: _Optional[int] = ..., data: _Optional[bytes] = ..., reason: _Optional[str] = ..., exit_code: _Optional[int] = ..., total_bytes: _Optional[int] = ...) -> None: ...

class SessionFrame(_message.Message):
    __slots__ = ("session_id", "frame")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    FRAME_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    frame: _session_pb2.Frame
    def __init__(self, session_id: _Optional[str] = ..., frame: _Optional[_Union[_session_pb2.Frame, _Mapping]] = ...) -> None: ...
