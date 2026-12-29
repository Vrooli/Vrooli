import datetime

from agent_manager.v1.domain import events_pb2 as _events_pb2
from agent_manager.v1.domain import effort_pb2 as _effort_pb2
from agent_manager.v1.domain import profile_pb2 as _profile_pb2
from agent_manager.v1.domain import run_pb2 as _run_pb2
from agent_manager.v1.domain import task_pb2 as _task_pb2
from agent_manager.v1.domain import types_pb2 as _types_pb2
from agent_manager.v1.domain import watch_pb2 as _watch_pb2
from agent_manager.v1.domain import workflow_pb2 as _workflow_pb2
from buf.validate import validate_pb2 as _validate_pb2
from common.v1 import types_pb2 as _types_pb2_1
from vrooli_events.v1.domain import envelope_pb2 as _envelope_pb2
from google.api import annotations_pb2 as _annotations_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ProfileReconcileStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PROFILE_RECONCILE_STATUS_UNSPECIFIED: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_CREATED: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_UPDATED: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_UNCHANGED: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_SKIPPED: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_CONFLICTED_LOCAL_OVERRIDE: _ClassVar[ProfileReconcileStatus]
    PROFILE_RECONCILE_STATUS_FAILED_VALIDATION: _ClassVar[ProfileReconcileStatus]

class WorkflowReconcileStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORKFLOW_RECONCILE_STATUS_UNSPECIFIED: _ClassVar[WorkflowReconcileStatus]
    WORKFLOW_RECONCILE_STATUS_CREATED: _ClassVar[WorkflowReconcileStatus]
    WORKFLOW_RECONCILE_STATUS_ACTIVATED: _ClassVar[WorkflowReconcileStatus]
    WORKFLOW_RECONCILE_STATUS_UNCHANGED: _ClassVar[WorkflowReconcileStatus]
    WORKFLOW_RECONCILE_STATUS_SKIPPED: _ClassVar[WorkflowReconcileStatus]
    WORKFLOW_RECONCILE_STATUS_FAILED_VALIDATION: _ClassVar[WorkflowReconcileStatus]

class ArtifactVerificationStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTIFACT_VERIFICATION_STATUS_UNSPECIFIED: _ClassVar[ArtifactVerificationStatus]
    ARTIFACT_VERIFICATION_STATUS_VERIFIED: _ClassVar[ArtifactVerificationStatus]
    ARTIFACT_VERIFICATION_STATUS_MISMATCH: _ClassVar[ArtifactVerificationStatus]
    ARTIFACT_VERIFICATION_STATUS_UNKNOWN: _ClassVar[ArtifactVerificationStatus]

class ArtifactVerificationReason(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTIFACT_VERIFICATION_REASON_NONE: _ClassVar[ArtifactVerificationReason]
    ARTIFACT_VERIFICATION_REASON_MISSING: _ClassVar[ArtifactVerificationReason]
    ARTIFACT_VERIFICATION_REASON_WRONG_RUN: _ClassVar[ArtifactVerificationReason]
    ARTIFACT_VERIFICATION_REASON_OVERSIZE: _ClassVar[ArtifactVerificationReason]
    ARTIFACT_VERIFICATION_REASON_UNREADABLE: _ClassVar[ArtifactVerificationReason]

class RunTreeResolution(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RUN_TREE_RESOLUTION_UNSPECIFIED: _ClassVar[RunTreeResolution]
    RUN_TREE_RESOLUTION_EXACT: _ClassVar[RunTreeResolution]
    RUN_TREE_RESOLUTION_NO_MATCH: _ClassVar[RunTreeResolution]
    RUN_TREE_RESOLUTION_AMBIGUOUS: _ClassVar[RunTreeResolution]

class PurgeTarget(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PURGE_TARGET_UNSPECIFIED: _ClassVar[PurgeTarget]
    PURGE_TARGET_PROFILES: _ClassVar[PurgeTarget]
    PURGE_TARGET_TASKS: _ClassVar[PurgeTarget]
    PURGE_TARGET_RUNS: _ClassVar[PurgeTarget]
PROFILE_RECONCILE_STATUS_UNSPECIFIED: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_CREATED: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_UPDATED: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_UNCHANGED: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_SKIPPED: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_CONFLICTED_LOCAL_OVERRIDE: ProfileReconcileStatus
PROFILE_RECONCILE_STATUS_FAILED_VALIDATION: ProfileReconcileStatus
WORKFLOW_RECONCILE_STATUS_UNSPECIFIED: WorkflowReconcileStatus
WORKFLOW_RECONCILE_STATUS_CREATED: WorkflowReconcileStatus
WORKFLOW_RECONCILE_STATUS_ACTIVATED: WorkflowReconcileStatus
WORKFLOW_RECONCILE_STATUS_UNCHANGED: WorkflowReconcileStatus
WORKFLOW_RECONCILE_STATUS_SKIPPED: WorkflowReconcileStatus
WORKFLOW_RECONCILE_STATUS_FAILED_VALIDATION: WorkflowReconcileStatus
ARTIFACT_VERIFICATION_STATUS_UNSPECIFIED: ArtifactVerificationStatus
ARTIFACT_VERIFICATION_STATUS_VERIFIED: ArtifactVerificationStatus
ARTIFACT_VERIFICATION_STATUS_MISMATCH: ArtifactVerificationStatus
ARTIFACT_VERIFICATION_STATUS_UNKNOWN: ArtifactVerificationStatus
ARTIFACT_VERIFICATION_REASON_NONE: ArtifactVerificationReason
ARTIFACT_VERIFICATION_REASON_MISSING: ArtifactVerificationReason
ARTIFACT_VERIFICATION_REASON_WRONG_RUN: ArtifactVerificationReason
ARTIFACT_VERIFICATION_REASON_OVERSIZE: ArtifactVerificationReason
ARTIFACT_VERIFICATION_REASON_UNREADABLE: ArtifactVerificationReason
RUN_TREE_RESOLUTION_UNSPECIFIED: RunTreeResolution
RUN_TREE_RESOLUTION_EXACT: RunTreeResolution
RUN_TREE_RESOLUTION_NO_MATCH: RunTreeResolution
RUN_TREE_RESOLUTION_AMBIGUOUS: RunTreeResolution
PURGE_TARGET_UNSPECIFIED: PurgeTarget
PURGE_TARGET_PROFILES: PurgeTarget
PURGE_TARGET_TASKS: PurgeTarget
PURGE_TARGET_RUNS: PurgeTarget

class HealthRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class HealthResponse(_message.Message):
    __slots__ = ("status", "service", "timestamp", "readiness", "version", "dependencies", "metrics")
    class DependenciesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _types_pb2_1.JsonValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_types_pb2_1.JsonValue, _Mapping]] = ...) -> None: ...
    class MetricsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _types_pb2_1.JsonValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_types_pb2_1.JsonValue, _Mapping]] = ...) -> None: ...
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SERVICE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    status: _types_pb2_1.HealthStatus
    service: str
    timestamp: str
    readiness: bool
    version: str
    dependencies: _containers.MessageMap[str, _types_pb2_1.JsonValue]
    metrics: _containers.MessageMap[str, _types_pb2_1.JsonValue]
    def __init__(self, status: _Optional[_Union[_types_pb2_1.HealthStatus, str]] = ..., service: _Optional[str] = ..., timestamp: _Optional[str] = ..., readiness: _Optional[bool] = ..., version: _Optional[str] = ..., dependencies: _Optional[_Mapping[str, _types_pb2_1.JsonValue]] = ..., metrics: _Optional[_Mapping[str, _types_pb2_1.JsonValue]] = ...) -> None: ...

class CreateProfileRequest(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: _profile_pb2.AgentProfile
    def __init__(self, profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ...) -> None: ...

class CreateProfileResponse(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: _profile_pb2.AgentProfile
    def __init__(self, profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ...) -> None: ...

class EnsureProfileRequest(_message.Message):
    __slots__ = ("profile_key", "defaults", "update_existing")
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    UPDATE_EXISTING_FIELD_NUMBER: _ClassVar[int]
    profile_key: str
    defaults: _profile_pb2.AgentProfile
    update_existing: bool
    def __init__(self, profile_key: _Optional[str] = ..., defaults: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ..., update_existing: _Optional[bool] = ...) -> None: ...

class EnsureProfileResponse(_message.Message):
    __slots__ = ("profile", "created", "updated")
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    profile: _profile_pb2.AgentProfile
    created: bool
    updated: bool
    def __init__(self, profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ..., created: _Optional[bool] = ..., updated: _Optional[bool] = ...) -> None: ...

class ReconcileScenarioProfilesRequest(_message.Message):
    __slots__ = ("scenario", "dry_run")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    dry_run: bool
    def __init__(self, scenario: _Optional[str] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class ProfileReconcileResult(_message.Message):
    __slots__ = ("profile_key", "source_path", "source_hash", "profile_id", "status", "message", "diagnostics")
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_HASH_FIELD_NUMBER: _ClassVar[int]
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    profile_key: str
    source_path: str
    source_hash: str
    profile_id: str
    status: ProfileReconcileStatus
    message: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowDiagnostic]
    def __init__(self, profile_key: _Optional[str] = ..., source_path: _Optional[str] = ..., source_hash: _Optional[str] = ..., profile_id: _Optional[str] = ..., status: _Optional[_Union[ProfileReconcileStatus, str]] = ..., message: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowDiagnostic, _Mapping]]] = ...) -> None: ...

class ReconcileScenarioProfilesResponse(_message.Message):
    __slots__ = ("scenario", "results", "created", "updated", "unchanged", "skipped", "conflicted", "failed", "dry_run")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    UPDATED_FIELD_NUMBER: _ClassVar[int]
    UNCHANGED_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    CONFLICTED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    results: _containers.RepeatedCompositeFieldContainer[ProfileReconcileResult]
    created: int
    updated: int
    unchanged: int
    skipped: int
    conflicted: int
    failed: int
    dry_run: bool
    def __init__(self, scenario: _Optional[str] = ..., results: _Optional[_Iterable[_Union[ProfileReconcileResult, _Mapping]]] = ..., created: _Optional[int] = ..., updated: _Optional[int] = ..., unchanged: _Optional[int] = ..., skipped: _Optional[int] = ..., conflicted: _Optional[int] = ..., failed: _Optional[int] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class ValidateWorkflowRequest(_message.Message):
    __slots__ = ("definition",)
    DEFINITION_FIELD_NUMBER: _ClassVar[int]
    definition: _struct_pb2.Struct
    def __init__(self, definition: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class ValidateWorkflowResponse(_message.Message):
    __slots__ = ("valid", "digest", "definition", "diagnostics")
    VALID_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    digest: str
    definition: _struct_pb2.Struct
    diagnostics: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowDiagnostic]
    def __init__(self, valid: _Optional[bool] = ..., digest: _Optional[str] = ..., definition: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., diagnostics: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowDiagnostic, _Mapping]]] = ...) -> None: ...

class ReconcileScenarioWorkflowsRequest(_message.Message):
    __slots__ = ("scenario", "dry_run", "validate_only")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    VALIDATE_ONLY_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    dry_run: bool
    validate_only: bool
    def __init__(self, scenario: _Optional[str] = ..., dry_run: _Optional[bool] = ..., validate_only: _Optional[bool] = ...) -> None: ...

class WorkflowReconcileResult(_message.Message):
    __slots__ = ("workflow_key", "version", "digest", "source_path", "status", "message", "diagnostics")
    WORKFLOW_KEY_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    workflow_key: str
    version: str
    digest: str
    source_path: str
    status: WorkflowReconcileStatus
    message: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowDiagnostic]
    def __init__(self, workflow_key: _Optional[str] = ..., version: _Optional[str] = ..., digest: _Optional[str] = ..., source_path: _Optional[str] = ..., status: _Optional[_Union[WorkflowReconcileStatus, str]] = ..., message: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowDiagnostic, _Mapping]]] = ...) -> None: ...

class ReconcileScenarioWorkflowsResponse(_message.Message):
    __slots__ = ("scenario", "results", "created", "activated", "unchanged", "skipped", "failed", "dry_run", "validate_only")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    ACTIVATED_FIELD_NUMBER: _ClassVar[int]
    UNCHANGED_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    VALIDATE_ONLY_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    results: _containers.RepeatedCompositeFieldContainer[WorkflowReconcileResult]
    created: int
    activated: int
    unchanged: int
    skipped: int
    failed: int
    dry_run: bool
    validate_only: bool
    def __init__(self, scenario: _Optional[str] = ..., results: _Optional[_Iterable[_Union[WorkflowReconcileResult, _Mapping]]] = ..., created: _Optional[int] = ..., activated: _Optional[int] = ..., unchanged: _Optional[int] = ..., skipped: _Optional[int] = ..., failed: _Optional[int] = ..., dry_run: _Optional[bool] = ..., validate_only: _Optional[bool] = ...) -> None: ...

class ReconcileScenarioDeclarationsRequest(_message.Message):
    __slots__ = ("scenario", "dry_run", "validate_only", "expected_workflow_digest", "expected_active_workflow_digest")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    VALIDATE_ONLY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_WORKFLOW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_ACTIVE_WORKFLOW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    dry_run: bool
    validate_only: bool
    expected_workflow_digest: str
    expected_active_workflow_digest: str
    def __init__(self, scenario: _Optional[str] = ..., dry_run: _Optional[bool] = ..., validate_only: _Optional[bool] = ..., expected_workflow_digest: _Optional[str] = ..., expected_active_workflow_digest: _Optional[str] = ...) -> None: ...

