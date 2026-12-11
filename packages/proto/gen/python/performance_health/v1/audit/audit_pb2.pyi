from common.v1 import metrics_pb2 as _metrics_pb2
from performance_health.v1.readiness import readiness_pb2 as _readiness_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LayoutCacheArm(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LAYOUT_CACHE_ARM_UNSPECIFIED: _ClassVar[LayoutCacheArm]
    LAYOUT_CACHE_ARM_ENABLED: _ClassVar[LayoutCacheArm]
    LAYOUT_CACHE_ARM_DISABLED: _ClassVar[LayoutCacheArm]

class AuditOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    AUDIT_OUTCOME_UNSPECIFIED: _ClassVar[AuditOutcome]
    AUDIT_OUTCOME_CAPTURED: _ClassVar[AuditOutcome]
    AUDIT_OUTCOME_SKIPPED: _ClassVar[AuditOutcome]
    AUDIT_OUTCOME_FAILED: _ClassVar[AuditOutcome]
    AUDIT_OUTCOME_UNAVAILABLE: _ClassVar[AuditOutcome]
LAYOUT_CACHE_ARM_UNSPECIFIED: LayoutCacheArm
LAYOUT_CACHE_ARM_ENABLED: LayoutCacheArm
LAYOUT_CACHE_ARM_DISABLED: LayoutCacheArm
AUDIT_OUTCOME_UNSPECIFIED: AuditOutcome
AUDIT_OUTCOME_CAPTURED: AuditOutcome
AUDIT_OUTCOME_SKIPPED: AuditOutcome
AUDIT_OUTCOME_FAILED: AuditOutcome
AUDIT_OUTCOME_UNAVAILABLE: AuditOutcome

class RunAuditRequest(_message.Message):
    __slots__ = ("scenario", "path", "workflow", "layout_cache_arm")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_FIELD_NUMBER: _ClassVar[int]
    LAYOUT_CACHE_ARM_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    path: str
    workflow: str
    layout_cache_arm: LayoutCacheArm
    def __init__(self, scenario: _Optional[str] = ..., path: _Optional[str] = ..., workflow: _Optional[str] = ..., layout_cache_arm: _Optional[_Union[LayoutCacheArm, str]] = ...) -> None: ...

class RunAuditResponse(_message.Message):
    __slots__ = ("scenario", "outcome", "tier", "trace_artifact", "web_vitals_artifact", "reason", "metrics", "layout_cache_arm", "process_tree_artifact", "process_tree_reference", "process_tree_session_id", "process_tree_lease_sha256")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    TRACE_ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    WEB_VITALS_ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    LAYOUT_CACHE_ARM_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TREE_ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TREE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TREE_SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    PROCESS_TREE_LEASE_SHA256_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    outcome: AuditOutcome
    tier: _readiness_pb2.CaptureTier
    trace_artifact: str
    web_vitals_artifact: str
    reason: str
    metrics: _metrics_pb2.ExecutionMetrics
    layout_cache_arm: LayoutCacheArm
    process_tree_artifact: str
    process_tree_reference: str
    process_tree_session_id: str
    process_tree_lease_sha256: str
    def __init__(self, scenario: _Optional[str] = ..., outcome: _Optional[_Union[AuditOutcome, str]] = ..., tier: _Optional[_Union[_readiness_pb2.CaptureTier, str]] = ..., trace_artifact: _Optional[str] = ..., web_vitals_artifact: _Optional[str] = ..., reason: _Optional[str] = ..., metrics: _Optional[_Union[_metrics_pb2.ExecutionMetrics, _Mapping]] = ..., layout_cache_arm: _Optional[_Union[LayoutCacheArm, str]] = ..., process_tree_artifact: _Optional[str] = ..., process_tree_reference: _Optional[str] = ..., process_tree_session_id: _Optional[str] = ..., process_tree_lease_sha256: _Optional[str] = ...) -> None: ...
