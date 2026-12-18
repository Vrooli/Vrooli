from ai_gateway.v1.shared import gateway_pb2 as _gateway_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class MediaExecutionStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MEDIA_EXECUTION_STATUS_UNSPECIFIED: _ClassVar[MediaExecutionStatus]
    MEDIA_EXECUTION_STATUS_QUEUED: _ClassVar[MediaExecutionStatus]
    MEDIA_EXECUTION_STATUS_RUNNING: _ClassVar[MediaExecutionStatus]
    MEDIA_EXECUTION_STATUS_SUCCEEDED: _ClassVar[MediaExecutionStatus]
    MEDIA_EXECUTION_STATUS_FAILED: _ClassVar[MediaExecutionStatus]
    MEDIA_EXECUTION_STATUS_CANCELLED: _ClassVar[MediaExecutionStatus]
MEDIA_EXECUTION_STATUS_UNSPECIFIED: MediaExecutionStatus
MEDIA_EXECUTION_STATUS_QUEUED: MediaExecutionStatus
MEDIA_EXECUTION_STATUS_RUNNING: MediaExecutionStatus
MEDIA_EXECUTION_STATUS_SUCCEEDED: MediaExecutionStatus
MEDIA_EXECUTION_STATUS_FAILED: MediaExecutionStatus
MEDIA_EXECUTION_STATUS_CANCELLED: MediaExecutionStatus

class RouteCandidate(_message.Message):
    __slots__ = ("provider", "role", "locality", "selected", "reasons", "fallback_eligible", "breaker_state", "half_open_probe", "rejection_reason", "capacity_verdict")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    BREAKER_STATE_FIELD_NUMBER: _ClassVar[int]
    HALF_OPEN_PROBE_FIELD_NUMBER: _ClassVar[int]
    REJECTION_REASON_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_VERDICT_FIELD_NUMBER: _ClassVar[int]
    provider: str
    role: str
    locality: str
    selected: bool
    reasons: _containers.RepeatedScalarFieldContainer[str]
    fallback_eligible: bool
    breaker_state: str
    half_open_probe: bool
    rejection_reason: str
    capacity_verdict: str
    def __init__(self, provider: _Optional[str] = ..., role: _Optional[str] = ..., locality: _Optional[str] = ..., selected: _Optional[bool] = ..., reasons: _Optional[_Iterable[str]] = ..., fallback_eligible: _Optional[bool] = ..., breaker_state: _Optional[str] = ..., half_open_probe: _Optional[bool] = ..., rejection_reason: _Optional[str] = ..., capacity_verdict: _Optional[str] = ...) -> None: ...

class PreviewRouteRequest(_message.Message):
    __slots__ = ("request",)
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    request: _gateway_pb2.GatewayRequest
    def __init__(self, request: _Optional[_Union[_gateway_pb2.GatewayRequest, _Mapping]] = ...) -> None: ...

class PreviewRouteResponse(_message.Message):
    __slots__ = ("valid", "issues", "candidates", "selected_provider", "policy_reasons", "fallback_allowed", "route_plan_id")
    VALID_FIELD_NUMBER: _ClassVar[int]
    ISSUES_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    SELECTED_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    POLICY_REASONS_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    ROUTE_PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    issues: _containers.RepeatedCompositeFieldContainer[_gateway_pb2.ValidationIssue]
    candidates: _containers.RepeatedCompositeFieldContainer[RouteCandidate]
    selected_provider: str
    policy_reasons: _containers.RepeatedScalarFieldContainer[str]
    fallback_allowed: bool
    route_plan_id: str
    def __init__(self, valid: _Optional[bool] = ..., issues: _Optional[_Iterable[_Union[_gateway_pb2.ValidationIssue, _Mapping]]] = ..., candidates: _Optional[_Iterable[_Union[RouteCandidate, _Mapping]]] = ..., selected_provider: _Optional[str] = ..., policy_reasons: _Optional[_Iterable[str]] = ..., fallback_allowed: _Optional[bool] = ..., route_plan_id: _Optional[str] = ...) -> None: ...

