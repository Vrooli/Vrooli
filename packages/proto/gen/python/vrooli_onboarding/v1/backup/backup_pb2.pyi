import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class WorkDestination(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class GetWorkBackupRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetWorkBackupResponse(_message.Message):
    __slots__ = ("computer", "available", "has_work", "trouble", "destinations", "last_copy_at", "manage_href", "restore_href")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    HAS_WORK_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    DESTINATIONS_FIELD_NUMBER: _ClassVar[int]
    LAST_COPY_AT_FIELD_NUMBER: _ClassVar[int]
    MANAGE_HREF_FIELD_NUMBER: _ClassVar[int]
    RESTORE_HREF_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    available: bool
    has_work: bool
    trouble: str
    destinations: _containers.RepeatedCompositeFieldContainer[WorkDestination]
    last_copy_at: _timestamp_pb2.Timestamp
    manage_href: str
    restore_href: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., available: _Optional[bool] = ..., has_work: _Optional[bool] = ..., trouble: _Optional[str] = ..., destinations: _Optional[_Iterable[_Union[WorkDestination, _Mapping]]] = ..., last_copy_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., manage_href: _Optional[str] = ..., restore_href: _Optional[str] = ...) -> None: ...

class PlanWorkBackupRequest(_message.Message):
    __slots__ = ("target", "destination_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    destination_id: str
    def __init__(self, target: _Optional[str] = ..., destination_id: _Optional[str] = ...) -> None: ...

class PlanWorkBackupResponse(_message.Message):
    __slots__ = ("computer", "plan_digest", "destination_id", "destination_name", "target_label", "sentence", "blocked", "reason", "plan_id", "creates_plan", "warnings")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_NAME_FIELD_NUMBER: _ClassVar[int]
    TARGET_LABEL_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    CREATES_PLAN_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan_digest: str
    destination_id: str
    destination_name: str
    target_label: str
    sentence: str
    blocked: bool
    reason: str
    plan_id: str
    creates_plan: bool
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan_digest: _Optional[str] = ..., destination_id: _Optional[str] = ..., destination_name: _Optional[str] = ..., target_label: _Optional[str] = ..., sentence: _Optional[str] = ..., blocked: _Optional[bool] = ..., reason: _Optional[str] = ..., plan_id: _Optional[str] = ..., creates_plan: _Optional[bool] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...

class StartWorkBackupRequest(_message.Message):
    __slots__ = ("target", "destination_id", "plan_digest", "idempotency_key")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    destination_id: str
    plan_digest: str
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., destination_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class StartWorkBackupResponse(_message.Message):
    __slots__ = ("computer", "run_id", "reused")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REUSED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    run_id: str
    reused: bool
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., run_id: _Optional[str] = ..., reused: _Optional[bool] = ...) -> None: ...

class GetWorkBackupRunRequest(_message.Message):
    __slots__ = ("target", "run_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    run_id: str
    def __init__(self, target: _Optional[str] = ..., run_id: _Optional[str] = ...) -> None: ...

class WorkBackupOutcome(_message.Message):
    __slots__ = ("label", "status", "reason", "bytes")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    label: str
    status: str
    reason: str
    bytes: int
    def __init__(self, label: _Optional[str] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., bytes: _Optional[int] = ...) -> None: ...

class GetWorkBackupRunResponse(_message.Message):
    __slots__ = ("computer", "run_id", "plan_id", "status", "finished", "succeeded", "message", "outcomes")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    SUCCEEDED_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    OUTCOMES_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    run_id: str
    plan_id: str
    status: str
    finished: bool
    succeeded: bool
    message: str
    outcomes: _containers.RepeatedCompositeFieldContainer[WorkBackupOutcome]
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., run_id: _Optional[str] = ..., plan_id: _Optional[str] = ..., status: _Optional[str] = ..., finished: _Optional[bool] = ..., succeeded: _Optional[bool] = ..., message: _Optional[str] = ..., outcomes: _Optional[_Iterable[_Union[WorkBackupOutcome, _Mapping]]] = ...) -> None: ...

class GetWorkBackupCheckRequest(_message.Message):
    __slots__ = ("target", "destination_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    destination_id: str
    def __init__(self, target: _Optional[str] = ..., destination_id: _Optional[str] = ...) -> None: ...

class GetWorkBackupCheckResponse(_message.Message):
    __slots__ = ("computer", "available", "saved", "destination_id", "destination_name", "saved_at", "verified_at", "verified_snapshot_id", "latest_snapshot_id", "current", "status", "message", "next_action", "check_id", "can_check", "reason")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_NAME_FIELD_NUMBER: _ClassVar[int]
    SAVED_AT_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_AT_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    LATEST_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    CHECK_ID_FIELD_NUMBER: _ClassVar[int]
    CAN_CHECK_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    available: bool
    saved: bool
    destination_id: str
    destination_name: str
    saved_at: _timestamp_pb2.Timestamp
    verified_at: _timestamp_pb2.Timestamp
    verified_snapshot_id: str
    latest_snapshot_id: str
    current: bool
    status: str
    message: str
    next_action: str
    check_id: str
    can_check: bool
    reason: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., available: _Optional[bool] = ..., saved: _Optional[bool] = ..., destination_id: _Optional[str] = ..., destination_name: _Optional[str] = ..., saved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., verified_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., verified_snapshot_id: _Optional[str] = ..., latest_snapshot_id: _Optional[str] = ..., current: _Optional[bool] = ..., status: _Optional[str] = ..., message: _Optional[str] = ..., next_action: _Optional[str] = ..., check_id: _Optional[str] = ..., can_check: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class StartWorkBackupCheckRequest(_message.Message):
    __slots__ = ("target", "destination_id", "plan_digest", "idempotency_key")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    destination_id: str
    plan_digest: str
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., destination_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class StartWorkBackupCheckResponse(_message.Message):
    __slots__ = ("computer", "check_id", "reused")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    CHECK_ID_FIELD_NUMBER: _ClassVar[int]
    REUSED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    check_id: str
    reused: bool
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., check_id: _Optional[str] = ..., reused: _Optional[bool] = ...) -> None: ...
