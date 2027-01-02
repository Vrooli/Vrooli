from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetProfileRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetProfileResponse(_message.Message):
    __slots__ = ("profile", "readiness", "deployment_manager_profile_id")
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_MANAGER_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    profile: StagingProfile
    readiness: StagingReadiness
    deployment_manager_profile_id: str
    def __init__(self, profile: _Optional[_Union[StagingProfile, _Mapping]] = ..., readiness: _Optional[_Union[StagingReadiness, _Mapping]] = ..., deployment_manager_profile_id: _Optional[str] = ...) -> None: ...

class StagingProfile(_message.Message):
    __slots__ = ("id", "scenario", "environment", "domain", "provider", "offer", "regions", "cap_currency", "cap_minor_units", "approval", "health_path")
    ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    CAP_CURRENCY_FIELD_NUMBER: _ClassVar[int]
    CAP_MINOR_UNITS_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_FIELD_NUMBER: _ClassVar[int]
    HEALTH_PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    scenario: str
    environment: str
    domain: str
    provider: str
    offer: str
    regions: _containers.RepeatedScalarFieldContainer[str]
    cap_currency: str
    cap_minor_units: int
    approval: str
    health_path: str
    def __init__(self, id: _Optional[str] = ..., scenario: _Optional[str] = ..., environment: _Optional[str] = ..., domain: _Optional[str] = ..., provider: _Optional[str] = ..., offer: _Optional[str] = ..., regions: _Optional[_Iterable[str]] = ..., cap_currency: _Optional[str] = ..., cap_minor_units: _Optional[int] = ..., approval: _Optional[str] = ..., health_path: _Optional[str] = ...) -> None: ...

class StagingReadiness(_message.Message):
    __slots__ = ("state", "reasons")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    state: str
    reasons: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, state: _Optional[str] = ..., reasons: _Optional[_Iterable[str]] = ...) -> None: ...

class ListOperationsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListOperationsResponse(_message.Message):
    __slots__ = ("operations",)
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    operations: _containers.RepeatedCompositeFieldContainer[StagingOperation]
    def __init__(self, operations: _Optional[_Iterable[_Union[StagingOperation, _Mapping]]] = ...) -> None: ...

class GetOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class GetOperationResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: StagingOperation
    def __init__(self, operation: _Optional[_Union[StagingOperation, _Mapping]] = ...) -> None: ...

class StagingOperation(_message.Message):
    __slots__ = ("operation_id", "release_id", "profile_id", "status", "active_stage", "error", "updated_at", "cloud_spend_quote_idempotency_key", "cloud_compute_manager_instance_id", "cloud_step", "resume_available", "resume_reason", "tls", "certificate")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    CLOUD_SPEND_QUOTE_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CLOUD_COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    CLOUD_STEP_FIELD_NUMBER: _ClassVar[int]
    RESUME_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    RESUME_REASON_FIELD_NUMBER: _ClassVar[int]
    TLS_FIELD_NUMBER: _ClassVar[int]
    CERTIFICATE_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    release_id: str
    profile_id: str
    status: str
    active_stage: str
    error: str
    updated_at: str
    cloud_spend_quote_idempotency_key: str
    cloud_compute_manager_instance_id: str
    cloud_step: StagingCloudStep
    resume_available: bool
    resume_reason: str
    tls: StagingTLS
    certificate: StagingCertificate
    def __init__(self, operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., status: _Optional[str] = ..., active_stage: _Optional[str] = ..., error: _Optional[str] = ..., updated_at: _Optional[str] = ..., cloud_spend_quote_idempotency_key: _Optional[str] = ..., cloud_compute_manager_instance_id: _Optional[str] = ..., cloud_step: _Optional[_Union[StagingCloudStep, _Mapping]] = ..., resume_available: _Optional[bool] = ..., resume_reason: _Optional[str] = ..., tls: _Optional[_Union[StagingTLS, _Mapping]] = ..., certificate: _Optional[_Union[StagingCertificate, _Mapping]] = ...) -> None: ...