class ExecuteRouteRequest(_message.Message):
    __slots__ = ("request", "input_text")
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    INPUT_TEXT_FIELD_NUMBER: _ClassVar[int]
    request: _gateway_pb2.GatewayRequest
    input_text: str
    def __init__(self, request: _Optional[_Union[_gateway_pb2.GatewayRequest, _Mapping]] = ..., input_text: _Optional[str] = ...) -> None: ...

class RouteEvidence(_message.Message):
    __slots__ = ("event_id", "request_id", "scenario", "operation", "role", "profile", "privacy_class", "selected_provider", "selected_locality", "status", "policy_reasons", "failure_reasons", "fallback_used", "prompt_redacted", "response_redacted", "latency_ms", "created_at", "breaker_state", "failure_class", "rejection_reason", "capacity_verdict", "capacity_claim_id", "capacity_required_bytes", "capacity_granted_bytes", "capacity_reclaim_required", "input_tokens", "output_tokens", "cost_estimate", "selected_model", "image_count", "attachment_bytes", "attachment_sha256", "attachments_redacted", "attachment_dimensions", "sampling_temperature", "sampling_temperature_support", "privacy_provenance", "task_role", "selected_resource_role", "preparation_duration_ns", "route_plan_duration_ns", "role_resolution_duration_ns", "eligibility_duration_ns", "capacity_admission_duration_ns", "provider_execution_duration_ns", "provider_runtime_duration_ns", "provider_admission_wait_ns", "total_duration_ns", "overhead_duration_ns", "caller", "resource_attempts", "selected_artifact_id", "selected_artifact_revision", "selected_artifact_digest_kind", "selected_artifact_digest")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    SELECTED_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SELECTED_LOCALITY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    POLICY_REASONS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASONS_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_USED_FIELD_NUMBER: _ClassVar[int]
    PROMPT_REDACTED_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_REDACTED_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    BREAKER_STATE_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    REJECTION_REASON_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_VERDICT_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_REQUIRED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_GRANTED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_RECLAIM_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    COST_ESTIMATE_FIELD_NUMBER: _ClassVar[int]
    SELECTED_MODEL_FIELD_NUMBER: _ClassVar[int]
    IMAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_BYTES_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_REDACTED_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENT_DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    SAMPLING_TEMPERATURE_FIELD_NUMBER: _ClassVar[int]
    SAMPLING_TEMPERATURE_SUPPORT_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    TASK_ROLE_FIELD_NUMBER: _ClassVar[int]
    SELECTED_RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    ROUTE_PLAN_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    ROLE_RESOLUTION_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_ADMISSION_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_EXECUTION_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_RUNTIME_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ADMISSION_WAIT_NS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    OVERHEAD_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    CALLER_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ARTIFACT_REVISION_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ARTIFACT_DIGEST_KIND_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    request_id: str
    scenario: str
    operation: str
    role: str
    profile: _gateway_pb2.Profile
    privacy_class: _gateway_pb2.PrivacyClass
    selected_provider: str
    selected_locality: str
    status: str
    policy_reasons: _containers.RepeatedScalarFieldContainer[str]
    failure_reasons: _containers.RepeatedScalarFieldContainer[str]
    fallback_used: bool
    prompt_redacted: bool
    response_redacted: bool
    latency_ms: int
    created_at: str
    breaker_state: str
    failure_class: str
    rejection_reason: str
    capacity_verdict: str
    capacity_claim_id: str
    capacity_required_bytes: int
    capacity_granted_bytes: int
    capacity_reclaim_required: bool
    input_tokens: int
    output_tokens: int
    cost_estimate: float
    selected_model: str
    image_count: int
    attachment_bytes: int
    attachment_sha256: str
    attachments_redacted: bool
    attachment_dimensions: _containers.RepeatedCompositeFieldContainer[AttachmentDimension]
    sampling_temperature: float
    sampling_temperature_support: _gateway_pb2.SamplingSupport
    privacy_provenance: str
    task_role: str
    selected_resource_role: str
    preparation_duration_ns: int
    route_plan_duration_ns: int
    role_resolution_duration_ns: int
    eligibility_duration_ns: int
    capacity_admission_duration_ns: int
    provider_execution_duration_ns: int
    provider_runtime_duration_ns: int
    provider_admission_wait_ns: int
    total_duration_ns: int
    overhead_duration_ns: int
    caller: str
    resource_attempts: _containers.RepeatedCompositeFieldContainer[ResourceAttemptTelemetry]
    selected_artifact_id: str
    selected_artifact_revision: str
    selected_artifact_digest_kind: str
    selected_artifact_digest: str
    def __init__(self, event_id: _Optional[str] = ..., request_id: _Optional[str] = ..., scenario: _Optional[str] = ..., operation: _Optional[str] = ..., role: _Optional[str] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., selected_provider: _Optional[str] = ..., selected_locality: _Optional[str] = ..., status: _Optional[str] = ..., policy_reasons: _Optional[_Iterable[str]] = ..., failure_reasons: _Optional[_Iterable[str]] = ..., fallback_used: _Optional[bool] = ..., prompt_redacted: _Optional[bool] = ..., response_redacted: _Optional[bool] = ..., latency_ms: _Optional[int] = ..., created_at: _Optional[str] = ..., breaker_state: _Optional[str] = ..., failure_class: _Optional[str] = ..., rejection_reason: _Optional[str] = ..., capacity_verdict: _Optional[str] = ..., capacity_claim_id: _Optional[str] = ..., capacity_required_bytes: _Optional[int] = ..., capacity_granted_bytes: _Optional[int] = ..., capacity_reclaim_required: _Optional[bool] = ..., input_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., cost_estimate: _Optional[float] = ..., selected_model: _Optional[str] = ..., image_count: _Optional[int] = ..., attachment_bytes: _Optional[int] = ..., attachment_sha256: _Optional[str] = ..., attachments_redacted: _Optional[bool] = ..., attachment_dimensions: _Optional[_Iterable[_Union[AttachmentDimension, _Mapping]]] = ..., sampling_temperature: _Optional[float] = ..., sampling_temperature_support: _Optional[_Union[_gateway_pb2.SamplingSupport, str]] = ..., privacy_provenance: _Optional[str] = ..., task_role: _Optional[str] = ..., selected_resource_role: _Optional[str] = ..., preparation_duration_ns: _Optional[int] = ..., route_plan_duration_ns: _Optional[int] = ..., role_resolution_duration_ns: _Optional[int] = ..., eligibility_duration_ns: _Optional[int] = ..., capacity_admission_duration_ns: _Optional[int] = ..., provider_execution_duration_ns: _Optional[int] = ..., provider_runtime_duration_ns: _Optional[int] = ..., provider_admission_wait_ns: _Optional[int] = ..., total_duration_ns: _Optional[int] = ..., overhead_duration_ns: _Optional[int] = ..., caller: _Optional[str] = ..., resource_attempts: _Optional[_Iterable[_Union[ResourceAttemptTelemetry, _Mapping]]] = ..., selected_artifact_id: _Optional[str] = ..., selected_artifact_revision: _Optional[str] = ..., selected_artifact_digest_kind: _Optional[str] = ..., selected_artifact_digest: _Optional[str] = ...) -> None: ...

