import datetime

from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from buf.validate import validate_pb2 as _validate_pb2
from scenario_to_cloud.v1.identity import identity_pb2 as _identity_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PreviewDeploymentUpdateRequest(_message.Message):
    __slots__ = ("deployment_id", "target_id", "candidate_id", "manifest_json", "candidate_bundle_sha256", "candidate_bundle_size_bytes", "candidate_bundle_path", "data_compatibility", "candidate_release_digest", "candidate_source_revision")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_JSON_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_BUNDLE_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_BUNDLE_PATH_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    target_id: str
    candidate_id: str
    manifest_json: str
    candidate_bundle_sha256: str
    candidate_bundle_size_bytes: int
    candidate_bundle_path: str
    data_compatibility: str
    candidate_release_digest: str
    candidate_source_revision: str
    def __init__(self, deployment_id: _Optional[str] = ..., target_id: _Optional[str] = ..., candidate_id: _Optional[str] = ..., manifest_json: _Optional[str] = ..., candidate_bundle_sha256: _Optional[str] = ..., candidate_bundle_size_bytes: _Optional[int] = ..., candidate_bundle_path: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., candidate_release_digest: _Optional[str] = ..., candidate_source_revision: _Optional[str] = ...) -> None: ...

class DeploymentUpdatePreview(_message.Message):
    __slots__ = ("schema_version", "deployment_id", "target_id", "target_fingerprint", "deployment_fence", "current_bundle_sha256", "current_release_digest", "candidate_id", "candidate_manifest_digest", "candidate_bundle_sha256", "candidate_bundle_size_bytes", "plan_digest", "preview_json", "change_summary", "data_effects", "downtime_summary", "recovery_summary", "data_compatibility", "data_compatibility_evidence", "current_deployment_observed_at", "candidate_release_digest", "candidate_source_revision", "candidate_source_dirty", "candidate_release_trust_mode", "candidate_release_signer_key_id")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_FENCE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_BUNDLE_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    CHANGE_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DATA_EFFECTS_FIELD_NUMBER: _ClassVar[int]
    DOWNTIME_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_DEPLOYMENT_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_SOURCE_DIRTY_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_TRUST_MODE_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_SIGNER_KEY_ID_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    deployment_id: str
    target_id: str
    target_fingerprint: str
    deployment_fence: int
    current_bundle_sha256: str
    current_release_digest: str
    candidate_id: str
    candidate_manifest_digest: str
    candidate_bundle_sha256: str
    candidate_bundle_size_bytes: int
    plan_digest: str
    preview_json: str
    change_summary: str
    data_effects: _containers.RepeatedScalarFieldContainer[str]
    downtime_summary: str
    recovery_summary: str
    data_compatibility: str
    data_compatibility_evidence: str
    current_deployment_observed_at: str
    candidate_release_digest: str
    candidate_source_revision: str
    candidate_source_dirty: bool
    candidate_release_trust_mode: str
    candidate_release_signer_key_id: str
    def __init__(self, schema_version: _Optional[str] = ..., deployment_id: _Optional[str] = ..., target_id: _Optional[str] = ..., target_fingerprint: _Optional[str] = ..., deployment_fence: _Optional[int] = ..., current_bundle_sha256: _Optional[str] = ..., current_release_digest: _Optional[str] = ..., candidate_id: _Optional[str] = ..., candidate_manifest_digest: _Optional[str] = ..., candidate_bundle_sha256: _Optional[str] = ..., candidate_bundle_size_bytes: _Optional[int] = ..., plan_digest: _Optional[str] = ..., preview_json: _Optional[str] = ..., change_summary: _Optional[str] = ..., data_effects: _Optional[_Iterable[str]] = ..., downtime_summary: _Optional[str] = ..., recovery_summary: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., data_compatibility_evidence: _Optional[str] = ..., current_deployment_observed_at: _Optional[str] = ..., candidate_release_digest: _Optional[str] = ..., candidate_source_revision: _Optional[str] = ..., candidate_source_dirty: _Optional[bool] = ..., candidate_release_trust_mode: _Optional[str] = ..., candidate_release_signer_key_id: _Optional[str] = ...) -> None: ...

