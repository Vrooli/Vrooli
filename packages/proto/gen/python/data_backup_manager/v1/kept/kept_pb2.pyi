import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class KeptState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    KEPT_STATE_UNSPECIFIED: _ClassVar[KeptState]
    KEPT_STATE_COPYING: _ClassVar[KeptState]
    KEPT_STATE_CHECKING: _ClassVar[KeptState]
    KEPT_STATE_KEPT: _ClassVar[KeptState]
    KEPT_STATE_FAILED: _ClassVar[KeptState]
    KEPT_STATE_ENDING: _ClassVar[KeptState]
    KEPT_STATE_GONE: _ClassVar[KeptState]

class KeptRestoreState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    KEPT_RESTORE_STATE_UNSPECIFIED: _ClassVar[KeptRestoreState]
    KEPT_RESTORE_STATE_WORKING: _ClassVar[KeptRestoreState]
    KEPT_RESTORE_STATE_RESTORED: _ClassVar[KeptRestoreState]
    KEPT_RESTORE_STATE_FAILED: _ClassVar[KeptRestoreState]
KEPT_STATE_UNSPECIFIED: KeptState
KEPT_STATE_COPYING: KeptState
KEPT_STATE_CHECKING: KeptState
KEPT_STATE_KEPT: KeptState
KEPT_STATE_FAILED: KeptState
KEPT_STATE_ENDING: KeptState
KEPT_STATE_GONE: KeptState
KEPT_RESTORE_STATE_UNSPECIFIED: KeptRestoreState
KEPT_RESTORE_STATE_WORKING: KeptRestoreState
KEPT_RESTORE_STATE_RESTORED: KeptRestoreState
KEPT_RESTORE_STATE_FAILED: KeptRestoreState

class KeptCopy(_message.Message):
    __slots__ = ("id", "name", "state", "reason", "reason_detail", "files", "bytes", "destination_id", "destination_name", "created_at", "verified_at", "keep_until", "digest", "left_out_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_NAME_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_AT_FIELD_NUMBER: _ClassVar[int]
    KEEP_UNTIL_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    state: KeptState
    reason: str
    reason_detail: str
    files: int
    bytes: int
    destination_id: str
    destination_name: str
    created_at: _timestamp_pb2.Timestamp
    verified_at: _timestamp_pb2.Timestamp
    keep_until: _timestamp_pb2.Timestamp
    digest: str
    left_out_count: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., state: _Optional[_Union[KeptState, str]] = ..., reason: _Optional[str] = ..., reason_detail: _Optional[str] = ..., files: _Optional[int] = ..., bytes: _Optional[int] = ..., destination_id: _Optional[str] = ..., destination_name: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., verified_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., keep_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., digest: _Optional[str] = ..., left_out_count: _Optional[int] = ...) -> None: ...

class CheckKeptRoomRequest(_message.Message):
    __slots__ = ("bytes",)
    BYTES_FIELD_NUMBER: _ClassVar[int]
    bytes: int
    def __init__(self, bytes: _Optional[int] = ...) -> None: ...

class CheckKeptRoomResponse(_message.Message):
    __slots__ = ("usable", "reason", "destination_id", "destination_name", "needs_bytes", "has_bytes")
    USABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_NAME_FIELD_NUMBER: _ClassVar[int]
    NEEDS_BYTES_FIELD_NUMBER: _ClassVar[int]
    HAS_BYTES_FIELD_NUMBER: _ClassVar[int]
    usable: bool
    reason: str
    destination_id: str
    destination_name: str
    needs_bytes: int
    has_bytes: int
    def __init__(self, usable: _Optional[bool] = ..., reason: _Optional[str] = ..., destination_id: _Optional[str] = ..., destination_name: _Optional[str] = ..., needs_bytes: _Optional[int] = ..., has_bytes: _Optional[int] = ...) -> None: ...

class KeepFolderRequest(_message.Message):
    __slots__ = ("idempotency_key", "folder", "name", "days")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    folder: str
    name: str
    days: int
    def __init__(self, idempotency_key: _Optional[str] = ..., folder: _Optional[str] = ..., name: _Optional[str] = ..., days: _Optional[int] = ...) -> None: ...

class KeptCopyRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class KeptCopyResponse(_message.Message):
    __slots__ = ("copy",)
    COPY_FIELD_NUMBER: _ClassVar[int]
    copy: KeptCopy
    def __init__(self, copy: _Optional[_Union[KeptCopy, _Mapping]] = ...) -> None: ...

class ListKeptCopiesRequest(_message.Message):
    __slots__ = ("all",)
    ALL_FIELD_NUMBER: _ClassVar[int]
    all: bool
    def __init__(self, all: _Optional[bool] = ...) -> None: ...

class ListKeptCopiesResponse(_message.Message):
    __slots__ = ("copies",)
    COPIES_FIELD_NUMBER: _ClassVar[int]
    copies: _containers.RepeatedCompositeFieldContainer[KeptCopy]
    def __init__(self, copies: _Optional[_Iterable[_Union[KeptCopy, _Mapping]]] = ...) -> None: ...

class KeptRestore(_message.Message):
    __slots__ = ("id", "copy_id", "to", "state", "reason", "reason_detail", "created_at", "finished_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    COPY_ID_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    copy_id: str
    to: str
    state: KeptRestoreState
    reason: str
    reason_detail: str
    created_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., copy_id: _Optional[str] = ..., to: _Optional[str] = ..., state: _Optional[_Union[KeptRestoreState, str]] = ..., reason: _Optional[str] = ..., reason_detail: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RestoreKeptCopyRequest(_message.Message):
    __slots__ = ("idempotency_key", "id", "to")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    id: str
    to: str
    def __init__(self, idempotency_key: _Optional[str] = ..., id: _Optional[str] = ..., to: _Optional[str] = ...) -> None: ...

class KeptRestoreRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class KeptRestoreResponse(_message.Message):
    __slots__ = ("restore",)
    RESTORE_FIELD_NUMBER: _ClassVar[int]
    restore: KeptRestore
    def __init__(self, restore: _Optional[_Union[KeptRestore, _Mapping]] = ...) -> None: ...