class ResourceAttemptTelemetry(_message.Message):
    __slots__ = ("attempt", "provider", "resource_role", "operation", "role", "model", "runtime_profile_version", "context_window_tokens", "requested_max_tokens", "admission_wait_ns", "provider_duration_ns", "load_duration_ns", "prompt_eval_count", "prompt_eval_duration_ns", "eval_count", "eval_duration_ns", "total_duration_ns", "ttft_available", "ttft_status", "gateway_queue_status", "route_total_status", "vram_status", "host_pressure_before", "host_pressure_after", "contract_version", "ttft_duration_ns")
    ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_PROFILE_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_WINDOW_TOKENS_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_MAX_TOKENS_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_WAIT_NS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    LOAD_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    PROMPT_EVAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROMPT_EVAL_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    EVAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    EVAL_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    TTFT_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    TTFT_STATUS_FIELD_NUMBER: _ClassVar[int]
    GATEWAY_QUEUE_STATUS_FIELD_NUMBER: _ClassVar[int]
    ROUTE_TOTAL_STATUS_FIELD_NUMBER: _ClassVar[int]
    VRAM_STATUS_FIELD_NUMBER: _ClassVar[int]
    HOST_PRESSURE_BEFORE_FIELD_NUMBER: _ClassVar[int]
    HOST_PRESSURE_AFTER_FIELD_NUMBER: _ClassVar[int]
    CONTRACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    TTFT_DURATION_NS_FIELD_NUMBER: _ClassVar[int]
    attempt: int
    provider: str
    resource_role: str
    operation: str
    role: str
    model: str
    runtime_profile_version: int
    context_window_tokens: int
    requested_max_tokens: int
    admission_wait_ns: int
    provider_duration_ns: int
    load_duration_ns: int
    prompt_eval_count: int
    prompt_eval_duration_ns: int
    eval_count: int
    eval_duration_ns: int
    total_duration_ns: int
    ttft_available: bool
    ttft_status: str
    gateway_queue_status: str
    route_total_status: str
    vram_status: str
    host_pressure_before: ResourceHostPressureTelemetry
    host_pressure_after: ResourceHostPressureTelemetry
    contract_version: str
    ttft_duration_ns: int
    def __init__(self, attempt: _Optional[int] = ..., provider: _Optional[str] = ..., resource_role: _Optional[str] = ..., operation: _Optional[str] = ..., role: _Optional[str] = ..., model: _Optional[str] = ..., runtime_profile_version: _Optional[int] = ..., context_window_tokens: _Optional[int] = ..., requested_max_tokens: _Optional[int] = ..., admission_wait_ns: _Optional[int] = ..., provider_duration_ns: _Optional[int] = ..., load_duration_ns: _Optional[int] = ..., prompt_eval_count: _Optional[int] = ..., prompt_eval_duration_ns: _Optional[int] = ..., eval_count: _Optional[int] = ..., eval_duration_ns: _Optional[int] = ..., total_duration_ns: _Optional[int] = ..., ttft_available: _Optional[bool] = ..., ttft_status: _Optional[str] = ..., gateway_queue_status: _Optional[str] = ..., route_total_status: _Optional[str] = ..., vram_status: _Optional[str] = ..., host_pressure_before: _Optional[_Union[ResourceHostPressureTelemetry, _Mapping]] = ..., host_pressure_after: _Optional[_Union[ResourceHostPressureTelemetry, _Mapping]] = ..., contract_version: _Optional[str] = ..., ttft_duration_ns: _Optional[int] = ...) -> None: ...