class ApplyDeploymentUpdateRequest(_message.Message):
    __slots__ = ("candidate", "reviewed_plan_digest", "request_key", "run_preflight", "expected_target_fingerprint", "expected_deployment_fence", "expected_current_bundle_sha256", "expected_current_release_digest")
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    RUN_PREFLIGHT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_TARGET_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_DEPLOYMENT_FENCE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    candidate: PreviewDeploymentUpdateRequest
    reviewed_plan_digest: str
    request_key: str
    run_preflight: bool
    expected_target_fingerprint: str
    expected_deployment_fence: int
    expected_current_bundle_sha256: str
    expected_current_release_digest: str
    def __init__(self, candidate: _Optional[_Union[PreviewDeploymentUpdateRequest, _Mapping]] = ..., reviewed_plan_digest: _Optional[str] = ..., request_key: _Optional[str] = ..., run_preflight: _Optional[bool] = ..., expected_target_fingerprint: _Optional[str] = ..., expected_deployment_fence: _Optional[int] = ..., expected_current_bundle_sha256: _Optional[str] = ..., expected_current_release_digest: _Optional[str] = ...) -> None: ...

class DeploymentUpdateAdmission(_message.Message):
    __slots__ = ("schema_version", "deployment_id", "operation_id", "candidate_id", "target_id", "target_fingerprint", "deployment_fence", "plan_digest", "request_key", "state", "replayed", "candidate_release_digest")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_FENCE_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REPLAYED_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    deployment_id: str
    operation_id: str
    candidate_id: str
    target_id: str
    target_fingerprint: str
    deployment_fence: int
    plan_digest: str
    request_key: str
    state: str
    replayed: bool
    candidate_release_digest: str
    def __init__(self, schema_version: _Optional[str] = ..., deployment_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., candidate_id: _Optional[str] = ..., target_id: _Optional[str] = ..., target_fingerprint: _Optional[str] = ..., deployment_fence: _Optional[int] = ..., plan_digest: _Optional[str] = ..., request_key: _Optional[str] = ..., state: _Optional[str] = ..., replayed: _Optional[bool] = ..., candidate_release_digest: _Optional[str] = ...) -> None: ...

