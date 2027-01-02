import datetime

from compute_manager.v1.computers import computers_pb2 as _computers_pb2
from compute_manager.v1.shared import money_pb2 as _money_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Entry(_message.Message):
    __slots__ = ("id", "kind", "subject_id", "subject_name", "provider_name", "amount", "at", "detail", "by", "operation_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    BY_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    subject_id: str
    subject_name: str
    provider_name: str
    amount: _money_pb2.Money
    at: _timestamp_pb2.Timestamp
    detail: str
    by: str
    operation_id: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., subject_name: _Optional[str] = ..., provider_name: _Optional[str] = ..., amount: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., detail: _Optional[str] = ..., by: _Optional[str] = ..., operation_id: _Optional[str] = ...) -> None: ...

class Notices(_message.Message):
    __slots__ = ("needs_you", "rental_ended", "savings", "destination", "unavailable_reason")
    NEEDS_YOU_FIELD_NUMBER: _ClassVar[int]
    RENTAL_ENDED_FIELD_NUMBER: _ClassVar[int]
    SAVINGS_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    needs_you: bool
    rental_ended: bool
    savings: bool
    destination: str
    unavailable_reason: str
    def __init__(self, needs_you: _Optional[bool] = ..., rental_ended: _Optional[bool] = ..., savings: _Optional[bool] = ..., destination: _Optional[str] = ..., unavailable_reason: _Optional[str] = ...) -> None: ...

class ListActivityRequest(_message.Message):
    __slots__ = ("limit", "before_id")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    BEFORE_ID_FIELD_NUMBER: _ClassVar[int]
    limit: int
    before_id: str
    def __init__(self, limit: _Optional[int] = ..., before_id: _Optional[str] = ...) -> None: ...

class ListActivityResponse(_message.Message):
    __slots__ = ("needs_you", "happened", "problems")
    NEEDS_YOU_FIELD_NUMBER: _ClassVar[int]
    HAPPENED_FIELD_NUMBER: _ClassVar[int]
    PROBLEMS_FIELD_NUMBER: _ClassVar[int]
    needs_you: _containers.RepeatedCompositeFieldContainer[Entry]
    happened: _containers.RepeatedCompositeFieldContainer[Entry]
    problems: _containers.RepeatedCompositeFieldContainer[_computers_pb2.SourceProblem]
    def __init__(self, needs_you: _Optional[_Iterable[_Union[Entry, _Mapping]]] = ..., happened: _Optional[_Iterable[_Union[Entry, _Mapping]]] = ..., problems: _Optional[_Iterable[_Union[_computers_pb2.SourceProblem, _Mapping]]] = ...) -> None: ...

class GetNoticesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetNoticesResponse(_message.Message):
    __slots__ = ("notices",)
    NOTICES_FIELD_NUMBER: _ClassVar[int]
    notices: Notices
    def __init__(self, notices: _Optional[_Union[Notices, _Mapping]] = ...) -> None: ...

class SetNoticesRequest(_message.Message):
    __slots__ = ("notices",)
    NOTICES_FIELD_NUMBER: _ClassVar[int]
    notices: Notices
    def __init__(self, notices: _Optional[_Union[Notices, _Mapping]] = ...) -> None: ...

class SetNoticesResponse(_message.Message):
    __slots__ = ("notices",)
    NOTICES_FIELD_NUMBER: _ClassVar[int]
    notices: Notices
    def __init__(self, notices: _Optional[_Union[Notices, _Mapping]] = ...) -> None: ...
