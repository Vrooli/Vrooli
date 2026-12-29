import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RecoveryState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RECOVERY_STATE_UNSPECIFIED: _ClassVar[RecoveryState]
    RECOVERY_STATE_WAITING: _ClassVar[RecoveryState]
    RECOVERY_STATE_RESTORING: _ClassVar[RecoveryState]
    RECOVERY_STATE_CHECKING: _ClassVar[RecoveryState]
    RECOVERY_STATE_RECOVERED: _ClassVar[RecoveryState]
    RECOVERY_STATE_FAILED: _ClassVar[RecoveryState]
RECOVERY_STATE_UNSPECIFIED: RecoveryState
RECOVERY_STATE_WAITING: RecoveryState
RECOVERY_STATE_RESTORING: RecoveryState
RECOVERY_STATE_CHECKING: RecoveryState
RECOVERY_STATE_RECOVERED: RecoveryState
RECOVERY_STATE_FAILED: RecoveryState

class DescribeCopyRequest(_message.Message):
    __slots__ = ("folder",)
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    folder: str
    def __init__(self, folder: _Optional[str] = ...) -> None: ...

class Backup(_message.Message):
    __slots__ = ("name", "computer", "folder", "created_at")
    NAME_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    name: str
    computer: str
    folder: str
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, name: _Optional[str] = ..., computer: _Optional[str] = ..., folder: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DescribeCopyResponse(_message.Message):
    __slots__ = ("backup",)
    BACKUP_FIELD_NUMBER: _ClassVar[int]
    backup: Backup
    def __init__(self, backup: _Optional[_Union[Backup, _Mapping]] = ...) -> None: ...

class ListCopyRequest(_message.Message):
    __slots__ = ("folder",)
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    folder: str
    def __init__(self, folder: _Optional[str] = ...) -> None: ...

class SavedItem(_message.Message):
    __slots__ = ("owner", "name", "kind", "snapshot_id", "saved_at", "bytes")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    SAVED_AT_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    owner: str
    name: str
    kind: str
    snapshot_id: str
    saved_at: _timestamp_pb2.Timestamp
    bytes: int
    def __init__(self, owner: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., snapshot_id: _Optional[str] = ..., saved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., bytes: _Optional[int] = ...) -> None: ...

class ListCopyResponse(_message.Message):
    __slots__ = ("backup", "items", "unread", "plan_digest", "needs_attachment", "output_root")
    BACKUP_FIELD_NUMBER: _ClassVar[int]
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    UNREAD_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    NEEDS_ATTACHMENT_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_ROOT_FIELD_NUMBER: _ClassVar[int]
    backup: Backup
    items: _containers.RepeatedCompositeFieldContainer[SavedItem]
    unread: int
    plan_digest: str
    needs_attachment: bool
    output_root: str
    def __init__(self, backup: _Optional[_Union[Backup, _Mapping]] = ..., items: _Optional[_Iterable[_Union[SavedItem, _Mapping]]] = ..., unread: _Optional[int] = ..., plan_digest: _Optional[str] = ..., needs_attachment: _Optional[bool] = ..., output_root: _Optional[str] = ...) -> None: ...

class StartRecoveryRequest(_message.Message):
    __slots__ = ("folder", "plan_digest", "snapshot_ids", "idempotency_key")
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_IDS_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    folder: str
    plan_digest: str
    snapshot_ids: _containers.RepeatedScalarFieldContainer[str]
    idempotency_key: str
    def __init__(self, folder: _Optional[str] = ..., plan_digest: _Optional[str] = ..., snapshot_ids: _Optional[_Iterable[str]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class StartRecoveryResponse(_message.Message):
    __slots__ = ("recovery",)
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    recovery: Recovery
    def __init__(self, recovery: _Optional[_Union[Recovery, _Mapping]] = ...) -> None: ...

class GetRecoveryRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetRecoveryResponse(_message.Message):
    __slots__ = ("recovery",)
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    recovery: Recovery
    def __init__(self, recovery: _Optional[_Union[Recovery, _Mapping]] = ...) -> None: ...

class RecoveryItem(_message.Message):
    __slots__ = ("item", "state", "reason", "folder")
    ITEM_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    item: SavedItem
    state: RecoveryState
    reason: str
    folder: str
    def __init__(self, item: _Optional[_Union[SavedItem, _Mapping]] = ..., state: _Optional[_Union[RecoveryState, str]] = ..., reason: _Optional[str] = ..., folder: _Optional[str] = ...) -> None: ...

class Recovery(_message.Message):
    __slots__ = ("id", "backup", "items", "finished", "folder", "attached")
    ID_FIELD_NUMBER: _ClassVar[int]
    BACKUP_FIELD_NUMBER: _ClassVar[int]
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    ATTACHED_FIELD_NUMBER: _ClassVar[int]
    id: str
    backup: Backup
    items: _containers.RepeatedCompositeFieldContainer[RecoveryItem]
    finished: bool
    folder: str
    attached: bool
    def __init__(self, id: _Optional[str] = ..., backup: _Optional[_Union[Backup, _Mapping]] = ..., items: _Optional[_Iterable[_Union[RecoveryItem, _Mapping]]] = ..., finished: _Optional[bool] = ..., folder: _Optional[str] = ..., attached: _Optional[bool] = ...) -> None: ...
