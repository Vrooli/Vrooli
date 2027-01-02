import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SignInState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SIGN_IN_STATE_UNSPECIFIED: _ClassVar[SignInState]
    SIGN_IN_STATE_ASKS: _ClassVar[SignInState]
    SIGN_IN_STATE_OPEN: _ClassVar[SignInState]
    SIGN_IN_STATE_NOT_KNOWN: _ClassVar[SignInState]
    SIGN_IN_STATE_OPEN_TO_SOME: _ClassVar[SignInState]

class RepairAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REPAIR_ACTION_UNSPECIFIED: _ClassVar[RepairAction]
    REPAIR_ACTION_REMOVE_APPLICATION: _ClassVar[RepairAction]
    REPAIR_ACTION_PUT_BACK_WILDCARD: _ClassVar[RepairAction]
    REPAIR_ACTION_CLOSE_ADDRESS: _ClassVar[RepairAction]
    REPAIR_ACTION_REOPEN_ADDRESS: _ClassVar[RepairAction]

class RepairOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REPAIR_OUTCOME_UNSPECIFIED: _ClassVar[RepairOutcome]
    REPAIR_OUTCOME_PLANNED: _ClassVar[RepairOutcome]
    REPAIR_OUTCOME_WAITING: _ClassVar[RepairOutcome]
    REPAIR_OUTCOME_DONE: _ClassVar[RepairOutcome]
    REPAIR_OUTCOME_FAILED: _ClassVar[RepairOutcome]
SIGN_IN_STATE_UNSPECIFIED: SignInState
SIGN_IN_STATE_ASKS: SignInState
SIGN_IN_STATE_OPEN: SignInState
SIGN_IN_STATE_NOT_KNOWN: SignInState
SIGN_IN_STATE_OPEN_TO_SOME: SignInState
REPAIR_ACTION_UNSPECIFIED: RepairAction
REPAIR_ACTION_REMOVE_APPLICATION: RepairAction
REPAIR_ACTION_PUT_BACK_WILDCARD: RepairAction
REPAIR_ACTION_CLOSE_ADDRESS: RepairAction
REPAIR_ACTION_REOPEN_ADDRESS: RepairAction
REPAIR_OUTCOME_UNSPECIFIED: RepairOutcome
REPAIR_OUTCOME_PLANNED: RepairOutcome
REPAIR_OUTCOME_WAITING: RepairOutcome
REPAIR_OUTCOME_DONE: RepairOutcome
REPAIR_OUTCOME_FAILED: RepairOutcome

class AccessApplication(_message.Message):
    __slots__ = ("id", "name", "address", "own", "policies")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    OWN_FIELD_NUMBER: _ClassVar[int]
    POLICIES_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    address: str
    own: bool
    policies: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., address: _Optional[str] = ..., own: _Optional[bool] = ..., policies: _Optional[_Iterable[str]] = ...) -> None: ...

class OpenPath(_message.Message):
    __slots__ = ("path", "application", "reason")
    PATH_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    path: str
    application: AccessApplication
    reason: str
    def __init__(self, path: _Optional[str] = ..., application: _Optional[_Union[AccessApplication, _Mapping]] = ..., reason: _Optional[str] = ...) -> None: ...

class SetupSignal(_message.Message):
    __slots__ = ("state", "detail", "application", "open_paths")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_FIELD_NUMBER: _ClassVar[int]
    OPEN_PATHS_FIELD_NUMBER: _ClassVar[int]
    state: SignInState
    detail: str
    application: AccessApplication
    open_paths: _containers.RepeatedCompositeFieldContainer[OpenPath]
    def __init__(self, state: _Optional[_Union[SignInState, str]] = ..., detail: _Optional[str] = ..., application: _Optional[_Union[AccessApplication, _Mapping]] = ..., open_paths: _Optional[_Iterable[_Union[OpenPath, _Mapping]]] = ...) -> None: ...

class OutsideCheck(_message.Message):
    __slots__ = ("path", "state", "detail", "status", "ray", "local_status", "same_as_local")
    PATH_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RAY_FIELD_NUMBER: _ClassVar[int]
    LOCAL_STATUS_FIELD_NUMBER: _ClassVar[int]
    SAME_AS_LOCAL_FIELD_NUMBER: _ClassVar[int]
    path: str
    state: SignInState
    detail: str
    status: int
    ray: str
    local_status: int
    same_as_local: bool
    def __init__(self, path: _Optional[str] = ..., state: _Optional[_Union[SignInState, str]] = ..., detail: _Optional[str] = ..., status: _Optional[int] = ..., ray: _Optional[str] = ..., local_status: _Optional[int] = ..., same_as_local: _Optional[bool] = ...) -> None: ...

