from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DataHook(_message.Message):
    __slots__ = ("tool", "argv")
    TOOL_FIELD_NUMBER: _ClassVar[int]
    ARGV_FIELD_NUMBER: _ClassVar[int]
    tool: str
    argv: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, tool: _Optional[str] = ..., argv: _Optional[_Iterable[str]] = ...) -> None: ...

class DataBinding(_message.Message):
    __slots__ = ("id", "owner", "kind", "provider", "locator", "migration_owner", "quiesce", "release", "provider_ref")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    LOCATOR_FIELD_NUMBER: _ClassVar[int]
    MIGRATION_OWNER_FIELD_NUMBER: _ClassVar[int]
    QUIESCE_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_REF_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    kind: str
    provider: str
    locator: str
    migration_owner: str
    quiesce: DataHook
    release: DataHook
    provider_ref: str
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., kind: _Optional[str] = ..., provider: _Optional[str] = ..., locator: _Optional[str] = ..., migration_owner: _Optional[str] = ..., quiesce: _Optional[_Union[DataHook, _Mapping]] = ..., release: _Optional[_Union[DataHook, _Mapping]] = ..., provider_ref: _Optional[str] = ...) -> None: ...

class BindingChecksum(_message.Message):
    __slots__ = ("count", "checksum", "comparable")
    COUNT_FIELD_NUMBER: _ClassVar[int]
    CHECKSUM_FIELD_NUMBER: _ClassVar[int]
    COMPARABLE_FIELD_NUMBER: _ClassVar[int]
    count: int
    checksum: str
    comparable: bool
    def __init__(self, count: _Optional[int] = ..., checksum: _Optional[str] = ..., comparable: _Optional[bool] = ...) -> None: ...

class ConsistencyRecord(_message.Message):
    __slots__ = ("binding", "mode", "write_quiescence", "token")
    BINDING_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    WRITE_QUIESCENCE_FIELD_NUMBER: _ClassVar[int]
    TOKEN_FIELD_NUMBER: _ClassVar[int]
    binding: str
    mode: str
    write_quiescence: str
    token: str
    def __init__(self, binding: _Optional[str] = ..., mode: _Optional[str] = ..., write_quiescence: _Optional[str] = ..., token: _Optional[str] = ...) -> None: ...

class RecoveryPoint(_message.Message):
    __slots__ = ("id", "deployment_id", "operation_id", "binding_ids", "bindings", "schema_version", "configuration_digest", "release_digest", "credential_version_refs", "consistency_token", "consistency", "captured_at", "provider", "provider_ref", "checksums", "encrypted", "recovery_key_ref", "retention_policy", "protected", "protected_by", "migration_posture", "manifest_digest")
    class ChecksumsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: BindingChecksum
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[BindingChecksum, _Mapping]] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    BINDING_IDS_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_VERSION_REFS_FIELD_NUMBER: _ClassVar[int]
    CONSISTENCY_TOKEN_FIELD_NUMBER: _ClassVar[int]
    CONSISTENCY_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_REF_FIELD_NUMBER: _ClassVar[int]
    CHECKSUMS_FIELD_NUMBER: _ClassVar[int]
    ENCRYPTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_KEY_REF_FIELD_NUMBER: _ClassVar[int]
    RETENTION_POLICY_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_BY_FIELD_NUMBER: _ClassVar[int]
    MIGRATION_POSTURE_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    deployment_id: str
    operation_id: str
    binding_ids: _containers.RepeatedScalarFieldContainer[str]
    bindings: _containers.RepeatedCompositeFieldContainer[DataBinding]
    schema_version: str
    configuration_digest: str
    release_digest: str
    credential_version_refs: _containers.RepeatedScalarFieldContainer[str]
    consistency_token: str
    consistency: _containers.RepeatedCompositeFieldContainer[ConsistencyRecord]
    captured_at: str
    provider: str
    provider_ref: str
    checksums: _containers.MessageMap[str, BindingChecksum]
    encrypted: bool
    recovery_key_ref: str
    retention_policy: str
    protected: bool
    protected_by: _containers.RepeatedScalarFieldContainer[str]
    migration_posture: str
    manifest_digest: str
    def __init__(self, id: _Optional[str] = ..., deployment_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., binding_ids: _Optional[_Iterable[str]] = ..., bindings: _Optional[_Iterable[_Union[DataBinding, _Mapping]]] = ..., schema_version: _Optional[str] = ..., configuration_digest: _Optional[str] = ..., release_digest: _Optional[str] = ..., credential_version_refs: _Optional[_Iterable[str]] = ..., consistency_token: _Optional[str] = ..., consistency: _Optional[_Iterable[_Union[ConsistencyRecord, _Mapping]]] = ..., captured_at: _Optional[str] = ..., provider: _Optional[str] = ..., provider_ref: _Optional[str] = ..., checksums: _Optional[_Mapping[str, BindingChecksum]] = ..., encrypted: _Optional[bool] = ..., recovery_key_ref: _Optional[str] = ..., retention_policy: _Optional[str] = ..., protected: _Optional[bool] = ..., protected_by: _Optional[_Iterable[str]] = ..., migration_posture: _Optional[str] = ..., manifest_digest: _Optional[str] = ...) -> None: ...

