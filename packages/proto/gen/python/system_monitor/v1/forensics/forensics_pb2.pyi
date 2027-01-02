import datetime

from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PstoreEntry(_message.Message):
    __slots__ = ("name", "kind", "size", "modified")
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    MODIFIED_FIELD_NUMBER: _ClassVar[int]
    name: str
    kind: str
    size: int
    modified: str
    def __init__(self, name: _Optional[str] = ..., kind: _Optional[str] = ..., size: _Optional[int] = ..., modified: _Optional[str] = ...) -> None: ...

class PstoreReport(_message.Message):
    __slots__ = ("path", "entries")
    PATH_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    path: str
    entries: _containers.RepeatedCompositeFieldContainer[PstoreEntry]
    def __init__(self, path: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[PstoreEntry, _Mapping]]] = ...) -> None: ...

class BootEntry(_message.Message):
    __slots__ = ("index", "boot_id", "first_entry", "last_entry", "clean", "reason")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    BOOT_ID_FIELD_NUMBER: _ClassVar[int]
    FIRST_ENTRY_FIELD_NUMBER: _ClassVar[int]
    LAST_ENTRY_FIELD_NUMBER: _ClassVar[int]
    CLEAN_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    index: int
    boot_id: str
    first_entry: str
    last_entry: str
    clean: bool
    reason: str
    def __init__(self, index: _Optional[int] = ..., boot_id: _Optional[str] = ..., first_entry: _Optional[str] = ..., last_entry: _Optional[str] = ..., clean: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class BootHistoryReport(_message.Message):
    __slots__ = ("boots",)
    BOOTS_FIELD_NUMBER: _ClassVar[int]
    boots: _containers.RepeatedCompositeFieldContainer[BootEntry]
    def __init__(self, boots: _Optional[_Iterable[_Union[BootEntry, _Mapping]]] = ...) -> None: ...

class MCEReport(_message.Message):
    __slots__ = ("window", "uncorrected", "corrected", "raw_summary")
    WINDOW_FIELD_NUMBER: _ClassVar[int]
    UNCORRECTED_FIELD_NUMBER: _ClassVar[int]
    CORRECTED_FIELD_NUMBER: _ClassVar[int]
    RAW_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    window: str
    uncorrected: int
    corrected: int
    raw_summary: str
    def __init__(self, window: _Optional[str] = ..., uncorrected: _Optional[int] = ..., corrected: _Optional[int] = ..., raw_summary: _Optional[str] = ...) -> None: ...

class GetPstoreRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPstoreResponse(_message.Message):
    __slots__ = ("available", "reason", "generated_at", "data")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    generated_at: _timestamp_pb2.Timestamp
    data: PstoreReport
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., data: _Optional[_Union[PstoreReport, _Mapping]] = ...) -> None: ...

class GetBootHistoryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetBootHistoryResponse(_message.Message):
    __slots__ = ("available", "reason", "generated_at", "data")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    generated_at: _timestamp_pb2.Timestamp
    data: BootHistoryReport
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., data: _Optional[_Union[BootHistoryReport, _Mapping]] = ...) -> None: ...

class GetMCERequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetMCEResponse(_message.Message):
    __slots__ = ("available", "reason", "generated_at", "data")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    generated_at: _timestamp_pb2.Timestamp
    data: MCEReport
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., data: _Optional[_Union[MCEReport, _Mapping]] = ...) -> None: ...

class AutohealCheck(_message.Message):
    __slots__ = ("check_id", "status", "message", "category", "details", "last_run_at")
    CHECK_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    DETAILS_FIELD_NUMBER: _ClassVar[int]
    LAST_RUN_AT_FIELD_NUMBER: _ClassVar[int]
    check_id: str
    status: str
    message: str
    category: str
    details: _struct_pb2.Struct
    last_run_at: str
    def __init__(self, check_id: _Optional[str] = ..., status: _Optional[str] = ..., message: _Optional[str] = ..., category: _Optional[str] = ..., details: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., last_run_at: _Optional[str] = ...) -> None: ...

class AutohealEnvelope(_message.Message):
    __slots__ = ("available", "reason", "checks")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    checks: _containers.RepeatedCompositeFieldContainer[AutohealCheck]
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., checks: _Optional[_Iterable[_Union[AutohealCheck, _Mapping]]] = ...) -> None: ...

class GetForensicsSummaryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetForensicsSummaryResponse(_message.Message):
    __slots__ = ("generated_at", "pstore", "boot_history", "mce", "autoheal")
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    PSTORE_FIELD_NUMBER: _ClassVar[int]
    BOOT_HISTORY_FIELD_NUMBER: _ClassVar[int]
    MCE_FIELD_NUMBER: _ClassVar[int]
    AUTOHEAL_FIELD_NUMBER: _ClassVar[int]
    generated_at: _timestamp_pb2.Timestamp
    pstore: GetPstoreResponse
    boot_history: GetBootHistoryResponse
    mce: GetMCEResponse
    autoheal: AutohealEnvelope
    def __init__(self, generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., pstore: _Optional[_Union[GetPstoreResponse, _Mapping]] = ..., boot_history: _Optional[_Union[GetBootHistoryResponse, _Mapping]] = ..., mce: _Optional[_Union[GetMCEResponse, _Mapping]] = ..., autoheal: _Optional[_Union[AutohealEnvelope, _Mapping]] = ...) -> None: ...
