import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from device_control.v1.shared import operation_outcome_pb2 as _operation_outcome_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class InspectSystemInventoryRequest(_message.Message):
    __slots__ = ("device_id", "actor", "lease_token", "transport")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    actor: str
    lease_token: str
    transport: str
    def __init__(self, device_id: _Optional[str] = ..., actor: _Optional[str] = ..., lease_token: _Optional[str] = ..., transport: _Optional[str] = ...) -> None: ...

class InspectSystemInventoryResponse(_message.Message):
    __slots__ = ("device_id", "transport", "observed_at", "cpu_logical_cores", "load_1", "load_5", "load_15", "memory_total_bytes", "memory_available_bytes", "data_total_bytes", "data_available_bytes", "installed_packages", "packages_truncated", "unavailable", "audit_id")
    class UnavailableEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    CPU_LOGICAL_CORES_FIELD_NUMBER: _ClassVar[int]
    LOAD_1_FIELD_NUMBER: _ClassVar[int]
    LOAD_5_FIELD_NUMBER: _ClassVar[int]
    LOAD_15_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_AVAILABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    DATA_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    DATA_AVAILABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_PACKAGES_FIELD_NUMBER: _ClassVar[int]
    PACKAGES_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    AUDIT_ID_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    transport: str
    observed_at: _timestamp_pb2.Timestamp
    cpu_logical_cores: int
    load_1: float
    load_5: float
    load_15: float
    memory_total_bytes: int
    memory_available_bytes: int
    data_total_bytes: int
    data_available_bytes: int
    installed_packages: _containers.RepeatedScalarFieldContainer[str]
    packages_truncated: bool
    unavailable: _containers.ScalarMap[str, str]
    audit_id: str
    def __init__(self, device_id: _Optional[str] = ..., transport: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu_logical_cores: _Optional[int] = ..., load_1: _Optional[float] = ..., load_5: _Optional[float] = ..., load_15: _Optional[float] = ..., memory_total_bytes: _Optional[int] = ..., memory_available_bytes: _Optional[int] = ..., data_total_bytes: _Optional[int] = ..., data_available_bytes: _Optional[int] = ..., installed_packages: _Optional[_Iterable[str]] = ..., packages_truncated: _Optional[bool] = ..., unavailable: _Optional[_Mapping[str, str]] = ..., audit_id: _Optional[str] = ...) -> None: ...

class InspectDeviceRequest(_message.Message):
    __slots__ = ("device_id", "transport")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    transport: str
    def __init__(self, device_id: _Optional[str] = ..., transport: _Optional[str] = ...) -> None: ...

class InspectDeviceResponse(_message.Message):
    __slots__ = ("device_id", "observed_at", "abis", "memory_total_bytes", "data_total_bytes", "data_available_bytes", "webview_package", "webview_version", "home_component", "low_ram", "unavailable", "transport", "voice", "video_encoders")
    class UnavailableEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    ABIS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    DATA_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    DATA_AVAILABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    WEBVIEW_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    WEBVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    HOME_COMPONENT_FIELD_NUMBER: _ClassVar[int]
    LOW_RAM_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    VOICE_FIELD_NUMBER: _ClassVar[int]
    VIDEO_ENCODERS_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    observed_at: _timestamp_pb2.Timestamp
    abis: _containers.RepeatedScalarFieldContainer[str]
    memory_total_bytes: int
    data_total_bytes: int
    data_available_bytes: int
    webview_package: str
    webview_version: str
    home_component: str
    low_ram: bool
    unavailable: _containers.ScalarMap[str, str]
    transport: str
    voice: VoiceInspection
    video_encoders: _containers.RepeatedCompositeFieldContainer[VideoEncoder]
    def __init__(self, device_id: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., abis: _Optional[_Iterable[str]] = ..., memory_total_bytes: _Optional[int] = ..., data_total_bytes: _Optional[int] = ..., data_available_bytes: _Optional[int] = ..., webview_package: _Optional[str] = ..., webview_version: _Optional[str] = ..., home_component: _Optional[str] = ..., low_ram: _Optional[bool] = ..., unavailable: _Optional[_Mapping[str, str]] = ..., transport: _Optional[str] = ..., voice: _Optional[_Union[VoiceInspection, _Mapping]] = ..., video_encoders: _Optional[_Iterable[_Union[VideoEncoder, _Mapping]]] = ...) -> None: ...

