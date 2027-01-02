import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class KeyState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    KEY_STATE_UNSPECIFIED: _ClassVar[KeyState]
    KEY_STATE_STORED: _ClassVar[KeyState]
    KEY_STATE_MISSING: _ClassVar[KeyState]
    KEY_STATE_REFUSED: _ClassVar[KeyState]
    KEY_STATE_NOT_KNOWN: _ClassVar[KeyState]
KEY_STATE_UNSPECIFIED: KeyState
KEY_STATE_STORED: KeyState
KEY_STATE_MISSING: KeyState
KEY_STATE_REFUSED: KeyState
KEY_STATE_NOT_KNOWN: KeyState

class Key(_message.Message):
    __slots__ = ("logical_id", "field", "name", "line", "state", "wanted_by", "obtain_url", "starts_with", "checked_at", "can_check")
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    WANTED_BY_FIELD_NUMBER: _ClassVar[int]
    OBTAIN_URL_FIELD_NUMBER: _ClassVar[int]
    STARTS_WITH_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    CAN_CHECK_FIELD_NUMBER: _ClassVar[int]
    logical_id: str
    field: str
    name: str
    line: str
    state: KeyState
    wanted_by: _containers.RepeatedCompositeFieldContainer[_library_pb2.Link]
    obtain_url: str
    starts_with: _containers.RepeatedScalarFieldContainer[str]
    checked_at: _timestamp_pb2.Timestamp
    can_check: bool
    def __init__(self, logical_id: _Optional[str] = ..., field: _Optional[str] = ..., name: _Optional[str] = ..., line: _Optional[str] = ..., state: _Optional[_Union[KeyState, str]] = ..., wanted_by: _Optional[_Iterable[_Union[_library_pb2.Link, _Mapping]]] = ..., obtain_url: _Optional[str] = ..., starts_with: _Optional[_Iterable[str]] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., can_check: _Optional[bool] = ...) -> None: ...

class ListKeysRequest(_message.Message):
    __slots__ = ("target", "logical_id", "field")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    target: str
    logical_id: str
    field: str
    def __init__(self, target: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ...) -> None: ...

class ListKeysResponse(_message.Message):
    __slots__ = ("computer", "keys", "own_count", "trouble")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    OWN_COUNT_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    keys: _containers.RepeatedCompositeFieldContainer[Key]
    own_count: int
    trouble: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., keys: _Optional[_Iterable[_Union[Key, _Mapping]]] = ..., own_count: _Optional[int] = ..., trouble: _Optional[str] = ...) -> None: ...

class CheckKeyRequest(_message.Message):
    __slots__ = ("target", "logical_id", "field")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    target: str
    logical_id: str
    field: str
    def __init__(self, target: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ...) -> None: ...

class CheckKeyResponse(_message.Message):
    __slots__ = ("key", "computer")
    KEY_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    key: Key
    computer: _library_pb2.Computer
    def __init__(self, key: _Optional[_Union[Key, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...