class ResourceHostPressureTelemetry(_message.Message):
    __slots__ = ("observed_at", "mem_total_bytes", "mem_available_bytes", "swap_total_bytes", "swap_free_bytes", "cpu_some_avg10", "memory_some_avg10", "memory_full_avg10", "io_some_avg10", "io_full_avg10")
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    MEM_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEM_AVAILABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SWAP_TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    SWAP_FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CPU_SOME_AVG10_FIELD_NUMBER: _ClassVar[int]
    MEMORY_SOME_AVG10_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FULL_AVG10_FIELD_NUMBER: _ClassVar[int]
    IO_SOME_AVG10_FIELD_NUMBER: _ClassVar[int]
    IO_FULL_AVG10_FIELD_NUMBER: _ClassVar[int]
    observed_at: str
    mem_total_bytes: int
    mem_available_bytes: int
    swap_total_bytes: int
    swap_free_bytes: int
    cpu_some_avg10: float
    memory_some_avg10: float
    memory_full_avg10: float
    io_some_avg10: float
    io_full_avg10: float
    def __init__(self, observed_at: _Optional[str] = ..., mem_total_bytes: _Optional[int] = ..., mem_available_bytes: _Optional[int] = ..., swap_total_bytes: _Optional[int] = ..., swap_free_bytes: _Optional[int] = ..., cpu_some_avg10: _Optional[float] = ..., memory_some_avg10: _Optional[float] = ..., memory_full_avg10: _Optional[float] = ..., io_some_avg10: _Optional[float] = ..., io_full_avg10: _Optional[float] = ...) -> None: ...