class ReconcileScenarioDeclarationsResponse(_message.Message):
    __slots__ = ("scenario", "profile_results", "workflow_results", "profiles_created", "profiles_updated", "profiles_unchanged", "profiles_skipped", "profiles_conflicted", "profiles_failed", "workflows_created", "workflows_activated", "workflows_unchanged", "workflows_skipped", "workflows_failed", "dry_run", "validate_only")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PROFILE_RESULTS_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_RESULTS_FIELD_NUMBER: _ClassVar[int]
    PROFILES_CREATED_FIELD_NUMBER: _ClassVar[int]
    PROFILES_UPDATED_FIELD_NUMBER: _ClassVar[int]
    PROFILES_UNCHANGED_FIELD_NUMBER: _ClassVar[int]
    PROFILES_SKIPPED_FIELD_NUMBER: _ClassVar[int]
    PROFILES_CONFLICTED_FIELD_NUMBER: _ClassVar[int]
    PROFILES_FAILED_FIELD_NUMBER: _ClassVar[int]
    WORKFLOWS_CREATED_FIELD_NUMBER: _ClassVar[int]
    WORKFLOWS_ACTIVATED_FIELD_NUMBER: _ClassVar[int]
    WORKFLOWS_UNCHANGED_FIELD_NUMBER: _ClassVar[int]
    WORKFLOWS_SKIPPED_FIELD_NUMBER: _ClassVar[int]
    WORKFLOWS_FAILED_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    VALIDATE_ONLY_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    profile_results: _containers.RepeatedCompositeFieldContainer[ProfileReconcileResult]
    workflow_results: _containers.RepeatedCompositeFieldContainer[WorkflowReconcileResult]
    profiles_created: int
    profiles_updated: int
    profiles_unchanged: int
    profiles_skipped: int
    profiles_conflicted: int
    profiles_failed: int
    workflows_created: int
    workflows_activated: int
    workflows_unchanged: int
    workflows_skipped: int
    workflows_failed: int
    dry_run: bool
    validate_only: bool
    def __init__(self, scenario: _Optional[str] = ..., profile_results: _Optional[_Iterable[_Union[ProfileReconcileResult, _Mapping]]] = ..., workflow_results: _Optional[_Iterable[_Union[WorkflowReconcileResult, _Mapping]]] = ..., profiles_created: _Optional[int] = ..., profiles_updated: _Optional[int] = ..., profiles_unchanged: _Optional[int] = ..., profiles_skipped: _Optional[int] = ..., profiles_conflicted: _Optional[int] = ..., profiles_failed: _Optional[int] = ..., workflows_created: _Optional[int] = ..., workflows_activated: _Optional[int] = ..., workflows_unchanged: _Optional[int] = ..., workflows_skipped: _Optional[int] = ..., workflows_failed: _Optional[int] = ..., dry_run: _Optional[bool] = ..., validate_only: _Optional[bool] = ...) -> None: ...

class ListWorkflowRevisionsRequest(_message.Message):
    __slots__ = ("owner", "key", "limit", "offset")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    owner: str
    key: str
    limit: int
    offset: int
    def __init__(self, owner: _Optional[str] = ..., key: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListWorkflowRevisionsResponse(_message.Message):
    __slots__ = ("revisions",)
    REVISIONS_FIELD_NUMBER: _ClassVar[int]
    revisions: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowRevision]
    def __init__(self, revisions: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowRevision, _Mapping]]] = ...) -> None: ...

class GetWorkflowRevisionRequest(_message.Message):
    __slots__ = ("owner", "key", "digest")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    owner: str
    key: str
    digest: str
    def __init__(self, owner: _Optional[str] = ..., key: _Optional[str] = ..., digest: _Optional[str] = ...) -> None: ...

class GetWorkflowRevisionResponse(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: _workflow_pb2.WorkflowRevision
    def __init__(self, revision: _Optional[_Union[_workflow_pb2.WorkflowRevision, _Mapping]] = ...) -> None: ...

class StartWorkflowExecutionRequest(_message.Message):
    __slots__ = ("owner", "workflow_key", "definition_digest", "input", "idempotency_key", "engagement_grant", "approval_digest", "grant_digest", "execution_preferences")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_KEY_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ENGAGEMENT_GRANT_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_DIGEST_FIELD_NUMBER: _ClassVar[int]
    GRANT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    owner: str
    workflow_key: str
    definition_digest: str
    input: _struct_pb2.Value
    idempotency_key: str
    engagement_grant: _workflow_pb2.WorkflowEngagementGrant
    approval_digest: str
    grant_digest: str
    execution_preferences: _profile_pb2.ExecutionPreferences
    def __init__(self, owner: _Optional[str] = ..., workflow_key: _Optional[str] = ..., definition_digest: _Optional[str] = ..., input: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., idempotency_key: _Optional[str] = ..., engagement_grant: _Optional[_Union[_workflow_pb2.WorkflowEngagementGrant, _Mapping]] = ..., approval_digest: _Optional[str] = ..., grant_digest: _Optional[str] = ..., execution_preferences: _Optional[_Union[_profile_pb2.ExecutionPreferences, _Mapping]] = ...) -> None: ...

class ListExecutionOptionsRequest(_message.Message):
    __slots__ = ("role_ref",)
    ROLE_REF_FIELD_NUMBER: _ClassVar[int]
    role_ref: str
    def __init__(self, role_ref: _Optional[str] = ...) -> None: ...

class ModelOption(_message.Message):
    __slots__ = ("id", "canonical_model", "is_default", "source")
    ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_MODEL_FIELD_NUMBER: _ClassVar[int]
    IS_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    canonical_model: str
    is_default: bool
    source: str
    def __init__(self, id: _Optional[str] = ..., canonical_model: _Optional[str] = ..., is_default: _Optional[bool] = ..., source: _Optional[str] = ...) -> None: ...

class ExecutionOption(_message.Message):
    __slots__ = ("runner_type", "available", "message", "native_objective", "sandbox_modes_with_native_objective", "default_model", "models", "effort_levels", "default_model_source")
    RUNNER_TYPE_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    NATIVE_OBJECTIVE_FIELD_NUMBER: _ClassVar[int]
    SANDBOX_MODES_WITH_NATIVE_OBJECTIVE_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_MODEL_FIELD_NUMBER: _ClassVar[int]
    MODELS_FIELD_NUMBER: _ClassVar[int]
    EFFORT_LEVELS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_MODEL_SOURCE_FIELD_NUMBER: _ClassVar[int]
    runner_type: _types_pb2.RunnerType
    available: bool
    message: str
    native_objective: bool
    sandbox_modes_with_native_objective: _containers.RepeatedScalarFieldContainer[str]
    default_model: str
    models: _containers.RepeatedCompositeFieldContainer[ModelOption]
    effort_levels: _containers.RepeatedScalarFieldContainer[str]
    default_model_source: str
    def __init__(self, runner_type: _Optional[_Union[_types_pb2.RunnerType, str]] = ..., available: _Optional[bool] = ..., message: _Optional[str] = ..., native_objective: _Optional[bool] = ..., sandbox_modes_with_native_objective: _Optional[_Iterable[str]] = ..., default_model: _Optional[str] = ..., models: _Optional[_Iterable[_Union[ModelOption, _Mapping]]] = ..., effort_levels: _Optional[_Iterable[str]] = ..., default_model_source: _Optional[str] = ...) -> None: ...

class ListExecutionOptionsResponse(_message.Message):
    __slots__ = ("options",)
    OPTIONS_FIELD_NUMBER: _ClassVar[int]
    options: _containers.RepeatedCompositeFieldContainer[ExecutionOption]
    def __init__(self, options: _Optional[_Iterable[_Union[ExecutionOption, _Mapping]]] = ...) -> None: ...

class GetWorkflowExecutionRequest(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class GetWorkflowExecutionResultRequest(_message.Message):
    __slots__ = ("execution_id", "explicitly_authorized")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPLICITLY_AUTHORIZED_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    explicitly_authorized: bool
    def __init__(self, execution_id: _Optional[str] = ..., explicitly_authorized: _Optional[bool] = ...) -> None: ...

class WorkflowExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: _workflow_pb2.WorkflowExecution
    def __init__(self, execution: _Optional[_Union[_workflow_pb2.WorkflowExecution, _Mapping]] = ...) -> None: ...

class WaitWorkflowExecutionRequest(_message.Message):
    __slots__ = ("execution_id", "timeout_seconds")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    timeout_seconds: int
    def __init__(self, execution_id: _Optional[str] = ..., timeout_seconds: _Optional[int] = ...) -> None: ...

class WaitWorkflowExecutionResponse(_message.Message):
    __slots__ = ("execution", "timed_out")
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    TIMED_OUT_FIELD_NUMBER: _ClassVar[int]
    execution: _workflow_pb2.WorkflowExecution
    timed_out: bool
    def __init__(self, execution: _Optional[_Union[_workflow_pb2.WorkflowExecution, _Mapping]] = ..., timed_out: _Optional[bool] = ...) -> None: ...

class ListWorkflowExecutionsRequest(_message.Message):
    __slots__ = ("owner", "workflow_key", "status", "limit", "offset", "idempotency_key")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_KEY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    owner: str
    workflow_key: str
    status: _workflow_pb2.WorkflowExecutionStatus
    limit: int
    offset: int
    idempotency_key: str
    def __init__(self, owner: _Optional[str] = ..., workflow_key: _Optional[str] = ..., status: _Optional[_Union[_workflow_pb2.WorkflowExecutionStatus, str]] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ListWorkflowExecutionsResponse(_message.Message):
    __slots__ = ("executions",)
    EXECUTIONS_FIELD_NUMBER: _ClassVar[int]
    executions: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowExecution]
    def __init__(self, executions: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowExecution, _Mapping]]] = ...) -> None: ...

class GetWorkflowExecutionTraceRequest(_message.Message):
    __slots__ = ("execution_id", "after_sequence", "limit")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    after_sequence: int
    limit: int
    def __init__(self, execution_id: _Optional[str] = ..., after_sequence: _Optional[int] = ..., limit: _Optional[int] = ...) -> None: ...

class GetWorkflowExecutionTraceResponse(_message.Message):
    __slots__ = ("execution", "attempts", "journal")
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    JOURNAL_FIELD_NUMBER: _ClassVar[int]
    execution: _workflow_pb2.WorkflowExecution
    attempts: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowNodeAttempt]
    journal: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowJournalEntry]
    def __init__(self, execution: _Optional[_Union[_workflow_pb2.WorkflowExecution, _Mapping]] = ..., attempts: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowNodeAttempt, _Mapping]]] = ..., journal: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowJournalEntry, _Mapping]]] = ...) -> None: ...

class ListWorkflowExecutionRunsRequest(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class ListWorkflowExecutionRunsResponse(_message.Message):
    __slots__ = ("attempts",)
    ATTEMPTS_FIELD_NUMBER: _ClassVar[int]
    attempts: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowNodeAttempt]
    def __init__(self, attempts: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowNodeAttempt, _Mapping]]] = ...) -> None: ...

class SignalWorkflowExecutionRequest(_message.Message):
    __slots__ = ("execution_id", "signal", "payload", "idempotency_key", "expected_version")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    SIGNAL_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    signal: str
    payload: _struct_pb2.Value
    idempotency_key: str
    expected_version: int
    def __init__(self, execution_id: _Optional[str] = ..., signal: _Optional[str] = ..., payload: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ..., idempotency_key: _Optional[str] = ..., expected_version: _Optional[int] = ...) -> None: ...

class WorkflowExecutionOperationRequest(_message.Message):
    __slots__ = ("execution_id", "idempotency_key", "expected_version", "reason")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    idempotency_key: str
    expected_version: int
    reason: str
    def __init__(self, execution_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., expected_version: _Optional[int] = ..., reason: _Optional[str] = ...) -> None: ...

class WorkflowExecutionOperationResponse(_message.Message):
    __slots__ = ("execution", "idempotent")
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENT_FIELD_NUMBER: _ClassVar[int]
    execution: _workflow_pb2.WorkflowExecution
    idempotent: bool
    def __init__(self, execution: _Optional[_Union[_workflow_pb2.WorkflowExecution, _Mapping]] = ..., idempotent: _Optional[bool] = ...) -> None: ...

class SimulateWorkflowRequest(_message.Message):
    __slots__ = ("owner", "workflow_key", "definition_digest", "input")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_KEY_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    owner: str
    workflow_key: str
    definition_digest: str
    input: _struct_pb2.Value
    def __init__(self, owner: _Optional[str] = ..., workflow_key: _Optional[str] = ..., definition_digest: _Optional[str] = ..., input: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ...) -> None: ...

class WorkflowNodePlan(_message.Message):
    __slots__ = ("node_id", "kind", "execution_strategy", "profile_key", "role_ref", "continuation_source", "child_workflow_key", "child_workflow_version", "wait_signal", "wait_timeout_seconds", "join_strategy", "join_quorum", "parallel")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_STRATEGY_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    ROLE_REF_FIELD_NUMBER: _ClassVar[int]
    CONTINUATION_SOURCE_FIELD_NUMBER: _ClassVar[int]
    CHILD_WORKFLOW_KEY_FIELD_NUMBER: _ClassVar[int]
    CHILD_WORKFLOW_VERSION_FIELD_NUMBER: _ClassVar[int]
    WAIT_SIGNAL_FIELD_NUMBER: _ClassVar[int]
    WAIT_TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    JOIN_STRATEGY_FIELD_NUMBER: _ClassVar[int]
    JOIN_QUORUM_FIELD_NUMBER: _ClassVar[int]
    PARALLEL_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    kind: str
    execution_strategy: str
    profile_key: str
    role_ref: str
    continuation_source: str
    child_workflow_key: str
    child_workflow_version: str
    wait_signal: str
    wait_timeout_seconds: int
    join_strategy: str
    join_quorum: int
    parallel: bool
    def __init__(self, node_id: _Optional[str] = ..., kind: _Optional[str] = ..., execution_strategy: _Optional[str] = ..., profile_key: _Optional[str] = ..., role_ref: _Optional[str] = ..., continuation_source: _Optional[str] = ..., child_workflow_key: _Optional[str] = ..., child_workflow_version: _Optional[str] = ..., wait_signal: _Optional[str] = ..., wait_timeout_seconds: _Optional[int] = ..., join_strategy: _Optional[str] = ..., join_quorum: _Optional[int] = ..., parallel: _Optional[bool] = ...) -> None: ...