class PredecessorState(_message.Message):
    __slots__ = ("exists", "has_data", "schema_version", "versioned")
    EXISTS_FIELD_NUMBER: _ClassVar[int]
    HAS_DATA_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    VERSIONED_FIELD_NUMBER: _ClassVar[int]
    exists: bool
    has_data: bool
    schema_version: str
    versioned: bool
    def __init__(self, exists: _Optional[bool] = ..., has_data: _Optional[bool] = ..., schema_version: _Optional[str] = ..., versioned: _Optional[bool] = ...) -> None: ...

class CaptureRecoveryPointRequest(_message.Message):
    __slots__ = ("deployment_id", "operation_id", "step", "recovery_point_id", "bindings", "release_digest", "schema_version", "configuration_digest", "credential_version_refs", "recovery_key_ref", "retention_policy", "migration_posture", "predecessor", "protected_by")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_ID_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    RELEASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_VERSION_REFS_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_KEY_REF_FIELD_NUMBER: _ClassVar[int]
    RETENTION_POLICY_FIELD_NUMBER: _ClassVar[int]
    MIGRATION_POSTURE_FIELD_NUMBER: _ClassVar[int]
    PREDECESSOR_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_BY_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    operation_id: str
    step: str
    recovery_point_id: str
    bindings: _containers.RepeatedCompositeFieldContainer[DataBinding]
    release_digest: str
    schema_version: str
    configuration_digest: str
    credential_version_refs: _containers.RepeatedScalarFieldContainer[str]
    recovery_key_ref: str
    retention_policy: str
    migration_posture: str
    predecessor: PredecessorState
    protected_by: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, deployment_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., step: _Optional[str] = ..., recovery_point_id: _Optional[str] = ..., bindings: _Optional[_Iterable[_Union[DataBinding, _Mapping]]] = ..., release_digest: _Optional[str] = ..., schema_version: _Optional[str] = ..., configuration_digest: _Optional[str] = ..., credential_version_refs: _Optional[_Iterable[str]] = ..., recovery_key_ref: _Optional[str] = ..., retention_policy: _Optional[str] = ..., migration_posture: _Optional[str] = ..., predecessor: _Optional[_Union[PredecessorState, _Mapping]] = ..., protected_by: _Optional[_Iterable[str]] = ...) -> None: ...

class CaptureRecoveryPointResponse(_message.Message):
    __slots__ = ("schema_version", "recovery_point")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    recovery_point: RecoveryPoint
    def __init__(self, schema_version: _Optional[str] = ..., recovery_point: _Optional[_Union[RecoveryPoint, _Mapping]] = ...) -> None: ...

class ListRecoveryPointsRequest(_message.Message):
    __slots__ = ("deployment_id",)
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    def __init__(self, deployment_id: _Optional[str] = ...) -> None: ...

class ListRecoveryPointsResponse(_message.Message):
    __slots__ = ("schema_version", "recovery_points")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINTS_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    recovery_points: _containers.RepeatedCompositeFieldContainer[RecoveryPoint]
    def __init__(self, schema_version: _Optional[str] = ..., recovery_points: _Optional[_Iterable[_Union[RecoveryPoint, _Mapping]]] = ...) -> None: ...

class InvariantResult(_message.Message):
    __slots__ = ("binding", "check", "expected", "observed", "passed")
    BINDING_FIELD_NUMBER: _ClassVar[int]
    CHECK_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_FIELD_NUMBER: _ClassVar[int]
    PASSED_FIELD_NUMBER: _ClassVar[int]
    binding: str
    check: str
    expected: str
    observed: str
    passed: bool
    def __init__(self, binding: _Optional[str] = ..., check: _Optional[str] = ..., expected: _Optional[str] = ..., observed: _Optional[str] = ..., passed: _Optional[bool] = ...) -> None: ...

