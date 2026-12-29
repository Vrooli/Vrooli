from device_control.v1.shared import flow_pb2 as _flow_pb2
from device_control.v1.shared import operation_outcome_pb2 as _operation_outcome_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ValidateFlowRequest(_message.Message):
    __slots__ = ("flow", "strategy_id", "baseline_id", "expected_version", "require_assertion")
    FLOW_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_ID_FIELD_NUMBER: _ClassVar[int]
    BASELINE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_ASSERTION_FIELD_NUMBER: _ClassVar[int]
    flow: _flow_pb2.Flow
    strategy_id: str
    baseline_id: str
    expected_version: int
    require_assertion: bool
    def __init__(self, flow: _Optional[_Union[_flow_pb2.Flow, _Mapping]] = ..., strategy_id: _Optional[str] = ..., baseline_id: _Optional[str] = ..., expected_version: _Optional[int] = ..., require_assertion: _Optional[bool] = ...) -> None: ...

class RunFlowRequest(_message.Message):
    __slots__ = ("flow", "device_id", "actor", "lease_token", "confirmed")
    FLOW_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    LEASE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    flow: _flow_pb2.Flow
    device_id: str
    actor: str
    lease_token: str
    confirmed: bool
    def __init__(self, flow: _Optional[_Union[_flow_pb2.Flow, _Mapping]] = ..., device_id: _Optional[str] = ..., actor: _Optional[str] = ..., lease_token: _Optional[str] = ..., confirmed: _Optional[bool] = ...) -> None: ...

class CapabilityGapReport(_message.Message):
    __slots__ = ("runnable", "gaps", "warnings")
    RUNNABLE_FIELD_NUMBER: _ClassVar[int]
    GAPS_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    runnable: bool
    gaps: _containers.RepeatedScalarFieldContainer[str]
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, runnable: _Optional[bool] = ..., gaps: _Optional[_Iterable[str]] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...

class RunResult(_message.Message):
    __slots__ = ("run_id", "disposition", "chapters", "resolutions", "evidence", "incomplete", "disconnect_reason", "disconnect_step", "binding")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    CHAPTERS_FIELD_NUMBER: _ClassVar[int]
    RESOLUTIONS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    INCOMPLETE_FIELD_NUMBER: _ClassVar[int]
    DISCONNECT_REASON_FIELD_NUMBER: _ClassVar[int]
    DISCONNECT_STEP_FIELD_NUMBER: _ClassVar[int]
    BINDING_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    disposition: str
    chapters: _containers.RepeatedCompositeFieldContainer[Chapter]
    resolutions: _containers.RepeatedCompositeFieldContainer[Resolution]
    evidence: _containers.RepeatedCompositeFieldContainer[EvidenceReference]
    incomplete: bool
    disconnect_reason: str
    disconnect_step: str
    binding: RunBinding
    def __init__(self, run_id: _Optional[str] = ..., disposition: _Optional[str] = ..., chapters: _Optional[_Iterable[_Union[Chapter, _Mapping]]] = ..., resolutions: _Optional[_Iterable[_Union[Resolution, _Mapping]]] = ..., evidence: _Optional[_Iterable[_Union[EvidenceReference, _Mapping]]] = ..., incomplete: _Optional[bool] = ..., disconnect_reason: _Optional[str] = ..., disconnect_step: _Optional[str] = ..., binding: _Optional[_Union[RunBinding, _Mapping]] = ...) -> None: ...

class RunBinding(_message.Message):
    __slots__ = ("device_id", "transport", "lease_id", "lease_epoch", "application_id", "application_revision", "saved_flow_id", "saved_flow_version", "context_key")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    SAVED_FLOW_ID_FIELD_NUMBER: _ClassVar[int]
    SAVED_FLOW_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    transport: str
    lease_id: str
    lease_epoch: int
    application_id: str
    application_revision: str
    saved_flow_id: str
    saved_flow_version: int
    context_key: str
    def __init__(self, device_id: _Optional[str] = ..., transport: _Optional[str] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., saved_flow_id: _Optional[str] = ..., saved_flow_version: _Optional[int] = ..., context_key: _Optional[str] = ...) -> None: ...

