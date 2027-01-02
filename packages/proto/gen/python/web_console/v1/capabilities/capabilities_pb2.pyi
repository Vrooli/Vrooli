from common.v1 import integrations_pb2 as _integrations_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListHarnessesRequest(_message.Message):
    __slots__ = ("target_id",)
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    def __init__(self, target_id: _Optional[str] = ...) -> None: ...

class HarnessUsageWindow(_message.Message):
    __slots__ = ("id", "window_minutes")
    ID_FIELD_NUMBER: _ClassVar[int]
    WINDOW_MINUTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    window_minutes: int
    def __init__(self, id: _Optional[str] = ..., window_minutes: _Optional[int] = ...) -> None: ...

class HarnessDescriptor(_message.Message):
    __slots__ = ("agent_id", "resource", "display_name", "icon", "usage_windows", "supports_context_limit", "supports_usage_mode", "supports_model_selection", "supports_provider_selection", "sign_in_command")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ICON_FIELD_NUMBER: _ClassVar[int]
    USAGE_WINDOWS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_CONTEXT_LIMIT_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_USAGE_MODE_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_MODEL_SELECTION_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_PROVIDER_SELECTION_FIELD_NUMBER: _ClassVar[int]
    SIGN_IN_COMMAND_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    resource: str
    display_name: str
    icon: str
    usage_windows: _containers.RepeatedCompositeFieldContainer[HarnessUsageWindow]
    supports_context_limit: bool
    supports_usage_mode: bool
    supports_model_selection: bool
    supports_provider_selection: bool
    sign_in_command: str
    def __init__(self, agent_id: _Optional[str] = ..., resource: _Optional[str] = ..., display_name: _Optional[str] = ..., icon: _Optional[str] = ..., usage_windows: _Optional[_Iterable[_Union[HarnessUsageWindow, _Mapping]]] = ..., supports_context_limit: _Optional[bool] = ..., supports_usage_mode: _Optional[bool] = ..., supports_model_selection: _Optional[bool] = ..., supports_provider_selection: _Optional[bool] = ..., sign_in_command: _Optional[str] = ...) -> None: ...

class ListHarnessesResponse(_message.Message):
    __slots__ = ("target_id", "harnesses")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    HARNESSES_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    harnesses: _containers.RepeatedCompositeFieldContainer[HarnessDescriptor]
    def __init__(self, target_id: _Optional[str] = ..., harnesses: _Optional[_Iterable[_Union[HarnessDescriptor, _Mapping]]] = ...) -> None: ...

class AgentUsageRequest(_message.Message):
    __slots__ = ("target_id", "agent_id")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    agent_id: str
    def __init__(self, target_id: _Optional[str] = ..., agent_id: _Optional[str] = ...) -> None: ...

class AgentUsageWindow(_message.Message):
    __slots__ = ("pool", "window_minutes", "used_percent", "resets_at", "observed_at")
    POOL_FIELD_NUMBER: _ClassVar[int]
    WINDOW_MINUTES_FIELD_NUMBER: _ClassVar[int]
    USED_PERCENT_FIELD_NUMBER: _ClassVar[int]
    RESETS_AT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    pool: str
    window_minutes: int
    used_percent: float
    resets_at: str
    observed_at: str
    def __init__(self, pool: _Optional[str] = ..., window_minutes: _Optional[int] = ..., used_percent: _Optional[float] = ..., resets_at: _Optional[str] = ..., observed_at: _Optional[str] = ...) -> None: ...

class AgentUsageResponse(_message.Message):
    __slots__ = ("target_id", "agent_id", "match", "reason", "source", "observed_at", "windows")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    MATCH_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    agent_id: str
    match: str
    reason: str
    source: str
    observed_at: str
    windows: _containers.RepeatedCompositeFieldContainer[AgentUsageWindow]
    def __init__(self, target_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., match: _Optional[str] = ..., reason: _Optional[str] = ..., source: _Optional[str] = ..., observed_at: _Optional[str] = ..., windows: _Optional[_Iterable[_Union[AgentUsageWindow, _Mapping]]] = ...) -> None: ...

class AgentUpdateRequest(_message.Message):
    __slots__ = ("target_id", "agent_id")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    agent_id: str
    def __init__(self, target_id: _Optional[str] = ..., agent_id: _Optional[str] = ...) -> None: ...