class VideoEncoder(_message.Message):
    __slots__ = ("mime_type", "name", "software_only", "hardware_accelerated")
    MIME_TYPE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SOFTWARE_ONLY_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_ACCELERATED_FIELD_NUMBER: _ClassVar[int]
    mime_type: str
    name: str
    software_only: bool
    hardware_accelerated: bool
    def __init__(self, mime_type: _Optional[str] = ..., name: _Optional[str] = ..., software_only: _Optional[bool] = ..., hardware_accelerated: _Optional[bool] = ...) -> None: ...

class VoiceInspection(_message.Message):
    __slots__ = ("microphone_feature", "assistant_role_holders", "assistant_component", "voice_interaction_component", "voice_interaction_services", "policy_input_types", "unavailable")
    class UnavailableEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    MICROPHONE_FEATURE_FIELD_NUMBER: _ClassVar[int]
    ASSISTANT_ROLE_HOLDERS_FIELD_NUMBER: _ClassVar[int]
    ASSISTANT_COMPONENT_FIELD_NUMBER: _ClassVar[int]
    VOICE_INTERACTION_COMPONENT_FIELD_NUMBER: _ClassVar[int]
    VOICE_INTERACTION_SERVICES_FIELD_NUMBER: _ClassVar[int]
    POLICY_INPUT_TYPES_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    microphone_feature: bool
    assistant_role_holders: _containers.RepeatedScalarFieldContainer[str]
    assistant_component: str
    voice_interaction_component: str
    voice_interaction_services: _containers.RepeatedScalarFieldContainer[str]
    policy_input_types: _containers.RepeatedScalarFieldContainer[str]
    unavailable: _containers.ScalarMap[str, str]
    def __init__(self, microphone_feature: _Optional[bool] = ..., assistant_role_holders: _Optional[_Iterable[str]] = ..., assistant_component: _Optional[str] = ..., voice_interaction_component: _Optional[str] = ..., voice_interaction_services: _Optional[_Iterable[str]] = ..., policy_input_types: _Optional[_Iterable[str]] = ..., unavailable: _Optional[_Mapping[str, str]] = ...) -> None: ...

class ListDevicesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListDevicesResponse(_message.Message):
    __slots__ = ("devices",)
    DEVICES_FIELD_NUMBER: _ClassVar[int]
    devices: _containers.RepeatedCompositeFieldContainer[Device]
    def __init__(self, devices: _Optional[_Iterable[_Union[Device, _Mapping]]] = ...) -> None: ...

class ConnectDeviceRequest(_message.Message):
    __slots__ = ("kind",)
    KIND_FIELD_NUMBER: _ClassVar[int]
    kind: str
    def __init__(self, kind: _Optional[str] = ...) -> None: ...

class ConnectDeviceResponse(_message.Message):
    __slots__ = ("rungs", "first_next_action")
    RUNGS_FIELD_NUMBER: _ClassVar[int]
    FIRST_NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    rungs: _containers.RepeatedCompositeFieldContainer[OnboardingRung]
    first_next_action: str
    def __init__(self, rungs: _Optional[_Iterable[_Union[OnboardingRung, _Mapping]]] = ..., first_next_action: _Optional[str] = ...) -> None: ...

class ReconnectDeviceRequest(_message.Message):
    __slots__ = ("device_id",)
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    def __init__(self, device_id: _Optional[str] = ...) -> None: ...

class ReconnectDeviceResponse(_message.Message):
    __slots__ = ("device",)
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    device: Device
    def __init__(self, device: _Optional[_Union[Device, _Mapping]] = ...) -> None: ...

class ExecuteVolumeRequest(_message.Message):
    __slots__ = ("device", "actor", "goal", "operation", "value", "direction", "verification_policy", "operation_id")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    GOAL_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_POLICY_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    device: str
    actor: str
    goal: str
    operation: str
    value: float
    direction: str
    verification_policy: str
    operation_id: str
    def __init__(self, device: _Optional[str] = ..., actor: _Optional[str] = ..., goal: _Optional[str] = ..., operation: _Optional[str] = ..., value: _Optional[float] = ..., direction: _Optional[str] = ..., verification_policy: _Optional[str] = ..., operation_id: _Optional[str] = ...) -> None: ...

