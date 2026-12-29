import datetime

from buf.validate import validate_pb2 as _validate_pb2
from compute_manager.v1.instance import instance_pb2 as _instance_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReceiptOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RECEIPT_OUTCOME_UNSPECIFIED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_PREPARED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_STAGED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_PUBLISHED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_VERIFIED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_FAILED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_AMBIGUOUS: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_UNAVAILABLE: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_IN_REVIEW: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_REFUSED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_HALTED: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_WITHDRAWN: _ClassVar[ReceiptOutcome]
    RECEIPT_OUTCOME_NEEDS_PERSON: _ClassVar[ReceiptOutcome]

class CloudTeardownState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLOUD_TEARDOWN_STATE_UNSPECIFIED: _ClassVar[CloudTeardownState]
    CLOUD_TEARDOWN_STATE_PENDING: _ClassVar[CloudTeardownState]
    CLOUD_TEARDOWN_STATE_RELEASED: _ClassVar[CloudTeardownState]
    CLOUD_TEARDOWN_STATE_REFUSED: _ClassVar[CloudTeardownState]
    CLOUD_TEARDOWN_STATE_FAILED: _ClassVar[CloudTeardownState]
    CLOUD_TEARDOWN_STATE_AMBIGUOUS: _ClassVar[CloudTeardownState]

class CloudLeaseRenewalState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLOUD_LEASE_RENEWAL_STATE_UNSPECIFIED: _ClassVar[CloudLeaseRenewalState]
    CLOUD_LEASE_RENEWAL_STATE_DUE: _ClassVar[CloudLeaseRenewalState]
    CLOUD_LEASE_RENEWAL_STATE_PENDING: _ClassVar[CloudLeaseRenewalState]
    CLOUD_LEASE_RENEWAL_STATE_RENEWED: _ClassVar[CloudLeaseRenewalState]
    CLOUD_LEASE_RENEWAL_STATE_BLOCKED: _ClassVar[CloudLeaseRenewalState]

class ReleaseOperationStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RELEASE_OPERATION_STATUS_UNSPECIFIED: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_QUEUED: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_RUNNING: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_COMPLETE: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_FAILED: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_CANCELED: _ClassVar[ReleaseOperationStatus]
    RELEASE_OPERATION_STATUS_AMBIGUOUS: _ClassVar[ReleaseOperationStatus]