class PreviewDeploymentRecoveryRequest(_message.Message):
    __slots__ = ("deployment_id", "action", "expected_current_bundle_sha256", "expected_current_release_digest", "last_good_release_digest", "review_ref", "data_compatibility", "idempotency_key")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    action: str
    expected_current_bundle_sha256: str
    expected_current_release_digest: str
    last_good_release_digest: str
    review_ref: str
    data_compatibility: str
    idempotency_key: str
    def __init__(self, deployment_id: _Optional[str] = ..., action: _Optional[str] = ..., expected_current_bundle_sha256: _Optional[str] = ..., expected_current_release_digest: _Optional[str] = ..., last_good_release_digest: _Optional[str] = ..., review_ref: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class DeploymentRecoveryPreview(_message.Message):
    __slots__ = ("deployment_id", "action", "current_bundle_sha256", "current_release_digest", "last_good_release_digest", "repair_bundle_sha256", "review_ref", "data_compatibility", "route_kind", "impact_summary", "preview_ref", "idempotency_key", "data_compatibility_declared")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REPAIR_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    ROUTE_KIND_FIELD_NUMBER: _ClassVar[int]
    IMPACT_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_DECLARED_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    action: str
    current_bundle_sha256: str
    current_release_digest: str
    last_good_release_digest: str
    repair_bundle_sha256: str
    review_ref: str
    data_compatibility: str
    route_kind: str
    impact_summary: str
    preview_ref: str
    idempotency_key: str
    data_compatibility_declared: bool
    def __init__(self, deployment_id: _Optional[str] = ..., action: _Optional[str] = ..., current_bundle_sha256: _Optional[str] = ..., current_release_digest: _Optional[str] = ..., last_good_release_digest: _Optional[str] = ..., repair_bundle_sha256: _Optional[str] = ..., review_ref: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., route_kind: _Optional[str] = ..., impact_summary: _Optional[str] = ..., preview_ref: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., data_compatibility_declared: _Optional[bool] = ...) -> None: ...

class StartDeploymentRecoveryRequest(_message.Message):
    __slots__ = ("deployment_id", "action", "expected_current_bundle_sha256", "last_good_release_digest", "review_ref", "preview_ref", "data_compatibility", "idempotency_key")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    action: str
    expected_current_bundle_sha256: str
    last_good_release_digest: str
    review_ref: str
    preview_ref: str
    data_compatibility: str
    idempotency_key: str
    def __init__(self, deployment_id: _Optional[str] = ..., action: _Optional[str] = ..., expected_current_bundle_sha256: _Optional[str] = ..., last_good_release_digest: _Optional[str] = ..., review_ref: _Optional[str] = ..., preview_ref: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class GetDeploymentRecoveryOperationRequest(_message.Message):
    __slots__ = ("deployment_id", "operation_id")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    operation_id: str
    def __init__(self, deployment_id: _Optional[str] = ..., operation_id: _Optional[str] = ...) -> None: ...

class FindDeploymentRecoveryOperationRequest(_message.Message):
    __slots__ = ("deployment_id", "idempotency_key")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    idempotency_key: str
    def __init__(self, deployment_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class DeploymentRecoveryOperation(_message.Message):
    __slots__ = ("schema_version", "deployment_id", "operation_id", "idempotency_key", "action", "status", "expected_current_bundle_sha256", "last_good_release_digest", "review_ref", "preview_ref", "data_compatibility", "receipt_json", "error", "release_digest")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CURRENT_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    deployment_id: str
    operation_id: str
    idempotency_key: str
    action: str
    status: str
    expected_current_bundle_sha256: str
    last_good_release_digest: str
    review_ref: str
    preview_ref: str
    data_compatibility: str
    receipt_json: str
    error: str
    release_digest: str
    def __init__(self, schema_version: _Optional[str] = ..., deployment_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., action: _Optional[str] = ..., status: _Optional[str] = ..., expected_current_bundle_sha256: _Optional[str] = ..., last_good_release_digest: _Optional[str] = ..., review_ref: _Optional[str] = ..., preview_ref: _Optional[str] = ..., data_compatibility: _Optional[str] = ..., receipt_json: _Optional[str] = ..., error: _Optional[str] = ..., release_digest: _Optional[str] = ...) -> None: ...

class CreateDeploymentRequest(_message.Message):
    __slots__ = ("name", "manifest_json", "bundle_path", "bundle_sha256", "bundle_size_bytes")
    NAME_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_JSON_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_PATH_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    name: str
    manifest_json: str
    bundle_path: str
    bundle_sha256: str
    bundle_size_bytes: int
    def __init__(self, name: _Optional[str] = ..., manifest_json: _Optional[str] = ..., bundle_path: _Optional[str] = ..., bundle_sha256: _Optional[str] = ..., bundle_size_bytes: _Optional[int] = ...) -> None: ...

class CreateDeploymentResponse(_message.Message):
    __slots__ = ("schema_version", "ref", "created")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    ref: _identity_pb2.DeploymentRef
    created: bool
    def __init__(self, schema_version: _Optional[str] = ..., ref: _Optional[_Union[_identity_pb2.DeploymentRef, _Mapping]] = ..., created: _Optional[bool] = ...) -> None: ...

class DeploymentSelector(_message.Message):
    __slots__ = ("id", "scenario_id", "environment", "domain", "host")
    ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_ID_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    HOST_FIELD_NUMBER: _ClassVar[int]
    id: str
    scenario_id: str
    environment: str
    domain: str
    host: str
    def __init__(self, id: _Optional[str] = ..., scenario_id: _Optional[str] = ..., environment: _Optional[str] = ..., domain: _Optional[str] = ..., host: _Optional[str] = ...) -> None: ...

class ResolveDeploymentRequest(_message.Message):
    __slots__ = ("selector",)
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    selector: DeploymentSelector
    def __init__(self, selector: _Optional[_Union[DeploymentSelector, _Mapping]] = ...) -> None: ...

class ResolveDeploymentResponse(_message.Message):
    __slots__ = ("schema_version", "ref")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    ref: _identity_pb2.DeploymentRef
    def __init__(self, schema_version: _Optional[str] = ..., ref: _Optional[_Union[_identity_pb2.DeploymentRef, _Mapping]] = ...) -> None: ...

class GetDeploymentRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetDeploymentResponse(_message.Message):
    __slots__ = ("schema_version", "deployment")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    deployment: Deployment
    def __init__(self, schema_version: _Optional[str] = ..., deployment: _Optional[_Union[Deployment, _Mapping]] = ...) -> None: ...

class ListDeploymentsRequest(_message.Message):
    __slots__ = ("scenario_id", "environment", "status", "page_size", "page_token")
    SCENARIO_ID_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    scenario_id: str
    environment: str
    status: str
    page_size: int
    page_token: str
    def __init__(self, scenario_id: _Optional[str] = ..., environment: _Optional[str] = ..., status: _Optional[str] = ..., page_size: _Optional[int] = ..., page_token: _Optional[str] = ...) -> None: ...

class ListDeploymentsResponse(_message.Message):
    __slots__ = ("schema_version", "deployments", "next_page_token")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    deployments: _containers.RepeatedCompositeFieldContainer[DeploymentSummary]
    next_page_token: str
    def __init__(self, schema_version: _Optional[str] = ..., deployments: _Optional[_Iterable[_Union[DeploymentSummary, _Mapping]]] = ..., next_page_token: _Optional[str] = ...) -> None: ...

class DeploymentSummary(_message.Message):
    __slots__ = ("ref", "name", "status", "domain", "error_message", "progress_step", "progress_percent", "created_at", "last_deployed_at")
    REF_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_STEP_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_PERCENT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_DEPLOYED_AT_FIELD_NUMBER: _ClassVar[int]
    ref: _identity_pb2.DeploymentRef
    name: str
    status: str
    domain: str
    error_message: str
    progress_step: str
    progress_percent: float
    created_at: _timestamp_pb2.Timestamp
    last_deployed_at: _timestamp_pb2.Timestamp
    def __init__(self, ref: _Optional[_Union[_identity_pb2.DeploymentRef, _Mapping]] = ..., name: _Optional[str] = ..., status: _Optional[str] = ..., domain: _Optional[str] = ..., error_message: _Optional[str] = ..., progress_step: _Optional[str] = ..., progress_percent: _Optional[float] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_deployed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Deployment(_message.Message):
    __slots__ = ("ref", "name", "status", "domain", "fence", "manifest", "bundle_sha256", "error_message", "error_step", "progress_step", "progress_percent", "created_at", "updated_at", "last_deployed_at", "last_inspected_at", "desired_state")
    REF_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_FIELD_NUMBER: _ClassVar[int]
    FENCE_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_STEP_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_STEP_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_PERCENT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_DEPLOYED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_INSPECTED_AT_FIELD_NUMBER: _ClassVar[int]
    DESIRED_STATE_FIELD_NUMBER: _ClassVar[int]
    ref: _identity_pb2.DeploymentRef
    name: str
    status: str
    domain: str
    fence: int
    manifest: _struct_pb2.Struct
    bundle_sha256: str
    error_message: str
    error_step: str
    progress_step: str
    progress_percent: float
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    last_deployed_at: _timestamp_pb2.Timestamp
    last_inspected_at: _timestamp_pb2.Timestamp
    desired_state: str
    def __init__(self, ref: _Optional[_Union[_identity_pb2.DeploymentRef, _Mapping]] = ..., name: _Optional[str] = ..., status: _Optional[str] = ..., domain: _Optional[str] = ..., fence: _Optional[int] = ..., manifest: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., bundle_sha256: _Optional[str] = ..., error_message: _Optional[str] = ..., error_step: _Optional[str] = ..., progress_step: _Optional[str] = ..., progress_percent: _Optional[float] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_deployed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_inspected_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., desired_state: _Optional[str] = ...) -> None: ...
