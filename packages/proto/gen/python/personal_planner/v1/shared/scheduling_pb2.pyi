from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class WorkReadiness(_message.Message):
    __slots__ = ("blocked", "ready_after")
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    READY_AFTER_FIELD_NUMBER: _ClassVar[int]
    blocked: bool
    ready_after: str
    def __init__(self, blocked: _Optional[bool] = ..., ready_after: _Optional[str] = ...) -> None: ...

class WorkReservation(_message.Message):
    __slots__ = ("allocation_id", "local_date", "start_minutes", "duration_minutes")
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    allocation_id: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, allocation_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...