class AgentUpdateResponse(_message.Message):
    __slots__ = ("target_id", "agent_id", "resource", "installed", "pinned", "latest", "status", "checked_at", "source_kind", "source_id", "probe_verified", "note", "state", "primary_action", "operator_command", "reason", "checks", "install_kind", "rollback_version", "newer_than_reviewed", "install_state", "sign_in_state", "update_state")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    LATEST_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROBE_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_ACTION_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_COMMAND_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    INSTALL_KIND_FIELD_NUMBER: _ClassVar[int]
    ROLLBACK_VERSION_FIELD_NUMBER: _ClassVar[int]
    NEWER_THAN_REVIEWED_FIELD_NUMBER: _ClassVar[int]
    INSTALL_STATE_FIELD_NUMBER: _ClassVar[int]
    SIGN_IN_STATE_FIELD_NUMBER: _ClassVar[int]
    UPDATE_STATE_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    agent_id: str
    resource: str
    installed: str
    pinned: str
    latest: str
    status: str
    checked_at: str
    source_kind: str
    source_id: str
    probe_verified: bool
    note: str
    state: str
    primary_action: str
    operator_command: str
    reason: str
    checks: _containers.RepeatedCompositeFieldContainer[AgentUpdateCheck]
    install_kind: str
    rollback_version: str
    newer_than_reviewed: bool
    install_state: str
    sign_in_state: str
    update_state: str
    def __init__(self, target_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., resource: _Optional[str] = ..., installed: _Optional[str] = ..., pinned: _Optional[str] = ..., latest: _Optional[str] = ..., status: _Optional[str] = ..., checked_at: _Optional[str] = ..., source_kind: _Optional[str] = ..., source_id: _Optional[str] = ..., probe_verified: _Optional[bool] = ..., note: _Optional[str] = ..., state: _Optional[str] = ..., primary_action: _Optional[str] = ..., operator_command: _Optional[str] = ..., reason: _Optional[str] = ..., checks: _Optional[_Iterable[_Union[AgentUpdateCheck, _Mapping]]] = ..., install_kind: _Optional[str] = ..., rollback_version: _Optional[str] = ..., newer_than_reviewed: _Optional[bool] = ..., install_state: _Optional[str] = ..., sign_in_state: _Optional[str] = ..., update_state: _Optional[str] = ...) -> None: ...

class AgentUpdateCheck(_message.Message):
    __slots__ = ("id", "passed", "message")
    ID_FIELD_NUMBER: _ClassVar[int]
    PASSED_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    passed: bool
    message: str
    def __init__(self, id: _Optional[str] = ..., passed: _Optional[bool] = ..., message: _Optional[str] = ...) -> None: ...

class RunAgentUpdateActionRequest(_message.Message):
    __slots__ = ("target_id", "agent_id", "action", "cleanup_plan_id", "idempotency_key")
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    CLEANUP_PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target_id: str
    agent_id: str
    action: str
    cleanup_plan_id: str
    idempotency_key: str
    def __init__(self, target_id: _Optional[str] = ..., agent_id: _Optional[str] = ..., action: _Optional[str] = ..., cleanup_plan_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class RunAgentUpdateActionResponse(_message.Message):
    __slots__ = ("success", "message", "update", "operation_id", "cleanup_plan")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    UPDATE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    CLEANUP_PLAN_FIELD_NUMBER: _ClassVar[int]
    success: bool
    message: str
    update: AgentUpdateResponse
    operation_id: str
    cleanup_plan: HarnessCleanupPlan
    def __init__(self, success: _Optional[bool] = ..., message: _Optional[str] = ..., update: _Optional[_Union[AgentUpdateResponse, _Mapping]] = ..., operation_id: _Optional[str] = ..., cleanup_plan: _Optional[_Union[HarnessCleanupPlan, _Mapping]] = ...) -> None: ...

class CapabilityState(_message.Message):
    __slots__ = ("id", "name", "description", "dependency_kind", "dependency_slug", "features", "status", "message", "checked_at", "reason_code", "action_kind", "action_label", "operator_command", "feature_status", "feature_reason", "feature_operator_command", "provider_status", "provider_features", "uses", "installation")
    class FeatureStatusEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class FeatureReasonEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class FeatureOperatorCommandEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class ProviderStatusEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class ProviderFeaturesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCY_KIND_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCY_SLUG_FIELD_NUMBER: _ClassVar[int]
    FEATURES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    ACTION_KIND_FIELD_NUMBER: _ClassVar[int]
    ACTION_LABEL_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_COMMAND_FIELD_NUMBER: _ClassVar[int]
    FEATURE_STATUS_FIELD_NUMBER: _ClassVar[int]
    FEATURE_REASON_FIELD_NUMBER: _ClassVar[int]
    FEATURE_OPERATOR_COMMAND_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_STATUS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FEATURES_FIELD_NUMBER: _ClassVar[int]
    USES_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    dependency_kind: str
    dependency_slug: str
    features: _containers.RepeatedScalarFieldContainer[str]
    status: str
    message: str
    checked_at: str
    reason_code: str
    action_kind: str
    action_label: str
    operator_command: str
    feature_status: _containers.ScalarMap[str, str]
    feature_reason: _containers.ScalarMap[str, str]
    feature_operator_command: _containers.ScalarMap[str, str]
    provider_status: _containers.ScalarMap[str, str]
    provider_features: _containers.ScalarMap[str, str]
    uses: _containers.RepeatedCompositeFieldContainer[_integrations_pb2.IntegrationUse]
    installation: _integrations_pb2.LocalInstallation
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., dependency_kind: _Optional[str] = ..., dependency_slug: _Optional[str] = ..., features: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ..., message: _Optional[str] = ..., checked_at: _Optional[str] = ..., reason_code: _Optional[str] = ..., action_kind: _Optional[str] = ..., action_label: _Optional[str] = ..., operator_command: _Optional[str] = ..., feature_status: _Optional[_Mapping[str, str]] = ..., feature_reason: _Optional[_Mapping[str, str]] = ..., feature_operator_command: _Optional[_Mapping[str, str]] = ..., provider_status: _Optional[_Mapping[str, str]] = ..., provider_features: _Optional[_Mapping[str, str]] = ..., uses: _Optional[_Iterable[_Union[_integrations_pb2.IntegrationUse, _Mapping]]] = ..., installation: _Optional[_Union[_integrations_pb2.LocalInstallation, _Mapping]] = ...) -> None: ...

