import datetime

from browser_automation_studio.v1.actions import action_pb2 as _action_pb2
from browser_automation_studio.v1.workflows import definition_pb2 as _definition_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class OpenSessionRequest(_message.Message):
    __slots__ = ("permission_ref", "consent_receipt", "tab_id", "backend", "start_url", "reuse_mode", "viewport_width", "viewport_height", "audio_mode", "audio_playback_pause_ms")
    PERMISSION_REF_FIELD_NUMBER: _ClassVar[int]
    CONSENT_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    TAB_ID_FIELD_NUMBER: _ClassVar[int]
    BACKEND_FIELD_NUMBER: _ClassVar[int]
    START_URL_FIELD_NUMBER: _ClassVar[int]
    REUSE_MODE_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    AUDIO_MODE_FIELD_NUMBER: _ClassVar[int]
    AUDIO_PLAYBACK_PAUSE_MS_FIELD_NUMBER: _ClassVar[int]
    permission_ref: str
    consent_receipt: str
    tab_id: str
    backend: str
    start_url: str
    reuse_mode: str
    viewport_width: int
    viewport_height: int
    audio_mode: str
    audio_playback_pause_ms: int
    def __init__(self, permission_ref: _Optional[str] = ..., consent_receipt: _Optional[str] = ..., tab_id: _Optional[str] = ..., backend: _Optional[str] = ..., start_url: _Optional[str] = ..., reuse_mode: _Optional[str] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ..., audio_mode: _Optional[str] = ..., audio_playback_pause_ms: _Optional[int] = ...) -> None: ...

class OpenSessionResponse(_message.Message):
    __slots__ = ("session_id", "permission_ref", "mode", "role", "capabilities", "pairing_code", "pairing_expires", "audio_device_enumerated", "audio_device_label", "audio_sample_rate", "audio_channel_count", "identity_profile", "actual_viewport", "identity_evidence")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_REF_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    PAIRING_CODE_FIELD_NUMBER: _ClassVar[int]
    PAIRING_EXPIRES_FIELD_NUMBER: _ClassVar[int]
    AUDIO_DEVICE_ENUMERATED_FIELD_NUMBER: _ClassVar[int]
    AUDIO_DEVICE_LABEL_FIELD_NUMBER: _ClassVar[int]
    AUDIO_SAMPLE_RATE_FIELD_NUMBER: _ClassVar[int]
    AUDIO_CHANNEL_COUNT_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_PROFILE_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_VIEWPORT_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    permission_ref: str
    mode: str
    role: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    pairing_code: str
    pairing_expires: _timestamp_pb2.Timestamp
    audio_device_enumerated: bool
    audio_device_label: str
    audio_sample_rate: int
    audio_channel_count: int
    identity_profile: BrowserIdentityProfile
    actual_viewport: ObservedViewport
    identity_evidence: EffectiveIdentityEvidence
    def __init__(self, session_id: _Optional[str] = ..., permission_ref: _Optional[str] = ..., mode: _Optional[str] = ..., role: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., pairing_code: _Optional[str] = ..., pairing_expires: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., audio_device_enumerated: _Optional[bool] = ..., audio_device_label: _Optional[str] = ..., audio_sample_rate: _Optional[int] = ..., audio_channel_count: _Optional[int] = ..., identity_profile: _Optional[_Union[BrowserIdentityProfile, _Mapping]] = ..., actual_viewport: _Optional[_Union[ObservedViewport, _Mapping]] = ..., identity_evidence: _Optional[_Union[EffectiveIdentityEvidence, _Mapping]] = ...) -> None: ...