class StrangerProof(_message.Message):
    __slots__ = ("resolver", "address", "warp", "gateway", "missing")
    RESOLVER_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    WARP_FIELD_NUMBER: _ClassVar[int]
    GATEWAY_FIELD_NUMBER: _ClassVar[int]
    MISSING_FIELD_NUMBER: _ClassVar[int]
    resolver: str
    address: str
    warp: str
    gateway: str
    missing: str
    def __init__(self, resolver: _Optional[str] = ..., address: _Optional[str] = ..., warp: _Optional[str] = ..., gateway: _Optional[str] = ..., missing: _Optional[str] = ...) -> None: ...

class OutsideSignal(_message.Message):
    __slots__ = ("state", "checks", "proof")
    STATE_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    PROOF_FIELD_NUMBER: _ClassVar[int]
    state: SignInState
    checks: _containers.RepeatedCompositeFieldContainer[OutsideCheck]
    proof: StrangerProof
    def __init__(self, state: _Optional[_Union[SignInState, str]] = ..., checks: _Optional[_Iterable[_Union[OutsideCheck, _Mapping]]] = ..., proof: _Optional[_Union[StrangerProof, _Mapping]] = ...) -> None: ...

class AddressFinding(_message.Message):
    __slots__ = ("hostname", "scenario", "published", "in_manifest", "state", "detail", "setup", "outside", "public_path", "proven", "declared_public", "closure")
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_FIELD_NUMBER: _ClassVar[int]
    IN_MANIFEST_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    SETUP_FIELD_NUMBER: _ClassVar[int]
    OUTSIDE_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_PATH_FIELD_NUMBER: _ClassVar[int]
    PROVEN_FIELD_NUMBER: _ClassVar[int]
    DECLARED_PUBLIC_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_FIELD_NUMBER: _ClassVar[int]
    hostname: str
    scenario: str
    published: bool
    in_manifest: bool
    state: SignInState
    detail: str
    setup: SetupSignal
    outside: OutsideSignal
    public_path: OutsideCheck
    proven: bool
    declared_public: PublicDeclaration
    closure: Closure
    def __init__(self, hostname: _Optional[str] = ..., scenario: _Optional[str] = ..., published: _Optional[bool] = ..., in_manifest: _Optional[bool] = ..., state: _Optional[_Union[SignInState, str]] = ..., detail: _Optional[str] = ..., setup: _Optional[_Union[SetupSignal, _Mapping]] = ..., outside: _Optional[_Union[OutsideSignal, _Mapping]] = ..., public_path: _Optional[_Union[OutsideCheck, _Mapping]] = ..., proven: _Optional[bool] = ..., declared_public: _Optional[_Union[PublicDeclaration, _Mapping]] = ..., closure: _Optional[_Union[Closure, _Mapping]] = ...) -> None: ...