class BackendOption(_message.Message):
    __slots__ = ("id", "display_name", "description", "survives_restart", "available", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SURVIVES_RESTART_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    display_name: str
    description: str
    survives_restart: bool
    available: bool
    reason: str
    def __init__(self, id: _Optional[str] = ..., display_name: _Optional[str] = ..., description: _Optional[str] = ..., survives_restart: _Optional[bool] = ..., available: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class GetRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetResponse(_message.Message):
    __slots__ = ("capabilities", "timestamp", "session_backends", "default_backend")
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    SESSION_BACKENDS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_BACKEND_FIELD_NUMBER: _ClassVar[int]
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilityState]
    timestamp: str
    session_backends: _containers.RepeatedCompositeFieldContainer[BackendOption]
    default_backend: str
    def __init__(self, capabilities: _Optional[_Iterable[_Union[CapabilityState, _Mapping]]] = ..., timestamp: _Optional[str] = ..., session_backends: _Optional[_Iterable[_Union[BackendOption, _Mapping]]] = ..., default_backend: _Optional[str] = ...) -> None: ...

class LivenessRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class LivenessResponse(_message.Message):
    __slots__ = ("capabilities", "timestamp")
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilityState]
    timestamp: str
    def __init__(self, capabilities: _Optional[_Iterable[_Union[CapabilityState, _Mapping]]] = ..., timestamp: _Optional[str] = ...) -> None: ...

class RunActionRequest(_message.Message):
    __slots__ = ("capability_id", "action_kind", "target_id")
    CAPABILITY_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_KIND_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    capability_id: str
    action_kind: str
    target_id: str
    def __init__(self, capability_id: _Optional[str] = ..., action_kind: _Optional[str] = ..., target_id: _Optional[str] = ...) -> None: ...

class RunActionResponse(_message.Message):
    __slots__ = ("success", "status", "message", "capability_id", "action_kind", "capabilities", "timestamp", "operation_id")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_KIND_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    success: bool
    status: str
    message: str
    capability_id: str
    action_kind: str
    capabilities: _containers.RepeatedCompositeFieldContainer[CapabilityState]
    timestamp: str
    operation_id: str
    def __init__(self, success: _Optional[bool] = ..., status: _Optional[str] = ..., message: _Optional[str] = ..., capability_id: _Optional[str] = ..., action_kind: _Optional[str] = ..., capabilities: _Optional[_Iterable[_Union[CapabilityState, _Mapping]]] = ..., timestamp: _Optional[str] = ..., operation_id: _Optional[str] = ...) -> None: ...

class HarnessCleanupPlan(_message.Message):
    __slots__ = ("id", "remove", "preserved")
    ID_FIELD_NUMBER: _ClassVar[int]
    REMOVE_FIELD_NUMBER: _ClassVar[int]
    PRESERVED_FIELD_NUMBER: _ClassVar[int]
    id: str
    remove: _containers.RepeatedScalarFieldContainer[str]
    preserved: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., remove: _Optional[_Iterable[str]] = ..., preserved: _Optional[_Iterable[str]] = ...) -> None: ...