class SimulateWorkflowResponse(_message.Message):
    __slots__ = ("valid", "definition_digest", "nodes", "possible_terminal_nodes", "diagnostics")
    VALID_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    NODES_FIELD_NUMBER: _ClassVar[int]
    POSSIBLE_TERMINAL_NODES_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    definition_digest: str
    nodes: _containers.RepeatedCompositeFieldContainer[WorkflowNodePlan]
    possible_terminal_nodes: _containers.RepeatedScalarFieldContainer[str]
    diagnostics: _containers.RepeatedCompositeFieldContainer[_workflow_pb2.WorkflowDiagnostic]
    def __init__(self, valid: _Optional[bool] = ..., definition_digest: _Optional[str] = ..., nodes: _Optional[_Iterable[_Union[WorkflowNodePlan, _Mapping]]] = ..., possible_terminal_nodes: _Optional[_Iterable[str]] = ..., diagnostics: _Optional[_Iterable[_Union[_workflow_pb2.WorkflowDiagnostic, _Mapping]]] = ...) -> None: ...

class GetProfileRequest(_message.Message):
    __slots__ = ("profile_id",)
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    def __init__(self, profile_id: _Optional[str] = ...) -> None: ...

class GetProfileResponse(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: _profile_pb2.AgentProfile
    def __init__(self, profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ...) -> None: ...

class ListProfilesRequest(_message.Message):
    __slots__ = ("limit", "offset")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    limit: int
    offset: int
    def __init__(self, limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListProfilesResponse(_message.Message):
    __slots__ = ("profiles", "total", "has_more")
    PROFILES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    profiles: _containers.RepeatedCompositeFieldContainer[_profile_pb2.AgentProfile]
    total: int
    has_more: bool
    def __init__(self, profiles: _Optional[_Iterable[_Union[_profile_pb2.AgentProfile, _Mapping]]] = ..., total: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...

class UpdateProfileRequest(_message.Message):
    __slots__ = ("profile_id", "profile")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    profile: _profile_pb2.AgentProfile
    def __init__(self, profile_id: _Optional[str] = ..., profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ...) -> None: ...

class UpdateProfileResponse(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: _profile_pb2.AgentProfile
    def __init__(self, profile: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ...) -> None: ...

class DeleteProfileRequest(_message.Message):
    __slots__ = ("profile_id",)
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    def __init__(self, profile_id: _Optional[str] = ...) -> None: ...

class DeleteProfileResponse(_message.Message):
    __slots__ = ("success",)
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    def __init__(self, success: _Optional[bool] = ...) -> None: ...

class CreateTaskRequest(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: _task_pb2.Task
    def __init__(self, task: _Optional[_Union[_task_pb2.Task, _Mapping]] = ...) -> None: ...

class CreateTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: _task_pb2.Task
    def __init__(self, task: _Optional[_Union[_task_pb2.Task, _Mapping]] = ...) -> None: ...

class GetTaskRequest(_message.Message):
    __slots__ = ("task_id",)
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    def __init__(self, task_id: _Optional[str] = ...) -> None: ...

class GetTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: _task_pb2.Task
    def __init__(self, task: _Optional[_Union[_task_pb2.Task, _Mapping]] = ...) -> None: ...

class ListTasksRequest(_message.Message):
    __slots__ = ("status", "scope_prefix", "limit", "offset")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_PREFIX_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    status: _types_pb2.TaskStatus
    scope_prefix: str
    limit: int
    offset: int
    def __init__(self, status: _Optional[_Union[_types_pb2.TaskStatus, str]] = ..., scope_prefix: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListTasksResponse(_message.Message):
    __slots__ = ("tasks", "total", "has_more")
    TASKS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    tasks: _containers.RepeatedCompositeFieldContainer[_task_pb2.Task]
    total: int
    has_more: bool
    def __init__(self, tasks: _Optional[_Iterable[_Union[_task_pb2.Task, _Mapping]]] = ..., total: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...

class UpdateTaskRequest(_message.Message):
    __slots__ = ("task_id", "task")
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    TASK_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    task: _task_pb2.Task
    def __init__(self, task_id: _Optional[str] = ..., task: _Optional[_Union[_task_pb2.Task, _Mapping]] = ...) -> None: ...

class UpdateTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: _task_pb2.Task
    def __init__(self, task: _Optional[_Union[_task_pb2.Task, _Mapping]] = ...) -> None: ...

class DeleteTaskRequest(_message.Message):
    __slots__ = ("task_id",)
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    def __init__(self, task_id: _Optional[str] = ...) -> None: ...

class DeleteTaskResponse(_message.Message):
    __slots__ = ("success",)
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    def __init__(self, success: _Optional[bool] = ...) -> None: ...

class CancelTaskRequest(_message.Message):
    __slots__ = ("task_id",)
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    def __init__(self, task_id: _Optional[str] = ...) -> None: ...

class CancelTaskResponse(_message.Message):
    __slots__ = ("success", "status")
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    status: str
    def __init__(self, success: _Optional[bool] = ..., status: _Optional[str] = ...) -> None: ...

class ProfileRef(_message.Message):
    __slots__ = ("profile_key", "defaults", "update_existing")
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    UPDATE_EXISTING_FIELD_NUMBER: _ClassVar[int]
    profile_key: str
    defaults: _profile_pb2.AgentProfile
    update_existing: bool
    def __init__(self, profile_key: _Optional[str] = ..., defaults: _Optional[_Union[_profile_pb2.AgentProfile, _Mapping]] = ..., update_existing: _Optional[bool] = ...) -> None: ...

class CreateRunRequest(_message.Message):
    __slots__ = ("task_id", "agent_profile_id", "tag", "run_mode", "inline_config", "force", "idempotency_key", "profile_ref", "prompt", "existing_sandbox_id", "environment", "conversation_id", "parent_run_id", "execution_mode", "work_references", "requested_scopes", "execution_preferences", "target_instances", "charter_path", "admission_contracts", "expected_profile_revision", "parent_contract_id")
    class EnvironmentEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    RUN_MODE_FIELD_NUMBER: _ClassVar[int]
    INLINE_CONFIG_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REF_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    EXISTING_SANDBOX_ID_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    CONVERSATION_ID_FIELD_NUMBER: _ClassVar[int]
    PARENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_MODE_FIELD_NUMBER: _ClassVar[int]
    WORK_REFERENCES_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_SCOPES_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    TARGET_INSTANCES_FIELD_NUMBER: _ClassVar[int]
    CHARTER_PATH_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_CONTRACTS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PARENT_CONTRACT_ID_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    agent_profile_id: str
    tag: str
    run_mode: _types_pb2.RunMode
    inline_config: _profile_pb2.RunConfigOverrides
    force: bool
    idempotency_key: str
    profile_ref: ProfileRef
    prompt: str
    existing_sandbox_id: str
    environment: _containers.ScalarMap[str, str]
    conversation_id: str
    parent_run_id: str
    execution_mode: _types_pb2.ExecutionMode
    work_references: _containers.RepeatedCompositeFieldContainer[_envelope_pb2.WorkReference]
    requested_scopes: RunIdentityScopeRequest
    execution_preferences: _profile_pb2.ExecutionPreferences
    target_instances: _containers.RepeatedScalarFieldContainer[str]
    charter_path: str
    admission_contracts: _containers.RepeatedCompositeFieldContainer[_run_pb2.AdmissionContractSnapshot]
    expected_profile_revision: str
    parent_contract_id: str
    def __init__(self, task_id: _Optional[str] = ..., agent_profile_id: _Optional[str] = ..., tag: _Optional[str] = ..., run_mode: _Optional[_Union[_types_pb2.RunMode, str]] = ..., inline_config: _Optional[_Union[_profile_pb2.RunConfigOverrides, _Mapping]] = ..., force: _Optional[bool] = ..., idempotency_key: _Optional[str] = ..., profile_ref: _Optional[_Union[ProfileRef, _Mapping]] = ..., prompt: _Optional[str] = ..., existing_sandbox_id: _Optional[str] = ..., environment: _Optional[_Mapping[str, str]] = ..., conversation_id: _Optional[str] = ..., parent_run_id: _Optional[str] = ..., execution_mode: _Optional[_Union[_types_pb2.ExecutionMode, str]] = ..., work_references: _Optional[_Iterable[_Union[_envelope_pb2.WorkReference, _Mapping]]] = ..., requested_scopes: _Optional[_Union[RunIdentityScopeRequest, _Mapping]] = ..., execution_preferences: _Optional[_Union[_profile_pb2.ExecutionPreferences, _Mapping]] = ..., target_instances: _Optional[_Iterable[str]] = ..., charter_path: _Optional[str] = ..., admission_contracts: _Optional[_Iterable[_Union[_run_pb2.AdmissionContractSnapshot, _Mapping]]] = ..., expected_profile_revision: _Optional[str] = ..., parent_contract_id: _Optional[str] = ...) -> None: ...

class RunIdentityScopeRequest(_message.Message):
    __slots__ = ("scopes", "expected_owner_subject")
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_OWNER_SUBJECT_FIELD_NUMBER: _ClassVar[int]
    scopes: _containers.RepeatedScalarFieldContainer[str]
    expected_owner_subject: str
    def __init__(self, scopes: _Optional[_Iterable[str]] = ..., expected_owner_subject: _Optional[str] = ...) -> None: ...

class AttachRunRequest(_message.Message):
    __slots__ = ("task_id", "harness_kind", "harness_session_id", "process_id", "harness_title")
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    HARNESS_KIND_FIELD_NUMBER: _ClassVar[int]
    HARNESS_SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ID_FIELD_NUMBER: _ClassVar[int]
    HARNESS_TITLE_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    harness_kind: str
    harness_session_id: str
    process_id: int
    harness_title: str
    def __init__(self, task_id: _Optional[str] = ..., harness_kind: _Optional[str] = ..., harness_session_id: _Optional[str] = ..., process_id: _Optional[int] = ..., harness_title: _Optional[str] = ...) -> None: ...

class AttachRunResponse(_message.Message):
    __slots__ = ("run", "identity_token", "expires_at")
    RUN_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_TOKEN_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    identity_token: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ..., identity_token: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DetachRunRequest(_message.Message):
    __slots__ = ("run_id", "reason")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    reason: str
    def __init__(self, run_id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class DetachRunResponse(_message.Message):
    __slots__ = ("run",)
    RUN_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ...) -> None: ...

class DeleteRunRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class DeleteRunResponse(_message.Message):
    __slots__ = ("success",)
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    success: bool
    def __init__(self, success: _Optional[bool] = ...) -> None: ...

class CreateRunResponse(_message.Message):
    __slots__ = ("run", "queue_depth", "active_count", "starting_count")
    RUN_FIELD_NUMBER: _ClassVar[int]
    QUEUE_DEPTH_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_COUNT_FIELD_NUMBER: _ClassVar[int]
    STARTING_COUNT_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    queue_depth: int
    active_count: int
    starting_count: int
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ..., queue_depth: _Optional[int] = ..., active_count: _Optional[int] = ..., starting_count: _Optional[int] = ...) -> None: ...

class GetRunRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class GetRunResponse(_message.Message):
    __slots__ = ("run",)
    RUN_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ...) -> None: ...

class VerifyRunArtifactsRequest(_message.Message):
    __slots__ = ("run_id", "artifacts")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    artifacts: _containers.RepeatedCompositeFieldContainer[ArtifactChecksumRef]
    def __init__(self, run_id: _Optional[str] = ..., artifacts: _Optional[_Iterable[_Union[ArtifactChecksumRef, _Mapping]]] = ...) -> None: ...

class StoreRunArtifactRequest(_message.Message):
    __slots__ = ("type", "name", "content")
    TYPE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    type: str
    name: str
    content: bytes
    def __init__(self, type: _Optional[str] = ..., name: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class StoreRunArtifactResponse(_message.Message):
    __slots__ = ("artifact_id", "sha256", "content_size")
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SIZE_FIELD_NUMBER: _ClassVar[int]
    artifact_id: str
    sha256: str
    content_size: int
    def __init__(self, artifact_id: _Optional[str] = ..., sha256: _Optional[str] = ..., content_size: _Optional[int] = ...) -> None: ...

class ArtifactChecksumRef(_message.Message):
    __slots__ = ("artifact_id", "sha256")
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    artifact_id: str
    sha256: str
    def __init__(self, artifact_id: _Optional[str] = ..., sha256: _Optional[str] = ...) -> None: ...

class VerifyRunArtifactsResponse(_message.Message):
    __slots__ = ("results",)
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[ArtifactVerificationResult]
    def __init__(self, results: _Optional[_Iterable[_Union[ArtifactVerificationResult, _Mapping]]] = ...) -> None: ...

class ArtifactVerificationResult(_message.Message):
    __slots__ = ("artifact_id", "status", "reason", "actual_sha256", "content_size")
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_SHA256_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SIZE_FIELD_NUMBER: _ClassVar[int]
    artifact_id: str
    status: ArtifactVerificationStatus
    reason: ArtifactVerificationReason
    actual_sha256: str
    content_size: int
    def __init__(self, artifact_id: _Optional[str] = ..., status: _Optional[_Union[ArtifactVerificationStatus, str]] = ..., reason: _Optional[_Union[ArtifactVerificationReason, str]] = ..., actual_sha256: _Optional[str] = ..., content_size: _Optional[int] = ...) -> None: ...

class GetRunReportRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class GetRunAccountingRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class RunAccounting(_message.Message):
    __slots__ = ("run_id", "terminal", "tokens", "turns", "tokens_known", "charge_micro_usd", "charge_measured", "wall_seconds", "non_cache_tokens", "cache_read_tokens", "model")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TERMINAL_FIELD_NUMBER: _ClassVar[int]
    TOKENS_FIELD_NUMBER: _ClassVar[int]
    TURNS_FIELD_NUMBER: _ClassVar[int]
    TOKENS_KNOWN_FIELD_NUMBER: _ClassVar[int]
    CHARGE_MICRO_USD_FIELD_NUMBER: _ClassVar[int]
    CHARGE_MEASURED_FIELD_NUMBER: _ClassVar[int]
    WALL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    NON_CACHE_TOKENS_FIELD_NUMBER: _ClassVar[int]
    CACHE_READ_TOKENS_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    terminal: bool
    tokens: int
    turns: int
    tokens_known: bool
    charge_micro_usd: int
    charge_measured: bool
    wall_seconds: int
    non_cache_tokens: int
    cache_read_tokens: int
    model: str
    def __init__(self, run_id: _Optional[str] = ..., terminal: _Optional[bool] = ..., tokens: _Optional[int] = ..., turns: _Optional[int] = ..., tokens_known: _Optional[bool] = ..., charge_micro_usd: _Optional[int] = ..., charge_measured: _Optional[bool] = ..., wall_seconds: _Optional[int] = ..., non_cache_tokens: _Optional[int] = ..., cache_read_tokens: _Optional[int] = ..., model: _Optional[str] = ...) -> None: ...

class RunReport(_message.Message):
    __slots__ = ("run_id", "status", "exit_code", "error", "duration_ms", "heartbeat_gap_ms", "turns", "tokens", "cost_usd", "result", "event_counts", "tools", "project_owned_tool_calls", "external_tool_calls", "requested_model", "actual_model", "fallback_count", "diff", "events_availability", "receipts_availability", "receipt_count", "repeated_tool_calls", "longest_event_gap_ms", "files_read_more_than_once", "time_accounting", "goal_outcome", "work_references", "goal_progress")
    class EventCountsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    HEARTBEAT_GAP_MS_FIELD_NUMBER: _ClassVar[int]
    TURNS_FIELD_NUMBER: _ClassVar[int]
    TOKENS_FIELD_NUMBER: _ClassVar[int]
    COST_USD_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    EVENT_COUNTS_FIELD_NUMBER: _ClassVar[int]
    TOOLS_FIELD_NUMBER: _ClassVar[int]
    PROJECT_OWNED_TOOL_CALLS_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_TOOL_CALLS_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_MODEL_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_MODEL_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_COUNT_FIELD_NUMBER: _ClassVar[int]
    DIFF_FIELD_NUMBER: _ClassVar[int]
    EVENTS_AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    RECEIPTS_AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_COUNT_FIELD_NUMBER: _ClassVar[int]
    REPEATED_TOOL_CALLS_FIELD_NUMBER: _ClassVar[int]
    LONGEST_EVENT_GAP_MS_FIELD_NUMBER: _ClassVar[int]
    FILES_READ_MORE_THAN_ONCE_FIELD_NUMBER: _ClassVar[int]
    TIME_ACCOUNTING_FIELD_NUMBER: _ClassVar[int]
    GOAL_OUTCOME_FIELD_NUMBER: _ClassVar[int]
    WORK_REFERENCES_FIELD_NUMBER: _ClassVar[int]
    GOAL_PROGRESS_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    status: str
    exit_code: int
    error: str
    duration_ms: int
    heartbeat_gap_ms: int
    turns: int
    tokens: int
    cost_usd: float
    result: RunReportResult
    event_counts: _containers.ScalarMap[str, int]
    tools: _containers.RepeatedCompositeFieldContainer[RunReportTool]
    project_owned_tool_calls: int
    external_tool_calls: int
    requested_model: str
    actual_model: str
    fallback_count: int
    diff: RunReportDiff
    events_availability: RunReportAvailability
    receipts_availability: RunReportAvailability
    receipt_count: int
    repeated_tool_calls: int
    longest_event_gap_ms: int
    files_read_more_than_once: int
    time_accounting: RunTimeAccounting
    goal_outcome: RunGoalOutcome
    work_references: _containers.RepeatedCompositeFieldContainer[_envelope_pb2.WorkReference]
    goal_progress: RunGoalProgress
    def __init__(self, run_id: _Optional[str] = ..., status: _Optional[str] = ..., exit_code: _Optional[int] = ..., error: _Optional[str] = ..., duration_ms: _Optional[int] = ..., heartbeat_gap_ms: _Optional[int] = ..., turns: _Optional[int] = ..., tokens: _Optional[int] = ..., cost_usd: _Optional[float] = ..., result: _Optional[_Union[RunReportResult, _Mapping]] = ..., event_counts: _Optional[_Mapping[str, int]] = ..., tools: _Optional[_Iterable[_Union[RunReportTool, _Mapping]]] = ..., project_owned_tool_calls: _Optional[int] = ..., external_tool_calls: _Optional[int] = ..., requested_model: _Optional[str] = ..., actual_model: _Optional[str] = ..., fallback_count: _Optional[int] = ..., diff: _Optional[_Union[RunReportDiff, _Mapping]] = ..., events_availability: _Optional[_Union[RunReportAvailability, _Mapping]] = ..., receipts_availability: _Optional[_Union[RunReportAvailability, _Mapping]] = ..., receipt_count: _Optional[int] = ..., repeated_tool_calls: _Optional[int] = ..., longest_event_gap_ms: _Optional[int] = ..., files_read_more_than_once: _Optional[int] = ..., time_accounting: _Optional[_Union[RunTimeAccounting, _Mapping]] = ..., goal_outcome: _Optional[_Union[RunGoalOutcome, _Mapping]] = ..., work_references: _Optional[_Iterable[_Union[_envelope_pb2.WorkReference, _Mapping]]] = ..., goal_progress: _Optional[_Union[RunGoalProgress, _Mapping]] = ...) -> None: ...

class RunGoalProgress(_message.Message):
    __slots__ = ("availability", "goal_id", "first_met_event_index", "first_met_turn_index", "time_to_first_met_ms", "tokens_to_first_met", "interventions_before_met", "regression", "restatement", "loop")
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIRST_MET_EVENT_INDEX_FIELD_NUMBER: _ClassVar[int]
    FIRST_MET_TURN_INDEX_FIELD_NUMBER: _ClassVar[int]
    TIME_TO_FIRST_MET_MS_FIELD_NUMBER: _ClassVar[int]
    TOKENS_TO_FIRST_MET_FIELD_NUMBER: _ClassVar[int]
    INTERVENTIONS_BEFORE_MET_FIELD_NUMBER: _ClassVar[int]
    REGRESSION_FIELD_NUMBER: _ClassVar[int]
    RESTATEMENT_FIELD_NUMBER: _ClassVar[int]
    LOOP_FIELD_NUMBER: _ClassVar[int]
    availability: RunReportAvailability
    goal_id: str
    first_met_event_index: int
    first_met_turn_index: int
    time_to_first_met_ms: int
    tokens_to_first_met: int
    interventions_before_met: int
    regression: bool
    restatement: bool
    loop: RunGoalLoopEvidence
    def __init__(self, availability: _Optional[_Union[RunReportAvailability, _Mapping]] = ..., goal_id: _Optional[str] = ..., first_met_event_index: _Optional[int] = ..., first_met_turn_index: _Optional[int] = ..., time_to_first_met_ms: _Optional[int] = ..., tokens_to_first_met: _Optional[int] = ..., interventions_before_met: _Optional[int] = ..., regression: _Optional[bool] = ..., restatement: _Optional[bool] = ..., loop: _Optional[_Union[RunGoalLoopEvidence, _Mapping]] = ...) -> None: ...

class RunGoalLoopEvidence(_message.Message):
    __slots__ = ("decisions", "measured", "pressure", "context_tokens", "window_tokens", "compact_percent", "stop_reason")
    DECISIONS_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    PRESSURE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    WINDOW_TOKENS_FIELD_NUMBER: _ClassVar[int]
    COMPACT_PERCENT_FIELD_NUMBER: _ClassVar[int]
    STOP_REASON_FIELD_NUMBER: _ClassVar[int]
    decisions: int
    measured: int
    pressure: int
    context_tokens: int
    window_tokens: int
    compact_percent: int
    stop_reason: str
    def __init__(self, decisions: _Optional[int] = ..., measured: _Optional[int] = ..., pressure: _Optional[int] = ..., context_tokens: _Optional[int] = ..., window_tokens: _Optional[int] = ..., compact_percent: _Optional[int] = ..., stop_reason: _Optional[str] = ...) -> None: ...

class RunGoalOutcome(_message.Message):
    __slots__ = ("goal_id", "status", "token_budget", "tokens_used", "time_used_seconds")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    TOKEN_BUDGET_FIELD_NUMBER: _ClassVar[int]
    TOKENS_USED_FIELD_NUMBER: _ClassVar[int]
    TIME_USED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    status: str
    token_budget: int
    tokens_used: int
    time_used_seconds: int
    def __init__(self, goal_id: _Optional[str] = ..., status: _Optional[str] = ..., token_budget: _Optional[int] = ..., tokens_used: _Optional[int] = ..., time_used_seconds: _Optional[int] = ...) -> None: ...

class RunTimeAccounting(_message.Message):
    __slots__ = ("model_generating_ms", "tool_executing_ms", "idle_waiting_ms", "awaiting_human_ms", "unattributable_ms", "model_tokens", "tool_tokens", "idle_tokens", "human_tokens", "unattributable_tokens")
    MODEL_GENERATING_MS_FIELD_NUMBER: _ClassVar[int]
    TOOL_EXECUTING_MS_FIELD_NUMBER: _ClassVar[int]
    IDLE_WAITING_MS_FIELD_NUMBER: _ClassVar[int]
    AWAITING_HUMAN_MS_FIELD_NUMBER: _ClassVar[int]
    UNATTRIBUTABLE_MS_FIELD_NUMBER: _ClassVar[int]
    MODEL_TOKENS_FIELD_NUMBER: _ClassVar[int]
    TOOL_TOKENS_FIELD_NUMBER: _ClassVar[int]
    IDLE_TOKENS_FIELD_NUMBER: _ClassVar[int]
    HUMAN_TOKENS_FIELD_NUMBER: _ClassVar[int]
    UNATTRIBUTABLE_TOKENS_FIELD_NUMBER: _ClassVar[int]
    model_generating_ms: int
    tool_executing_ms: int
    idle_waiting_ms: int
    awaiting_human_ms: int
    unattributable_ms: int
    model_tokens: int
    tool_tokens: int
    idle_tokens: int
    human_tokens: int
    unattributable_tokens: int
    def __init__(self, model_generating_ms: _Optional[int] = ..., tool_executing_ms: _Optional[int] = ..., idle_waiting_ms: _Optional[int] = ..., awaiting_human_ms: _Optional[int] = ..., unattributable_ms: _Optional[int] = ..., model_tokens: _Optional[int] = ..., tool_tokens: _Optional[int] = ..., idle_tokens: _Optional[int] = ..., human_tokens: _Optional[int] = ..., unattributable_tokens: _Optional[int] = ...) -> None: ...

class RunReportResult(_message.Message):
    __slots__ = ("selection_status", "selection_rule", "candidate_count", "structured_status", "structured_method", "diagnostic_codes")
    SELECTION_STATUS_FIELD_NUMBER: _ClassVar[int]
    SELECTION_RULE_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    STRUCTURED_STATUS_FIELD_NUMBER: _ClassVar[int]
    STRUCTURED_METHOD_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_CODES_FIELD_NUMBER: _ClassVar[int]
    selection_status: str
    selection_rule: str
    candidate_count: int
    structured_status: str
    structured_method: str
    diagnostic_codes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, selection_status: _Optional[str] = ..., selection_rule: _Optional[str] = ..., candidate_count: _Optional[int] = ..., structured_status: _Optional[str] = ..., structured_method: _Optional[str] = ..., diagnostic_codes: _Optional[_Iterable[str]] = ...) -> None: ...

class RunReportTool(_message.Message):
    __slots__ = ("name", "calls", "successes", "failures", "unresolved", "returned", "unknown_outcome")
    NAME_FIELD_NUMBER: _ClassVar[int]
    CALLS_FIELD_NUMBER: _ClassVar[int]
    SUCCESSES_FIELD_NUMBER: _ClassVar[int]
    FAILURES_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    RETURNED_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_OUTCOME_FIELD_NUMBER: _ClassVar[int]
    name: str
    calls: int
    successes: int
    failures: int
    unresolved: int
    returned: int
    unknown_outcome: int
    def __init__(self, name: _Optional[str] = ..., calls: _Optional[int] = ..., successes: _Optional[int] = ..., failures: _Optional[int] = ..., unresolved: _Optional[int] = ..., returned: _Optional[int] = ..., unknown_outcome: _Optional[int] = ...) -> None: ...

class RunReportDiff(_message.Message):
    __slots__ = ("files", "bytes", "available")
    FILES_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    files: int
    bytes: int
    available: RunReportAvailability
    def __init__(self, files: _Optional[int] = ..., bytes: _Optional[int] = ..., available: _Optional[_Union[RunReportAvailability, _Mapping]] = ...) -> None: ...

class RunReportAvailability(_message.Message):
    __slots__ = ("state", "reason")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    state: str
    reason: str
    def __init__(self, state: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class GetRunByTagRequest(_message.Message):
    __slots__ = ("tag",)
    TAG_FIELD_NUMBER: _ClassVar[int]
    tag: str
    def __init__(self, tag: _Optional[str] = ...) -> None: ...

class GetRunByTagResponse(_message.Message):
    __slots__ = ("run",)
    RUN_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ...) -> None: ...

class ListRunsRequest(_message.Message):
    __slots__ = ("status", "task_id", "agent_profile_id", "tag_prefix", "limit", "offset", "top_level", "origin", "parent_run_id")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    TAG_PREFIX_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    TOP_LEVEL_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    PARENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    status: _types_pb2.RunStatus
    task_id: str
    agent_profile_id: str
    tag_prefix: str
    limit: int
    offset: int
    top_level: bool
    origin: str
    parent_run_id: str
    def __init__(self, status: _Optional[_Union[_types_pb2.RunStatus, str]] = ..., task_id: _Optional[str] = ..., agent_profile_id: _Optional[str] = ..., tag_prefix: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ..., top_level: _Optional[bool] = ..., origin: _Optional[str] = ..., parent_run_id: _Optional[str] = ...) -> None: ...

class WaitRunRequest(_message.Message):
    __slots__ = ("run_id", "timeout_seconds")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    timeout_seconds: int
    def __init__(self, run_id: _Optional[str] = ..., timeout_seconds: _Optional[int] = ...) -> None: ...

class WaitRunResponse(_message.Message):
    __slots__ = ("run", "outcome")
    RUN_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    outcome: str
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ..., outcome: _Optional[str] = ...) -> None: ...

class WaitRunChildrenRequest(_message.Message):
    __slots__ = ("parent_run_id", "timeout_seconds", "since")
    PARENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    parent_run_id: str
    timeout_seconds: int
    since: _timestamp_pb2.Timestamp
    def __init__(self, parent_run_id: _Optional[str] = ..., timeout_seconds: _Optional[int] = ..., since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RunChildSummary(_message.Message):
    __slots__ = ("run_id", "status", "ended_at")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    status: str
    ended_at: _timestamp_pb2.Timestamp
    def __init__(self, run_id: _Optional[str] = ..., status: _Optional[str] = ..., ended_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class WaitRunChildrenResponse(_message.Message):
    __slots__ = ("wake_reason", "ended", "active", "observed_at")
    WAKE_REASON_FIELD_NUMBER: _ClassVar[int]
    ENDED_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    wake_reason: str
    ended: _containers.RepeatedCompositeFieldContainer[RunChildSummary]
    active: _containers.RepeatedCompositeFieldContainer[RunChildSummary]
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, wake_reason: _Optional[str] = ..., ended: _Optional[_Iterable[_Union[RunChildSummary, _Mapping]]] = ..., active: _Optional[_Iterable[_Union[RunChildSummary, _Mapping]]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetRunTreeRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class GetRunTreeEffortWindowRequest(_message.Message):
    __slots__ = ("run_id", "to")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    to: _timestamp_pb2.Timestamp
    def __init__(self, run_id: _Optional[str] = ..., to: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., **kwargs) -> None: ...

class GetRunTreeByWebConsoleThreadRequest(_message.Message):
    __slots__ = ("web_console_session_id", "thread_id")
    WEB_CONSOLE_SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    web_console_session_id: str
    thread_id: str
    def __init__(self, web_console_session_id: _Optional[str] = ..., thread_id: _Optional[str] = ...) -> None: ...

class GetRunTreeByWebConsoleThreadResponse(_message.Message):
    __slots__ = ("resolution", "candidate_count", "root_run_id", "tree")
    RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    ROOT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TREE_FIELD_NUMBER: _ClassVar[int]
    resolution: RunTreeResolution
    candidate_count: int
    root_run_id: str
    tree: RunTree
    def __init__(self, resolution: _Optional[_Union[RunTreeResolution, str]] = ..., candidate_count: _Optional[int] = ..., root_run_id: _Optional[str] = ..., tree: _Optional[_Union[RunTree, _Mapping]] = ...) -> None: ...

class RunTreeNode(_message.Message):
    __slots__ = ("run_id", "parent_run_id", "depth", "status", "label", "runner", "model", "goal_delivery", "started_at", "ended_at", "elapsed_seconds", "weighted_tokens", "weighted_tokens_known", "orphaned", "charter_path", "children", "owner_expires_at", "step_back", "goal_id", "goal_identity_known", "usage_mode_id", "usage_mode_relation", "usage_mode_source", "usage_mode_basis", "active_ms", "wall_ms", "ledger_freshness", "measurement_coverage", "measurement_reason", "effort_active_ms", "effort_coverage", "effort_freshness", "effort_reason", "admission_contracts", "admission_contract_binding")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    PARENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    RUNNER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    GOAL_DELIVERY_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    ELAPSED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    WEIGHTED_TOKENS_FIELD_NUMBER: _ClassVar[int]
    WEIGHTED_TOKENS_KNOWN_FIELD_NUMBER: _ClassVar[int]
    ORPHANED_FIELD_NUMBER: _ClassVar[int]
    CHARTER_PATH_FIELD_NUMBER: _ClassVar[int]
    CHILDREN_FIELD_NUMBER: _ClassVar[int]
    OWNER_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    STEP_BACK_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    GOAL_IDENTITY_KNOWN_FIELD_NUMBER: _ClassVar[int]
    USAGE_MODE_ID_FIELD_NUMBER: _ClassVar[int]
    USAGE_MODE_RELATION_FIELD_NUMBER: _ClassVar[int]
    USAGE_MODE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    USAGE_MODE_BASIS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_MS_FIELD_NUMBER: _ClassVar[int]
    WALL_MS_FIELD_NUMBER: _ClassVar[int]
    LEDGER_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    MEASUREMENT_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    MEASUREMENT_REASON_FIELD_NUMBER: _ClassVar[int]
    EFFORT_ACTIVE_MS_FIELD_NUMBER: _ClassVar[int]
    EFFORT_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    EFFORT_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    EFFORT_REASON_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_CONTRACTS_FIELD_NUMBER: _ClassVar[int]
    ADMISSION_CONTRACT_BINDING_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    parent_run_id: str
    depth: int
    status: _types_pb2.RunStatus
    label: str
    runner: str
    model: str
    goal_delivery: str
    started_at: _timestamp_pb2.Timestamp
    ended_at: _timestamp_pb2.Timestamp
    elapsed_seconds: int
    weighted_tokens: float
    weighted_tokens_known: bool
    orphaned: bool
    charter_path: str
    children: _containers.RepeatedCompositeFieldContainer[RunTreeNode]
    owner_expires_at: _timestamp_pb2.Timestamp
    step_back: _containers.RepeatedCompositeFieldContainer[_effort_pb2.StepBackTrigger]
    goal_id: str
    goal_identity_known: bool
    usage_mode_id: str
    usage_mode_relation: str
    usage_mode_source: str
    usage_mode_basis: str
    active_ms: int
    wall_ms: int
    ledger_freshness: str
    measurement_coverage: str
    measurement_reason: str
    effort_active_ms: int
    effort_coverage: str
    effort_freshness: str
    effort_reason: str
    admission_contracts: _containers.RepeatedCompositeFieldContainer[_run_pb2.AdmissionContractSnapshot]
    admission_contract_binding: _run_pb2.AdmissionContractBinding
    def __init__(self, run_id: _Optional[str] = ..., parent_run_id: _Optional[str] = ..., depth: _Optional[int] = ..., status: _Optional[_Union[_types_pb2.RunStatus, str]] = ..., label: _Optional[str] = ..., runner: _Optional[str] = ..., model: _Optional[str] = ..., goal_delivery: _Optional[str] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ended_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., elapsed_seconds: _Optional[int] = ..., weighted_tokens: _Optional[float] = ..., weighted_tokens_known: _Optional[bool] = ..., orphaned: _Optional[bool] = ..., charter_path: _Optional[str] = ..., children: _Optional[_Iterable[_Union[RunTreeNode, _Mapping]]] = ..., owner_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., step_back: _Optional[_Iterable[_Union[_effort_pb2.StepBackTrigger, _Mapping]]] = ..., goal_id: _Optional[str] = ..., goal_identity_known: _Optional[bool] = ..., usage_mode_id: _Optional[str] = ..., usage_mode_relation: _Optional[str] = ..., usage_mode_source: _Optional[str] = ..., usage_mode_basis: _Optional[str] = ..., active_ms: _Optional[int] = ..., wall_ms: _Optional[int] = ..., ledger_freshness: _Optional[str] = ..., measurement_coverage: _Optional[str] = ..., measurement_reason: _Optional[str] = ..., effort_active_ms: _Optional[int] = ..., effort_coverage: _Optional[str] = ..., effort_freshness: _Optional[str] = ..., effort_reason: _Optional[str] = ..., admission_contracts: _Optional[_Iterable[_Union[_run_pb2.AdmissionContractSnapshot, _Mapping]]] = ..., admission_contract_binding: _Optional[_Union[_run_pb2.AdmissionContractBinding, _Mapping]] = ...) -> None: ...

class RunTree(_message.Message):
    __slots__ = ("root", "node_count", "truncated", "max_child_depth", "effort_from", "effort_to", "effort_active_ms", "effort_coverage", "effort_freshness", "effort_reason")
    ROOT_FIELD_NUMBER: _ClassVar[int]
    NODE_COUNT_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    MAX_CHILD_DEPTH_FIELD_NUMBER: _ClassVar[int]
    EFFORT_FROM_FIELD_NUMBER: _ClassVar[int]
    EFFORT_TO_FIELD_NUMBER: _ClassVar[int]
    EFFORT_ACTIVE_MS_FIELD_NUMBER: _ClassVar[int]
    EFFORT_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    EFFORT_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    EFFORT_REASON_FIELD_NUMBER: _ClassVar[int]
    root: RunTreeNode
    node_count: int
    truncated: bool
    max_child_depth: int
    effort_from: _timestamp_pb2.Timestamp
    effort_to: _timestamp_pb2.Timestamp
    effort_active_ms: int
    effort_coverage: str
    effort_freshness: str
    effort_reason: str
    def __init__(self, root: _Optional[_Union[RunTreeNode, _Mapping]] = ..., node_count: _Optional[int] = ..., truncated: _Optional[bool] = ..., max_child_depth: _Optional[int] = ..., effort_from: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., effort_to: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., effort_active_ms: _Optional[int] = ..., effort_coverage: _Optional[str] = ..., effort_freshness: _Optional[str] = ..., effort_reason: _Optional[str] = ...) -> None: ...

class ListRunsResponse(_message.Message):
    __slots__ = ("runs", "total", "has_more")
    RUNS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    runs: _containers.RepeatedCompositeFieldContainer[_run_pb2.Run]
    total: int
    has_more: bool
    def __init__(self, runs: _Optional[_Iterable[_Union[_run_pb2.Run, _Mapping]]] = ..., total: _Optional[int] = ..., has_more: _Optional[bool] = ...) -> None: ...

class StopRunRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class StopRunResponse(_message.Message):
    __slots__ = ("status", "run")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    status: str
    run: _run_pb2.Run
    def __init__(self, status: _Optional[str] = ..., run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ...) -> None: ...

class StopRunByTagRequest(_message.Message):
    __slots__ = ("tag",)
    TAG_FIELD_NUMBER: _ClassVar[int]
    tag: str
    def __init__(self, tag: _Optional[str] = ...) -> None: ...

class StopRunByTagResponse(_message.Message):
    __slots__ = ("status", "tag", "run")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    status: str
    tag: str
    run: _run_pb2.Run
    def __init__(self, status: _Optional[str] = ..., tag: _Optional[str] = ..., run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ...) -> None: ...

class SyncRunFromSandboxRequest(_message.Message):
    __slots__ = ("run_id", "sandbox_id", "status", "actor", "reason", "applied", "remaining", "is_partial", "commit_hash")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SANDBOX_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    IS_PARTIAL_FIELD_NUMBER: _ClassVar[int]
    COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    sandbox_id: str
    status: str
    actor: str
    reason: str
    applied: int
    remaining: int
    is_partial: bool
    commit_hash: str
    def __init__(self, run_id: _Optional[str] = ..., sandbox_id: _Optional[str] = ..., status: _Optional[str] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ..., applied: _Optional[int] = ..., remaining: _Optional[int] = ..., is_partial: _Optional[bool] = ..., commit_hash: _Optional[str] = ...) -> None: ...

class SyncRunFromSandboxResponse(_message.Message):
    __slots__ = ("status", "run_id", "run_status", "approval_state")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_STATUS_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_STATE_FIELD_NUMBER: _ClassVar[int]
    status: str
    run_id: str
    run_status: str
    approval_state: str
    def __init__(self, status: _Optional[str] = ..., run_id: _Optional[str] = ..., run_status: _Optional[str] = ..., approval_state: _Optional[str] = ...) -> None: ...

class StopAllRunsRequest(_message.Message):
    __slots__ = ("tag_prefix", "force")
    TAG_PREFIX_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    tag_prefix: str
    force: bool
    def __init__(self, tag_prefix: _Optional[str] = ..., force: _Optional[bool] = ...) -> None: ...

class StopAllRunsResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: _run_pb2.StopAllResult
    def __init__(self, result: _Optional[_Union[_run_pb2.StopAllResult, _Mapping]] = ...) -> None: ...

class QuiesceScenarioRequest(_message.Message):
    __slots__ = ("scenario", "scope_prefix", "tag_prefix", "exclude_run_id", "timeout", "force", "instance", "exclude_run_ids")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SCOPE_PREFIX_FIELD_NUMBER: _ClassVar[int]
    TAG_PREFIX_FIELD_NUMBER: _ClassVar[int]
    EXCLUDE_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    EXCLUDE_RUN_IDS_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    scope_prefix: str
    tag_prefix: str
    exclude_run_id: str
    timeout: str
    force: bool
    instance: str
    exclude_run_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, scenario: _Optional[str] = ..., scope_prefix: _Optional[str] = ..., tag_prefix: _Optional[str] = ..., exclude_run_id: _Optional[str] = ..., timeout: _Optional[str] = ..., force: _Optional[bool] = ..., instance: _Optional[str] = ..., exclude_run_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class QuiesceScenarioResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: QuiesceResult
    def __init__(self, result: _Optional[_Union[QuiesceResult, _Mapping]] = ...) -> None: ...

class QuiesceResult(_message.Message):
    __slots__ = ("scenario", "drained", "aborted", "initial", "in_flight", "cancelled", "waited_ms", "reason", "excluded", "not_drained")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DRAINED_FIELD_NUMBER: _ClassVar[int]
    ABORTED_FIELD_NUMBER: _ClassVar[int]
    INITIAL_FIELD_NUMBER: _ClassVar[int]
    IN_FLIGHT_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_FIELD_NUMBER: _ClassVar[int]
    WAITED_MS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_FIELD_NUMBER: _ClassVar[int]
    NOT_DRAINED_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    drained: bool
    aborted: bool
    initial: int
    in_flight: _containers.RepeatedCompositeFieldContainer[QuiesceRunRef]
    cancelled: _containers.RepeatedCompositeFieldContainer[QuiesceRunRef]
    waited_ms: int
    reason: str
    excluded: _containers.RepeatedCompositeFieldContainer[QuiesceRunRef]
    not_drained: _containers.RepeatedCompositeFieldContainer[QuiesceRunRef]
    def __init__(self, scenario: _Optional[str] = ..., drained: _Optional[bool] = ..., aborted: _Optional[bool] = ..., initial: _Optional[int] = ..., in_flight: _Optional[_Iterable[_Union[QuiesceRunRef, _Mapping]]] = ..., cancelled: _Optional[_Iterable[_Union[QuiesceRunRef, _Mapping]]] = ..., waited_ms: _Optional[int] = ..., reason: _Optional[str] = ..., excluded: _Optional[_Iterable[_Union[QuiesceRunRef, _Mapping]]] = ..., not_drained: _Optional[_Iterable[_Union[QuiesceRunRef, _Mapping]]] = ...) -> None: ...

class QuiesceRunRef(_message.Message):
    __slots__ = ("id", "tag", "status", "scope_path", "instances")
    ID_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_PATH_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    id: str
    tag: str
    status: str
    scope_path: str
    instances: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., tag: _Optional[str] = ..., status: _Optional[str] = ..., scope_path: _Optional[str] = ..., instances: _Optional[_Iterable[str]] = ...) -> None: ...

class RecoverRunRequest(_message.Message):
    __slots__ = ("run_id", "transcript_from_byte", "transcript_through_byte", "transcript_sha256")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPT_FROM_BYTE_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPT_THROUGH_BYTE_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    transcript_from_byte: int
    transcript_through_byte: int
    transcript_sha256: str
    def __init__(self, run_id: _Optional[str] = ..., transcript_from_byte: _Optional[int] = ..., transcript_through_byte: _Optional[int] = ..., transcript_sha256: _Optional[str] = ...) -> None: ...

class RecoverRunResponse(_message.Message):
    __slots__ = ("run", "recovered", "idempotent", "message", "transcript_replay")
    RUN_FIELD_NUMBER: _ClassVar[int]
    RECOVERED_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENT_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPT_REPLAY_FIELD_NUMBER: _ClassVar[int]
    run: _run_pb2.Run
    recovered: bool
    idempotent: bool
    message: str
    transcript_replay: TranscriptEvidenceReplayReceipt
    def __init__(self, run: _Optional[_Union[_run_pb2.Run, _Mapping]] = ..., recovered: _Optional[bool] = ..., idempotent: _Optional[bool] = ..., message: _Optional[str] = ..., transcript_replay: _Optional[_Union[TranscriptEvidenceReplayReceipt, _Mapping]] = ...) -> None: ...

class TranscriptEvidenceReplayReceipt(_message.Message):
    __slots__ = ("from_byte", "through_byte", "source_sha256", "records_parsed", "events_inserted", "events_replayed", "events_ignored", "events_with_publication_time", "inserted_event_ids")
    FROM_BYTE_FIELD_NUMBER: _ClassVar[int]
    THROUGH_BYTE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    RECORDS_PARSED_FIELD_NUMBER: _ClassVar[int]
    EVENTS_INSERTED_FIELD_NUMBER: _ClassVar[int]
    EVENTS_REPLAYED_FIELD_NUMBER: _ClassVar[int]
    EVENTS_IGNORED_FIELD_NUMBER: _ClassVar[int]
    EVENTS_WITH_PUBLICATION_TIME_FIELD_NUMBER: _ClassVar[int]
    INSERTED_EVENT_IDS_FIELD_NUMBER: _ClassVar[int]
    from_byte: int
    through_byte: int
    source_sha256: str
    records_parsed: int
    events_inserted: int
    events_replayed: int
    events_ignored: int
    events_with_publication_time: int
    inserted_event_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, from_byte: _Optional[int] = ..., through_byte: _Optional[int] = ..., source_sha256: _Optional[str] = ..., records_parsed: _Optional[int] = ..., events_inserted: _Optional[int] = ..., events_replayed: _Optional[int] = ..., events_ignored: _Optional[int] = ..., events_with_publication_time: _Optional[int] = ..., inserted_event_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GetRunEventsRequest(_message.Message):
    __slots__ = ("run_id", "after_sequence", "limit", "event_types", "summary_only")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    EVENT_TYPES_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_ONLY_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    after_sequence: int
    limit: int
    event_types: _containers.RepeatedScalarFieldContainer[_types_pb2.RunEventType]
    summary_only: bool
    def __init__(self, run_id: _Optional[str] = ..., after_sequence: _Optional[int] = ..., limit: _Optional[int] = ..., event_types: _Optional[_Iterable[_Union[_types_pb2.RunEventType, str]]] = ..., summary_only: _Optional[bool] = ...) -> None: ...

class GetRunEventsResponse(_message.Message):
    __slots__ = ("events", "has_more", "summary")
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[_events_pb2.RunEvent]
    has_more: bool
    summary: RunEventSummary
    def __init__(self, events: _Optional[_Iterable[_Union[_events_pb2.RunEvent, _Mapping]]] = ..., has_more: _Optional[bool] = ..., summary: _Optional[_Union[RunEventSummary, _Mapping]] = ...) -> None: ...

class RunEventSummary(_message.Message):
    __slots__ = ("counts", "latest_sequence")
    class CountsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    COUNTS_FIELD_NUMBER: _ClassVar[int]
    LATEST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    counts: _containers.ScalarMap[str, int]
    latest_sequence: int
    def __init__(self, counts: _Optional[_Mapping[str, int]] = ..., latest_sequence: _Optional[int] = ...) -> None: ...

class GetRunDiffRequest(_message.Message):
    __slots__ = ("run_id",)
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    def __init__(self, run_id: _Optional[str] = ...) -> None: ...

class GetRunDiffResponse(_message.Message):
    __slots__ = ("diff",)
    DIFF_FIELD_NUMBER: _ClassVar[int]
    diff: _run_pb2.RunDiff
    def __init__(self, diff: _Optional[_Union[_run_pb2.RunDiff, _Mapping]] = ...) -> None: ...

class ApproveRunRequest(_message.Message):
    __slots__ = ("run_id", "actor", "commit_msg", "force")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    COMMIT_MSG_FIELD_NUMBER: _ClassVar[int]
    FORCE_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    actor: str
    commit_msg: str
    force: bool
    def __init__(self, run_id: _Optional[str] = ..., actor: _Optional[str] = ..., commit_msg: _Optional[str] = ..., force: _Optional[bool] = ...) -> None: ...

class ApproveReviewedRunRequest(_message.Message):
    __slots__ = ("run_id", "actor", "expected_patch_sha256")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PATCH_SHA256_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    actor: str
    expected_patch_sha256: str
    def __init__(self, run_id: _Optional[str] = ..., actor: _Optional[str] = ..., expected_patch_sha256: _Optional[str] = ...) -> None: ...

class ApproveRunResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: _run_pb2.ApproveResult
    def __init__(self, result: _Optional[_Union[_run_pb2.ApproveResult, _Mapping]] = ...) -> None: ...

class RejectRunRequest(_message.Message):
    __slots__ = ("run_id", "actor", "reason")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    actor: str
    reason: str
    def __init__(self, run_id: _Optional[str] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class RejectReviewedRunRequest(_message.Message):
    __slots__ = ("run_id", "actor", "expected_patch_sha256", "reason")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PATCH_SHA256_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    actor: str
    expected_patch_sha256: str
    reason: str
    def __init__(self, run_id: _Optional[str] = ..., actor: _Optional[str] = ..., expected_patch_sha256: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class RejectRunResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...

class PartialApproveRunRequest(_message.Message):
    __slots__ = ("run_id", "file_ids", "actor", "commit_msg")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    FILE_IDS_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    COMMIT_MSG_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    file_ids: _containers.RepeatedScalarFieldContainer[str]
    actor: str
    commit_msg: str
    def __init__(self, run_id: _Optional[str] = ..., file_ids: _Optional[_Iterable[str]] = ..., actor: _Optional[str] = ..., commit_msg: _Optional[str] = ...) -> None: ...

class PartialApproveRunResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: _run_pb2.ApproveResult
    def __init__(self, result: _Optional[_Union[_run_pb2.ApproveResult, _Mapping]] = ...) -> None: ...

class GetRunnerStatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetRunnerStatusResponse(_message.Message):
    __slots__ = ("runners",)
    RUNNERS_FIELD_NUMBER: _ClassVar[int]
    runners: _containers.RepeatedCompositeFieldContainer[_run_pb2.RunnerStatus]
    def __init__(self, runners: _Optional[_Iterable[_Union[_run_pb2.RunnerStatus, _Mapping]]] = ...) -> None: ...

class ProbeRunnerRequest(_message.Message):
    __slots__ = ("runner_type",)
    RUNNER_TYPE_FIELD_NUMBER: _ClassVar[int]
    runner_type: _types_pb2.RunnerType
    def __init__(self, runner_type: _Optional[_Union[_types_pb2.RunnerType, str]] = ...) -> None: ...

class ProbeRunnerResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: _run_pb2.ProbeResult
    def __init__(self, result: _Optional[_Union[_run_pb2.ProbeResult, _Mapping]] = ...) -> None: ...

class RolePolicyDiagnostic(_message.Message):
    __slots__ = ("code", "message", "cause")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CAUSE_FIELD_NUMBER: _ClassVar[int]
    code: str
    message: str
    cause: str
    def __init__(self, code: _Optional[str] = ..., message: _Optional[str] = ..., cause: _Optional[str] = ...) -> None: ...

class RolePolicyRequirement(_message.Message):
    __slots__ = ("required", "reason")
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    required: bool
    reason: str
    def __init__(self, required: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class RolePolicyReloadAttempt(_message.Message):
    __slots__ = ("attempted_at", "succeeded", "digest", "diagnostic")
    ATTEMPTED_AT_FIELD_NUMBER: _ClassVar[int]
    SUCCEEDED_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    attempted_at: _timestamp_pb2.Timestamp
    succeeded: bool
    digest: str
    diagnostic: RolePolicyDiagnostic
    def __init__(self, attempted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., succeeded: _Optional[bool] = ..., digest: _Optional[str] = ..., diagnostic: _Optional[_Union[RolePolicyDiagnostic, _Mapping]] = ...) -> None: ...

class RolePolicyStatus(_message.Message):
    __slots__ = ("path", "requirement", "ready", "active_digest", "activated_at", "last_reload_attempt")
    PATH_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTIVATED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_RELOAD_ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    path: str
    requirement: RolePolicyRequirement
    ready: bool
    active_digest: str
    activated_at: _timestamp_pb2.Timestamp
    last_reload_attempt: RolePolicyReloadAttempt
    def __init__(self, path: _Optional[str] = ..., requirement: _Optional[_Union[RolePolicyRequirement, _Mapping]] = ..., ready: _Optional[bool] = ..., active_digest: _Optional[str] = ..., activated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_reload_attempt: _Optional[_Union[RolePolicyReloadAttempt, _Mapping]] = ...) -> None: ...

class RolePolicyCatalogMetadata(_message.Message):
    __slots__ = ("catalog_id", "updated_at")
    CATALOG_ID_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    catalog_id: str
    updated_at: str
    def __init__(self, catalog_id: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class RolePolicyCandidate(_message.Message):
    __slots__ = ("runner_type", "resource_role")
    RUNNER_TYPE_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ROLE_FIELD_NUMBER: _ClassVar[int]
    runner_type: _types_pb2.RunnerType
    resource_role: str
    def __init__(self, runner_type: _Optional[_Union[_types_pb2.RunnerType, str]] = ..., resource_role: _Optional[str] = ...) -> None: ...

class RolePolicyDefinition(_message.Message):
    __slots__ = ("role_ref", "intent", "description", "candidates", "browser_candidates")
    ROLE_REF_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    BROWSER_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    role_ref: str
    intent: str
    description: str
    candidates: _containers.RepeatedCompositeFieldContainer[RolePolicyCandidate]
    browser_candidates: _containers.RepeatedCompositeFieldContainer[RolePolicyCandidate]
    def __init__(self, role_ref: _Optional[str] = ..., intent: _Optional[str] = ..., description: _Optional[str] = ..., candidates: _Optional[_Iterable[_Union[RolePolicyCandidate, _Mapping]]] = ..., browser_candidates: _Optional[_Iterable[_Union[RolePolicyCandidate, _Mapping]]] = ...) -> None: ...

class RolePolicyCatalog(_message.Message):
    __slots__ = ("schema_version", "metadata", "default_role", "roles")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    METADATA_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_ROLE_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    metadata: RolePolicyCatalogMetadata
    default_role: str
    roles: _containers.RepeatedCompositeFieldContainer[RolePolicyDefinition]
    def __init__(self, schema_version: _Optional[int] = ..., metadata: _Optional[_Union[RolePolicyCatalogMetadata, _Mapping]] = ..., default_role: _Optional[str] = ..., roles: _Optional[_Iterable[_Union[RolePolicyDefinition, _Mapping]]] = ...) -> None: ...

class GetRolePolicyStatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetRolePolicyStatusResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: RolePolicyStatus
    def __init__(self, status: _Optional[_Union[RolePolicyStatus, _Mapping]] = ...) -> None: ...

class GetRolePolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetRolePolicyCatalogResponse(_message.Message):
    __slots__ = ("status", "catalog")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    status: RolePolicyStatus
    catalog: RolePolicyCatalog
    def __init__(self, status: _Optional[_Union[RolePolicyStatus, _Mapping]] = ..., catalog: _Optional[_Union[RolePolicyCatalog, _Mapping]] = ...) -> None: ...

class AuthorizationApprovalPending(_message.Message):
    __slots__ = ("subject", "detail")
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    subject: str
    detail: str
    def __init__(self, subject: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class ValidateRolePolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ValidateRolePolicyCatalogResponse(_message.Message):
    __slots__ = ("valid", "candidate_digest", "active_digest", "diagnostic")
    VALID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    candidate_digest: str
    active_digest: str
    diagnostic: RolePolicyDiagnostic
    def __init__(self, valid: _Optional[bool] = ..., candidate_digest: _Optional[str] = ..., active_digest: _Optional[str] = ..., diagnostic: _Optional[_Union[RolePolicyDiagnostic, _Mapping]] = ...) -> None: ...

class ReloadRolePolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReloadRolePolicyCatalogResponse(_message.Message):
    __slots__ = ("activated", "status", "diagnostic")
    ACTIVATED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    activated: bool
    status: RolePolicyStatus
    diagnostic: RolePolicyDiagnostic
    def __init__(self, activated: _Optional[bool] = ..., status: _Optional[_Union[RolePolicyStatus, _Mapping]] = ..., diagnostic: _Optional[_Union[RolePolicyDiagnostic, _Mapping]] = ...) -> None: ...

class ExplainRolePolicyRequest(_message.Message):
    __slots__ = ("profile_id", "run_id")
    PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    profile_id: str
    run_id: str
    def __init__(self, profile_id: _Optional[str] = ..., run_id: _Optional[str] = ...) -> None: ...

class ExplainRolePolicyResponse(_message.Message):
    __slots__ = ("target_type", "target_id", "snapshot", "summary", "historical_without_snapshot")
    TARGET_TYPE_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    HISTORICAL_WITHOUT_SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    target_type: str
    target_id: str
    snapshot: _profile_pb2.ExecutionPolicySnapshot
    summary: str
    historical_without_snapshot: bool
    def __init__(self, target_type: _Optional[str] = ..., target_id: _Optional[str] = ..., snapshot: _Optional[_Union[_profile_pb2.ExecutionPolicySnapshot, _Mapping]] = ..., summary: _Optional[str] = ..., historical_without_snapshot: _Optional[bool] = ...) -> None: ...

class PermissionPolicyDiagnostic(_message.Message):
    __slots__ = ("code", "message", "cause")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CAUSE_FIELD_NUMBER: _ClassVar[int]
    code: str
    message: str
    cause: str
    def __init__(self, code: _Optional[str] = ..., message: _Optional[str] = ..., cause: _Optional[str] = ...) -> None: ...

class PermissionPolicyRequirement(_message.Message):
    __slots__ = ("required", "reason")
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    required: bool
    reason: str
    def __init__(self, required: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class PermissionPolicyReloadAttempt(_message.Message):
    __slots__ = ("attempted_at", "succeeded", "digest", "diagnostic")
    ATTEMPTED_AT_FIELD_NUMBER: _ClassVar[int]
    SUCCEEDED_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    attempted_at: _timestamp_pb2.Timestamp
    succeeded: bool
    digest: str
    diagnostic: PermissionPolicyDiagnostic
    def __init__(self, attempted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., succeeded: _Optional[bool] = ..., digest: _Optional[str] = ..., diagnostic: _Optional[_Union[PermissionPolicyDiagnostic, _Mapping]] = ...) -> None: ...

class PermissionPolicyStatus(_message.Message):
    __slots__ = ("path", "requirement", "ready", "active_digest", "activated_at", "last_reload_attempt")
    PATH_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTIVATED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_RELOAD_ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    path: str
    requirement: PermissionPolicyRequirement
    ready: bool
    active_digest: str
    activated_at: _timestamp_pb2.Timestamp
    last_reload_attempt: PermissionPolicyReloadAttempt
    def __init__(self, path: _Optional[str] = ..., requirement: _Optional[_Union[PermissionPolicyRequirement, _Mapping]] = ..., ready: _Optional[bool] = ..., active_digest: _Optional[str] = ..., activated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_reload_attempt: _Optional[_Union[PermissionPolicyReloadAttempt, _Mapping]] = ...) -> None: ...

class PermissionPolicyCatalogMetadata(_message.Message):
    __slots__ = ("catalog_id", "updated_at")
    CATALOG_ID_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    catalog_id: str
    updated_at: str
    def __init__(self, catalog_id: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class PermissionPolicyMatcher(_message.Message):
    __slots__ = ("kind", "pattern")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PATTERN_FIELD_NUMBER: _ClassVar[int]
    kind: str
    pattern: str
    def __init__(self, kind: _Optional[str] = ..., pattern: _Optional[str] = ...) -> None: ...

class PermissionPolicyRule(_message.Message):
    __slots__ = ("id", "action", "matcher", "rationale", "owner", "target_scope", "requires_hard_enforcement")
    ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    MATCHER_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TARGET_SCOPE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_HARD_ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    id: str
    action: str
    matcher: PermissionPolicyMatcher
    rationale: str
    owner: str
    target_scope: str
    requires_hard_enforcement: bool
    def __init__(self, id: _Optional[str] = ..., action: _Optional[str] = ..., matcher: _Optional[_Union[PermissionPolicyMatcher, _Mapping]] = ..., rationale: _Optional[str] = ..., owner: _Optional[str] = ..., target_scope: _Optional[str] = ..., requires_hard_enforcement: _Optional[bool] = ...) -> None: ...

class PermissionPolicyCatalog(_message.Message):
    __slots__ = ("schema_version", "metadata", "target_scopes", "rules")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    METADATA_FIELD_NUMBER: _ClassVar[int]
    TARGET_SCOPES_FIELD_NUMBER: _ClassVar[int]
    RULES_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    metadata: PermissionPolicyCatalogMetadata
    target_scopes: _containers.RepeatedScalarFieldContainer[str]
    rules: _containers.RepeatedCompositeFieldContainer[PermissionPolicyRule]
    def __init__(self, schema_version: _Optional[int] = ..., metadata: _Optional[_Union[PermissionPolicyCatalogMetadata, _Mapping]] = ..., target_scopes: _Optional[_Iterable[str]] = ..., rules: _Optional[_Iterable[_Union[PermissionPolicyRule, _Mapping]]] = ...) -> None: ...

class PermissionPolicyEnforcement(_message.Message):
    __slots__ = ("permissions", "caveats")
    PERMISSIONS_FIELD_NUMBER: _ClassVar[int]
    CAVEATS_FIELD_NUMBER: _ClassVar[int]
    permissions: str
    caveats: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, permissions: _Optional[str] = ..., caveats: _Optional[_Iterable[str]] = ...) -> None: ...

class PermissionPolicyResourceResult(_message.Message):
    __slots__ = ("runner_type", "scope", "installed", "status", "error", "desired_digest", "desired_fingerprint", "live_fingerprint", "drift", "changes", "native_paths", "enforcement", "unsupported_matchers")
    RUNNER_TYPE_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DESIRED_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DESIRED_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    LIVE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    DRIFT_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    NATIVE_PATHS_FIELD_NUMBER: _ClassVar[int]
    ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_MATCHERS_FIELD_NUMBER: _ClassVar[int]
    runner_type: _types_pb2.RunnerType
    scope: str
    installed: bool
    status: str
    error: str
    desired_digest: str
    desired_fingerprint: str
    live_fingerprint: str
    drift: bool
    changes: _containers.RepeatedScalarFieldContainer[str]
    native_paths: _containers.RepeatedScalarFieldContainer[str]
    enforcement: PermissionPolicyEnforcement
    unsupported_matchers: _containers.RepeatedCompositeFieldContainer[PermissionPolicyMatcher]
    def __init__(self, runner_type: _Optional[_Union[_types_pb2.RunnerType, str]] = ..., scope: _Optional[str] = ..., installed: _Optional[bool] = ..., status: _Optional[str] = ..., error: _Optional[str] = ..., desired_digest: _Optional[str] = ..., desired_fingerprint: _Optional[str] = ..., live_fingerprint: _Optional[str] = ..., drift: _Optional[bool] = ..., changes: _Optional[_Iterable[str]] = ..., native_paths: _Optional[_Iterable[str]] = ..., enforcement: _Optional[_Union[PermissionPolicyEnforcement, _Mapping]] = ..., unsupported_matchers: _Optional[_Iterable[_Union[PermissionPolicyMatcher, _Mapping]]] = ...) -> None: ...

class PermissionPolicyPlan(_message.Message):
    __slots__ = ("catalog_digest", "resources", "hard_enforcement_satisfied", "missing_hard_enforcement_rule_ids")
    CATALOG_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    HARD_ENFORCEMENT_SATISFIED_FIELD_NUMBER: _ClassVar[int]
    MISSING_HARD_ENFORCEMENT_RULE_IDS_FIELD_NUMBER: _ClassVar[int]
    catalog_digest: str
    resources: _containers.RepeatedCompositeFieldContainer[PermissionPolicyResourceResult]
    hard_enforcement_satisfied: bool
    missing_hard_enforcement_rule_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, catalog_digest: _Optional[str] = ..., resources: _Optional[_Iterable[_Union[PermissionPolicyResourceResult, _Mapping]]] = ..., hard_enforcement_satisfied: _Optional[bool] = ..., missing_hard_enforcement_rule_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class PermissionPolicyReconcileResult(_message.Message):
    __slots__ = ("catalog_digest", "started_at", "finished_at", "explicitly_authorized", "success", "hard_enforcement_satisfied", "missing_hard_enforcement_rule_ids", "resources")
    CATALOG_DIGEST_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPLICITLY_AUTHORIZED_FIELD_NUMBER: _ClassVar[int]
    SUCCESS_FIELD_NUMBER: _ClassVar[int]
    HARD_ENFORCEMENT_SATISFIED_FIELD_NUMBER: _ClassVar[int]
    MISSING_HARD_ENFORCEMENT_RULE_IDS_FIELD_NUMBER: _ClassVar[int]
    RESOURCES_FIELD_NUMBER: _ClassVar[int]
    catalog_digest: str
    started_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    explicitly_authorized: bool
    success: bool
    hard_enforcement_satisfied: bool
    missing_hard_enforcement_rule_ids: _containers.RepeatedScalarFieldContainer[str]
    resources: _containers.RepeatedCompositeFieldContainer[PermissionPolicyResourceResult]
    def __init__(self, catalog_digest: _Optional[str] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., explicitly_authorized: _Optional[bool] = ..., success: _Optional[bool] = ..., hard_enforcement_satisfied: _Optional[bool] = ..., missing_hard_enforcement_rule_ids: _Optional[_Iterable[str]] = ..., resources: _Optional[_Iterable[_Union[PermissionPolicyResourceResult, _Mapping]]] = ...) -> None: ...

class GetPermissionPolicyStatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPermissionPolicyStatusResponse(_message.Message):
    __slots__ = ("status", "last_reconcile")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LAST_RECONCILE_FIELD_NUMBER: _ClassVar[int]
    status: PermissionPolicyStatus
    last_reconcile: PermissionPolicyReconcileResult
    def __init__(self, status: _Optional[_Union[PermissionPolicyStatus, _Mapping]] = ..., last_reconcile: _Optional[_Union[PermissionPolicyReconcileResult, _Mapping]] = ...) -> None: ...

class GetPermissionPolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPermissionPolicyCatalogResponse(_message.Message):
    __slots__ = ("status", "catalog")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    status: PermissionPolicyStatus
    catalog: PermissionPolicyCatalog
    def __init__(self, status: _Optional[_Union[PermissionPolicyStatus, _Mapping]] = ..., catalog: _Optional[_Union[PermissionPolicyCatalog, _Mapping]] = ...) -> None: ...

class ValidatePermissionPolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ValidatePermissionPolicyCatalogResponse(_message.Message):
    __slots__ = ("valid", "candidate_digest", "active_digest", "diagnostic")
    VALID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    candidate_digest: str
    active_digest: str
    diagnostic: PermissionPolicyDiagnostic
    def __init__(self, valid: _Optional[bool] = ..., candidate_digest: _Optional[str] = ..., active_digest: _Optional[str] = ..., diagnostic: _Optional[_Union[PermissionPolicyDiagnostic, _Mapping]] = ...) -> None: ...

class ReloadPermissionPolicyCatalogRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReloadPermissionPolicyCatalogResponse(_message.Message):
    __slots__ = ("activated", "status", "diagnostic")
    ACTIVATED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTIC_FIELD_NUMBER: _ClassVar[int]
    activated: bool
    status: PermissionPolicyStatus
    diagnostic: PermissionPolicyDiagnostic
    def __init__(self, activated: _Optional[bool] = ..., status: _Optional[_Union[PermissionPolicyStatus, _Mapping]] = ..., diagnostic: _Optional[_Union[PermissionPolicyDiagnostic, _Mapping]] = ...) -> None: ...

class PlanPermissionPolicyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PlanPermissionPolicyResponse(_message.Message):
    __slots__ = ("plan",)
    PLAN_FIELD_NUMBER: _ClassVar[int]
    plan: PermissionPolicyPlan
    def __init__(self, plan: _Optional[_Union[PermissionPolicyPlan, _Mapping]] = ...) -> None: ...

class ReconcilePermissionPolicyRequest(_message.Message):
    __slots__ = ("explicitly_authorized",)
    EXPLICITLY_AUTHORIZED_FIELD_NUMBER: _ClassVar[int]
    explicitly_authorized: bool
    def __init__(self, explicitly_authorized: _Optional[bool] = ...) -> None: ...

class ReconcilePermissionPolicyResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: PermissionPolicyReconcileResult
    def __init__(self, result: _Optional[_Union[PermissionPolicyReconcileResult, _Mapping]] = ...) -> None: ...

class DoctorPermissionPolicyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class DoctorPermissionPolicyResponse(_message.Message):
    __slots__ = ("status", "plan", "healthy", "summary")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    HEALTHY_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    status: PermissionPolicyStatus
    plan: PermissionPolicyPlan
    healthy: bool
    summary: str
    def __init__(self, status: _Optional[_Union[PermissionPolicyStatus, _Mapping]] = ..., plan: _Optional[_Union[PermissionPolicyPlan, _Mapping]] = ..., healthy: _Optional[bool] = ..., summary: _Optional[str] = ...) -> None: ...

class PurgeDataRequest(_message.Message):
    __slots__ = ("pattern", "targets", "dry_run")
    PATTERN_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    pattern: str
    targets: _containers.RepeatedScalarFieldContainer[PurgeTarget]
    dry_run: bool
    def __init__(self, pattern: _Optional[str] = ..., targets: _Optional[_Iterable[_Union[PurgeTarget, str]]] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class PurgeCounts(_message.Message):
    __slots__ = ("profiles", "tasks", "runs")
    PROFILES_FIELD_NUMBER: _ClassVar[int]
    TASKS_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    profiles: int
    tasks: int
    runs: int
    def __init__(self, profiles: _Optional[int] = ..., tasks: _Optional[int] = ..., runs: _Optional[int] = ...) -> None: ...

class PurgeDataResponse(_message.Message):
    __slots__ = ("matched", "deleted", "dry_run")
    MATCHED_FIELD_NUMBER: _ClassVar[int]
    DELETED_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    matched: PurgeCounts
    deleted: PurgeCounts
    dry_run: bool
    def __init__(self, matched: _Optional[_Union[PurgeCounts, _Mapping]] = ..., deleted: _Optional[_Union[PurgeCounts, _Mapping]] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class InvestigationSubject(_message.Message):
    __slots__ = ("owner", "kind", "ref", "revision", "run_ids")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    RUN_IDS_FIELD_NUMBER: _ClassVar[int]
    owner: str
    kind: str
    ref: str
    revision: str
    run_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, owner: _Optional[str] = ..., kind: _Optional[str] = ..., ref: _Optional[str] = ..., revision: _Optional[str] = ..., run_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class InvestigationEvidenceReference(_message.Message):
    __slots__ = ("owner", "kind", "ref", "revision", "schema_version", "subject_run_ids")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_RUN_IDS_FIELD_NUMBER: _ClassVar[int]
    owner: str
    kind: str
    ref: str
    revision: str
    schema_version: str
    subject_run_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, owner: _Optional[str] = ..., kind: _Optional[str] = ..., ref: _Optional[str] = ..., revision: _Optional[str] = ..., schema_version: _Optional[str] = ..., subject_run_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class InvestigationMethodReference(_message.Message):
    __slots__ = ("skill_id", "revision")
    SKILL_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    skill_id: str
    revision: str
    def __init__(self, skill_id: _Optional[str] = ..., revision: _Optional[str] = ...) -> None: ...

class InvestigationEvidencePolicy(_message.Message):
    __slots__ = ("mode", "required_planes", "optional_planes", "max_events", "max_evidence_bytes", "max_reconciliations")
    MODE_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_PLANES_FIELD_NUMBER: _ClassVar[int]
    OPTIONAL_PLANES_FIELD_NUMBER: _ClassVar[int]
    MAX_EVENTS_FIELD_NUMBER: _ClassVar[int]
    MAX_EVIDENCE_BYTES_FIELD_NUMBER: _ClassVar[int]
    MAX_RECONCILIATIONS_FIELD_NUMBER: _ClassVar[int]
    mode: str
    required_planes: _containers.RepeatedScalarFieldContainer[str]
    optional_planes: _containers.RepeatedScalarFieldContainer[str]
    max_events: int
    max_evidence_bytes: int
    max_reconciliations: int
    def __init__(self, mode: _Optional[str] = ..., required_planes: _Optional[_Iterable[str]] = ..., optional_planes: _Optional[_Iterable[str]] = ..., max_events: _Optional[int] = ..., max_evidence_bytes: _Optional[int] = ..., max_reconciliations: _Optional[int] = ...) -> None: ...

class InvestigationBudget(_message.Message):
    __slots__ = ("max_delegated_runs", "max_turns", "wall_seconds", "max_charge_micro_usd")
    MAX_DELEGATED_RUNS_FIELD_NUMBER: _ClassVar[int]
    MAX_TURNS_FIELD_NUMBER: _ClassVar[int]
    WALL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MAX_CHARGE_MICRO_USD_FIELD_NUMBER: _ClassVar[int]
    max_delegated_runs: int
    max_turns: int
    wall_seconds: int
    max_charge_micro_usd: int
    def __init__(self, max_delegated_runs: _Optional[int] = ..., max_turns: _Optional[int] = ..., wall_seconds: _Optional[int] = ..., max_charge_micro_usd: _Optional[int] = ...) -> None: ...

class InvestigationRecommendationPolicy(_message.Message):
    __slots__ = ("allowed_kinds", "allow_subject_mutation")
    ALLOWED_KINDS_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SUBJECT_MUTATION_FIELD_NUMBER: _ClassVar[int]
    allowed_kinds: _containers.RepeatedScalarFieldContainer[str]
    allow_subject_mutation: bool
    def __init__(self, allowed_kinds: _Optional[_Iterable[str]] = ..., allow_subject_mutation: _Optional[bool] = ...) -> None: ...

class InvestigationProvenance(_message.Message):
    __slots__ = ("kind", "trigger_occurrence_ref")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_OCCURRENCE_REF_FIELD_NUMBER: _ClassVar[int]
    kind: str
    trigger_occurrence_ref: str
    def __init__(self, kind: _Optional[str] = ..., trigger_occurrence_ref: _Optional[str] = ...) -> None: ...

class InvestigationRequest(_message.Message):
    __slots__ = ("schema_version", "request_key", "caller_authority", "subject", "question", "method_ref", "domain_evidence", "evidence_policy", "budget", "recommendation_policy", "provenance")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    CALLER_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    METHOD_REF_FIELD_NUMBER: _ClassVar[int]
    DOMAIN_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_POLICY_FIELD_NUMBER: _ClassVar[int]
    BUDGET_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATION_POLICY_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    request_key: str
    caller_authority: str
    subject: InvestigationSubject
    question: str
    method_ref: InvestigationMethodReference
    domain_evidence: _containers.RepeatedCompositeFieldContainer[InvestigationEvidenceReference]
    evidence_policy: InvestigationEvidencePolicy
    budget: InvestigationBudget
    recommendation_policy: InvestigationRecommendationPolicy
    provenance: InvestigationProvenance
    def __init__(self, schema_version: _Optional[str] = ..., request_key: _Optional[str] = ..., caller_authority: _Optional[str] = ..., subject: _Optional[_Union[InvestigationSubject, _Mapping]] = ..., question: _Optional[str] = ..., method_ref: _Optional[_Union[InvestigationMethodReference, _Mapping]] = ..., domain_evidence: _Optional[_Iterable[_Union[InvestigationEvidenceReference, _Mapping]]] = ..., evidence_policy: _Optional[_Union[InvestigationEvidencePolicy, _Mapping]] = ..., budget: _Optional[_Union[InvestigationBudget, _Mapping]] = ..., recommendation_policy: _Optional[_Union[InvestigationRecommendationPolicy, _Mapping]] = ..., provenance: _Optional[_Union[InvestigationProvenance, _Mapping]] = ...) -> None: ...

class InvestigationRecord(_message.Message):
    __slots__ = ("investigation_id", "request", "request_digest", "operation_status", "result_json", "source_cut_json", "workflow_ref", "cancel_requested", "created_at", "updated_at", "completed_at", "cancelled_at")
    INVESTIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    OPERATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    SOURCE_CUT_JSON_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_REF_FIELD_NUMBER: _ClassVar[int]
    CANCEL_REQUESTED_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_AT_FIELD_NUMBER: _ClassVar[int]
    investigation_id: str
    request: InvestigationRequest
    request_digest: str
    operation_status: str
    result_json: str
    source_cut_json: str
    workflow_ref: str
    cancel_requested: bool
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    completed_at: _timestamp_pb2.Timestamp
    cancelled_at: _timestamp_pb2.Timestamp
    def __init__(self, investigation_id: _Optional[str] = ..., request: _Optional[_Union[InvestigationRequest, _Mapping]] = ..., request_digest: _Optional[str] = ..., operation_status: _Optional[str] = ..., result_json: _Optional[str] = ..., source_cut_json: _Optional[str] = ..., workflow_ref: _Optional[str] = ..., cancel_requested: _Optional[bool] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cancelled_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class StartInvestigationRequest(_message.Message):
    __slots__ = ("request",)
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    request: InvestigationRequest
    def __init__(self, request: _Optional[_Union[InvestigationRequest, _Mapping]] = ...) -> None: ...

class StartInvestigationResponse(_message.Message):
    __slots__ = ("investigation", "reused")
    INVESTIGATION_FIELD_NUMBER: _ClassVar[int]
    REUSED_FIELD_NUMBER: _ClassVar[int]
    investigation: InvestigationRecord
    reused: bool
    def __init__(self, investigation: _Optional[_Union[InvestigationRecord, _Mapping]] = ..., reused: _Optional[bool] = ...) -> None: ...

class GetInvestigationRequest(_message.Message):
    __slots__ = ("investigation_id",)
    INVESTIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    investigation_id: str
    def __init__(self, investigation_id: _Optional[str] = ...) -> None: ...

class ListInvestigationsRequest(_message.Message):
    __slots__ = ("operation_status", "limit")
    OPERATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    operation_status: str
    limit: int
    def __init__(self, operation_status: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListInvestigationsResponse(_message.Message):
    __slots__ = ("investigations",)
    INVESTIGATIONS_FIELD_NUMBER: _ClassVar[int]
    investigations: _containers.RepeatedCompositeFieldContainer[InvestigationRecord]
    def __init__(self, investigations: _Optional[_Iterable[_Union[InvestigationRecord, _Mapping]]] = ...) -> None: ...

class WaitInvestigationRequest(_message.Message):
    __slots__ = ("investigation_id", "timeout_seconds")
    INVESTIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    investigation_id: str
    timeout_seconds: int
    def __init__(self, investigation_id: _Optional[str] = ..., timeout_seconds: _Optional[int] = ...) -> None: ...

class WaitInvestigationResponse(_message.Message):
    __slots__ = ("investigation", "terminal")
    INVESTIGATION_FIELD_NUMBER: _ClassVar[int]
    TERMINAL_FIELD_NUMBER: _ClassVar[int]
    investigation: InvestigationRecord
    terminal: bool
    def __init__(self, investigation: _Optional[_Union[InvestigationRecord, _Mapping]] = ..., terminal: _Optional[bool] = ...) -> None: ...

class CancelInvestigationRequest(_message.Message):
    __slots__ = ("investigation_id",)
    INVESTIGATION_ID_FIELD_NUMBER: _ClassVar[int]
    investigation_id: str
    def __init__(self, investigation_id: _Optional[str] = ...) -> None: ...

class GetRuntimeActivityRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetRuntimeActivityResponse(_message.Message):
    __slots__ = ("observed_at", "complete", "executing_runs", "observed_executing_runs", "logical_queued_runs", "unknown_reasons", "reason")
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    EXECUTING_RUNS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_EXECUTING_RUNS_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_QUEUED_RUNS_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_REASONS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    observed_at: _timestamp_pb2.Timestamp
    complete: bool
    executing_runs: int
    observed_executing_runs: int
    logical_queued_runs: int
    unknown_reasons: _containers.RepeatedScalarFieldContainer[str]
    reason: str
    def __init__(self, observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., complete: _Optional[bool] = ..., executing_runs: _Optional[int] = ..., observed_executing_runs: _Optional[int] = ..., logical_queued_runs: _Optional[int] = ..., unknown_reasons: _Optional[_Iterable[str]] = ..., reason: _Optional[str] = ...) -> None: ...