class PublicDeclaration(_message.Message):
    __slots__ = ("hostname", "reason", "declared_at")
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DECLARED_AT_FIELD_NUMBER: _ClassVar[int]
    hostname: str
    reason: str
    declared_at: _timestamp_pb2.Timestamp
    def __init__(self, hostname: _Optional[str] = ..., reason: _Optional[str] = ..., declared_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Closure(_message.Message):
    __slots__ = ("hostname", "reason", "comes_back", "closed_at")
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    COMES_BACK_FIELD_NUMBER: _ClassVar[int]
    CLOSED_AT_FIELD_NUMBER: _ClassVar[int]
    hostname: str
    reason: str
    comes_back: str
    closed_at: _timestamp_pb2.Timestamp
    def __init__(self, hostname: _Optional[str] = ..., reason: _Optional[str] = ..., comes_back: _Optional[str] = ..., closed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class AuditAccessRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AuditAccessResponse(_message.Message):
    __slots__ = ("checked_at", "findings", "asks_count", "open_count", "not_known_count", "would_open_count", "open_to_some_count")
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    ASKS_COUNT_FIELD_NUMBER: _ClassVar[int]
    OPEN_COUNT_FIELD_NUMBER: _ClassVar[int]
    NOT_KNOWN_COUNT_FIELD_NUMBER: _ClassVar[int]
    WOULD_OPEN_COUNT_FIELD_NUMBER: _ClassVar[int]
    OPEN_TO_SOME_COUNT_FIELD_NUMBER: _ClassVar[int]
    checked_at: _timestamp_pb2.Timestamp
    findings: _containers.RepeatedCompositeFieldContainer[AddressFinding]
    asks_count: int
    open_count: int
    not_known_count: int
    would_open_count: int
    open_to_some_count: int
    def __init__(self, checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., findings: _Optional[_Iterable[_Union[AddressFinding, _Mapping]]] = ..., asks_count: _Optional[int] = ..., open_count: _Optional[int] = ..., not_known_count: _Optional[int] = ..., would_open_count: _Optional[int] = ..., open_to_some_count: _Optional[int] = ...) -> None: ...

class RepairStep(_message.Message):
    __slots__ = ("hostname", "action", "outcome", "detail", "application", "saved_id", "again_at")
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_FIELD_NUMBER: _ClassVar[int]
    SAVED_ID_FIELD_NUMBER: _ClassVar[int]
    AGAIN_AT_FIELD_NUMBER: _ClassVar[int]
    hostname: str
    action: RepairAction
    outcome: RepairOutcome
    detail: str
    application: AccessApplication
    saved_id: str
    again_at: _timestamp_pb2.Timestamp
    def __init__(self, hostname: _Optional[str] = ..., action: _Optional[_Union[RepairAction, str]] = ..., outcome: _Optional[_Union[RepairOutcome, str]] = ..., detail: _Optional[str] = ..., application: _Optional[_Union[AccessApplication, _Mapping]] = ..., saved_id: _Optional[str] = ..., again_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RepairAccessRequest(_message.Message):
    __slots__ = ("dry_run", "hostname")
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    dry_run: bool
    hostname: str
    def __init__(self, dry_run: _Optional[bool] = ..., hostname: _Optional[str] = ...) -> None: ...

class RepairAccessResponse(_message.Message):
    __slots__ = ("steps", "audit")
    STEPS_FIELD_NUMBER: _ClassVar[int]
    AUDIT_FIELD_NUMBER: _ClassVar[int]
    steps: _containers.RepeatedCompositeFieldContainer[RepairStep]
    audit: AuditAccessResponse
    def __init__(self, steps: _Optional[_Iterable[_Union[RepairStep, _Mapping]]] = ..., audit: _Optional[_Union[AuditAccessResponse, _Mapping]] = ...) -> None: ...

class SavedApplication(_message.Message):
    __slots__ = ("id", "application", "reason", "saved_at", "restored_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SAVED_AT_FIELD_NUMBER: _ClassVar[int]
    RESTORED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    application: AccessApplication
    reason: str
    saved_at: _timestamp_pb2.Timestamp
    restored_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., application: _Optional[_Union[AccessApplication, _Mapping]] = ..., reason: _Optional[str] = ..., saved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., restored_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RestoreAccessRequest(_message.Message):
    __slots__ = ("saved_id",)
    SAVED_ID_FIELD_NUMBER: _ClassVar[int]
    saved_id: str
    def __init__(self, saved_id: _Optional[str] = ...) -> None: ...

class RestoreAccessResponse(_message.Message):
    __slots__ = ("saved", "finding")
    SAVED_FIELD_NUMBER: _ClassVar[int]
    FINDING_FIELD_NUMBER: _ClassVar[int]
    saved: SavedApplication
    finding: AddressFinding
    def __init__(self, saved: _Optional[_Union[SavedApplication, _Mapping]] = ..., finding: _Optional[_Union[AddressFinding, _Mapping]] = ...) -> None: ...

class DeclarePublicRequest(_message.Message):
    __slots__ = ("hostname", "open_to_everyone", "reason")
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    OPEN_TO_EVERYONE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    hostname: str
    open_to_everyone: bool
    reason: str
    def __init__(self, hostname: _Optional[str] = ..., open_to_everyone: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class DeclarePublicResponse(_message.Message):
    __slots__ = ("declaration",)
    DECLARATION_FIELD_NUMBER: _ClassVar[int]
    declaration: PublicDeclaration
    def __init__(self, declaration: _Optional[_Union[PublicDeclaration, _Mapping]] = ...) -> None: ...

class AccessEvent(_message.Message):
    __slots__ = ("at", "hostname", "text", "step")
    AT_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    at: _timestamp_pb2.Timestamp
    hostname: str
    text: str
    step: RepairStep
    def __init__(self, at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., hostname: _Optional[str] = ..., text: _Optional[str] = ..., step: _Optional[_Union[RepairStep, _Mapping]] = ...) -> None: ...

class GetAccessHistoryRequest(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: int
    def __init__(self, limit: _Optional[int] = ...) -> None: ...

class GetAccessHistoryResponse(_message.Message):
    __slots__ = ("last_audit", "saved", "closed", "events", "declared_public")
    LAST_AUDIT_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    CLOSED_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    DECLARED_PUBLIC_FIELD_NUMBER: _ClassVar[int]
    last_audit: AuditAccessResponse
    saved: _containers.RepeatedCompositeFieldContainer[SavedApplication]
    closed: _containers.RepeatedCompositeFieldContainer[Closure]
    events: _containers.RepeatedCompositeFieldContainer[AccessEvent]
    declared_public: _containers.RepeatedCompositeFieldContainer[PublicDeclaration]
    def __init__(self, last_audit: _Optional[_Union[AuditAccessResponse, _Mapping]] = ..., saved: _Optional[_Iterable[_Union[SavedApplication, _Mapping]]] = ..., closed: _Optional[_Iterable[_Union[Closure, _Mapping]]] = ..., events: _Optional[_Iterable[_Union[AccessEvent, _Mapping]]] = ..., declared_public: _Optional[_Iterable[_Union[PublicDeclaration, _Mapping]]] = ...) -> None: ...
