from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ActivityEvent(_message.Message):
    __slots__ = ("id", "actor", "action", "subject_kind", "subject_id", "summary", "before_json", "after_json", "at", "trace_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    BEFORE_JSON_FIELD_NUMBER: _ClassVar[int]
    AFTER_JSON_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    TRACE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    actor: str
    action: str
    subject_kind: str
    subject_id: str
    summary: str
    before_json: str
    after_json: str
    at: str
    trace_id: str
    def __init__(self, id: _Optional[str] = ..., actor: _Optional[str] = ..., action: _Optional[str] = ..., subject_kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., summary: _Optional[str] = ..., before_json: _Optional[str] = ..., after_json: _Optional[str] = ..., at: _Optional[str] = ..., trace_id: _Optional[str] = ...) -> None: ...

class ListActivityRequest(_message.Message):
    __slots__ = ("subject_kind", "subject_id", "actor", "limit", "since")
    SUBJECT_KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    subject_kind: str
    subject_id: str
    actor: str
    limit: int
    since: str
    def __init__(self, subject_kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., actor: _Optional[str] = ..., limit: _Optional[int] = ..., since: _Optional[str] = ...) -> None: ...

class ListActivityResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[ActivityEvent]
    def __init__(self, events: _Optional[_Iterable[_Union[ActivityEvent, _Mapping]]] = ...) -> None: ...

class GetActivitySummaryRequest(_message.Message):
    __slots__ = ("days",)
    DAYS_FIELD_NUMBER: _ClassVar[int]
    days: int
    def __init__(self, days: _Optional[int] = ...) -> None: ...

class ActivityDay(_message.Message):
    __slots__ = ("date", "count")
    DATE_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    date: str
    count: int
    def __init__(self, date: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class ActivityActor(_message.Message):
    __slots__ = ("actor", "count")
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    actor: str
    count: int
    def __init__(self, actor: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class ActivityAction(_message.Message):
    __slots__ = ("action", "count")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    action: str
    count: int
    def __init__(self, action: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class GetActivitySummaryResponse(_message.Message):
    __slots__ = ("total", "by_day", "by_actor", "by_action", "empty")
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    BY_DAY_FIELD_NUMBER: _ClassVar[int]
    BY_ACTOR_FIELD_NUMBER: _ClassVar[int]
    BY_ACTION_FIELD_NUMBER: _ClassVar[int]
    EMPTY_FIELD_NUMBER: _ClassVar[int]
    total: int
    by_day: _containers.RepeatedCompositeFieldContainer[ActivityDay]
    by_actor: _containers.RepeatedCompositeFieldContainer[ActivityActor]
    by_action: _containers.RepeatedCompositeFieldContainer[ActivityAction]
    empty: bool
    def __init__(self, total: _Optional[int] = ..., by_day: _Optional[_Iterable[_Union[ActivityDay, _Mapping]]] = ..., by_actor: _Optional[_Iterable[_Union[ActivityActor, _Mapping]]] = ..., by_action: _Optional[_Iterable[_Union[ActivityAction, _Mapping]]] = ..., empty: _Optional[bool] = ...) -> None: ...