class ExecuteVolumeResponse(_message.Message):
    __slots__ = ("status", "operation_id", "device_id", "device_name", "plan", "before", "after", "verification_class", "evidence", "recovery_attempts", "next_action")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    DEVICE_NAME_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_CLASS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    status: str
    operation_id: str
    device_id: str
    device_name: str
    plan: _struct_pb2.Struct
    before: _struct_pb2.Struct
    after: _struct_pb2.Struct
    verification_class: str
    evidence: _containers.RepeatedScalarFieldContainer[str]
    recovery_attempts: int
    next_action: str
    def __init__(self, status: _Optional[str] = ..., operation_id: _Optional[str] = ..., device_id: _Optional[str] = ..., device_name: _Optional[str] = ..., plan: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., before: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., after: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., verification_class: _Optional[str] = ..., evidence: _Optional[_Iterable[str]] = ..., recovery_attempts: _Optional[int] = ..., next_action: _Optional[str] = ...) -> None: ...

class CaptureDeviceRequest(_message.Message):
    __slots__ = ("device", "actor", "kind", "seconds", "package", "wake", "home", "require_audio")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SECONDS_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_FIELD_NUMBER: _ClassVar[int]
    WAKE_FIELD_NUMBER: _ClassVar[int]
    HOME_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_AUDIO_FIELD_NUMBER: _ClassVar[int]
    device: str
    actor: str
    kind: str
    seconds: int
    package: str
    wake: bool
    home: bool
    require_audio: bool
    def __init__(self, device: _Optional[str] = ..., actor: _Optional[str] = ..., kind: _Optional[str] = ..., seconds: _Optional[int] = ..., package: _Optional[str] = ..., wake: _Optional[bool] = ..., home: _Optional[bool] = ..., require_audio: _Optional[bool] = ...) -> None: ...

class CaptureDeviceResponse(_message.Message):
    __slots__ = ("disposition", "device_id", "evidence_ids", "message", "failure_class", "next_action", "outcome", "failure_code")
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_IDS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CODE_FIELD_NUMBER: _ClassVar[int]
    disposition: str
    device_id: str
    evidence_ids: _containers.RepeatedScalarFieldContainer[str]
    message: str
    failure_class: str
    next_action: str
    outcome: _operation_outcome_pb2.OperationOutcome
    failure_code: str
    def __init__(self, disposition: _Optional[str] = ..., device_id: _Optional[str] = ..., evidence_ids: _Optional[_Iterable[str]] = ..., message: _Optional[str] = ..., failure_class: _Optional[str] = ..., next_action: _Optional[str] = ..., outcome: _Optional[_Union[_operation_outcome_pb2.OperationOutcome, _Mapping]] = ..., failure_code: _Optional[str] = ...) -> None: ...

class LaunchAppRequest(_message.Message):
    __slots__ = ("device", "actor", "app", "wake")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    APP_FIELD_NUMBER: _ClassVar[int]
    WAKE_FIELD_NUMBER: _ClassVar[int]
    device: str
    actor: str
    app: str
    wake: bool
    def __init__(self, device: _Optional[str] = ..., actor: _Optional[str] = ..., app: _Optional[str] = ..., wake: _Optional[bool] = ...) -> None: ...

class LaunchAppResponse(_message.Message):
    __slots__ = ("status", "device_id", "package", "foreground_package", "detail", "next_action", "outcome", "failure_code")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_FIELD_NUMBER: _ClassVar[int]
    FOREGROUND_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CODE_FIELD_NUMBER: _ClassVar[int]
    status: str
    device_id: str
    package: str
    foreground_package: str
    detail: str
    next_action: str
    outcome: _operation_outcome_pb2.OperationOutcome
    failure_code: str
    def __init__(self, status: _Optional[str] = ..., device_id: _Optional[str] = ..., package: _Optional[str] = ..., foreground_package: _Optional[str] = ..., detail: _Optional[str] = ..., next_action: _Optional[str] = ..., outcome: _Optional[_Union[_operation_outcome_pb2.OperationOutcome, _Mapping]] = ..., failure_code: _Optional[str] = ...) -> None: ...

class InstallAppRequest(_message.Message):
    __slots__ = ("device", "actor", "apk", "open", "screenshot")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    APK_FIELD_NUMBER: _ClassVar[int]
    OPEN_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_FIELD_NUMBER: _ClassVar[int]
    device: str
    actor: str
    apk: str
    open: bool
    screenshot: bool
    def __init__(self, device: _Optional[str] = ..., actor: _Optional[str] = ..., apk: _Optional[str] = ..., open: _Optional[bool] = ..., screenshot: _Optional[bool] = ...) -> None: ...