class Chapter(_message.Message):
    __slots__ = ("id", "title", "disposition", "message", "evidence_ids", "failure_class", "attempts", "artifact_install", "outcome", "failure_code")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_IDS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CLASS_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_INSTALL_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    FAILURE_CODE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    disposition: str
    message: str
    evidence_ids: _containers.RepeatedScalarFieldContainer[str]
    failure_class: str
    attempts: int
    artifact_install: ArtifactInstallProof
    outcome: _operation_outcome_pb2.OperationOutcome
    failure_code: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., disposition: _Optional[str] = ..., message: _Optional[str] = ..., evidence_ids: _Optional[_Iterable[str]] = ..., failure_class: _Optional[str] = ..., attempts: _Optional[int] = ..., artifact_install: _Optional[_Union[ArtifactInstallProof, _Mapping]] = ..., outcome: _Optional[_Union[_operation_outcome_pb2.OperationOutcome, _Mapping]] = ..., failure_code: _Optional[str] = ...) -> None: ...

class ArtifactInstallProof(_message.Message):
    __slots__ = ("immutable_ref", "artifact_checksum", "apk_checksum", "package_name", "version_name", "version_code", "install_accepted", "installed", "installed_version", "post_install_verified", "signing_certificate_sha256", "installed_signing_certificate_sha256", "installed_version_code", "post_error_readback_status", "outcome")
    IMMUTABLE_REF_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_CHECKSUM_FIELD_NUMBER: _ClassVar[int]
    APK_CHECKSUM_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_CODE_FIELD_NUMBER: _ClassVar[int]
    INSTALL_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_VERSION_FIELD_NUMBER: _ClassVar[int]
    POST_INSTALL_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    SIGNING_CERTIFICATE_SHA256_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_SIGNING_CERTIFICATE_SHA256_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_VERSION_CODE_FIELD_NUMBER: _ClassVar[int]
    POST_ERROR_READBACK_STATUS_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    immutable_ref: str
    artifact_checksum: str
    apk_checksum: str
    package_name: str
    version_name: str
    version_code: int
    install_accepted: bool
    installed: bool
    installed_version: str
    post_install_verified: bool
    signing_certificate_sha256: str
    installed_signing_certificate_sha256: str
    installed_version_code: int
    post_error_readback_status: str
    outcome: _operation_outcome_pb2.OperationOutcome
    def __init__(self, immutable_ref: _Optional[str] = ..., artifact_checksum: _Optional[str] = ..., apk_checksum: _Optional[str] = ..., package_name: _Optional[str] = ..., version_name: _Optional[str] = ..., version_code: _Optional[int] = ..., install_accepted: _Optional[bool] = ..., installed: _Optional[bool] = ..., installed_version: _Optional[str] = ..., post_install_verified: _Optional[bool] = ..., signing_certificate_sha256: _Optional[str] = ..., installed_signing_certificate_sha256: _Optional[str] = ..., installed_version_code: _Optional[int] = ..., post_error_readback_status: _Optional[str] = ..., outcome: _Optional[_Union[_operation_outcome_pb2.OperationOutcome, _Mapping]] = ...) -> None: ...

class Resolution(_message.Message):
    __slots__ = ("target", "rung", "confidence")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUNG_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    target: str
    rung: str
    confidence: float
    def __init__(self, target: _Optional[str] = ..., rung: _Optional[str] = ..., confidence: _Optional[float] = ...) -> None: ...