class RestoreReceipt(_message.Message):
    __slots__ = ("id", "recovery_point_id", "deployment_id", "target_ref", "started_at", "completed_at", "measured_rto_ms", "recovery_point_age_ms", "invariant_results", "outcome", "error_code", "error_message", "rto_budget_seconds", "rpo_budget_seconds", "within_budgets")
    ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_ID_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_REF_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    MEASURED_RTO_MS_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_AGE_MS_FIELD_NUMBER: _ClassVar[int]
    INVARIANT_RESULTS_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    ERROR_CODE_FIELD_NUMBER: _ClassVar[int]
    ERROR_MESSAGE_FIELD_NUMBER: _ClassVar[int]
    RTO_BUDGET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    RPO_BUDGET_SECONDS_FIELD_NUMBER: _ClassVar[int]
    WITHIN_BUDGETS_FIELD_NUMBER: _ClassVar[int]
    id: str
    recovery_point_id: str
    deployment_id: str
    target_ref: str
    started_at: str
    completed_at: str
    measured_rto_ms: int
    recovery_point_age_ms: int
    invariant_results: _containers.RepeatedCompositeFieldContainer[InvariantResult]
    outcome: str
    error_code: str
    error_message: str
    rto_budget_seconds: int
    rpo_budget_seconds: int
    within_budgets: bool
    def __init__(self, id: _Optional[str] = ..., recovery_point_id: _Optional[str] = ..., deployment_id: _Optional[str] = ..., target_ref: _Optional[str] = ..., started_at: _Optional[str] = ..., completed_at: _Optional[str] = ..., measured_rto_ms: _Optional[int] = ..., recovery_point_age_ms: _Optional[int] = ..., invariant_results: _Optional[_Iterable[_Union[InvariantResult, _Mapping]]] = ..., outcome: _Optional[str] = ..., error_code: _Optional[str] = ..., error_message: _Optional[str] = ..., rto_budget_seconds: _Optional[int] = ..., rpo_budget_seconds: _Optional[int] = ..., within_budgets: _Optional[bool] = ...) -> None: ...

class RestoreRecoveryPointRequest(_message.Message):
    __slots__ = ("deployment_id", "recovery_point_id", "target_ref", "into", "bindings", "expect")
    class IntoEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class ExpectEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: BindingChecksum
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[BindingChecksum, _Mapping]] = ...) -> None: ...
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_REF_FIELD_NUMBER: _ClassVar[int]
    INTO_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    EXPECT_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    recovery_point_id: str
    target_ref: str
    into: _containers.ScalarMap[str, str]
    bindings: _containers.RepeatedScalarFieldContainer[str]
    expect: _containers.MessageMap[str, BindingChecksum]
    def __init__(self, deployment_id: _Optional[str] = ..., recovery_point_id: _Optional[str] = ..., target_ref: _Optional[str] = ..., into: _Optional[_Mapping[str, str]] = ..., bindings: _Optional[_Iterable[str]] = ..., expect: _Optional[_Mapping[str, BindingChecksum]] = ...) -> None: ...

class RestoreRecoveryPointResponse(_message.Message):
    __slots__ = ("schema_version", "receipt")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    receipt: RestoreReceipt
    def __init__(self, schema_version: _Optional[str] = ..., receipt: _Optional[_Union[RestoreReceipt, _Mapping]] = ...) -> None: ...

class VerifyRecoveryPointRequest(_message.Message):
    __slots__ = ("deployment_id", "recovery_point_id", "open_artifacts", "expect")
    class ExpectEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: BindingChecksum
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[BindingChecksum, _Mapping]] = ...) -> None: ...
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_ID_FIELD_NUMBER: _ClassVar[int]
    OPEN_ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    EXPECT_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    recovery_point_id: str
    open_artifacts: bool
    expect: _containers.MessageMap[str, BindingChecksum]
    def __init__(self, deployment_id: _Optional[str] = ..., recovery_point_id: _Optional[str] = ..., open_artifacts: _Optional[bool] = ..., expect: _Optional[_Mapping[str, BindingChecksum]] = ...) -> None: ...

class VerifyRecoveryPointResponse(_message.Message):
    __slots__ = ("schema_version", "recovery_point", "verified_at", "recovery_point_age_ms", "artifacts_intact", "key_resolved", "artifacts_opened", "invariants", "outcome")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_AT_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_AGE_MS_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_INTACT_FIELD_NUMBER: _ClassVar[int]
    KEY_RESOLVED_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_OPENED_FIELD_NUMBER: _ClassVar[int]
    INVARIANTS_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    recovery_point: RecoveryPoint
    verified_at: str
    recovery_point_age_ms: int
    artifacts_intact: bool
    key_resolved: bool
    artifacts_opened: bool
    invariants: _containers.RepeatedCompositeFieldContainer[InvariantResult]
    outcome: str
    def __init__(self, schema_version: _Optional[str] = ..., recovery_point: _Optional[_Union[RecoveryPoint, _Mapping]] = ..., verified_at: _Optional[str] = ..., recovery_point_age_ms: _Optional[int] = ..., artifacts_intact: _Optional[bool] = ..., key_resolved: _Optional[bool] = ..., artifacts_opened: _Optional[bool] = ..., invariants: _Optional[_Iterable[_Union[InvariantResult, _Mapping]]] = ..., outcome: _Optional[str] = ...) -> None: ...

