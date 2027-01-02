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

class AskState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ASK_STATE_UNSPECIFIED: _ClassVar[AskState]
    ASK_STATE_WAITING: _ClassVar[AskState]
    ASK_STATE_ALLOWED: _ClassVar[AskState]
    ASK_STATE_REFUSED: _ClassVar[AskState]
    ASK_STATE_EXPIRED: _ClassVar[AskState]
ASK_STATE_UNSPECIFIED: AskState
ASK_STATE_WAITING: AskState
ASK_STATE_ALLOWED: AskState
ASK_STATE_REFUSED: AskState
ASK_STATE_EXPIRED: AskState

class Ask(_message.Message):
    __slots__ = ("id", "node_id", "level", "reason", "asked_by", "state", "asked_at", "expires_at", "answered_by", "answered_at", "delivered")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ASKED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_BY_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_AT_FIELD_NUMBER: _ClassVar[int]
    DELIVERED_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    level: str
    reason: str
    asked_by: str
    state: AskState
    asked_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    answered_by: str
    answered_at: _timestamp_pb2.Timestamp
    delivered: bool
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., level: _Optional[str] = ..., reason: _Optional[str] = ..., asked_by: _Optional[str] = ..., state: _Optional[_Union[AskState, str]] = ..., asked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., answered_by: _Optional[str] = ..., answered_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., delivered: _Optional[bool] = ...) -> None: ...

class AskForMoreRequest(_message.Message):
    __slots__ = ("node_id", "level", "reason", "asked_by")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    level: str
    reason: str
    asked_by: str
    def __init__(self, node_id: _Optional[str] = ..., level: _Optional[str] = ..., reason: _Optional[str] = ..., asked_by: _Optional[str] = ...) -> None: ...

class AskForMoreResponse(_message.Message):
    __slots__ = ("ask",)
    ASK_FIELD_NUMBER: _ClassVar[int]
    ask: Ask
    def __init__(self, ask: _Optional[_Union[Ask, _Mapping]] = ...) -> None: ...

class GetAskRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetAskResponse(_message.Message):
    __slots__ = ("ask",)
    ASK_FIELD_NUMBER: _ClassVar[int]
    ask: Ask
    def __init__(self, ask: _Optional[_Union[Ask, _Mapping]] = ...) -> None: ...

class ListAsksRequest(_message.Message):
    __slots__ = ("node_id",)
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    def __init__(self, node_id: _Optional[str] = ...) -> None: ...

class ListAsksResponse(_message.Message):
    __slots__ = ("asks",)
    ASKS_FIELD_NUMBER: _ClassVar[int]
    asks: _containers.RepeatedCompositeFieldContainer[Ask]
    def __init__(self, asks: _Optional[_Iterable[_Union[Ask, _Mapping]]] = ...) -> None: ...

class ListReceivedAsksRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListReceivedAsksResponse(_message.Message):
    __slots__ = ("asks", "allowed_level", "limit_set_by", "limit_set_at", "joined", "limit_unreadable")
    ASKS_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_LEVEL_FIELD_NUMBER: _ClassVar[int]
    LIMIT_SET_BY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_SET_AT_FIELD_NUMBER: _ClassVar[int]
    JOINED_FIELD_NUMBER: _ClassVar[int]
    LIMIT_UNREADABLE_FIELD_NUMBER: _ClassVar[int]
    asks: _containers.RepeatedCompositeFieldContainer[Ask]
    allowed_level: str
    limit_set_by: str
    limit_set_at: _timestamp_pb2.Timestamp
    joined: bool
    limit_unreadable: bool
    def __init__(self, asks: _Optional[_Iterable[_Union[Ask, _Mapping]]] = ..., allowed_level: _Optional[str] = ..., limit_set_by: _Optional[str] = ..., limit_set_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., joined: _Optional[bool] = ..., limit_unreadable: _Optional[bool] = ...) -> None: ...

class SetLimitRequest(_message.Message):
    __slots__ = ("level",)
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    level: str
    def __init__(self, level: _Optional[str] = ...) -> None: ...

class SetLimitResponse(_message.Message):
    __slots__ = ("allowed_level",)
    ALLOWED_LEVEL_FIELD_NUMBER: _ClassVar[int]
    allowed_level: str
    def __init__(self, allowed_level: _Optional[str] = ...) -> None: ...

class AnswerReceivedAskRequest(_message.Message):
    __slots__ = ("id", "allow")
    ID_FIELD_NUMBER: _ClassVar[int]
    ALLOW_FIELD_NUMBER: _ClassVar[int]
    id: str
    allow: bool
    def __init__(self, id: _Optional[str] = ..., allow: _Optional[bool] = ...) -> None: ...

class AnswerReceivedAskResponse(_message.Message):
    __slots__ = ("ask",)
    ASK_FIELD_NUMBER: _ClassVar[int]
    ask: Ask
    def __init__(self, ask: _Optional[_Union[Ask, _Mapping]] = ...) -> None: ...

class ReportAnswerRequest(_message.Message):
    __slots__ = ("ask_id", "node_id", "allowed", "answered_by", "answered_at")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_BY_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_AT_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    node_id: str
    allowed: bool
    answered_by: str
    answered_at: _timestamp_pb2.Timestamp
    def __init__(self, ask_id: _Optional[str] = ..., node_id: _Optional[str] = ..., allowed: _Optional[bool] = ..., answered_by: _Optional[str] = ..., answered_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReportAnswerResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