class StagingTLS(_message.Message):
    __slots__ = ("state", "reason", "sampled_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SAMPLED_AT_FIELD_NUMBER: _ClassVar[int]
    state: str
    reason: str
    sampled_at: str
    def __init__(self, state: _Optional[str] = ..., reason: _Optional[str] = ..., sampled_at: _Optional[str] = ...) -> None: ...

class StagingCertificate(_message.Message):
    __slots__ = ("state", "not_after", "sampled_at", "renewal", "renewal_reason", "reason")
    STATE_FIELD_NUMBER: _ClassVar[int]
    NOT_AFTER_FIELD_NUMBER: _ClassVar[int]
    SAMPLED_AT_FIELD_NUMBER: _ClassVar[int]
    RENEWAL_FIELD_NUMBER: _ClassVar[int]
    RENEWAL_REASON_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    state: str
    not_after: str
    sampled_at: str
    renewal: str
    renewal_reason: str
    reason: str
    def __init__(self, state: _Optional[str] = ..., not_after: _Optional[str] = ..., sampled_at: _Optional[str] = ..., renewal: _Optional[str] = ..., renewal_reason: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class StagingCloudStep(_message.Message):
    __slots__ = ("state", "reason", "deployment_id", "owner_operation_id", "request_key", "request_digest", "receipt_json", "verification_receipt_json", "updated_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    state: str
    reason: str
    deployment_id: str
    owner_operation_id: str
    request_key: str
    request_digest: str
    receipt_json: str
    verification_receipt_json: str
    updated_at: str
    def __init__(self, state: _Optional[str] = ..., reason: _Optional[str] = ..., deployment_id: _Optional[str] = ..., owner_operation_id: _Optional[str] = ..., request_key: _Optional[str] = ..., request_digest: _Optional[str] = ..., receipt_json: _Optional[str] = ..., verification_receipt_json: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class CheckStartRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class CheckStartResponse(_message.Message):
    __slots__ = ("state", "reasons", "profile_id", "deployment_manager_called")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_MANAGER_CALLED_FIELD_NUMBER: _ClassVar[int]
    state: str
    reasons: _containers.RepeatedScalarFieldContainer[str]
    profile_id: str
    deployment_manager_called: bool
    def __init__(self, state: _Optional[str] = ..., reasons: _Optional[_Iterable[str]] = ..., profile_id: _Optional[str] = ..., deployment_manager_called: _Optional[bool] = ...) -> None: ...

class ResumeOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class ResumeOperationResponse(_message.Message):
    __slots__ = ("operation", "blocked_reason")
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_REASON_FIELD_NUMBER: _ClassVar[int]
    operation: StagingOperation
    blocked_reason: str
    def __init__(self, operation: _Optional[_Union[StagingOperation, _Mapping]] = ..., blocked_reason: _Optional[str] = ...) -> None: ...

class GetRecoveryRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class PreviewRecoveryRequest(_message.Message):
    __slots__ = ("operation_id", "compatibility_confirmed")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    COMPATIBILITY_CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    compatibility_confirmed: bool
    def __init__(self, operation_id: _Optional[str] = ..., compatibility_confirmed: _Optional[bool] = ...) -> None: ...

class ConfirmRecoveryRequest(_message.Message):
    __slots__ = ("operation_id", "confirmed_preview_ref", "confirmed")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    confirmed_preview_ref: str
    confirmed: bool
    def __init__(self, operation_id: _Optional[str] = ..., confirmed_preview_ref: _Optional[str] = ..., confirmed: _Optional[bool] = ...) -> None: ...

class StagingRecovery(_message.Message):
    __slots__ = ("state", "reason", "operation_id", "deployment_id", "current_release_digest", "current_bundle_sha256", "last_good_release_digest", "last_good_bundle_sha256", "review_ref", "data_compatibility", "preview_ref", "route_kind", "impact_summary", "recovery_operation_id", "recovery_status", "recovery_error", "recovery_receipt_json")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    ROUTE_KIND_FIELD_NUMBER: _ClassVar[int]
    IMPACT_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_ERROR_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    state: str
    reason: str
    operation_id: str
    deployment_id: str
    current_release_digest: str
    current_bundle_sha256: str
    last_good_release_digest: str
    last_good_bundle_sha256: str
    review_ref: str
    data_compatibility: str
    preview_ref: str
    route_kind: str
    impact_summary: str
    recovery_operation_id: str
    recovery_status: str
    recovery_error: str
    recovery_receipt_json: str
    def __init__(self, state: _Optional[str] = ..., reason: _Optional[str] = ..., operation_id: _Optional[str] = ..., deployment_id: _Optional[str] = ..., current_release_digest: _Optional[str] = ..., current_bundle_sha256: _Optional[str] = ..., last_good_release_digest: _Optional[str] = ..., last_good_bundle_sha256: _Optional[str] = ..., review_ref: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., preview_ref: _Optional[str] = ..., route_kind: _Optional[str] = ..., impact_summary: _Optional[str] = ..., recovery_operation_id: _Optional[str] = ..., recovery_status: _Optional[str] = ..., recovery_error: _Optional[str] = ..., recovery_receipt_json: _Optional[str] = ...) -> None: ...
