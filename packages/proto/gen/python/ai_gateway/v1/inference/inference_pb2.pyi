from ai_gateway.v1.shared import gateway_pb2 as _gateway_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class UsageProvenance(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    USAGE_PROVENANCE_UNSPECIFIED: _ClassVar[UsageProvenance]
    USAGE_PROVENANCE_UNKNOWN: _ClassVar[UsageProvenance]
    USAGE_PROVENANCE_PROVIDER_REPORTED: _ClassVar[UsageProvenance]
    USAGE_PROVENANCE_GATEWAY_ESTIMATE: _ClassVar[UsageProvenance]
    USAGE_PROVENANCE_MIXED: _ClassVar[UsageProvenance]

class InferenceErrorCode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INFERENCE_ERROR_CODE_UNSPECIFIED: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_UNAVAILABLE: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_INVALID_REQUEST: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_UNSUPPORTED_SCHEMA: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_VALIDATION_FAILED: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_PROVIDER_FAILED: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_UNSUPPORTED_SAMPLING: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_CONTEXT_OVERFLOW: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN: _ClassVar[InferenceErrorCode]
    INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE: _ClassVar[InferenceErrorCode]

class RecoveryReceiptState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RECOVERY_RECEIPT_STATE_UNSPECIFIED: _ClassVar[RecoveryReceiptState]
    RECOVERY_RECEIPT_STATE_UNCERTAIN: _ClassVar[RecoveryReceiptState]
    RECOVERY_RECEIPT_STATE_PENDING: _ClassVar[RecoveryReceiptState]
    RECOVERY_RECEIPT_STATE_SETTLED: _ClassVar[RecoveryReceiptState]
    RECOVERY_RECEIPT_STATE_RELEASED: _ClassVar[RecoveryReceiptState]
    RECOVERY_RECEIPT_STATE_OUTPUT_UNAVAILABLE: _ClassVar[RecoveryReceiptState]

class DecisionQuestionType(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DECISION_QUESTION_TYPE_UNSPECIFIED: _ClassVar[DecisionQuestionType]
    DECISION_QUESTION_TYPE_CHOICE: _ClassVar[DecisionQuestionType]
    DECISION_QUESTION_TYPE_SCORE: _ClassVar[DecisionQuestionType]
    DECISION_QUESTION_TYPE_NOUL: _ClassVar[DecisionQuestionType]

class ResidencyLeaseStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RESIDENCY_LEASE_STATUS_UNSPECIFIED: _ClassVar[ResidencyLeaseStatus]
    RESIDENCY_LEASE_STATUS_ACQUIRED: _ClassVar[ResidencyLeaseStatus]
    RESIDENCY_LEASE_STATUS_REFUSED: _ClassVar[ResidencyLeaseStatus]

class DecisionMethod(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DECISION_METHOD_UNSPECIFIED: _ClassVar[DecisionMethod]
    DECISION_METHOD_DECISION_MODEL: _ClassVar[DecisionMethod]
    DECISION_METHOD_LLM_ENUM: _ClassVar[DecisionMethod]

class DecisionCandidateStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DECISION_CANDIDATE_STATUS_UNSPECIFIED: _ClassVar[DecisionCandidateStatus]
    DECISION_CANDIDATE_STATUS_ANSWERED: _ClassVar[DecisionCandidateStatus]
    DECISION_CANDIDATE_STATUS_SKIPPED: _ClassVar[DecisionCandidateStatus]
    DECISION_CANDIDATE_STATUS_FAILED: _ClassVar[DecisionCandidateStatus]
    DECISION_CANDIDATE_STATUS_NOT_ATTEMPTED: _ClassVar[DecisionCandidateStatus]
USAGE_PROVENANCE_UNSPECIFIED: UsageProvenance
USAGE_PROVENANCE_UNKNOWN: UsageProvenance
USAGE_PROVENANCE_PROVIDER_REPORTED: UsageProvenance
USAGE_PROVENANCE_GATEWAY_ESTIMATE: UsageProvenance
USAGE_PROVENANCE_MIXED: UsageProvenance
INFERENCE_ERROR_CODE_UNSPECIFIED: InferenceErrorCode
INFERENCE_ERROR_CODE_UNAVAILABLE: InferenceErrorCode
INFERENCE_ERROR_CODE_INVALID_REQUEST: InferenceErrorCode
INFERENCE_ERROR_CODE_UNSUPPORTED_SCHEMA: InferenceErrorCode
INFERENCE_ERROR_CODE_VALIDATION_FAILED: InferenceErrorCode
INFERENCE_ERROR_CODE_PROVIDER_FAILED: InferenceErrorCode
INFERENCE_ERROR_CODE_UNSUPPORTED_SAMPLING: InferenceErrorCode
INFERENCE_ERROR_CODE_CONTEXT_OVERFLOW: InferenceErrorCode
INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN: InferenceErrorCode
INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE: InferenceErrorCode
RECOVERY_RECEIPT_STATE_UNSPECIFIED: RecoveryReceiptState
RECOVERY_RECEIPT_STATE_UNCERTAIN: RecoveryReceiptState
RECOVERY_RECEIPT_STATE_PENDING: RecoveryReceiptState
RECOVERY_RECEIPT_STATE_SETTLED: RecoveryReceiptState
RECOVERY_RECEIPT_STATE_RELEASED: RecoveryReceiptState
RECOVERY_RECEIPT_STATE_OUTPUT_UNAVAILABLE: RecoveryReceiptState
DECISION_QUESTION_TYPE_UNSPECIFIED: DecisionQuestionType
DECISION_QUESTION_TYPE_CHOICE: DecisionQuestionType
DECISION_QUESTION_TYPE_SCORE: DecisionQuestionType
DECISION_QUESTION_TYPE_NOUL: DecisionQuestionType
RESIDENCY_LEASE_STATUS_UNSPECIFIED: ResidencyLeaseStatus
RESIDENCY_LEASE_STATUS_ACQUIRED: ResidencyLeaseStatus
RESIDENCY_LEASE_STATUS_REFUSED: ResidencyLeaseStatus
DECISION_METHOD_UNSPECIFIED: DecisionMethod
DECISION_METHOD_DECISION_MODEL: DecisionMethod
DECISION_METHOD_LLM_ENUM: DecisionMethod
DECISION_CANDIDATE_STATUS_UNSPECIFIED: DecisionCandidateStatus
DECISION_CANDIDATE_STATUS_ANSWERED: DecisionCandidateStatus
DECISION_CANDIDATE_STATUS_SKIPPED: DecisionCandidateStatus
DECISION_CANDIDATE_STATUS_FAILED: DecisionCandidateStatus
DECISION_CANDIDATE_STATUS_NOT_ATTEMPTED: DecisionCandidateStatus

class Usage(_message.Message):
    __slots__ = ("input_tokens", "output_tokens", "cost_micros", "input_tokens_provenance", "output_tokens_provenance", "cost_provenance", "credits_charged", "accounting_status")
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    COST_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    CREDITS_CHARGED_FIELD_NUMBER: _ClassVar[int]
    ACCOUNTING_STATUS_FIELD_NUMBER: _ClassVar[int]
    input_tokens: int
    output_tokens: int
    cost_micros: int
    input_tokens_provenance: UsageProvenance
    output_tokens_provenance: UsageProvenance
    cost_provenance: UsageProvenance
    credits_charged: int
    accounting_status: str
    def __init__(self, input_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., cost_micros: _Optional[int] = ..., input_tokens_provenance: _Optional[_Union[UsageProvenance, str]] = ..., output_tokens_provenance: _Optional[_Union[UsageProvenance, str]] = ..., cost_provenance: _Optional[_Union[UsageProvenance, str]] = ..., credits_charged: _Optional[int] = ..., accounting_status: _Optional[str] = ...) -> None: ...

class InferenceError(_message.Message):
    __slots__ = ("code", "message", "construct")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CONSTRUCT_FIELD_NUMBER: _ClassVar[int]
    code: InferenceErrorCode
    message: str
    construct: str
    def __init__(self, code: _Optional[_Union[InferenceErrorCode, str]] = ..., message: _Optional[str] = ..., construct: _Optional[str] = ...) -> None: ...

class Turn(_message.Message):
    __slots__ = ("role", "text", "attachments")
    ROLE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    role: str
    text: str
    attachments: _containers.RepeatedCompositeFieldContainer[_gateway_pb2.Attachment]
    def __init__(self, role: _Optional[str] = ..., text: _Optional[str] = ..., attachments: _Optional[_Iterable[_Union[_gateway_pb2.Attachment, _Mapping]]] = ...) -> None: ...

class SpendLimit(_message.Message):
    __slots__ = ("max_cost_micros", "operation_id", "input_fingerprint", "reference_sha256", "image_count", "funding_route")
    MAX_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INPUT_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    IMAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    FUNDING_ROUTE_FIELD_NUMBER: _ClassVar[int]
    max_cost_micros: int
    operation_id: str
    input_fingerprint: str
    reference_sha256: _containers.RepeatedScalarFieldContainer[str]
    image_count: int
    funding_route: str
    def __init__(self, max_cost_micros: _Optional[int] = ..., operation_id: _Optional[str] = ..., input_fingerprint: _Optional[str] = ..., reference_sha256: _Optional[_Iterable[str]] = ..., image_count: _Optional[int] = ..., funding_route: _Optional[str] = ...) -> None: ...

class SpendAuthorization(_message.Message):
    __slots__ = ("authorization_id", "status", "max_cost_micros", "input_tokens_bound", "output_tokens_bound", "image_count", "context_source", "operation_id", "input_fingerprint", "reference_sha256", "funding_route", "account_identity", "model", "provider_controls_sha256", "context_window_tokens")
    AUTHORIZATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MAX_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_BOUND_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_BOUND_FIELD_NUMBER: _ClassVar[int]
    IMAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_SOURCE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INPUT_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    FUNDING_ROUTE_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_IDENTITY_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_CONTROLS_SHA256_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_WINDOW_TOKENS_FIELD_NUMBER: _ClassVar[int]
    authorization_id: str
    status: str
    max_cost_micros: int
    input_tokens_bound: int
    output_tokens_bound: int
    image_count: int
    context_source: str
    operation_id: str
    input_fingerprint: str
    reference_sha256: _containers.RepeatedScalarFieldContainer[str]
    funding_route: str
    account_identity: str
    model: str
    provider_controls_sha256: str
    context_window_tokens: int
    def __init__(self, authorization_id: _Optional[str] = ..., status: _Optional[str] = ..., max_cost_micros: _Optional[int] = ..., input_tokens_bound: _Optional[int] = ..., output_tokens_bound: _Optional[int] = ..., image_count: _Optional[int] = ..., context_source: _Optional[str] = ..., operation_id: _Optional[str] = ..., input_fingerprint: _Optional[str] = ..., reference_sha256: _Optional[_Iterable[str]] = ..., funding_route: _Optional[str] = ..., account_identity: _Optional[str] = ..., model: _Optional[str] = ..., provider_controls_sha256: _Optional[str] = ..., context_window_tokens: _Optional[int] = ...) -> None: ...

class RecoveryReceipt(_message.Message):
    __slots__ = ("attempt_reference", "state", "accounting_status", "charged_credits")
    ATTEMPT_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ACCOUNTING_STATUS_FIELD_NUMBER: _ClassVar[int]
    CHARGED_CREDITS_FIELD_NUMBER: _ClassVar[int]
    attempt_reference: str
    state: RecoveryReceiptState
    accounting_status: str
    charged_credits: int
    def __init__(self, attempt_reference: _Optional[str] = ..., state: _Optional[_Union[RecoveryReceiptState, str]] = ..., accounting_status: _Optional[str] = ..., charged_credits: _Optional[int] = ...) -> None: ...

class BrowserSessionBinding(_message.Message):
    __slots__ = ("run_id", "session_id", "grant_receipt", "reservation_id")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    GRANT_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    RESERVATION_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    session_id: str
    grant_receipt: str
    reservation_id: str
    def __init__(self, run_id: _Optional[str] = ..., session_id: _Optional[str] = ..., grant_receipt: _Optional[str] = ..., reservation_id: _Optional[str] = ...) -> None: ...

class RunRequest(_message.Message):
    __slots__ = ("source", "schema_json", "instruction", "role", "turns", "attachments", "profile", "sampling", "max_output_tokens", "max_provider_calls", "spend_limit", "root_operation_id", "privacy_class", "privacy_provenance", "allow_semantic_escalation", "browser_session", "cpu_only")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_JSON_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    TURNS_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    SAMPLING_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    MAX_PROVIDER_CALLS_FIELD_NUMBER: _ClassVar[int]
    SPEND_LIMIT_FIELD_NUMBER: _ClassVar[int]
    ROOT_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SEMANTIC_ESCALATION_FIELD_NUMBER: _ClassVar[int]
    BROWSER_SESSION_FIELD_NUMBER: _ClassVar[int]
    CPU_ONLY_FIELD_NUMBER: _ClassVar[int]
    source: str
    schema_json: str
    instruction: str
    role: str
    turns: _containers.RepeatedCompositeFieldContainer[Turn]
    attachments: _containers.RepeatedCompositeFieldContainer[_gateway_pb2.Attachment]
    profile: _gateway_pb2.Profile
    sampling: _gateway_pb2.SamplingControls
    max_output_tokens: int
    max_provider_calls: int
    spend_limit: SpendLimit
    root_operation_id: str
    privacy_class: _gateway_pb2.PrivacyClass
    privacy_provenance: str
    allow_semantic_escalation: bool
    browser_session: BrowserSessionBinding
    cpu_only: bool
    def __init__(self, source: _Optional[str] = ..., schema_json: _Optional[str] = ..., instruction: _Optional[str] = ..., role: _Optional[str] = ..., turns: _Optional[_Iterable[_Union[Turn, _Mapping]]] = ..., attachments: _Optional[_Iterable[_Union[_gateway_pb2.Attachment, _Mapping]]] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., sampling: _Optional[_Union[_gateway_pb2.SamplingControls, _Mapping]] = ..., max_output_tokens: _Optional[int] = ..., max_provider_calls: _Optional[int] = ..., spend_limit: _Optional[_Union[SpendLimit, _Mapping]] = ..., root_operation_id: _Optional[str] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., privacy_provenance: _Optional[str] = ..., allow_semantic_escalation: _Optional[bool] = ..., browser_session: _Optional[_Union[BrowserSessionBinding, _Mapping]] = ..., cpu_only: _Optional[bool] = ...) -> None: ...

class CPUWorkerReceipt(_message.Message):
    __slots__ = ("model", "artifact_digest_sha256", "observed_at")
    MODEL_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    model: str
    artifact_digest_sha256: str
    observed_at: str
    def __init__(self, model: _Optional[str] = ..., artifact_digest_sha256: _Optional[str] = ..., observed_at: _Optional[str] = ...) -> None: ...

class RunResponse(_message.Message):
    __slots__ = ("value_json", "provider", "model", "validated", "usage", "error", "applied", "provider_calls_made", "spend_authorization", "recovery", "billing_operation_id", "cpu_worker", "program_runtime_session_id", "program_runtime_program_id")
    VALUE_JSON_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    VALIDATED_FIELD_NUMBER: _ClassVar[int]
    USAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_CALLS_MADE_FIELD_NUMBER: _ClassVar[int]
    SPEND_AUTHORIZATION_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    BILLING_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    CPU_WORKER_FIELD_NUMBER: _ClassVar[int]
    PROGRAM_RUNTIME_SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PROGRAM_RUNTIME_PROGRAM_ID_FIELD_NUMBER: _ClassVar[int]
    value_json: str
    provider: str
    model: str
    validated: bool
    usage: Usage
    error: InferenceError
    applied: _gateway_pb2.AppliedSettings
    provider_calls_made: int
    spend_authorization: SpendAuthorization
    recovery: RecoveryReceipt
    billing_operation_id: str
    cpu_worker: CPUWorkerReceipt
    program_runtime_session_id: str
    program_runtime_program_id: str
    def __init__(self, value_json: _Optional[str] = ..., provider: _Optional[str] = ..., model: _Optional[str] = ..., validated: _Optional[bool] = ..., usage: _Optional[_Union[Usage, _Mapping]] = ..., error: _Optional[_Union[InferenceError, _Mapping]] = ..., applied: _Optional[_Union[_gateway_pb2.AppliedSettings, _Mapping]] = ..., provider_calls_made: _Optional[int] = ..., spend_authorization: _Optional[_Union[SpendAuthorization, _Mapping]] = ..., recovery: _Optional[_Union[RecoveryReceipt, _Mapping]] = ..., billing_operation_id: _Optional[str] = ..., cpu_worker: _Optional[_Union[CPUWorkerReceipt, _Mapping]] = ..., program_runtime_session_id: _Optional[str] = ..., program_runtime_program_id: _Optional[str] = ...) -> None: ...

class RunBatchItem(_message.Message):
    __slots__ = ("source",)
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    source: str
    def __init__(self, source: _Optional[str] = ...) -> None: ...

class RunBatchRequest(_message.Message):
    __slots__ = ("items", "schema_json", "instruction", "role", "profile", "privacy_class", "privacy_provenance")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_JSON_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[RunBatchItem]
    schema_json: str
    instruction: str
    role: str
    profile: _gateway_pb2.Profile
    privacy_class: _gateway_pb2.PrivacyClass
    privacy_provenance: str
    def __init__(self, items: _Optional[_Iterable[_Union[RunBatchItem, _Mapping]]] = ..., schema_json: _Optional[str] = ..., instruction: _Optional[str] = ..., role: _Optional[str] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., privacy_provenance: _Optional[str] = ...) -> None: ...

class RunBatchResponse(_message.Message):
    __slots__ = ("results", "usage")
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    USAGE_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[RunResponse]
    usage: Usage
    def __init__(self, results: _Optional[_Iterable[_Union[RunResponse, _Mapping]]] = ..., usage: _Optional[_Union[Usage, _Mapping]] = ...) -> None: ...

class EmbedRequest(_message.Message):
    __slots__ = ("texts", "role", "sampling", "profile", "privacy_class", "privacy_provenance")
    TEXTS_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    SAMPLING_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    texts: _containers.RepeatedScalarFieldContainer[str]
    role: str
    sampling: _gateway_pb2.SamplingControls
    profile: _gateway_pb2.Profile
    privacy_class: _gateway_pb2.PrivacyClass
    privacy_provenance: str
    def __init__(self, texts: _Optional[_Iterable[str]] = ..., role: _Optional[str] = ..., sampling: _Optional[_Union[_gateway_pb2.SamplingControls, _Mapping]] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., privacy_provenance: _Optional[str] = ...) -> None: ...

class EmbedResponse(_message.Message):
    __slots__ = ("vectors", "provider", "model", "dimension", "usage", "error", "normalization", "artifact_sha256")
    VECTORS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    DIMENSION_FIELD_NUMBER: _ClassVar[int]
    USAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    NORMALIZATION_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_SHA256_FIELD_NUMBER: _ClassVar[int]
    vectors: _containers.RepeatedCompositeFieldContainer[EmbeddingVector]
    provider: str
    model: str
    dimension: int
    usage: Usage
    error: InferenceError
    normalization: str
    artifact_sha256: str
    def __init__(self, vectors: _Optional[_Iterable[_Union[EmbeddingVector, _Mapping]]] = ..., provider: _Optional[str] = ..., model: _Optional[str] = ..., dimension: _Optional[int] = ..., usage: _Optional[_Union[Usage, _Mapping]] = ..., error: _Optional[_Union[InferenceError, _Mapping]] = ..., normalization: _Optional[str] = ..., artifact_sha256: _Optional[str] = ...) -> None: ...

class EmbeddingVector(_message.Message):
    __slots__ = ("values",)
    VALUES_FIELD_NUMBER: _ClassVar[int]
    values: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, values: _Optional[_Iterable[float]] = ...) -> None: ...

class DecisionOption(_message.Message):
    __slots__ = ("label", "description")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    label: str
    description: str
    def __init__(self, label: _Optional[str] = ..., description: _Optional[str] = ...) -> None: ...

class DecisionQuestion(_message.Message):
    __slots__ = ("id", "type", "instructions", "options", "levels", "true_description", "false_description")
    ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    OPTIONS_FIELD_NUMBER: _ClassVar[int]
    LEVELS_FIELD_NUMBER: _ClassVar[int]
    TRUE_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    FALSE_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    id: str
    type: DecisionQuestionType
    instructions: str
    options: _containers.RepeatedCompositeFieldContainer[DecisionOption]
    levels: _containers.RepeatedScalarFieldContainer[str]
    true_description: str
    false_description: str
    def __init__(self, id: _Optional[str] = ..., type: _Optional[_Union[DecisionQuestionType, str]] = ..., instructions: _Optional[str] = ..., options: _Optional[_Iterable[_Union[DecisionOption, _Mapping]]] = ..., levels: _Optional[_Iterable[str]] = ..., true_description: _Optional[str] = ..., false_description: _Optional[str] = ...) -> None: ...

class DecideRequest(_message.Message):
    __slots__ = ("role", "state", "state_json", "questions", "profile", "privacy_class", "privacy_provenance", "pin_resource_role", "residency_lease_id", "root_operation_id", "spend_limit")
    ROLE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    STATE_JSON_FIELD_NUMBER: _ClassVar[int]
    QUESTIONS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    PIN_RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    RESIDENCY_LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ROOT_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    SPEND_LIMIT_FIELD_NUMBER: _ClassVar[int]
    role: str
    state: str
    state_json: str
    questions: _containers.RepeatedCompositeFieldContainer[DecisionQuestion]
    profile: _gateway_pb2.Profile
    privacy_class: _gateway_pb2.PrivacyClass
    privacy_provenance: str
    pin_resource_role: str
    residency_lease_id: str
    root_operation_id: str
    spend_limit: SpendLimit
    def __init__(self, role: _Optional[str] = ..., state: _Optional[str] = ..., state_json: _Optional[str] = ..., questions: _Optional[_Iterable[_Union[DecisionQuestion, _Mapping]]] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., privacy_provenance: _Optional[str] = ..., pin_resource_role: _Optional[str] = ..., residency_lease_id: _Optional[str] = ..., root_operation_id: _Optional[str] = ..., spend_limit: _Optional[_Union[SpendLimit, _Mapping]] = ...) -> None: ...

class AcquireLeaseRequest(_message.Message):
    __slots__ = ("resource_role", "max_dwell_ms", "queue_timeout_ms")
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    MAX_DWELL_MS_FIELD_NUMBER: _ClassVar[int]
    QUEUE_TIMEOUT_MS_FIELD_NUMBER: _ClassVar[int]
    resource_role: str
    max_dwell_ms: int
    queue_timeout_ms: int
    def __init__(self, resource_role: _Optional[str] = ..., max_dwell_ms: _Optional[int] = ..., queue_timeout_ms: _Optional[int] = ...) -> None: ...

class AcquireLeaseResponse(_message.Message):
    __slots__ = ("status", "reason", "lease_id", "resource_role", "model", "digest", "expires_at_unix_ms", "declared_vram_bytes", "resident_before_acquire", "residency_memory_observed", "ensure_resident_ms", "observed_vram_bytes")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    DECLARED_VRAM_BYTES_FIELD_NUMBER: _ClassVar[int]
    RESIDENT_BEFORE_ACQUIRE_FIELD_NUMBER: _ClassVar[int]
    RESIDENCY_MEMORY_OBSERVED_FIELD_NUMBER: _ClassVar[int]
    ENSURE_RESIDENT_MS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_VRAM_BYTES_FIELD_NUMBER: _ClassVar[int]
    status: ResidencyLeaseStatus
    reason: str
    lease_id: str
    resource_role: str
    model: str
    digest: str
    expires_at_unix_ms: int
    declared_vram_bytes: int
    resident_before_acquire: bool
    residency_memory_observed: bool
    ensure_resident_ms: int
    observed_vram_bytes: int
    def __init__(self, status: _Optional[_Union[ResidencyLeaseStatus, str]] = ..., reason: _Optional[str] = ..., lease_id: _Optional[str] = ..., resource_role: _Optional[str] = ..., model: _Optional[str] = ..., digest: _Optional[str] = ..., expires_at_unix_ms: _Optional[int] = ..., declared_vram_bytes: _Optional[int] = ..., resident_before_acquire: _Optional[bool] = ..., residency_memory_observed: _Optional[bool] = ..., ensure_resident_ms: _Optional[int] = ..., observed_vram_bytes: _Optional[int] = ...) -> None: ...

class RenewLeaseRequest(_message.Message):
    __slots__ = ("lease_id", "max_dwell_ms")
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    MAX_DWELL_MS_FIELD_NUMBER: _ClassVar[int]
    lease_id: str
    max_dwell_ms: int
    def __init__(self, lease_id: _Optional[str] = ..., max_dwell_ms: _Optional[int] = ...) -> None: ...

class RenewLeaseResponse(_message.Message):
    __slots__ = ("status", "reason", "lease_id", "resource_role", "expires_at_unix_ms")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_MS_FIELD_NUMBER: _ClassVar[int]
    status: ResidencyLeaseStatus
    reason: str
    lease_id: str
    resource_role: str
    expires_at_unix_ms: int
    def __init__(self, status: _Optional[_Union[ResidencyLeaseStatus, str]] = ..., reason: _Optional[str] = ..., lease_id: _Optional[str] = ..., resource_role: _Optional[str] = ..., expires_at_unix_ms: _Optional[int] = ...) -> None: ...

class ReleaseLeaseRequest(_message.Message):
    __slots__ = ("lease_id",)
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    lease_id: str
    def __init__(self, lease_id: _Optional[str] = ...) -> None: ...

class ReleaseLeaseResponse(_message.Message):
    __slots__ = ("released",)
    RELEASED_FIELD_NUMBER: _ClassVar[int]
    released: bool
    def __init__(self, released: _Optional[bool] = ...) -> None: ...

class DecisionProbability(_message.Message):
    __slots__ = ("option", "probability")
    OPTION_FIELD_NUMBER: _ClassVar[int]
    PROBABILITY_FIELD_NUMBER: _ClassVar[int]
    option: str
    probability: float
    def __init__(self, option: _Optional[str] = ..., probability: _Optional[float] = ...) -> None: ...

class DecisionAnswer(_message.Message):
    __slots__ = ("question_id", "type", "choice", "score", "noul", "confidence", "probabilities")
    QUESTION_ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    NOUL_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    PROBABILITIES_FIELD_NUMBER: _ClassVar[int]
    question_id: str
    type: DecisionQuestionType
    choice: str
    score: float
    noul: float
    confidence: float
    probabilities: _containers.RepeatedCompositeFieldContainer[DecisionProbability]
    def __init__(self, question_id: _Optional[str] = ..., type: _Optional[_Union[DecisionQuestionType, str]] = ..., choice: _Optional[str] = ..., score: _Optional[float] = ..., noul: _Optional[float] = ..., confidence: _Optional[float] = ..., probabilities: _Optional[_Iterable[_Union[DecisionProbability, _Mapping]]] = ...) -> None: ...

class DecisionCandidate(_message.Message):
    __slots__ = ("provider", "resource_role", "locality", "status", "reason", "detail", "latency_ms")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    provider: str
    resource_role: str
    locality: str
    status: DecisionCandidateStatus
    reason: str
    detail: str
    latency_ms: int
    def __init__(self, provider: _Optional[str] = ..., resource_role: _Optional[str] = ..., locality: _Optional[str] = ..., status: _Optional[_Union[DecisionCandidateStatus, str]] = ..., reason: _Optional[str] = ..., detail: _Optional[str] = ..., latency_ms: _Optional[int] = ...) -> None: ...

class DecideResponse(_message.Message):
    __slots__ = ("answers", "provider", "model", "method", "usage", "error", "latency_ms", "candidates", "resource_role", "locality")
    ANSWERS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    USAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    answers: _containers.RepeatedCompositeFieldContainer[DecisionAnswer]
    provider: str
    model: str
    method: DecisionMethod
    usage: Usage
    error: InferenceError
    latency_ms: int
    candidates: _containers.RepeatedCompositeFieldContainer[DecisionCandidate]
    resource_role: str
    locality: str
    def __init__(self, answers: _Optional[_Iterable[_Union[DecisionAnswer, _Mapping]]] = ..., provider: _Optional[str] = ..., model: _Optional[str] = ..., method: _Optional[_Union[DecisionMethod, str]] = ..., usage: _Optional[_Union[Usage, _Mapping]] = ..., error: _Optional[_Union[InferenceError, _Mapping]] = ..., latency_ms: _Optional[int] = ..., candidates: _Optional[_Iterable[_Union[DecisionCandidate, _Mapping]]] = ..., resource_role: _Optional[str] = ..., locality: _Optional[str] = ...) -> None: ...

class DecideBatchItem(_message.Message):
    __slots__ = ("state", "state_json")
    STATE_FIELD_NUMBER: _ClassVar[int]
    STATE_JSON_FIELD_NUMBER: _ClassVar[int]
    state: str
    state_json: str
    def __init__(self, state: _Optional[str] = ..., state_json: _Optional[str] = ...) -> None: ...

class DecideBatchRequest(_message.Message):
    __slots__ = ("role", "questions", "items", "profile", "privacy_class", "privacy_provenance", "pin_resource_role")
    ROLE_FIELD_NUMBER: _ClassVar[int]
    QUESTIONS_FIELD_NUMBER: _ClassVar[int]
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    PIN_RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    role: str
    questions: _containers.RepeatedCompositeFieldContainer[DecisionQuestion]
    items: _containers.RepeatedCompositeFieldContainer[DecideBatchItem]
    profile: _gateway_pb2.Profile
    privacy_class: _gateway_pb2.PrivacyClass
    privacy_provenance: str
    pin_resource_role: str
    def __init__(self, role: _Optional[str] = ..., questions: _Optional[_Iterable[_Union[DecisionQuestion, _Mapping]]] = ..., items: _Optional[_Iterable[_Union[DecideBatchItem, _Mapping]]] = ..., profile: _Optional[_Union[_gateway_pb2.Profile, str]] = ..., privacy_class: _Optional[_Union[_gateway_pb2.PrivacyClass, str]] = ..., privacy_provenance: _Optional[str] = ..., pin_resource_role: _Optional[str] = ...) -> None: ...

class DecideBatchResponse(_message.Message):
    __slots__ = ("results", "usage")
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    USAGE_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[DecideResponse]
    usage: Usage
    def __init__(self, results: _Optional[_Iterable[_Union[DecideResponse, _Mapping]]] = ..., usage: _Optional[_Union[Usage, _Mapping]] = ...) -> None: ...