class IdentityDimensionEvidence(_message.Message):
    __slots__ = ("configured", "observed", "effective", "status", "source", "reason")
    CONFIGURED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    configured: _struct_pb2.Value
    observed: _struct_pb2.Value
    effective: _struct_pb2.Value
    status: str
    source: str
    reason: str
    def __init__(self, configured: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., observed: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., effective: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., status: _Optional[str] = ..., source: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class EffectiveIdentityEvidence(_message.Message):
    __slots__ = ("engine", "engine_version", "engine_source", "user_agent", "locale", "timezone", "color_scheme", "device_scale_factor", "viewport")
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    ENGINE_VERSION_FIELD_NUMBER: _ClassVar[int]
    ENGINE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    USER_AGENT_FIELD_NUMBER: _ClassVar[int]
    LOCALE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    COLOR_SCHEME_FIELD_NUMBER: _ClassVar[int]
    DEVICE_SCALE_FACTOR_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_FIELD_NUMBER: _ClassVar[int]
    engine: str
    engine_version: str
    engine_source: str
    user_agent: IdentityDimensionEvidence
    locale: IdentityDimensionEvidence
    timezone: IdentityDimensionEvidence
    color_scheme: IdentityDimensionEvidence
    device_scale_factor: IdentityDimensionEvidence
    viewport: IdentityDimensionEvidence
    def __init__(self, engine: _Optional[str] = ..., engine_version: _Optional[str] = ..., engine_source: _Optional[str] = ..., user_agent: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ..., locale: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ..., timezone: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ..., color_scheme: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ..., device_scale_factor: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ..., viewport: _Optional[_Union[IdentityDimensionEvidence, _Mapping]] = ...) -> None: ...

class BrowserIdentityProfile(_message.Message):
    __slots__ = ("preset", "viewport_width", "viewport_height", "device_scale_factor", "locale", "timezone_id", "color_scheme")
    PRESET_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    DEVICE_SCALE_FACTOR_FIELD_NUMBER: _ClassVar[int]
    LOCALE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_ID_FIELD_NUMBER: _ClassVar[int]
    COLOR_SCHEME_FIELD_NUMBER: _ClassVar[int]
    preset: str
    viewport_width: int
    viewport_height: int
    device_scale_factor: float
    locale: str
    timezone_id: str
    color_scheme: str
    def __init__(self, preset: _Optional[str] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ..., device_scale_factor: _Optional[float] = ..., locale: _Optional[str] = ..., timezone_id: _Optional[str] = ..., color_scheme: _Optional[str] = ...) -> None: ...

class ObservedViewport(_message.Message):
    __slots__ = ("width", "height", "source", "reason")
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    width: int
    height: int
    source: str
    reason: str
    def __init__(self, width: _Optional[int] = ..., height: _Optional[int] = ..., source: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class ObserveRequest(_message.Message):
    __slots__ = ("session_id", "page_id")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PAGE_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    page_id: str
    def __init__(self, session_id: _Optional[str] = ..., page_id: _Optional[str] = ...) -> None: ...

class ObserveResponse(_message.Message):
    __slots__ = ("session_id", "observed_at", "url", "title", "text", "screenshot_data", "screenshot_media_type", "screenshot_width", "screenshot_height", "screenshot_captured_at")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_DATA_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    observed_at: _timestamp_pb2.Timestamp
    url: str
    title: str
    text: str
    screenshot_data: str
    screenshot_media_type: str
    screenshot_width: int
    screenshot_height: int
    screenshot_captured_at: _timestamp_pb2.Timestamp
    def __init__(self, session_id: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., url: _Optional[str] = ..., title: _Optional[str] = ..., text: _Optional[str] = ..., screenshot_data: _Optional[str] = ..., screenshot_media_type: _Optional[str] = ..., screenshot_width: _Optional[int] = ..., screenshot_height: _Optional[int] = ..., screenshot_captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ActRequest(_message.Message):
    __slots__ = ("session_id", "instruction_index", "node_id", "action", "target_url", "approval_receipt")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_INDEX_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    TARGET_URL_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    instruction_index: int
    node_id: str
    action: _action_pb2.ActionDefinition
    target_url: str
    approval_receipt: str
    def __init__(self, session_id: _Optional[str] = ..., instruction_index: _Optional[int] = ..., node_id: _Optional[str] = ..., action: _Optional[_Union[_action_pb2.ActionDefinition, _Mapping]] = ..., target_url: _Optional[str] = ..., approval_receipt: _Optional[str] = ...) -> None: ...

class ActResponse(_message.Message):
    __slots__ = ("session_id", "success", "step_type", "failure_class", "failure_detail")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    STEP_TYPE_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_DETAIL_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    success: bool
    step_type: str
    failure_class: str
    failure_detail: str
    def __init__(self, session_id: _Optional[str] = ..., success: _Optional[bool] = ..., step_type: _Optional[str] = ..., failure_class: _Optional[str] = ..., failure_detail: _Optional[str] = ...) -> None: ...

class AttachSessionRequest(_message.Message):
    __slots__ = ("session_id", "permission_ref", "tab_id", "consent_receipt", "approval_receipt")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_REF_FIELD_NUMBER: _ClassVar[int]
    TAB_ID_FIELD_NUMBER: _ClassVar[int]
    CONSENT_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    permission_ref: str
    tab_id: str
    consent_receipt: str
    approval_receipt: str
    def __init__(self, session_id: _Optional[str] = ..., permission_ref: _Optional[str] = ..., tab_id: _Optional[str] = ..., consent_receipt: _Optional[str] = ..., approval_receipt: _Optional[str] = ...) -> None: ...

class AttachSessionResponse(_message.Message):
    __slots__ = ("session_id", "permission_ref", "mode", "role", "capabilities", "pairing_code", "pairing_expires")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_REF_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    PAIRING_CODE_FIELD_NUMBER: _ClassVar[int]
    PAIRING_EXPIRES_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    permission_ref: str
    mode: str
    role: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    pairing_code: str
    pairing_expires: _timestamp_pb2.Timestamp
    def __init__(self, session_id: _Optional[str] = ..., permission_ref: _Optional[str] = ..., mode: _Optional[str] = ..., role: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., pairing_code: _Optional[str] = ..., pairing_expires: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RunTaskRequest(_message.Message):
    __slots__ = ("session_id", "instructions")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    instructions: _containers.RepeatedCompositeFieldContainer[RunTaskInstruction]
    def __init__(self, session_id: _Optional[str] = ..., instructions: _Optional[_Iterable[_Union[RunTaskInstruction, _Mapping]]] = ...) -> None: ...

class RunTaskInstruction(_message.Message):
    __slots__ = ("instruction_index", "node_id", "action", "target_url", "approval_receipt")
    INSTRUCTION_INDEX_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    TARGET_URL_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    instruction_index: int
    node_id: str
    action: _action_pb2.ActionDefinition
    target_url: str
    approval_receipt: str
    def __init__(self, instruction_index: _Optional[int] = ..., node_id: _Optional[str] = ..., action: _Optional[_Union[_action_pb2.ActionDefinition, _Mapping]] = ..., target_url: _Optional[str] = ..., approval_receipt: _Optional[str] = ...) -> None: ...

class RunTaskActionResult(_message.Message):
    __slots__ = ("instruction_index", "success", "step_type", "failure_class")
    INSTRUCTION_INDEX_FIELD_NUMBER: _ClassVar[int]
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    STEP_TYPE_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    instruction_index: int
    success: bool
    step_type: str
    failure_class: str
    def __init__(self, instruction_index: _Optional[int] = ..., success: _Optional[bool] = ..., step_type: _Optional[str] = ..., failure_class: _Optional[str] = ...) -> None: ...

class RunTaskResponse(_message.Message):
    __slots__ = ("session_id", "completed", "results")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    completed: bool
    results: _containers.RepeatedCompositeFieldContainer[RunTaskActionResult]
    def __init__(self, session_id: _Optional[str] = ..., completed: _Optional[bool] = ..., results: _Optional[_Iterable[_Union[RunTaskActionResult, _Mapping]]] = ...) -> None: ...

class ReadTraceRequest(_message.Message):
    __slots__ = ("session_id",)
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    def __init__(self, session_id: _Optional[str] = ...) -> None: ...

class TraceEvent(_message.Message):
    __slots__ = ("sequence", "kind", "occurred_at", "url", "title", "instruction", "action_succeeded", "parameters", "unpromotable_reason", "permission_class", "effect_class", "target_origin")
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    ACTION_SUCCEEDED_FIELD_NUMBER: _ClassVar[int]
    PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    UNPROMOTABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_CLASS_FIELD_NUMBER: _ClassVar[int]
    EFFECT_CLASS_FIELD_NUMBER: _ClassVar[int]
    TARGET_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    sequence: int
    kind: str
    occurred_at: _timestamp_pb2.Timestamp
    url: str
    title: str
    instruction: _action_pb2.ActionDefinition
    action_succeeded: bool
    parameters: _containers.RepeatedCompositeFieldContainer[TraceParameter]
    unpromotable_reason: str
    permission_class: str
    effect_class: str
    target_origin: str
    def __init__(self, sequence: _Optional[int] = ..., kind: _Optional[str] = ..., occurred_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., url: _Optional[str] = ..., title: _Optional[str] = ..., instruction: _Optional[_Union[_action_pb2.ActionDefinition, _Mapping]] = ..., action_succeeded: _Optional[bool] = ..., parameters: _Optional[_Iterable[_Union[TraceParameter, _Mapping]]] = ..., unpromotable_reason: _Optional[str] = ..., permission_class: _Optional[str] = ..., effect_class: _Optional[str] = ..., target_origin: _Optional[str] = ...) -> None: ...

class TraceParameter(_message.Message):
    __slots__ = ("name", "kind")
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    name: str
    kind: str
    def __init__(self, name: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class ReadTraceResponse(_message.Message):
    __slots__ = ("trace_id", "session_id", "permission_ref", "events")
    TRACE_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_REF_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    trace_id: str
    session_id: str
    permission_ref: str
    events: _containers.RepeatedCompositeFieldContainer[TraceEvent]
    def __init__(self, trace_id: _Optional[str] = ..., session_id: _Optional[str] = ..., permission_ref: _Optional[str] = ..., events: _Optional[_Iterable[_Union[TraceEvent, _Mapping]]] = ...) -> None: ...

class PromoteTraceRequest(_message.Message):
    __slots__ = ("session_id", "name", "description", "assertions", "project_id")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ASSERTIONS_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    name: str
    description: str
    assertions: _containers.RepeatedCompositeFieldContainer[_action_pb2.ActionDefinition]
    project_id: str
    def __init__(self, session_id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., assertions: _Optional[_Iterable[_Union[_action_pb2.ActionDefinition, _Mapping]]] = ..., project_id: _Optional[str] = ...) -> None: ...

class DraftTraceRequest(_message.Message):
    __slots__ = ("session_id", "name", "description", "assertions")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ASSERTIONS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    name: str
    description: str
    assertions: _containers.RepeatedCompositeFieldContainer[_action_pb2.ActionDefinition]
    def __init__(self, session_id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., assertions: _Optional[_Iterable[_Union[_action_pb2.ActionDefinition, _Mapping]]] = ...) -> None: ...

class DraftTraceResponse(_message.Message):
    __slots__ = ("trace_id", "session_id", "definition", "required_parameters", "action_count", "draft_digest")
    TRACE_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    ACTION_COUNT_FIELD_NUMBER: _ClassVar[int]
    DRAFT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    trace_id: str
    session_id: str
    definition: _definition_pb2.WorkflowDefinitionV2
    required_parameters: _containers.RepeatedCompositeFieldContainer[TraceParameter]
    action_count: int
    draft_digest: str
    def __init__(self, trace_id: _Optional[str] = ..., session_id: _Optional[str] = ..., definition: _Optional[_Union[_definition_pb2.WorkflowDefinitionV2, _Mapping]] = ..., required_parameters: _Optional[_Iterable[_Union[TraceParameter, _Mapping]]] = ..., action_count: _Optional[int] = ..., draft_digest: _Optional[str] = ...) -> None: ...

class PromoteTraceResponse(_message.Message):
    __slots__ = ("trace_id", "session_id", "definition", "required_parameters", "action_count", "workflow_id", "workflow_version")
    TRACE_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    ACTION_COUNT_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_VERSION_FIELD_NUMBER: _ClassVar[int]
    trace_id: str
    session_id: str
    definition: _definition_pb2.WorkflowDefinitionV2
    required_parameters: _containers.RepeatedCompositeFieldContainer[TraceParameter]
    action_count: int
    workflow_id: str
    workflow_version: int
    def __init__(self, trace_id: _Optional[str] = ..., session_id: _Optional[str] = ..., definition: _Optional[_Union[_definition_pb2.WorkflowDefinitionV2, _Mapping]] = ..., required_parameters: _Optional[_Iterable[_Union[TraceParameter, _Mapping]]] = ..., action_count: _Optional[int] = ..., workflow_id: _Optional[str] = ..., workflow_version: _Optional[int] = ...) -> None: ...

class ReplayWorkflowRequest(_message.Message):
    __slots__ = ("session_id", "workflow_id", "parameters", "workflow_version")
    class ParametersEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_VERSION_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    workflow_id: str
    parameters: _containers.ScalarMap[str, str]
    workflow_version: int
    def __init__(self, session_id: _Optional[str] = ..., workflow_id: _Optional[str] = ..., parameters: _Optional[_Mapping[str, str]] = ..., workflow_version: _Optional[int] = ...) -> None: ...

class ReplayWorkflowResponse(_message.Message):
    __slots__ = ("session_id", "workflow_id", "workflow_version", "completed", "results")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_ID_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_VERSION_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    workflow_id: str
    workflow_version: int
    completed: bool
    results: _containers.RepeatedCompositeFieldContainer[ReplayWorkflowActionResult]
    def __init__(self, session_id: _Optional[str] = ..., workflow_id: _Optional[str] = ..., workflow_version: _Optional[int] = ..., completed: _Optional[bool] = ..., results: _Optional[_Iterable[_Union[ReplayWorkflowActionResult, _Mapping]]] = ...) -> None: ...

class ReplayWorkflowActionResult(_message.Message):
    __slots__ = ("node_id", "success", "step_type", "failure_class")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    STEP_TYPE_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    success: bool
    step_type: str
    failure_class: str
    def __init__(self, node_id: _Optional[str] = ..., success: _Optional[bool] = ..., step_type: _Optional[str] = ..., failure_class: _Optional[str] = ...) -> None: ...

class CloseSessionRequest(_message.Message):
    __slots__ = ("session_id",)
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    def __init__(self, session_id: _Optional[str] = ...) -> None: ...

class CloseSessionResponse(_message.Message):
    __slots__ = ("closed",)
    CLOSED_FIELD_NUMBER: _ClassVar[int]
    closed: bool
    def __init__(self, closed: _Optional[bool] = ...) -> None: ...
