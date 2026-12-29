from buf.validate import validate_pb2 as _validate_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Light(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIGHT_UNSPECIFIED: _ClassVar[Light]
    LIGHT_NIGHT: _ClassVar[Light]
    LIGHT_DUSK: _ClassVar[Light]
    LIGHT_DAY: _ClassVar[Light]
LIGHT_UNSPECIFIED: Light
LIGHT_NIGHT: Light
LIGHT_DUSK: Light
LIGHT_DAY: Light

class World(_message.Message):
    __slots__ = ("house", "place", "light")
    HOUSE_FIELD_NUMBER: _ClassVar[int]
    PLACE_FIELD_NUMBER: _ClassVar[int]
    LIGHT_FIELD_NUMBER: _ClassVar[int]
    house: str
    place: str
    light: Light
    def __init__(self, house: _Optional[str] = ..., place: _Optional[str] = ..., light: _Optional[_Union[Light, str]] = ...) -> None: ...

class GetHouseRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetHouseResponse(_message.Message):
    __slots__ = ("target", "world", "trying", "product_name", "columns", "floors", "computer", "went_home")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WORLD_FIELD_NUMBER: _ClassVar[int]
    TRYING_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_NAME_FIELD_NUMBER: _ClassVar[int]
    COLUMNS_FIELD_NUMBER: _ClassVar[int]
    FLOORS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    WENT_HOME_FIELD_NUMBER: _ClassVar[int]
    target: str
    world: World
    trying: World
    product_name: str
    columns: int
    floors: int
    computer: _library_pb2.Computer
    went_home: World
    def __init__(self, target: _Optional[str] = ..., world: _Optional[_Union[World, _Mapping]] = ..., trying: _Optional[_Union[World, _Mapping]] = ..., product_name: _Optional[str] = ..., columns: _Optional[int] = ..., floors: _Optional[int] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., went_home: _Optional[_Union[World, _Mapping]] = ...) -> None: ...

class SetWorldRequest(_message.Message):
    __slots__ = ("target", "world", "only_try")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WORLD_FIELD_NUMBER: _ClassVar[int]
    ONLY_TRY_FIELD_NUMBER: _ClassVar[int]
    target: str
    world: World
    only_try: bool
    def __init__(self, target: _Optional[str] = ..., world: _Optional[_Union[World, _Mapping]] = ..., only_try: _Optional[bool] = ...) -> None: ...

class SetWorldResponse(_message.Message):
    __slots__ = ("target", "world", "trying", "computer")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WORLD_FIELD_NUMBER: _ClassVar[int]
    TRYING_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    target: str
    world: World
    trying: World
    computer: _library_pb2.Computer
    def __init__(self, target: _Optional[str] = ..., world: _Optional[_Union[World, _Mapping]] = ..., trying: _Optional[_Union[World, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...
