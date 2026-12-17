import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LogQuery(_message.Message):
    __slots__ = ("unit", "user_unit", "kernel", "since", "until", "boot", "priority", "grep", "cursor", "direction", "limit")
    UNIT_FIELD_NUMBER: _ClassVar[int]
    USER_UNIT_FIELD_NUMBER: _ClassVar[int]
    KERNEL_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    UNTIL_FIELD_NUMBER: _ClassVar[int]
    BOOT_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_FIELD_NUMBER: _ClassVar[int]
    GREP_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    unit: _containers.RepeatedScalarFieldContainer[str]
    user_unit: _containers.RepeatedScalarFieldContainer[str]
    kernel: bool
    since: str
    until: str
    boot: str
    priority: str
    grep: str
    cursor: str
    direction: str
    limit: int
    def __init__(self, unit: _Optional[_Iterable[str]] = ..., user_unit: _Optional[_Iterable[str]] = ..., kernel: _Optional[bool] = ..., since: _Optional[str] = ..., until: _Optional[str] = ..., boot: _Optional[str] = ..., priority: _Optional[str] = ..., grep: _Optional[str] = ..., cursor: _Optional[str] = ..., direction: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class LogEntry(_message.Message):
    __slots__ = ("timestamp", "realtime", "priority", "unit", "user_unit", "identifier", "hostname", "pid", "boot_id", "cursor", "message", "raw")
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    REALTIME_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    USER_UNIT_FIELD_NUMBER: _ClassVar[int]
    IDENTIFIER_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    PID_FIELD_NUMBER: _ClassVar[int]
    BOOT_ID_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    RAW_FIELD_NUMBER: _ClassVar[int]
    timestamp: _timestamp_pb2.Timestamp
    realtime: int
    priority: int
    unit: str
    user_unit: str
    identifier: str
    hostname: str
    pid: int
    boot_id: str
    cursor: str
    message: str
    raw: str
    def __init__(self, timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., realtime: _Optional[int] = ..., priority: _Optional[int] = ..., unit: _Optional[str] = ..., user_unit: _Optional[str] = ..., identifier: _Optional[str] = ..., hostname: _Optional[str] = ..., pid: _Optional[int] = ..., boot_id: _Optional[str] = ..., cursor: _Optional[str] = ..., message: _Optional[str] = ..., raw: _Optional[str] = ...) -> None: ...

class QueryLogsRequest(_message.Message):
    __slots__ = ("query",)
    QUERY_FIELD_NUMBER: _ClassVar[int]
    query: LogQuery
    def __init__(self, query: _Optional[_Union[LogQuery, _Mapping]] = ...) -> None: ...

class QueryLogsResponse(_message.Message):
    __slots__ = ("available", "reason", "error", "entries", "next_cursor", "direction", "limit", "generated_at")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    error: str
    entries: _containers.RepeatedCompositeFieldContainer[LogEntry]
    next_cursor: str
    direction: str
    limit: int
    generated_at: _timestamp_pb2.Timestamp
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., error: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[LogEntry, _Mapping]]] = ..., next_cursor: _Optional[str] = ..., direction: _Optional[str] = ..., limit: _Optional[int] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListLogUnitsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListLogUnitsResponse(_message.Message):
    __slots__ = ("available", "reason", "units", "generated_at")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    UNITS_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    units: _containers.RepeatedScalarFieldContainer[str]
    generated_at: _timestamp_pb2.Timestamp
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., units: _Optional[_Iterable[str]] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListLogBootsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class LogBootRecord(_message.Message):
    __slots__ = ("index", "boot_id", "first_entry", "last_entry")
    INDEX_FIELD_NUMBER: _ClassVar[int]
    BOOT_ID_FIELD_NUMBER: _ClassVar[int]
    FIRST_ENTRY_FIELD_NUMBER: _ClassVar[int]
    LAST_ENTRY_FIELD_NUMBER: _ClassVar[int]
    index: int
    boot_id: str
    first_entry: _timestamp_pb2.Timestamp
    last_entry: _timestamp_pb2.Timestamp
    def __init__(self, index: _Optional[int] = ..., boot_id: _Optional[str] = ..., first_entry: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_entry: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListLogBootsResponse(_message.Message):
    __slots__ = ("available", "reason", "boots", "generated_at")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BOOTS_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    available: bool
    reason: str
    boots: _containers.RepeatedCompositeFieldContainer[LogBootRecord]
    generated_at: _timestamp_pb2.Timestamp
    def __init__(self, available: _Optional[bool] = ..., reason: _Optional[str] = ..., boots: _Optional[_Iterable[_Union[LogBootRecord, _Mapping]]] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...