class CloudTeardownIntent(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLOUD_TEARDOWN_INTENT_UNSPECIFIED: _ClassVar[CloudTeardownIntent]
    CLOUD_TEARDOWN_INTENT_CHECK: _ClassVar[CloudTeardownIntent]
    CLOUD_TEARDOWN_INTENT_CANCEL_RESERVATION: _ClassVar[CloudTeardownIntent]
    CLOUD_TEARDOWN_INTENT_RETRY: _ClassVar[CloudTeardownIntent]
    CLOUD_TEARDOWN_INTENT_IMPORT_RETIREMENT: _ClassVar[CloudTeardownIntent]
RECEIPT_OUTCOME_UNSPECIFIED: ReceiptOutcome
RECEIPT_OUTCOME_PREPARED: ReceiptOutcome
RECEIPT_OUTCOME_STAGED: ReceiptOutcome
RECEIPT_OUTCOME_PUBLISHED: ReceiptOutcome
RECEIPT_OUTCOME_VERIFIED: ReceiptOutcome
RECEIPT_OUTCOME_FAILED: ReceiptOutcome
RECEIPT_OUTCOME_AMBIGUOUS: ReceiptOutcome
RECEIPT_OUTCOME_UNAVAILABLE: ReceiptOutcome
RECEIPT_OUTCOME_IN_REVIEW: ReceiptOutcome
RECEIPT_OUTCOME_REFUSED: ReceiptOutcome
RECEIPT_OUTCOME_HALTED: ReceiptOutcome
RECEIPT_OUTCOME_WITHDRAWN: ReceiptOutcome
RECEIPT_OUTCOME_NEEDS_PERSON: ReceiptOutcome
CLOUD_TEARDOWN_STATE_UNSPECIFIED: CloudTeardownState
CLOUD_TEARDOWN_STATE_PENDING: CloudTeardownState
CLOUD_TEARDOWN_STATE_RELEASED: CloudTeardownState
CLOUD_TEARDOWN_STATE_REFUSED: CloudTeardownState
CLOUD_TEARDOWN_STATE_FAILED: CloudTeardownState
CLOUD_TEARDOWN_STATE_AMBIGUOUS: CloudTeardownState
CLOUD_LEASE_RENEWAL_STATE_UNSPECIFIED: CloudLeaseRenewalState
CLOUD_LEASE_RENEWAL_STATE_DUE: CloudLeaseRenewalState
CLOUD_LEASE_RENEWAL_STATE_PENDING: CloudLeaseRenewalState
CLOUD_LEASE_RENEWAL_STATE_RENEWED: CloudLeaseRenewalState
CLOUD_LEASE_RENEWAL_STATE_BLOCKED: CloudLeaseRenewalState
RELEASE_OPERATION_STATUS_UNSPECIFIED: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_QUEUED: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_RUNNING: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_COMPLETE: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_FAILED: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_CANCELED: ReleaseOperationStatus
RELEASE_OPERATION_STATUS_AMBIGUOUS: ReleaseOperationStatus
CLOUD_TEARDOWN_INTENT_UNSPECIFIED: CloudTeardownIntent
CLOUD_TEARDOWN_INTENT_CHECK: CloudTeardownIntent
CLOUD_TEARDOWN_INTENT_CANCEL_RESERVATION: CloudTeardownIntent
CLOUD_TEARDOWN_INTENT_RETRY: CloudTeardownIntent
CLOUD_TEARDOWN_INTENT_IMPORT_RETIREMENT: CloudTeardownIntent

class TargetIdentity(_message.Message):
    __slots__ = ("id", "platform", "os", "architecture", "format")
    ID_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCHITECTURE_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    id: str
    platform: str
    os: str
    architecture: str
    format: str
    def __init__(self, id: _Optional[str] = ..., platform: _Optional[str] = ..., os: _Optional[str] = ..., architecture: _Optional[str] = ..., format: _Optional[str] = ...) -> None: ...

class CandidateArtifact(_message.Message):
    __slots__ = ("target", "immutable_ref", "digest", "size_bytes", "signature_digest", "signer_ref")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    IMMUTABLE_REF_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SIGNATURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    SIGNER_REF_FIELD_NUMBER: _ClassVar[int]
    target: TargetIdentity
    immutable_ref: str
    digest: str
    size_bytes: int
    signature_digest: str
    signer_ref: str
    def __init__(self, target: _Optional[_Union[TargetIdentity, _Mapping]] = ..., immutable_ref: _Optional[str] = ..., digest: _Optional[str] = ..., size_bytes: _Optional[int] = ..., signature_digest: _Optional[str] = ..., signer_ref: _Optional[str] = ...) -> None: ...

class CapabilityDeclaration(_message.Message):
    __slots__ = ("support_owner", "incident_owner", "customer_contact", "release_authority", "rollback_authority", "degraded_mode_authority")
    SUPPORT_OWNER_FIELD_NUMBER: _ClassVar[int]
    INCIDENT_OWNER_FIELD_NUMBER: _ClassVar[int]
    CUSTOMER_CONTACT_FIELD_NUMBER: _ClassVar[int]
    RELEASE_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    ROLLBACK_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_MODE_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    support_owner: str
    incident_owner: str
    customer_contact: str
    release_authority: str
    rollback_authority: str
    degraded_mode_authority: str
    def __init__(self, support_owner: _Optional[str] = ..., incident_owner: _Optional[str] = ..., customer_contact: _Optional[str] = ..., release_authority: _Optional[str] = ..., rollback_authority: _Optional[str] = ..., degraded_mode_authority: _Optional[str] = ...) -> None: ...

class Candidate(_message.Message):
    __slots__ = ("source_revision", "profile_revision", "build_inputs", "dependency_lock_digest", "policy_digest", "artifacts", "candidate_id", "capability_declaration")
    class BuildInputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    BUILD_INPUTS_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCY_LOCK_DIGEST_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_DECLARATION_FIELD_NUMBER: _ClassVar[int]
    source_revision: str
    profile_revision: str
    build_inputs: _containers.ScalarMap[str, str]
    dependency_lock_digest: str
    policy_digest: str
    artifacts: _containers.RepeatedCompositeFieldContainer[CandidateArtifact]
    candidate_id: str
    capability_declaration: CapabilityDeclaration
    def __init__(self, source_revision: _Optional[str] = ..., profile_revision: _Optional[str] = ..., build_inputs: _Optional[_Mapping[str, str]] = ..., dependency_lock_digest: _Optional[str] = ..., policy_digest: _Optional[str] = ..., artifacts: _Optional[_Iterable[_Union[CandidateArtifact, _Mapping]]] = ..., candidate_id: _Optional[str] = ..., capability_declaration: _Optional[_Union[CapabilityDeclaration, _Mapping]] = ...) -> None: ...

class CandidateIntent(_message.Message):
    __slots__ = ("scenario", "profile_id", "candidate_commit", "profile_revision", "policy_digest", "capability_declaration", "targets", "channel", "policy_version", "destination_revision_id", "authorization_epoch", "source_release_digest", "expected_linux_signer_ref", "expected_signer_ref", "installation_scopes")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_COMMIT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_DECLARATION_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZATION_EPOCH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_LINUX_SIGNER_REF_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SIGNER_REF_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_SCOPES_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    profile_id: str
    candidate_commit: str
    profile_revision: str
    policy_digest: str
    capability_declaration: CapabilityDeclaration
    targets: _containers.RepeatedCompositeFieldContainer[TargetIdentity]
    channel: str
    policy_version: int
    destination_revision_id: str
    authorization_epoch: int
    source_release_digest: str
    expected_linux_signer_ref: str
    expected_signer_ref: str
    installation_scopes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, scenario: _Optional[str] = ..., profile_id: _Optional[str] = ..., candidate_commit: _Optional[str] = ..., profile_revision: _Optional[str] = ..., policy_digest: _Optional[str] = ..., capability_declaration: _Optional[_Union[CapabilityDeclaration, _Mapping]] = ..., targets: _Optional[_Iterable[_Union[TargetIdentity, _Mapping]]] = ..., channel: _Optional[str] = ..., policy_version: _Optional[int] = ..., destination_revision_id: _Optional[str] = ..., authorization_epoch: _Optional[int] = ..., source_release_digest: _Optional[str] = ..., expected_linux_signer_ref: _Optional[str] = ..., expected_signer_ref: _Optional[str] = ..., installation_scopes: _Optional[_Iterable[str]] = ...) -> None: ...