class InstallAppResponse(_message.Message):
    __slots__ = ("status", "device_id", "package", "version_name", "version_code", "detail", "launch_status", "foreground_package", "next_action", "evidence_ids", "install_accepted", "observed_version_name", "observed_version_code", "package_readback_status", "observed_package", "outcome")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_FIELD_NUMBER: _ClassVar[int]
    VERSION_NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_CODE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    LAUNCH_STATUS_FIELD_NUMBER: _ClassVar[int]
    FOREGROUND_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_IDS_FIELD_NUMBER: _ClassVar[int]
    INSTALL_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_VERSION_NAME_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_VERSION_CODE_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_READBACK_STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    status: str
    device_id: str
    package: str
    version_name: str
    version_code: int
    detail: str
    launch_status: str
    foreground_package: str
    next_action: str
    evidence_ids: _containers.RepeatedScalarFieldContainer[str]
    install_accepted: bool
    observed_version_name: str
    observed_version_code: int
    package_readback_status: str
    observed_package: str
    outcome: _operation_outcome_pb2.OperationOutcome
    def __init__(self, status: _Optional[str] = ..., device_id: _Optional[str] = ..., package: _Optional[str] = ..., version_name: _Optional[str] = ..., version_code: _Optional[int] = ..., detail: _Optional[str] = ..., launch_status: _Optional[str] = ..., foreground_package: _Optional[str] = ..., next_action: _Optional[str] = ..., evidence_ids: _Optional[_Iterable[str]] = ..., install_accepted: _Optional[bool] = ..., observed_version_name: _Optional[str] = ..., observed_version_code: _Optional[int] = ..., package_readback_status: _Optional[str] = ..., observed_package: _Optional[str] = ..., outcome: _Optional[_Union[_operation_outcome_pb2.OperationOutcome, _Mapping]] = ...) -> None: ...

class Device(_message.Message):
    __slots__ = ("id", "name", "kind", "strategy_id", "status", "health_reason", "host_node_id", "capabilities", "observed_at", "serial", "model", "os_version", "transport", "health", "first_seen_at", "last_seen_at", "transports", "identity_key", "identity_reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    HEALTH_REASON_FIELD_NUMBER: _ClassVar[int]
    HOST_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    SERIAL_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    OS_VERSION_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    FIRST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    TRANSPORTS_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_KEY_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: str
    strategy_id: str
    status: str
    health_reason: str
    host_node_id: str
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilitySnapshot]
    observed_at: _timestamp_pb2.Timestamp
    serial: str
    model: str
    os_version: str
    transport: str
    health: str
    first_seen_at: str
    last_seen_at: str
    transports: _containers.RepeatedCompositeFieldContainer[TransportProfile]
    identity_key: str
    identity_reason: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., strategy_id: _Optional[str] = ..., status: _Optional[str] = ..., health_reason: _Optional[str] = ..., host_node_id: _Optional[str] = ..., capabilities: _Optional[_Iterable[_Union[CapabilitySnapshot, _Mapping]]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., serial: _Optional[str] = ..., model: _Optional[str] = ..., os_version: _Optional[str] = ..., transport: _Optional[str] = ..., health: _Optional[str] = ..., first_seen_at: _Optional[str] = ..., last_seen_at: _Optional[str] = ..., transports: _Optional[_Iterable[_Union[TransportProfile, _Mapping]]] = ..., identity_key: _Optional[str] = ..., identity_reason: _Optional[str] = ...) -> None: ...

class CapabilitySnapshot(_message.Message):
    __slots__ = ("name", "status", "prerequisite", "next_action")
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITE_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    name: str
    status: str
    prerequisite: str
    next_action: str
    def __init__(self, name: _Optional[str] = ..., status: _Optional[str] = ..., prerequisite: _Optional[str] = ..., next_action: _Optional[str] = ...) -> None: ...

class TransportProfile(_message.Message):
    __slots__ = ("strategy_id", "name", "role", "endpoint", "health", "health_reason", "capabilities", "operations", "endpoints")
    STRATEGY_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    ENDPOINT_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    HEALTH_REASON_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    ENDPOINTS_FIELD_NUMBER: _ClassVar[int]
    strategy_id: str
    name: str
    role: str
    endpoint: str
    health: str
    health_reason: str
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilitySnapshot]
    operations: _containers.RepeatedScalarFieldContainer[str]
    endpoints: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, strategy_id: _Optional[str] = ..., name: _Optional[str] = ..., role: _Optional[str] = ..., endpoint: _Optional[str] = ..., health: _Optional[str] = ..., health_reason: _Optional[str] = ..., capabilities: _Optional[_Iterable[_Union[CapabilitySnapshot, _Mapping]]] = ..., operations: _Optional[_Iterable[str]] = ..., endpoints: _Optional[_Iterable[str]] = ...) -> None: ...