class RecoveryPlan(_message.Message):
    __slots__ = ("kind", "recovery_point_id", "preconditions", "steps")
    KIND_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_POINT_ID_FIELD_NUMBER: _ClassVar[int]
    PRECONDITIONS_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    kind: str
    recovery_point_id: str
    preconditions: _containers.RepeatedScalarFieldContainer[str]
    steps: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, kind: _Optional[str] = ..., recovery_point_id: _Optional[str] = ..., preconditions: _Optional[_Iterable[str]] = ..., steps: _Optional[_Iterable[str]] = ...) -> None: ...

class EvaluateRollbackRequest(_message.Message):
    __slots__ = ("deployment_id", "current_schema", "target_schema", "schema_strategy", "code_rollback", "readable_by")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    TARGET_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_STRATEGY_FIELD_NUMBER: _ClassVar[int]
    CODE_ROLLBACK_FIELD_NUMBER: _ClassVar[int]
    READABLE_BY_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    current_schema: str
    target_schema: str
    schema_strategy: str
    code_rollback: str
    readable_by: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, deployment_id: _Optional[str] = ..., current_schema: _Optional[str] = ..., target_schema: _Optional[str] = ..., schema_strategy: _Optional[str] = ..., code_rollback: _Optional[str] = ..., readable_by: _Optional[_Iterable[str]] = ...) -> None: ...

class EvaluateRollbackResponse(_message.Message):
    __slots__ = ("schema_version", "compatible", "schema_strategy", "current_schema", "target_schema", "reason_code", "reason", "plan")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    COMPATIBLE_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_STRATEGY_FIELD_NUMBER: _ClassVar[int]
    CURRENT_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    TARGET_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    compatible: bool
    schema_strategy: str
    current_schema: str
    target_schema: str
    reason_code: str
    reason: str
    plan: RecoveryPlan
    def __init__(self, schema_version: _Optional[str] = ..., compatible: _Optional[bool] = ..., schema_strategy: _Optional[str] = ..., current_schema: _Optional[str] = ..., target_schema: _Optional[str] = ..., reason_code: _Optional[str] = ..., reason: _Optional[str] = ..., plan: _Optional[_Union[RecoveryPlan, _Mapping]] = ...) -> None: ...

class PruneRecoveryPointsRequest(_message.Message):
    __slots__ = ("deployment_id", "keep_last", "max_age_seconds", "active_releases", "retained_releases", "non_terminal_operations", "pinned_recovery_points")
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    KEEP_LAST_FIELD_NUMBER: _ClassVar[int]
    MAX_AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_RELEASES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_RELEASES_FIELD_NUMBER: _ClassVar[int]
    NON_TERMINAL_OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    PINNED_RECOVERY_POINTS_FIELD_NUMBER: _ClassVar[int]
    deployment_id: str
    keep_last: int
    max_age_seconds: int
    active_releases: _containers.RepeatedScalarFieldContainer[str]
    retained_releases: _containers.RepeatedScalarFieldContainer[str]
    non_terminal_operations: _containers.RepeatedScalarFieldContainer[str]
    pinned_recovery_points: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, deployment_id: _Optional[str] = ..., keep_last: _Optional[int] = ..., max_age_seconds: _Optional[int] = ..., active_releases: _Optional[_Iterable[str]] = ..., retained_releases: _Optional[_Iterable[str]] = ..., non_terminal_operations: _Optional[_Iterable[str]] = ..., pinned_recovery_points: _Optional[_Iterable[str]] = ...) -> None: ...

class PruneRecoveryPointsResponse(_message.Message):
    __slots__ = ("schema_version", "keep", "delete", "protected")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    DELETE_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    keep: _containers.RepeatedScalarFieldContainer[str]
    delete: _containers.RepeatedScalarFieldContainer[str]
    protected: _struct_pb2.Struct
    def __init__(self, schema_version: _Optional[str] = ..., keep: _Optional[_Iterable[str]] = ..., delete: _Optional[_Iterable[str]] = ..., protected: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...