class AttachmentDimension(_message.Message):
    __slots__ = ("modality", "media_type", "width", "height", "bytes")
    MODALITY_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    modality: _gateway_pb2.Modality
    media_type: str
    width: int
    height: int
    bytes: int
    def __init__(self, modality: _Optional[_Union[_gateway_pb2.Modality, str]] = ..., media_type: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., bytes: _Optional[int] = ...) -> None: ...

class ExecuteRouteResponse(_message.Message):
    __slots__ = ("valid", "issues", "evidence", "output_text", "policy_reasons", "applied")
    VALID_FIELD_NUMBER: _ClassVar[int]
    ISSUES_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TEXT_FIELD_NUMBER: _ClassVar[int]
    POLICY_REASONS_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    issues: _containers.RepeatedCompositeFieldContainer[_gateway_pb2.ValidationIssue]
    evidence: RouteEvidence
    output_text: str
    policy_reasons: _containers.RepeatedScalarFieldContainer[str]
    applied: _gateway_pb2.AppliedSettings
    def __init__(self, valid: _Optional[bool] = ..., issues: _Optional[_Iterable[_Union[_gateway_pb2.ValidationIssue, _Mapping]]] = ..., evidence: _Optional[_Union[RouteEvidence, _Mapping]] = ..., output_text: _Optional[str] = ..., policy_reasons: _Optional[_Iterable[str]] = ..., applied: _Optional[_Union[_gateway_pb2.AppliedSettings, _Mapping]] = ...) -> None: ...

class MediaInput(_message.Message):
    __slots__ = ("reference", "media_type")
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    reference: str
    media_type: str
    def __init__(self, reference: _Optional[str] = ..., media_type: _Optional[str] = ...) -> None: ...

class MediaOutput(_message.Message):
    __slots__ = ("reference", "media_type", "bytes", "checksum")
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    CHECKSUM_FIELD_NUMBER: _ClassVar[int]
    reference: str
    media_type: str
    bytes: int
    checksum: str
    def __init__(self, reference: _Optional[str] = ..., media_type: _Optional[str] = ..., bytes: _Optional[int] = ..., checksum: _Optional[str] = ...) -> None: ...

class SubmitMediaRequest(_message.Message):
    __slots__ = ("request", "prompt", "inputs", "output_count", "idempotency_key", "output_reference")
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_COUNT_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    request: _gateway_pb2.GatewayRequest
    prompt: str
    inputs: _containers.RepeatedCompositeFieldContainer[MediaInput]
    output_count: int
    idempotency_key: str
    output_reference: str
    def __init__(self, request: _Optional[_Union[_gateway_pb2.GatewayRequest, _Mapping]] = ..., prompt: _Optional[str] = ..., inputs: _Optional[_Iterable[_Union[MediaInput, _Mapping]]] = ..., output_count: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., output_reference: _Optional[str] = ...) -> None: ...

class MediaExecution(_message.Message):
    __slots__ = ("execution_id", "idempotency_key", "status", "created_at", "started_at", "completed_at", "route_evidence", "outputs", "actual_cost_usd", "resolved_model", "seed", "warnings", "error_code", "error_message")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    ROUTE_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_COST_USD_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_MODEL_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    ERROR_CODE_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    idempotency_key: str
    status: MediaExecutionStatus
    created_at: str
    started_at: str
    completed_at: str
    route_evidence: RouteEvidence
    outputs: _containers.RepeatedCompositeFieldContainer[MediaOutput]
    actual_cost_usd: float
    resolved_model: str
    seed: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    error_code: str
    error_message: str
    def __init__(self, execution_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., status: _Optional[_Union[MediaExecutionStatus, str]] = ..., created_at: _Optional[str] = ..., started_at: _Optional[str] = ..., completed_at: _Optional[str] = ..., route_evidence: _Optional[_Union[RouteEvidence, _Mapping]] = ..., outputs: _Optional[_Iterable[_Union[MediaOutput, _Mapping]]] = ..., actual_cost_usd: _Optional[float] = ..., resolved_model: _Optional[str] = ..., seed: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ..., error_code: _Optional[str] = ..., error_message: _Optional[str] = ...) -> None: ...

class SubmitMediaResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: MediaExecution
    def __init__(self, execution: _Optional[_Union[MediaExecution, _Mapping]] = ...) -> None: ...

class GetMediaExecutionRequest(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class GetMediaExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: MediaExecution
    def __init__(self, execution: _Optional[_Union[MediaExecution, _Mapping]] = ...) -> None: ...

class WaitMediaExecutionRequest(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class WaitMediaExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: MediaExecution
    def __init__(self, execution: _Optional[_Union[MediaExecution, _Mapping]] = ...) -> None: ...

class CancelMediaExecutionRequest(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class CancelMediaExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: MediaExecution
    def __init__(self, execution: _Optional[_Union[MediaExecution, _Mapping]] = ...) -> None: ...

class RetryMediaExecutionRequest(_message.Message):
    __slots__ = ("execution_id", "idempotency_key")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    idempotency_key: str
    def __init__(self, execution_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class RetryMediaExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: MediaExecution
    def __init__(self, execution: _Optional[_Union[MediaExecution, _Mapping]] = ...) -> None: ...

class ListRouteEvidenceRequest(_message.Message):
    __slots__ = ("limit", "scenario")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    limit: int
    scenario: str
    def __init__(self, limit: _Optional[int] = ..., scenario: _Optional[str] = ...) -> None: ...

class ListRouteEvidenceResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[RouteEvidence]
    def __init__(self, events: _Optional[_Iterable[_Union[RouteEvidence, _Mapping]]] = ...) -> None: ...

class GetRouteEvidenceRequest(_message.Message):
    __slots__ = ("event_id",)
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    def __init__(self, event_id: _Optional[str] = ...) -> None: ...

class GetRouteEvidenceResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: RouteEvidence
    def __init__(self, event: _Optional[_Union[RouteEvidence, _Mapping]] = ...) -> None: ...

class ProviderHealth(_message.Message):
    __slots__ = ("provider", "role", "kind", "state", "effective_state", "consecutive_failures", "last_failure_class", "last_success_at", "last_failure_at", "cooldown_until", "opened_at", "generation", "updated_at")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_STATE_FIELD_NUMBER: _ClassVar[int]
    CONSECUTIVE_FAILURES_FIELD_NUMBER: _ClassVar[int]
    LAST_FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    LAST_SUCCESS_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_FAILURE_AT_FIELD_NUMBER: _ClassVar[int]
    COOLDOWN_UNTIL_FIELD_NUMBER: _ClassVar[int]
    OPENED_AT_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    provider: str
    role: str
    kind: _gateway_pb2.RequestKind
    state: str
    effective_state: str
    consecutive_failures: int
    last_failure_class: str
    last_success_at: str
    last_failure_at: str
    cooldown_until: str
    opened_at: str
    generation: int
    updated_at: str
    def __init__(self, provider: _Optional[str] = ..., role: _Optional[str] = ..., kind: _Optional[_Union[_gateway_pb2.RequestKind, str]] = ..., state: _Optional[str] = ..., effective_state: _Optional[str] = ..., consecutive_failures: _Optional[int] = ..., last_failure_class: _Optional[str] = ..., last_success_at: _Optional[str] = ..., last_failure_at: _Optional[str] = ..., cooldown_until: _Optional[str] = ..., opened_at: _Optional[str] = ..., generation: _Optional[int] = ..., updated_at: _Optional[str] = ...) -> None: ...

class ListProviderHealthRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListProviderHealthResponse(_message.Message):
    __slots__ = ("items",)
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[ProviderHealth]
    def __init__(self, items: _Optional[_Iterable[_Union[ProviderHealth, _Mapping]]] = ...) -> None: ...