class OnboardingRung(_message.Message):
    __slots__ = ("id", "prerequisite", "owner", "status", "next_action")
    ID_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITE_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    id: str
    prerequisite: str
    owner: str
    status: str
    next_action: str
    def __init__(self, id: _Optional[str] = ..., prerequisite: _Optional[str] = ..., owner: _Optional[str] = ..., status: _Optional[str] = ..., next_action: _Optional[str] = ...) -> None: ...

class PlanDeviceRequest(_message.Message):
    __slots__ = ("device", "goal", "expect_foreground", "probe")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    GOAL_FIELD_NUMBER: _ClassVar[int]
    EXPECT_FOREGROUND_FIELD_NUMBER: _ClassVar[int]
    PROBE_FIELD_NUMBER: _ClassVar[int]
    device: str
    goal: str
    expect_foreground: str
    probe: bool
    def __init__(self, device: _Optional[str] = ..., goal: _Optional[str] = ..., expect_foreground: _Optional[str] = ..., probe: _Optional[bool] = ...) -> None: ...

class PlanRoute(_message.Message):
    __slots__ = ("step_kind", "action", "value", "source")
    STEP_KIND_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    step_kind: str
    action: str
    value: _struct_pb2.Value
    source: str
    def __init__(self, step_kind: _Optional[str] = ..., action: _Optional[str] = ..., value: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., source: _Optional[str] = ...) -> None: ...

class PlanCost(_message.Message):
    __slots__ = ("inference_calls",)
    INFERENCE_CALLS_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    inference_calls: int
    def __init__(self, inference_calls: _Optional[int] = ..., **kwargs) -> None: ...

class DevicePlan(_message.Message):
    __slots__ = ("device_id", "goal", "transport", "deterministic", "route", "needs_observation", "cost", "fallback", "notes")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    GOAL_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    DETERMINISTIC_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    NEEDS_OBSERVATION_FIELD_NUMBER: _ClassVar[int]
    COST_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    goal: str
    transport: str
    deterministic: bool
    route: PlanRoute
    needs_observation: _containers.RepeatedScalarFieldContainer[str]
    cost: PlanCost
    fallback: PlanCost
    notes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, device_id: _Optional[str] = ..., goal: _Optional[str] = ..., transport: _Optional[str] = ..., deterministic: _Optional[bool] = ..., route: _Optional[_Union[PlanRoute, _Mapping]] = ..., needs_observation: _Optional[_Iterable[str]] = ..., cost: _Optional[_Union[PlanCost, _Mapping]] = ..., fallback: _Optional[_Union[PlanCost, _Mapping]] = ..., notes: _Optional[_Iterable[str]] = ...) -> None: ...

class RunDeviceRequest(_message.Message):
    __slots__ = ("device", "actor", "goal", "expect_foreground", "probe", "dry_run")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    GOAL_FIELD_NUMBER: _ClassVar[int]
    EXPECT_FOREGROUND_FIELD_NUMBER: _ClassVar[int]
    PROBE_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    device: str
    actor: str
    goal: str
    expect_foreground: str
    probe: bool
    dry_run: bool
    def __init__(self, device: _Optional[str] = ..., actor: _Optional[str] = ..., goal: _Optional[str] = ..., expect_foreground: _Optional[str] = ..., probe: _Optional[bool] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class RunDeviceResponse(_message.Message):
    __slots__ = ("plan", "executed", "reason", "run")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    EXECUTED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    plan: DevicePlan
    executed: bool
    reason: str
    run: _struct_pb2.Struct
    def __init__(self, plan: _Optional[_Union[DevicePlan, _Mapping]] = ..., executed: _Optional[bool] = ..., reason: _Optional[str] = ..., run: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class SurfaceDeviceRequest(_message.Message):
    __slots__ = ("device", "state")
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    device: str
    state: bool
    def __init__(self, device: _Optional[str] = ..., state: _Optional[bool] = ...) -> None: ...

class SurfaceDeviceResponse(_message.Message):
    __slots__ = ("surface",)
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    surface: _struct_pb2.Struct
    def __init__(self, surface: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...
