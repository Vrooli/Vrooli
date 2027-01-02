from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class TrailerResolution(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TRAILER_RESOLUTION_UNSPECIFIED: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_RESOLVED: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_UNRESOLVED: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_AMBIGUOUS: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_INACCESSIBLE: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_DELETED: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_LEGACY: _ClassVar[TrailerResolution]
    TRAILER_RESOLUTION_NOT_APPLICABLE: _ClassVar[TrailerResolution]
TRAILER_RESOLUTION_UNSPECIFIED: TrailerResolution
TRAILER_RESOLUTION_RESOLVED: TrailerResolution
TRAILER_RESOLUTION_UNRESOLVED: TrailerResolution
TRAILER_RESOLUTION_AMBIGUOUS: TrailerResolution
TRAILER_RESOLUTION_INACCESSIBLE: TrailerResolution
TRAILER_RESOLUTION_DELETED: TrailerResolution
TRAILER_RESOLUTION_LEGACY: TrailerResolution
TRAILER_RESOLUTION_NOT_APPLICABLE: TrailerResolution

class ProposalTrailer(_message.Message):
    __slots__ = ("key", "value", "kind", "resolution", "detail", "known")
    KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    KNOWN_FIELD_NUMBER: _ClassVar[int]
    key: str
    value: str
    kind: str
    resolution: TrailerResolution
    detail: str
    known: bool
    def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ..., kind: _Optional[str] = ..., resolution: _Optional[_Union[TrailerResolution, str]] = ..., detail: _Optional[str] = ..., known: _Optional[bool] = ...) -> None: ...