class EvidenceReference(_message.Message):
    __slots__ = ("id", "sha256", "size_bytes", "created_at", "redaction_verified", "recording_method", "effective_fps", "producer", "kind", "applied_rules", "opted_out", "claim_class", "minimum_useful_fps", "disposition", "disposition_reason", "audio_track_present", "audio_track_coverage")
    ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    REDACTION_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    RECORDING_METHOD_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_FPS_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    APPLIED_RULES_FIELD_NUMBER: _ClassVar[int]
    OPTED_OUT_FIELD_NUMBER: _ClassVar[int]
    CLAIM_CLASS_FIELD_NUMBER: _ClassVar[int]
    MINIMUM_USEFUL_FPS_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_REASON_FIELD_NUMBER: _ClassVar[int]
    AUDIO_TRACK_PRESENT_FIELD_NUMBER: _ClassVar[int]
    AUDIO_TRACK_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    sha256: str
    size_bytes: int
    created_at: str
    redaction_verified: bool
    recording_method: str
    effective_fps: float
    producer: str
    kind: str
    applied_rules: _containers.RepeatedScalarFieldContainer[str]
    opted_out: bool
    claim_class: str
    minimum_useful_fps: float
    disposition: str
    disposition_reason: str
    audio_track_present: bool
    audio_track_coverage: str
    def __init__(self, id: _Optional[str] = ..., sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ..., created_at: _Optional[str] = ..., redaction_verified: _Optional[bool] = ..., recording_method: _Optional[str] = ..., effective_fps: _Optional[float] = ..., producer: _Optional[str] = ..., kind: _Optional[str] = ..., applied_rules: _Optional[_Iterable[str]] = ..., opted_out: _Optional[bool] = ..., claim_class: _Optional[str] = ..., minimum_useful_fps: _Optional[float] = ..., disposition: _Optional[str] = ..., disposition_reason: _Optional[str] = ..., audio_track_present: _Optional[bool] = ..., audio_track_coverage: _Optional[str] = ...) -> None: ...

class SavedFlow(_message.Message):
    __slots__ = ("id", "version", "device_id", "context_key", "source_run_id", "flow", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    FLOW_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    version: int
    device_id: str
    context_key: str
    source_run_id: str
    flow: _flow_pb2.Flow
    created_at: str
    def __init__(self, id: _Optional[str] = ..., version: _Optional[int] = ..., device_id: _Optional[str] = ..., context_key: _Optional[str] = ..., source_run_id: _Optional[str] = ..., flow: _Optional[_Union[_flow_pb2.Flow, _Mapping]] = ..., created_at: _Optional[str] = ...) -> None: ...

class ListSavedFlowsRequest(_message.Message):
    __slots__ = ("device_id", "context_key")
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    device_id: str
    context_key: str
    def __init__(self, device_id: _Optional[str] = ..., context_key: _Optional[str] = ...) -> None: ...

class ListSavedFlowsResponse(_message.Message):
    __slots__ = ("flows",)
    FLOWS_FIELD_NUMBER: _ClassVar[int]
    flows: _containers.RepeatedCompositeFieldContainer[SavedFlow]
    def __init__(self, flows: _Optional[_Iterable[_Union[SavedFlow, _Mapping]]] = ...) -> None: ...

class GetSavedFlowRequest(_message.Message):
    __slots__ = ("id", "version")
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    id: str
    version: int
    def __init__(self, id: _Optional[str] = ..., version: _Optional[int] = ...) -> None: ...

class SaveValidatedFlowRequest(_message.Message):
    __slots__ = ("run_id", "device_id", "context_key", "id", "expected_version")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    device_id: str
    context_key: str
    id: str
    expected_version: int
    def __init__(self, run_id: _Optional[str] = ..., device_id: _Optional[str] = ..., context_key: _Optional[str] = ..., id: _Optional[str] = ..., expected_version: _Optional[int] = ...) -> None: ...

class RunSavedFlowRequest(_message.Message):
    __slots__ = ("id", "version", "device_id", "context_key", "actor")
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    id: str
    version: int
    device_id: str
    context_key: str
    actor: str
    def __init__(self, id: _Optional[str] = ..., version: _Optional[int] = ..., device_id: _Optional[str] = ..., context_key: _Optional[str] = ..., actor: _Optional[str] = ...) -> None: ...
