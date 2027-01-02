from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LocalProfileKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LOCAL_PROFILE_KIND_UNSPECIFIED: _ClassVar[LocalProfileKind]
    LOCAL_PROFILE_KIND_DEVICE: _ClassVar[LocalProfileKind]
    LOCAL_PROFILE_KIND_OPERATOR: _ClassVar[LocalProfileKind]
LOCAL_PROFILE_KIND_UNSPECIFIED: LocalProfileKind
LOCAL_PROFILE_KIND_DEVICE: LocalProfileKind
LOCAL_PROFILE_KIND_OPERATOR: LocalProfileKind

class GetLocalProfileRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetLocalProfileResponse(_message.Message):
    __slots__ = ("kind", "storage_scope", "expires_at_unix")
    KIND_FIELD_NUMBER: _ClassVar[int]
    STORAGE_SCOPE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_UNIX_FIELD_NUMBER: _ClassVar[int]
    kind: LocalProfileKind
    storage_scope: str
    expires_at_unix: int
    def __init__(self, kind: _Optional[_Union[LocalProfileKind, str]] = ..., storage_scope: _Optional[str] = ..., expires_at_unix: _Optional[int] = ...) -> None: ...