class CandidateIntentRecord(_message.Message):
    __slots__ = ("candidate_intent_id", "intent", "created_at")
    CANDIDATE_INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    candidate_intent_id: str
    intent: CandidateIntent
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, candidate_intent_id: _Optional[str] = ..., intent: _Optional[_Union[CandidateIntent, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CandidatePreparationContext(_message.Message):
    __slots__ = ("profile_id", "scenario", "profile_version", "profile_revision", "policy_version", "policy_digest", "linux_signer_ref", "signer_ref", "target", "installation_scopes")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PROFILE_VERSION_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    LINUX_SIGNER_REF_FIELD_NUMBER: _ClassVar[int]
    SIGNER_REF_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_SCOPES_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    scenario: str
    profile_version: int
    profile_revision: str
    policy_version: int
    policy_digest: str
    linux_signer_ref: str
    signer_ref: str
    target: TargetIdentity
    installation_scopes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, profile_id: _Optional[str] = ..., scenario: _Optional[str] = ..., profile_version: _Optional[int] = ..., profile_revision: _Optional[str] = ..., policy_version: _Optional[int] = ..., policy_digest: _Optional[str] = ..., linux_signer_ref: _Optional[str] = ..., signer_ref: _Optional[str] = ..., target: _Optional[_Union[TargetIdentity, _Mapping]] = ..., installation_scopes: _Optional[_Iterable[str]] = ...) -> None: ...

class DestinationRevision(_message.Message):
    __slots__ = ("kind", "destination_id", "configuration_digest", "channel", "expected_channel_revision", "destination_revision_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CHANNEL_REVISION_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    destination_id: str
    configuration_digest: str
    channel: str
    expected_channel_revision: str
    destination_revision_id: str
    def __init__(self, kind: _Optional[str] = ..., destination_id: _Optional[str] = ..., configuration_digest: _Optional[str] = ..., channel: _Optional[str] = ..., expected_channel_revision: _Optional[str] = ..., destination_revision_id: _Optional[str] = ...) -> None: ...

class ReviewBinding(_message.Message):
    __slots__ = ("candidate_id", "destination_revision_id", "targets", "channel", "evidence_set_digest", "policy_digest", "authorization_epoch", "review_id")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_SET_DIGEST_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZATION_EPOCH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    destination_revision_id: str
    targets: _containers.RepeatedScalarFieldContainer[str]
    channel: str
    evidence_set_digest: str
    policy_digest: str
    authorization_epoch: int
    review_id: str
    def __init__(self, candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., targets: _Optional[_Iterable[str]] = ..., channel: _Optional[str] = ..., evidence_set_digest: _Optional[str] = ..., policy_digest: _Optional[str] = ..., authorization_epoch: _Optional[int] = ..., review_id: _Optional[str] = ...) -> None: ...

class PublicationReceipt(_message.Message):
    __slots__ = ("candidate_id", "destination_revision_id", "target_id", "artifact_digest", "destination_object", "producer", "external_receipt", "outcome", "observed_at")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_OBJECT_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    destination_revision_id: str
    target_id: str
    artifact_digest: str
    destination_object: str
    producer: str
    external_receipt: str
    outcome: ReceiptOutcome
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., target_id: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., destination_object: _Optional[str] = ..., producer: _Optional[str] = ..., external_receipt: _Optional[str] = ..., outcome: _Optional[_Union[ReceiptOutcome, str]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ClientUpdateReceipt(_message.Message):
    __slots__ = ("candidate_id", "predecessor_ref", "successor_digest", "target_id", "verified_version", "outcome", "producer", "external_receipt", "observed_at", "windows")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    PREDECESSOR_REF_FIELD_NUMBER: _ClassVar[int]
    SUCCESSOR_DIGEST_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_VERSION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    predecessor_ref: str
    successor_digest: str
    target_id: str
    verified_version: str
    outcome: ReceiptOutcome
    producer: str
    external_receipt: str
    observed_at: _timestamp_pb2.Timestamp
    windows: WindowsClientReadback
    def __init__(self, candidate_id: _Optional[str] = ..., predecessor_ref: _Optional[str] = ..., successor_digest: _Optional[str] = ..., target_id: _Optional[str] = ..., verified_version: _Optional[str] = ..., outcome: _Optional[_Union[ReceiptOutcome, str]] = ..., producer: _Optional[str] = ..., external_receipt: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., windows: _Optional[_Union[WindowsClientReadback, _Mapping]] = ...) -> None: ...

class WindowsClientReadback(_message.Message):
    __slots__ = ("installer", "download", "installer_bytes", "executable", "uninstaller", "payload", "files", "bytes", "from_version", "saved_task", "reopened_task")
    INSTALLER_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_FIELD_NUMBER: _ClassVar[int]
    INSTALLER_BYTES_FIELD_NUMBER: _ClassVar[int]
    EXECUTABLE_FIELD_NUMBER: _ClassVar[int]
    UNINSTALLER_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    FROM_VERSION_FIELD_NUMBER: _ClassVar[int]
    SAVED_TASK_FIELD_NUMBER: _ClassVar[int]
    REOPENED_TASK_FIELD_NUMBER: _ClassVar[int]
    installer: str
    download: str
    installer_bytes: int
    executable: str
    uninstaller: str
    payload: str
    files: int
    bytes: int
    from_version: str
    saved_task: str
    reopened_task: str
    def __init__(self, installer: _Optional[str] = ..., download: _Optional[str] = ..., installer_bytes: _Optional[int] = ..., executable: _Optional[str] = ..., uninstaller: _Optional[str] = ..., payload: _Optional[str] = ..., files: _Optional[int] = ..., bytes: _Optional[int] = ..., from_version: _Optional[str] = ..., saved_task: _Optional[str] = ..., reopened_task: _Optional[str] = ...) -> None: ...

class RecoveryReceipt(_message.Message):
    __slots__ = ("release_id", "candidate_id", "destination_revision_id", "deployment_id", "action", "outcome", "health", "external_receipt", "observed_at", "dry_run", "bundle_sha256", "release_digest", "preview_ref")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    candidate_id: str
    destination_revision_id: str
    deployment_id: str
    action: str
    outcome: str
    health: str
    external_receipt: str
    observed_at: _timestamp_pb2.Timestamp
    dry_run: bool
    bundle_sha256: str
    release_digest: str
    preview_ref: str
    def __init__(self, release_id: _Optional[str] = ..., candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., deployment_id: _Optional[str] = ..., action: _Optional[str] = ..., outcome: _Optional[str] = ..., health: _Optional[str] = ..., external_receipt: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., dry_run: _Optional[bool] = ..., bundle_sha256: _Optional[str] = ..., release_digest: _Optional[str] = ..., preview_ref: _Optional[str] = ...) -> None: ...

class ReleaseOperation(_message.Message):
    __slots__ = ("operation_id", "release_id", "profile_id", "idempotency_key", "status", "active_stage", "error", "created_at", "updated_at", "completed_at", "cloud_step", "cloud_spend_quote_idempotency_key", "cloud_compute_manager_instance_id", "cloud_acquire_idempotency_key", "cloud_acquire_region", "cloud_acquire_receipt", "cloud_teardown_receipt", "cloud_lease_renewal_receipt")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STAGE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    CLOUD_STEP_FIELD_NUMBER: _ClassVar[int]
    CLOUD_SPEND_QUOTE_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CLOUD_COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    CLOUD_ACQUIRE_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CLOUD_ACQUIRE_REGION_FIELD_NUMBER: _ClassVar[int]
    CLOUD_ACQUIRE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    CLOUD_TEARDOWN_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    CLOUD_LEASE_RENEWAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    release_id: str
    profile_id: str
    idempotency_key: str
    status: ReleaseOperationStatus
    active_stage: str
    error: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    cloud_step: ReleaseCloudStep
    cloud_spend_quote_idempotency_key: str
    cloud_compute_manager_instance_id: str
    cloud_acquire_idempotency_key: str
    cloud_acquire_region: str
    cloud_acquire_receipt: CloudAcquireReceipt
    cloud_teardown_receipt: CloudTeardownReceipt
    cloud_lease_renewal_receipt: CloudLeaseRenewalReceipt
    def __init__(self, operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., status: _Optional[_Union[ReleaseOperationStatus, str]] = ..., active_stage: _Optional[str] = ..., error: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cloud_step: _Optional[_Union[ReleaseCloudStep, _Mapping]] = ..., cloud_spend_quote_idempotency_key: _Optional[str] = ..., cloud_compute_manager_instance_id: _Optional[str] = ..., cloud_acquire_idempotency_key: _Optional[str] = ..., cloud_acquire_region: _Optional[str] = ..., cloud_acquire_receipt: _Optional[_Union[CloudAcquireReceipt, _Mapping]] = ..., cloud_teardown_receipt: _Optional[_Union[CloudTeardownReceipt, _Mapping]] = ..., cloud_lease_renewal_receipt: _Optional[_Union[CloudLeaseRenewalReceipt, _Mapping]] = ...) -> None: ...

class CloudAcquireReceipt(_message.Message):
    __slots__ = ("schema_version", "operation_id", "release_id", "profile_id", "acquisition_idempotency_key", "compute_manager_instance_id", "stored_target_sha256", "source_receipt_sha256", "persisted_at", "source_receipt")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    STORED_TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RECEIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    PERSISTED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    operation_id: str
    release_id: str
    profile_id: str
    acquisition_idempotency_key: str
    compute_manager_instance_id: str
    stored_target_sha256: str
    source_receipt_sha256: str
    persisted_at: _timestamp_pb2.Timestamp
    source_receipt: _instance_pb2.GetAcquireReceiptResponse
    def __init__(self, schema_version: _Optional[int] = ..., operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., acquisition_idempotency_key: _Optional[str] = ..., compute_manager_instance_id: _Optional[str] = ..., stored_target_sha256: _Optional[str] = ..., source_receipt_sha256: _Optional[str] = ..., persisted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source_receipt: _Optional[_Union[_instance_pb2.GetAcquireReceiptResponse, _Mapping]] = ...) -> None: ...

class CloudTeardownReceipt(_message.Message):
    __slots__ = ("schema_version", "operation_id", "release_id", "profile_id", "teardown_idempotency_key", "acquisition_receipt_sha256", "compute_manager_instance_id", "provider", "provider_instance_id", "stored_target_sha256", "state", "reason", "persisted_at", "owner_receipt")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    TEARDOWN_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_RECEIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    STORED_TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PERSISTED_AT_FIELD_NUMBER: _ClassVar[int]
    OWNER_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    operation_id: str
    release_id: str
    profile_id: str
    teardown_idempotency_key: str
    acquisition_receipt_sha256: str
    compute_manager_instance_id: str
    provider: str
    provider_instance_id: str
    stored_target_sha256: str
    state: CloudTeardownState
    reason: str
    persisted_at: _timestamp_pb2.Timestamp
    owner_receipt: _instance_pb2.ReleaseReceipt
    def __init__(self, schema_version: _Optional[int] = ..., operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., teardown_idempotency_key: _Optional[str] = ..., acquisition_receipt_sha256: _Optional[str] = ..., compute_manager_instance_id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_instance_id: _Optional[str] = ..., stored_target_sha256: _Optional[str] = ..., state: _Optional[_Union[CloudTeardownState, str]] = ..., reason: _Optional[str] = ..., persisted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., owner_receipt: _Optional[_Union[_instance_pb2.ReleaseReceipt, _Mapping]] = ...) -> None: ...

class CloudLeaseRenewalReceipt(_message.Message):
    __slots__ = ("schema_version", "operation_id", "release_id", "profile_id", "renewal_idempotency_key", "acquisition_receipt_sha256", "compute_manager_instance_id", "old_expires_at", "new_expires_at", "quote_idempotency_key", "quote_fingerprint", "authorization_fact", "state", "reason", "persisted_at", "compute_manager_provider", "compute_manager_provider_instance_id", "requested_until", "compute_manager_receipt")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    RENEWAL_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_RECEIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    OLD_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    NEW_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    QUOTE_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    QUOTE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZATION_FACT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PERSISTED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_PROVIDER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    operation_id: str
    release_id: str
    profile_id: str
    renewal_idempotency_key: str
    acquisition_receipt_sha256: str
    compute_manager_instance_id: str
    old_expires_at: _timestamp_pb2.Timestamp
    new_expires_at: _timestamp_pb2.Timestamp
    quote_idempotency_key: str
    quote_fingerprint: str
    authorization_fact: str
    state: CloudLeaseRenewalState
    reason: str
    persisted_at: _timestamp_pb2.Timestamp
    compute_manager_provider: str
    compute_manager_provider_instance_id: str
    requested_until: _timestamp_pb2.Timestamp
    compute_manager_receipt: _instance_pb2.RenewalReceipt
    def __init__(self, schema_version: _Optional[int] = ..., operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., renewal_idempotency_key: _Optional[str] = ..., acquisition_receipt_sha256: _Optional[str] = ..., compute_manager_instance_id: _Optional[str] = ..., old_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., new_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., quote_idempotency_key: _Optional[str] = ..., quote_fingerprint: _Optional[str] = ..., authorization_fact: _Optional[str] = ..., state: _Optional[_Union[CloudLeaseRenewalState, str]] = ..., reason: _Optional[str] = ..., persisted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., compute_manager_provider: _Optional[str] = ..., compute_manager_provider_instance_id: _Optional[str] = ..., requested_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., compute_manager_receipt: _Optional[_Union[_instance_pb2.RenewalReceipt, _Mapping]] = ...) -> None: ...

class ReleaseCloudStep(_message.Message):
    __slots__ = ("operation_id", "fence", "request_key", "request_digest", "state", "deployment_id", "owner_operation_id", "receipt_json", "reason", "updated_at", "verification_receipt_json", "recovery_idempotency_key", "recovery_owner_operation_id", "recovery_state", "recovery_preview_ref", "recovery_receipt_json", "recovery_reason", "verification_key", "verification_request_digest", "verification_state", "verification_attempted_at", "managed_dns_state", "managed_dns_reason", "managed_dns_evidence_sha256", "target_verification_receipt_json", "target_verification_key", "target_verification_request_digest", "target_verification_state", "target_verification_attempted_at", "recovery_release_digest", "recovery_target_verification_receipt_json", "recovery_target_verification_key", "recovery_target_verification_request_digest", "recovery_target_verification_state", "recovery_target_verification_attempted_at", "publication_closure")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    FENCE_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_OWNER_OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_STATE_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_REASON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_KEY_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_STATE_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_ATTEMPTED_AT_FIELD_NUMBER: _ClassVar[int]
    MANAGED_DNS_STATE_FIELD_NUMBER: _ClassVar[int]
    MANAGED_DNS_REASON_FIELD_NUMBER: _ClassVar[int]
    MANAGED_DNS_EVIDENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_VERIFICATION_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    TARGET_VERIFICATION_KEY_FIELD_NUMBER: _ClassVar[int]
    TARGET_VERIFICATION_REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    TARGET_VERIFICATION_STATE_FIELD_NUMBER: _ClassVar[int]
    TARGET_VERIFICATION_ATTEMPTED_AT_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_TARGET_VERIFICATION_RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_TARGET_VERIFICATION_KEY_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_TARGET_VERIFICATION_REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_TARGET_VERIFICATION_STATE_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_TARGET_VERIFICATION_ATTEMPTED_AT_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_CLOSURE_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    fence: int
    request_key: str
    request_digest: str
    state: str
    deployment_id: str
    owner_operation_id: str
    receipt_json: str
    reason: str
    updated_at: _timestamp_pb2.Timestamp
    verification_receipt_json: str
    recovery_idempotency_key: str
    recovery_owner_operation_id: str
    recovery_state: str
    recovery_preview_ref: str
    recovery_receipt_json: str
    recovery_reason: str
    verification_key: str
    verification_request_digest: str
    verification_state: str
    verification_attempted_at: _timestamp_pb2.Timestamp
    managed_dns_state: str
    managed_dns_reason: str
    managed_dns_evidence_sha256: str
    target_verification_receipt_json: str
    target_verification_key: str
    target_verification_request_digest: str
    target_verification_state: str
    target_verification_attempted_at: _timestamp_pb2.Timestamp
    recovery_release_digest: str
    recovery_target_verification_receipt_json: str
    recovery_target_verification_key: str
    recovery_target_verification_request_digest: str
    recovery_target_verification_state: str
    recovery_target_verification_attempted_at: _timestamp_pb2.Timestamp
    publication_closure: CloudPublicationClosure
    def __init__(self, operation_id: _Optional[str] = ..., fence: _Optional[int] = ..., request_key: _Optional[str] = ..., request_digest: _Optional[str] = ..., state: _Optional[str] = ..., deployment_id: _Optional[str] = ..., owner_operation_id: _Optional[str] = ..., receipt_json: _Optional[str] = ..., reason: _Optional[str] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., verification_receipt_json: _Optional[str] = ..., recovery_idempotency_key: _Optional[str] = ..., recovery_owner_operation_id: _Optional[str] = ..., recovery_state: _Optional[str] = ..., recovery_preview_ref: _Optional[str] = ..., recovery_receipt_json: _Optional[str] = ..., recovery_reason: _Optional[str] = ..., verification_key: _Optional[str] = ..., verification_request_digest: _Optional[str] = ..., verification_state: _Optional[str] = ..., verification_attempted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., managed_dns_state: _Optional[str] = ..., managed_dns_reason: _Optional[str] = ..., managed_dns_evidence_sha256: _Optional[str] = ..., target_verification_receipt_json: _Optional[str] = ..., target_verification_key: _Optional[str] = ..., target_verification_request_digest: _Optional[str] = ..., target_verification_state: _Optional[str] = ..., target_verification_attempted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., recovery_release_digest: _Optional[str] = ..., recovery_target_verification_receipt_json: _Optional[str] = ..., recovery_target_verification_key: _Optional[str] = ..., recovery_target_verification_request_digest: _Optional[str] = ..., recovery_target_verification_state: _Optional[str] = ..., recovery_target_verification_attempted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., publication_closure: _Optional[_Union[CloudPublicationClosure, _Mapping]] = ...) -> None: ...

class CloudPublicationClosure(_message.Message):
    __slots__ = ("review_key", "original_evidence_digest", "current_evidence_digest", "deployment_id", "observed_bundle_sha256", "observed_at", "closed_by", "closed_at", "observed_healthy")
    REVIEW_KEY_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_EVIDENCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CURRENT_EVIDENCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    CLOSED_BY_FIELD_NUMBER: _ClassVar[int]
    CLOSED_AT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_HEALTHY_FIELD_NUMBER: _ClassVar[int]
    review_key: str
    original_evidence_digest: str
    current_evidence_digest: str
    deployment_id: str
    observed_bundle_sha256: str
    observed_at: _timestamp_pb2.Timestamp
    closed_by: str
    closed_at: _timestamp_pb2.Timestamp
    observed_healthy: bool
    def __init__(self, review_key: _Optional[str] = ..., original_evidence_digest: _Optional[str] = ..., current_evidence_digest: _Optional[str] = ..., deployment_id: _Optional[str] = ..., observed_bundle_sha256: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., closed_by: _Optional[str] = ..., closed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., observed_healthy: _Optional[bool] = ...) -> None: ...

class ReconcileCloudRecoveryOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class ReleasePlatformView(_message.Message):
    __slots__ = ("platform", "status", "error")
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    platform: str
    status: str
    error: str
    def __init__(self, platform: _Optional[str] = ..., status: _Optional[str] = ..., error: _Optional[str] = ...) -> None: ...

class ReleaseVerificationView(_message.Message):
    __slots__ = ("platform", "channel", "expected_version", "observed_version", "sha512_match", "match", "error", "checked_at")
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_VERSION_FIELD_NUMBER: _ClassVar[int]
    SHA512_MATCH_FIELD_NUMBER: _ClassVar[int]
    MATCH_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    platform: str
    channel: str
    expected_version: str
    observed_version: str
    sha512_match: bool
    match: bool
    error: str
    checked_at: _timestamp_pb2.Timestamp
    def __init__(self, platform: _Optional[str] = ..., channel: _Optional[str] = ..., expected_version: _Optional[str] = ..., observed_version: _Optional[str] = ..., sha512_match: _Optional[bool] = ..., match: _Optional[bool] = ..., error: _Optional[str] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReleaseView(_message.Message):
    __slots__ = ("release_id", "profile_id", "git_commit_hash", "artifact_digest", "candidate_id", "destination_revision_id", "authorization_epoch", "readiness_review_key", "release_version", "channel", "status", "release_notes", "released_by", "platforms", "created_at", "published_at", "updated_at", "candidate", "destination_revision", "review_binding", "publication_receipts", "client_update_receipts", "deployment_id", "recovery_receipts", "operation_id", "verification_evidence")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    GIT_COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZATION_EPOCH_FIELD_NUMBER: _ClassVar[int]
    READINESS_REVIEW_KEY_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RELEASE_NOTES_FIELD_NUMBER: _ClassVar[int]
    RELEASED_BY_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    REVIEW_BINDING_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    CLIENT_UPDATE_RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    profile_id: str
    git_commit_hash: str
    artifact_digest: str
    candidate_id: str
    destination_revision_id: str
    authorization_epoch: int
    readiness_review_key: str
    release_version: str
    channel: str
    status: str
    release_notes: str
    released_by: str
    platforms: _containers.RepeatedCompositeFieldContainer[ReleasePlatformView]
    created_at: _timestamp_pb2.Timestamp
    published_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    candidate: Candidate
    destination_revision: DestinationRevision
    review_binding: ReviewBinding
    publication_receipts: _containers.RepeatedCompositeFieldContainer[PublicationReceipt]
    client_update_receipts: _containers.RepeatedCompositeFieldContainer[ClientUpdateReceipt]
    deployment_id: str
    recovery_receipts: _containers.RepeatedCompositeFieldContainer[RecoveryReceipt]
    operation_id: str
    verification_evidence: _containers.RepeatedCompositeFieldContainer[ReleaseVerificationView]
    def __init__(self, release_id: _Optional[str] = ..., profile_id: _Optional[str] = ..., git_commit_hash: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., authorization_epoch: _Optional[int] = ..., readiness_review_key: _Optional[str] = ..., release_version: _Optional[str] = ..., channel: _Optional[str] = ..., status: _Optional[str] = ..., release_notes: _Optional[str] = ..., released_by: _Optional[str] = ..., platforms: _Optional[_Iterable[_Union[ReleasePlatformView, _Mapping]]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., published_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., candidate: _Optional[_Union[Candidate, _Mapping]] = ..., destination_revision: _Optional[_Union[DestinationRevision, _Mapping]] = ..., review_binding: _Optional[_Union[ReviewBinding, _Mapping]] = ..., publication_receipts: _Optional[_Iterable[_Union[PublicationReceipt, _Mapping]]] = ..., client_update_receipts: _Optional[_Iterable[_Union[ClientUpdateReceipt, _Mapping]]] = ..., deployment_id: _Optional[str] = ..., recovery_receipts: _Optional[_Iterable[_Union[RecoveryReceipt, _Mapping]]] = ..., operation_id: _Optional[str] = ..., verification_evidence: _Optional[_Iterable[_Union[ReleaseVerificationView, _Mapping]]] = ...) -> None: ...

class ListReleasesRequest(_message.Message):
    __slots__ = ("profile_id", "limit")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    limit: int
    def __init__(self, profile_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListReleasesResponse(_message.Message):
    __slots__ = ("releases",)
    RELEASES_FIELD_NUMBER: _ClassVar[int]
    releases: _containers.RepeatedCompositeFieldContainer[ReleaseView]
    def __init__(self, releases: _Optional[_Iterable[_Union[ReleaseView, _Mapping]]] = ...) -> None: ...

class GetReleaseRequest(_message.Message):
    __slots__ = ("release_id",)
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    def __init__(self, release_id: _Optional[str] = ...) -> None: ...

class GetReleaseResponse(_message.Message):
    __slots__ = ("release",)
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    release: ReleaseView
    def __init__(self, release: _Optional[_Union[ReleaseView, _Mapping]] = ...) -> None: ...

class GetReleaseOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class GetReleaseOperationResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: ReleaseOperation
    def __init__(self, operation: _Optional[_Union[ReleaseOperation, _Mapping]] = ...) -> None: ...

class ListReleaseOperationsByProfileRequest(_message.Message):
    __slots__ = ("profile_id", "page_size", "page_token")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    page_size: int
    page_token: str
    def __init__(self, profile_id: _Optional[str] = ..., page_size: _Optional[int] = ..., page_token: _Optional[str] = ...) -> None: ...

class ListReleaseOperationsByProfileResponse(_message.Message):
    __slots__ = ("operation_ids", "next_page_token")
    OPERATION_IDS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    operation_ids: _containers.RepeatedScalarFieldContainer[str]
    next_page_token: str
    def __init__(self, operation_ids: _Optional[_Iterable[str]] = ..., next_page_token: _Optional[str] = ...) -> None: ...

class ResolveStagingTargetRequest(_message.Message):
    __slots__ = ("operation_id", "instance_id", "target_id", "manifest_sha256", "candidate_release_digest", "candidate_source_revision", "bundle_sha256")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    instance_id: str
    target_id: str
    manifest_sha256: str
    candidate_release_digest: str
    candidate_source_revision: str
    bundle_sha256: str
    def __init__(self, operation_id: _Optional[str] = ..., instance_id: _Optional[str] = ..., target_id: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., candidate_release_digest: _Optional[str] = ..., candidate_source_revision: _Optional[str] = ..., bundle_sha256: _Optional[str] = ...) -> None: ...

class ResolveStagingTargetResponse(_message.Message):
    __slots__ = ("operation_id", "instance")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    instance: _instance_pb2.Instance
    def __init__(self, operation_id: _Optional[str] = ..., instance: _Optional[_Union[_instance_pb2.Instance, _Mapping]] = ...) -> None: ...

class ResumeCloudOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class ResumeCloudVerificationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class RequestCloudTeardownRequest(_message.Message):
    __slots__ = ("operation_id", "intent")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    intent: CloudTeardownIntent
    def __init__(self, operation_id: _Optional[str] = ..., intent: _Optional[_Union[CloudTeardownIntent, str]] = ...) -> None: ...

class RequestCloudLeaseRenewalRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class ReleaseAlert(_message.Message):
    __slots__ = ("code", "severity", "target", "message", "next_action")
    CODE_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    code: str
    severity: str
    target: str
    message: str
    next_action: str
    def __init__(self, code: _Optional[str] = ..., severity: _Optional[str] = ..., target: _Optional[str] = ..., message: _Optional[str] = ..., next_action: _Optional[str] = ...) -> None: ...

class ReleaseHealth(_message.Message):
    __slots__ = ("release_id", "status", "observed_at", "publication_verified", "client_updates_healthy", "recovery_standing", "alerts", "known_durations_millis", "supported_controls", "unsupported_controls")
    class KnownDurationsMillisEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    CLIENT_UPDATES_HEALTHY_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_STANDING_FIELD_NUMBER: _ClassVar[int]
    ALERTS_FIELD_NUMBER: _ClassVar[int]
    KNOWN_DURATIONS_MILLIS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_CONTROLS_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_CONTROLS_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    status: str
    observed_at: _timestamp_pb2.Timestamp
    publication_verified: bool
    client_updates_healthy: bool
    recovery_standing: str
    alerts: _containers.RepeatedCompositeFieldContainer[ReleaseAlert]
    known_durations_millis: _containers.ScalarMap[str, int]
    supported_controls: _containers.RepeatedScalarFieldContainer[str]
    unsupported_controls: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, release_id: _Optional[str] = ..., status: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., publication_verified: _Optional[bool] = ..., client_updates_healthy: _Optional[bool] = ..., recovery_standing: _Optional[str] = ..., alerts: _Optional[_Iterable[_Union[ReleaseAlert, _Mapping]]] = ..., known_durations_millis: _Optional[_Mapping[str, int]] = ..., supported_controls: _Optional[_Iterable[str]] = ..., unsupported_controls: _Optional[_Iterable[str]] = ...) -> None: ...

class CandidateRecord(_message.Message):
    __slots__ = ("candidate_id", "candidate", "artifact_manifest_digest", "created_at")
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    candidate_id: str
    candidate: Candidate
    artifact_manifest_digest: str
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, candidate_id: _Optional[str] = ..., candidate: _Optional[_Union[Candidate, _Mapping]] = ..., artifact_manifest_digest: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DestinationRevisionRecord(_message.Message):
    __slots__ = ("destination_revision_id", "revision", "created_at")
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    destination_revision_id: str
    revision: DestinationRevision
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, destination_revision_id: _Optional[str] = ..., revision: _Optional[_Union[DestinationRevision, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReviewRecord(_message.Message):
    __slots__ = ("review_id", "binding", "status", "approved_at", "revoked_at", "created_at")
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    BINDING_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    APPROVED_AT_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    review_id: str
    binding: ReviewBinding
    status: str
    approved_at: _timestamp_pb2.Timestamp
    revoked_at: _timestamp_pb2.Timestamp
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, review_id: _Optional[str] = ..., binding: _Optional[_Union[ReviewBinding, _Mapping]] = ..., status: _Optional[str] = ..., approved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revoked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReleaseDossier(_message.Message):
    __slots__ = ("schema_version", "generated_at", "release", "health", "candidate", "destination", "review", "missing_proof")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    MISSING_PROOF_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    generated_at: _timestamp_pb2.Timestamp
    release: ReleaseView
    health: ReleaseHealth
    candidate: CandidateRecord
    destination: DestinationRevisionRecord
    review: ReviewRecord
    missing_proof: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, schema_version: _Optional[int] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., release: _Optional[_Union[ReleaseView, _Mapping]] = ..., health: _Optional[_Union[ReleaseHealth, _Mapping]] = ..., candidate: _Optional[_Union[CandidateRecord, _Mapping]] = ..., destination: _Optional[_Union[DestinationRevisionRecord, _Mapping]] = ..., review: _Optional[_Union[ReviewRecord, _Mapping]] = ..., missing_proof: _Optional[_Iterable[str]] = ...) -> None: ...

class GetReleaseDossierRequest(_message.Message):
    __slots__ = ("release_id",)
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    def __init__(self, release_id: _Optional[str] = ...) -> None: ...

class GetReleaseDossierResponse(_message.Message):
    __slots__ = ("dossier",)
    DOSSIER_FIELD_NUMBER: _ClassVar[int]
    dossier: ReleaseDossier
    def __init__(self, dossier: _Optional[_Union[ReleaseDossier, _Mapping]] = ...) -> None: ...

class ReverifyReleaseRequest(_message.Message):
    __slots__ = ("release_id", "deep")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    DEEP_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    deep: bool
    def __init__(self, release_id: _Optional[str] = ..., deep: _Optional[bool] = ...) -> None: ...

class ReverifyReleaseResponse(_message.Message):
    __slots__ = ("release",)
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    release: ReleaseView
    def __init__(self, release: _Optional[_Union[ReleaseView, _Mapping]] = ...) -> None: ...

class ReconcileReleaseRequest(_message.Message):
    __slots__ = ("release_id", "deep")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    DEEP_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    deep: bool
    def __init__(self, release_id: _Optional[str] = ..., deep: _Optional[bool] = ...) -> None: ...

class ReconcileReleaseResponse(_message.Message):
    __slots__ = ("release",)
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    release: ReleaseView
    def __init__(self, release: _Optional[_Union[ReleaseView, _Mapping]] = ...) -> None: ...

class RecoverReleaseRequest(_message.Message):
    __slots__ = ("release_id", "review_key", "candidate_id", "destination_revision_id", "action", "expected_predecessor_revision", "data_compatibility", "repair_artifact_ids", "repair_bundle_sha256", "idempotency_key", "confirmation", "dry_run", "preview_ref")
    class RepairArtifactIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_KEY_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PREDECESSOR_REVISION_FIELD_NUMBER: _ClassVar[int]
    DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    REPAIR_ARTIFACT_IDS_FIELD_NUMBER: _ClassVar[int]
    REPAIR_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CONFIRMATION_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_REF_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    review_key: str
    candidate_id: str
    destination_revision_id: str
    action: str
    expected_predecessor_revision: int
    data_compatibility: str
    repair_artifact_ids: _containers.ScalarMap[str, int]
    repair_bundle_sha256: str
    idempotency_key: str
    confirmation: str
    dry_run: bool
    preview_ref: str
    def __init__(self, release_id: _Optional[str] = ..., review_key: _Optional[str] = ..., candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., action: _Optional[str] = ..., expected_predecessor_revision: _Optional[int] = ..., data_compatibility: _Optional[str] = ..., repair_artifact_ids: _Optional[_Mapping[str, int]] = ..., repair_bundle_sha256: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., confirmation: _Optional[str] = ..., dry_run: _Optional[bool] = ..., preview_ref: _Optional[str] = ...) -> None: ...

class RecoverReleaseResponse(_message.Message):
    __slots__ = ("release_id", "dry_run", "receipt")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    dry_run: bool
    receipt: RecoveryReceipt
    def __init__(self, release_id: _Optional[str] = ..., dry_run: _Optional[bool] = ..., receipt: _Optional[_Union[RecoveryReceipt, _Mapping]] = ...) -> None: ...

class StartReleaseRequest(_message.Message):
    __slots__ = ("profile_id", "channel", "git_commit_hash", "artifact_digest", "candidate_id", "destination_revision_id", "authorization_epoch", "idempotency_key", "readiness_review_key", "release_version", "release_notes", "platforms", "cloud_manifest_json", "cloud_deployment_name", "cloud_bundle_path", "cloud_bundle_sha256", "cloud_bundle_size_bytes", "cloud_run_preflight", "cloud_spend_quote_idempotency_key", "cloud_compute_manager_instance_id", "cloud_acquire_compute", "cloud_acquire_region", "cloud_reviewed_plan_digest", "cloud_existing_deployment_id", "cloud_target_id", "cloud_data_compatibility", "cloud_qualification_receipt_id")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    GIT_COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    AUTHORIZATION_EPOCH_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    READINESS_REVIEW_KEY_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    RELEASE_NOTES_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    CLOUD_MANIFEST_JSON_FIELD_NUMBER: _ClassVar[int]
    CLOUD_DEPLOYMENT_NAME_FIELD_NUMBER: _ClassVar[int]
    CLOUD_BUNDLE_PATH_FIELD_NUMBER: _ClassVar[int]
    CLOUD_BUNDLE_SHA256_FIELD_NUMBER: _ClassVar[int]
    CLOUD_BUNDLE_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CLOUD_RUN_PREFLIGHT_FIELD_NUMBER: _ClassVar[int]
    CLOUD_SPEND_QUOTE_IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    CLOUD_COMPUTE_MANAGER_INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    CLOUD_ACQUIRE_COMPUTE_FIELD_NUMBER: _ClassVar[int]
    CLOUD_ACQUIRE_REGION_FIELD_NUMBER: _ClassVar[int]
    CLOUD_REVIEWED_PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CLOUD_EXISTING_DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CLOUD_TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    CLOUD_DATA_COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    CLOUD_QUALIFICATION_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    channel: str
    git_commit_hash: str
    artifact_digest: str
    candidate_id: str
    destination_revision_id: str
    authorization_epoch: int
    idempotency_key: str
    readiness_review_key: str
    release_version: str
    release_notes: str
    platforms: _containers.RepeatedScalarFieldContainer[str]
    cloud_manifest_json: str
    cloud_deployment_name: str
    cloud_bundle_path: str
    cloud_bundle_sha256: str
    cloud_bundle_size_bytes: int
    cloud_run_preflight: bool
    cloud_spend_quote_idempotency_key: str
    cloud_compute_manager_instance_id: str
    cloud_acquire_compute: bool
    cloud_acquire_region: str
    cloud_reviewed_plan_digest: str
    cloud_existing_deployment_id: str
    cloud_target_id: str
    cloud_data_compatibility: str
    cloud_qualification_receipt_id: str
    def __init__(self, profile_id: _Optional[str] = ..., channel: _Optional[str] = ..., git_commit_hash: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., candidate_id: _Optional[str] = ..., destination_revision_id: _Optional[str] = ..., authorization_epoch: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., readiness_review_key: _Optional[str] = ..., release_version: _Optional[str] = ..., release_notes: _Optional[str] = ..., platforms: _Optional[_Iterable[str]] = ..., cloud_manifest_json: _Optional[str] = ..., cloud_deployment_name: _Optional[str] = ..., cloud_bundle_path: _Optional[str] = ..., cloud_bundle_sha256: _Optional[str] = ..., cloud_bundle_size_bytes: _Optional[int] = ..., cloud_run_preflight: _Optional[bool] = ..., cloud_spend_quote_idempotency_key: _Optional[str] = ..., cloud_compute_manager_instance_id: _Optional[str] = ..., cloud_acquire_compute: _Optional[bool] = ..., cloud_acquire_region: _Optional[str] = ..., cloud_reviewed_plan_digest: _Optional[str] = ..., cloud_existing_deployment_id: _Optional[str] = ..., cloud_target_id: _Optional[str] = ..., cloud_data_compatibility: _Optional[str] = ..., cloud_qualification_receipt_id: _Optional[str] = ...) -> None: ...

class StartReleaseResponse(_message.Message):
    __slots__ = ("operation_id", "release_id", "status", "release", "operation")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    release_id: str
    status: str
    release: ReleaseView
    operation: ReleaseOperation
    def __init__(self, operation_id: _Optional[str] = ..., release_id: _Optional[str] = ..., status: _Optional[str] = ..., release: _Optional[_Union[ReleaseView, _Mapping]] = ..., operation: _Optional[_Union[ReleaseOperation, _Mapping]] = ...) -> None: ...
