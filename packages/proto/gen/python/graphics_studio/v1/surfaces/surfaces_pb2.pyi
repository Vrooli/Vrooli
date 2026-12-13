from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListSurfacesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SafeZone(_message.Message):
    __slots__ = ("id", "x", "y", "width", "height")
    ID_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    id: str
    x: float
    y: float
    width: float
    height: float
    def __init__(self, id: _Optional[str] = ..., x: _Optional[float] = ..., y: _Optional[float] = ..., width: _Optional[float] = ..., height: _Optional[float] = ...) -> None: ...

class Surface(_message.Message):
    __slots__ = ("id", "name", "kind", "width", "height", "placements", "authority", "confirmed_on", "safe_zones", "formats", "alpha_allowed", "dpi")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    PLACEMENTS_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_ON_FIELD_NUMBER: _ClassVar[int]
    SAFE_ZONES_FIELD_NUMBER: _ClassVar[int]
    FORMATS_FIELD_NUMBER: _ClassVar[int]
    ALPHA_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    DPI_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: str
    width: int
    height: int
    placements: _containers.RepeatedScalarFieldContainer[str]
    authority: str
    confirmed_on: str
    safe_zones: _containers.RepeatedCompositeFieldContainer[SafeZone]
    formats: _containers.RepeatedScalarFieldContainer[str]
    alpha_allowed: bool
    dpi: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., placements: _Optional[_Iterable[str]] = ..., authority: _Optional[str] = ..., confirmed_on: _Optional[str] = ..., safe_zones: _Optional[_Iterable[_Union[SafeZone, _Mapping]]] = ..., formats: _Optional[_Iterable[str]] = ..., alpha_allowed: _Optional[bool] = ..., dpi: _Optional[int] = ...) -> None: ...

class ListSurfacesResponse(_message.Message):
    __slots__ = ("surfaces",)
    SURFACES_FIELD_NUMBER: _ClassVar[int]
    surfaces: _containers.RepeatedCompositeFieldContainer[Surface]
    def __init__(self, surfaces: _Optional[_Iterable[_Union[Surface, _Mapping]]] = ...) -> None: ...
