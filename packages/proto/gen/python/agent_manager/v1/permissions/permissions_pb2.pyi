import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListPermissionProjectionRequest(_message.Message):
    __slots__ = ("limit", "cursor")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    limit: int
    cursor: str
    def __init__(self, limit: _Optional[int] = ..., cursor: _Optional[str] = ...) -> None: ...

class PermissionScopeDeclaration(_message.Message):
    __slots__ = ("scenario", "scope", "effect", "run_eligible", "permissions", "command", "service", "method")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    EFFECT_FIELD_NUMBER: _ClassVar[int]
    RUN_ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    PERMISSIONS_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    SERVICE_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    scope: str
    effect: str
    run_eligible: bool
    permissions: _containers.RepeatedScalarFieldContainer[str]
    command: str
    service: str
    method: str
    def __init__(self, scenario: _Optional[str] = ..., scope: _Optional[str] = ..., effect: _Optional[str] = ..., run_eligible: _Optional[bool] = ..., permissions: _Optional[_Iterable[str]] = ..., command: _Optional[str] = ..., service: _Optional[str] = ..., method: _Optional[str] = ...) -> None: ...

class StandingGrantMetadata(_message.Message):
    __slots__ = ("grant_ref", "subject", "approver", "operations", "targets", "state", "max_concurrent_runs", "max_run_budget_usd", "approved_at", "expires_at", "revoked_at")
    GRANT_REF_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    APPROVER_FIELD_NUMBER: _ClassVar[int]
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    MAX_CONCURRENT_RUNS_FIELD_NUMBER: _ClassVar[int]
    MAX_RUN_BUDGET_USD_FIELD_NUMBER: _ClassVar[int]
    APPROVED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_FIELD_NUMBER: _ClassVar[int]
    grant_ref: str
    subject: str
    approver: str
    operations: _containers.RepeatedScalarFieldContainer[str]
    targets: _containers.RepeatedScalarFieldContainer[str]
    state: str
    max_concurrent_runs: int
    max_run_budget_usd: float
    approved_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    revoked_at: _timestamp_pb2.Timestamp
    def __init__(self, grant_ref: _Optional[str] = ..., subject: _Optional[str] = ..., approver: _Optional[str] = ..., operations: _Optional[_Iterable[str]] = ..., targets: _Optional[_Iterable[str]] = ..., state: _Optional[str] = ..., max_concurrent_runs: _Optional[int] = ..., max_run_budget_usd: _Optional[float] = ..., approved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revoked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListPermissionProjectionResponse(_message.Message):
    __slots__ = ("owner", "source_revision", "scope_catalog", "grants", "next_cursor")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SCOPE_CATALOG_FIELD_NUMBER: _ClassVar[int]
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    owner: str
    source_revision: str
    scope_catalog: _containers.RepeatedCompositeFieldContainer[PermissionScopeDeclaration]
    grants: _containers.RepeatedCompositeFieldContainer[StandingGrantMetadata]
    next_cursor: str
    def __init__(self, owner: _Optional[str] = ..., source_revision: _Optional[str] = ..., scope_catalog: _Optional[_Iterable[_Union[PermissionScopeDeclaration, _Mapping]]] = ..., grants: _Optional[_Iterable[_Union[StandingGrantMetadata, _Mapping]]] = ..., next_cursor: _Optional[str] = ...) -> None: ...

class ReadPermissionProjectionRequest(_message.Message):
    __slots__ = ("kind", "reference", "expected_source_revision")
    KIND_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    kind: str
    reference: str
    expected_source_revision: str
    def __init__(self, kind: _Optional[str] = ..., reference: _Optional[str] = ..., expected_source_revision: _Optional[str] = ...) -> None: ...

class ReadPermissionProjectionResponse(_message.Message):
    __slots__ = ("owner", "source_revision", "scope", "grant")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    GRANT_FIELD_NUMBER: _ClassVar[int]
    owner: str
    source_revision: str
    scope: PermissionScopeDeclaration
    grant: StandingGrantMetadata
    def __init__(self, owner: _Optional[str] = ..., source_revision: _Optional[str] = ..., scope: _Optional[_Union[PermissionScopeDeclaration, _Mapping]] = ..., grant: _Optional[_Union[StandingGrantMetadata, _Mapping]] = ...) -> None: ...
