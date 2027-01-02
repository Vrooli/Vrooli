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

class AppPrice(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APP_PRICE_UNSPECIFIED: _ClassVar[AppPrice]
    APP_PRICE_INCLUDED: _ClassVar[AppPrice]
    APP_PRICE_IN_PLAN: _ClassVar[AppPrice]
    APP_PRICE_BUY: _ClassVar[AppPrice]
APP_PRICE_UNSPECIFIED: AppPrice
APP_PRICE_INCLUDED: AppPrice
APP_PRICE_IN_PLAN: AppPrice
APP_PRICE_BUY: AppPrice

class AppPackage(_message.Message):
    __slots__ = ("os", "arch", "version", "released_at", "download_bytes", "sha256", "entry_url")
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    RELEASED_AT_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    ENTRY_URL_FIELD_NUMBER: _ClassVar[int]
    os: str
    arch: str
    version: str
    released_at: _timestamp_pb2.Timestamp
    download_bytes: int
    sha256: str
    entry_url: str
    def __init__(self, os: _Optional[str] = ..., arch: _Optional[str] = ..., version: _Optional[str] = ..., released_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., download_bytes: _Optional[int] = ..., sha256: _Optional[str] = ..., entry_url: _Optional[str] = ...) -> None: ...

class ListedApp(_message.Message):
    __slots__ = ("id", "name", "tagline", "icon_url", "publisher", "price", "packages")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TAGLINE_FIELD_NUMBER: _ClassVar[int]
    ICON_URL_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    PACKAGES_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    tagline: str
    icon_url: str
    publisher: str
    price: AppPrice
    packages: _containers.RepeatedCompositeFieldContainer[AppPackage]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., tagline: _Optional[str] = ..., icon_url: _Optional[str] = ..., publisher: _Optional[str] = ..., price: _Optional[_Union[AppPrice, str]] = ..., packages: _Optional[_Iterable[_Union[AppPackage, _Mapping]]] = ...) -> None: ...

class WithdrawnApp(_message.Message):
    __slots__ = ("id", "withdrawn_at", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    WITHDRAWN_AT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    withdrawn_at: _timestamp_pb2.Timestamp
    reason: str
    def __init__(self, id: _Optional[str] = ..., withdrawn_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., reason: _Optional[str] = ...) -> None: ...

class AppList(_message.Message):
    __slots__ = ("sequence", "published_at", "apps", "withdrawn")
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    WITHDRAWN_FIELD_NUMBER: _ClassVar[int]
    sequence: int
    published_at: _timestamp_pb2.Timestamp
    apps: _containers.RepeatedCompositeFieldContainer[ListedApp]
    withdrawn: _containers.RepeatedCompositeFieldContainer[WithdrawnApp]
    def __init__(self, sequence: _Optional[int] = ..., published_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., apps: _Optional[_Iterable[_Union[ListedApp, _Mapping]]] = ..., withdrawn: _Optional[_Iterable[_Union[WithdrawnApp, _Mapping]]] = ...) -> None: ...

class AppListSignature(_message.Message):
    __slots__ = ("schema_version", "key_id", "algorithm", "signature")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    KEY_ID_FIELD_NUMBER: _ClassVar[int]
    ALGORITHM_FIELD_NUMBER: _ClassVar[int]
    SIGNATURE_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    key_id: str
    algorithm: str
    signature: str
    def __init__(self, schema_version: _Optional[str] = ..., key_id: _Optional[str] = ..., algorithm: _Optional[str] = ..., signature: _Optional[str] = ...) -> None: ...

class SignedAppList(_message.Message):
    __slots__ = ("list", "signature")
    LIST_FIELD_NUMBER: _ClassVar[int]
    SIGNATURE_FIELD_NUMBER: _ClassVar[int]
    list: bytes
    signature: AppListSignature
    def __init__(self, list: _Optional[bytes] = ..., signature: _Optional[_Union[AppListSignature, _Mapping]] = ...) -> None: ...

class GetAppListRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetAppListResponse(_message.Message):
    __slots__ = ("signed",)
    SIGNED_FIELD_NUMBER: _ClassVar[int]
    signed: SignedAppList
    def __init__(self, signed: _Optional[_Union[SignedAppList, _Mapping]] = ...) -> None: ...

class PrepareAppListRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PrepareAppListResponse(_message.Message):
    __slots__ = ("list", "changed", "left_out", "published")
    LIST_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_FIELD_NUMBER: _ClassVar[int]
    list: bytes
    changed: bool
    left_out: _containers.RepeatedCompositeFieldContainer[LeftOutApp]
    published: bytes
    def __init__(self, list: _Optional[bytes] = ..., changed: _Optional[bool] = ..., left_out: _Optional[_Iterable[_Union[LeftOutApp, _Mapping]]] = ..., published: _Optional[bytes] = ...) -> None: ...

class LeftOutApp(_message.Message):
    __slots__ = ("id", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    reason: str
    def __init__(self, id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class PublishAppListRequest(_message.Message):
    __slots__ = ("signed",)
    SIGNED_FIELD_NUMBER: _ClassVar[int]
    signed: SignedAppList
    def __init__(self, signed: _Optional[_Union[SignedAppList, _Mapping]] = ...) -> None: ...

class PublishAppListResponse(_message.Message):
    __slots__ = ("sequence", "apps")
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    sequence: int
    apps: int
    def __init__(self, sequence: _Optional[int] = ..., apps: _Optional[int] = ...) -> None: ...

class WithdrawAppRequest(_message.Message):
    __slots__ = ("id", "reason", "restore")
    ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    RESTORE_FIELD_NUMBER: _ClassVar[int]
    id: str
    reason: str
    restore: bool
    def __init__(self, id: _Optional[str] = ..., reason: _Optional[str] = ..., restore: _Optional[bool] = ...) -> None: ...

class WithdrawAppResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
