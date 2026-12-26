from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Schedule(_message.Message):
    __slots__ = ("id", "revision", "start_date", "start_time", "timezone", "duration_minutes", "weekdays", "end_date", "active")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    START_TIME_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    start_date: str
    start_time: str
    timezone: str
    duration_minutes: int
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    end_date: str
    active: bool
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., start_date: _Optional[str] = ..., start_time: _Optional[str] = ..., timezone: _Optional[str] = ..., duration_minutes: _Optional[int] = ..., weekdays: _Optional[_Iterable[int]] = ..., end_date: _Optional[str] = ..., active: _Optional[bool] = ...) -> None: ...

class Occurrence(_message.Message):
    __slots__ = ("schedule_id", "schedule_revision", "start_at", "end_at", "timezone")
    SCHEDULE_ID_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_REVISION_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    END_AT_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    schedule_id: str
    schedule_revision: int
    start_at: str
    end_at: str
    timezone: str
    def __init__(self, schedule_id: _Optional[str] = ..., schedule_revision: _Optional[int] = ..., start_at: _Optional[str] = ..., end_at: _Optional[str] = ..., timezone: _Optional[str] = ...) -> None: ...

class ListSchedulesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListSchedulesResponse(_message.Message):
    __slots__ = ("schedules",)
    SCHEDULES_FIELD_NUMBER: _ClassVar[int]
    schedules: _containers.RepeatedCompositeFieldContainer[Schedule]
    def __init__(self, schedules: _Optional[_Iterable[_Union[Schedule, _Mapping]]] = ...) -> None: ...

class CreateScheduleRequest(_message.Message):
    __slots__ = ("workspace_id", "start_date", "start_time", "timezone", "duration_minutes", "weekdays", "end_date", "idempotency_key")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    START_TIME_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    start_date: str
    start_time: str
    timezone: str
    duration_minutes: int
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    end_date: str
    idempotency_key: str
    def __init__(self, workspace_id: _Optional[str] = ..., start_date: _Optional[str] = ..., start_time: _Optional[str] = ..., timezone: _Optional[str] = ..., duration_minutes: _Optional[int] = ..., weekdays: _Optional[_Iterable[int]] = ..., end_date: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class CreateScheduleResponse(_message.Message):
    __slots__ = ("schedule",)
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    schedule: Schedule
    def __init__(self, schedule: _Optional[_Union[Schedule, _Mapping]] = ...) -> None: ...

class UpdateScheduleRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "expected_revision", "start_date", "start_time", "timezone", "duration_minutes", "weekdays", "end_date", "active")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    START_TIME_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    expected_revision: int
    start_date: str
    start_time: str
    timezone: str
    duration_minutes: int
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    end_date: str
    active: bool
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., start_date: _Optional[str] = ..., start_time: _Optional[str] = ..., timezone: _Optional[str] = ..., duration_minutes: _Optional[int] = ..., weekdays: _Optional[_Iterable[int]] = ..., end_date: _Optional[str] = ..., active: _Optional[bool] = ...) -> None: ...

class UpdateScheduleResponse(_message.Message):
    __slots__ = ("schedule",)
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    schedule: Schedule
    def __init__(self, schedule: _Optional[_Union[Schedule, _Mapping]] = ...) -> None: ...

class ListOccurrencesRequest(_message.Message):
    __slots__ = ("workspace_id", "from_date", "to_date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    from_date: str
    to_date: str
    def __init__(self, workspace_id: _Optional[str] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ...) -> None: ...

class ListOccurrencesResponse(_message.Message):
    __slots__ = ("occurrences",)
    OCCURRENCES_FIELD_NUMBER: _ClassVar[int]
    occurrences: _containers.RepeatedCompositeFieldContainer[Occurrence]
    def __init__(self, occurrences: _Optional[_Iterable[_Union[Occurrence, _Mapping]]] = ...) -> None: ...
