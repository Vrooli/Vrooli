from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AppReleasePlan(_message.Message):
    __slots__ = ("digest", "sentences", "blocked")
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    SENTENCES_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    digest: str
    sentences: _containers.RepeatedScalarFieldContainer[str]
    blocked: str
    def __init__(self, digest: _Optional[str] = ..., sentences: _Optional[_Iterable[str]] = ..., blocked: _Optional[str] = ...) -> None: ...

class PlanAppRequest(_message.Message):
    __slots__ = ("target", "stage_dir")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    STAGE_DIR_FIELD_NUMBER: _ClassVar[int]
    target: str
    stage_dir: str
    def __init__(self, target: _Optional[str] = ..., stage_dir: _Optional[str] = ...) -> None: ...

class PlanAppResponse(_message.Message):
    __slots__ = ("plan", "app_id", "release", "address")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    plan: AppReleasePlan
    app_id: str
    release: str
    address: str
    def __init__(self, plan: _Optional[_Union[AppReleasePlan, _Mapping]] = ..., app_id: _Optional[str] = ..., release: _Optional[str] = ..., address: _Optional[str] = ...) -> None: ...

class PublishAppRequest(_message.Message):
    __slots__ = ("target", "stage_dir", "plan_digest")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    STAGE_DIR_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    target: str
    stage_dir: str
    plan_digest: str
    def __init__(self, target: _Optional[str] = ..., stage_dir: _Optional[str] = ..., plan_digest: _Optional[str] = ...) -> None: ...

class PublishAppResponse(_message.Message):
    __slots__ = ("app_id", "release", "address")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    ADDRESS_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    release: str
    address: str
    def __init__(self, app_id: _Optional[str] = ..., release: _Optional[str] = ..., address: _Optional[str] = ...) -> None: ...

class PlanAppListRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class LeftOutApp(_message.Message):
    __slots__ = ("id", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    reason: str
    def __init__(self, id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class PlanAppListResponse(_message.Message):
    __slots__ = ("plan", "changed", "apps", "left_out", "single_change")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    SINGLE_CHANGE_FIELD_NUMBER: _ClassVar[int]
    plan: AppReleasePlan
    changed: bool
    apps: int
    left_out: _containers.RepeatedCompositeFieldContainer[LeftOutApp]
    single_change: AppListChange
    def __init__(self, plan: _Optional[_Union[AppReleasePlan, _Mapping]] = ..., changed: _Optional[bool] = ..., apps: _Optional[int] = ..., left_out: _Optional[_Iterable[_Union[LeftOutApp, _Mapping]]] = ..., single_change: _Optional[_Union[AppListChange, _Mapping]] = ...) -> None: ...

class AppListChange(_message.Message):
    __slots__ = ("app_id", "withdrawn", "packages")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    WITHDRAWN_FIELD_NUMBER: _ClassVar[int]
    PACKAGES_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    withdrawn: bool
    packages: _containers.RepeatedCompositeFieldContainer[AppListPackage]
    def __init__(self, app_id: _Optional[str] = ..., withdrawn: _Optional[bool] = ..., packages: _Optional[_Iterable[_Union[AppListPackage, _Mapping]]] = ...) -> None: ...

class AppListPackage(_message.Message):
    __slots__ = ("version", "sha256", "entry_url")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    ENTRY_URL_FIELD_NUMBER: _ClassVar[int]
    version: str
    sha256: str
    entry_url: str
    def __init__(self, version: _Optional[str] = ..., sha256: _Optional[str] = ..., entry_url: _Optional[str] = ...) -> None: ...

class PublishAppListRequest(_message.Message):
    __slots__ = ("target", "plan_digest")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    target: str
    plan_digest: str
    def __init__(self, target: _Optional[str] = ..., plan_digest: _Optional[str] = ...) -> None: ...

class PublishAppListResponse(_message.Message):
    __slots__ = ("sequence", "apps", "left_out")
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    sequence: int
    apps: int
    left_out: _containers.RepeatedCompositeFieldContainer[LeftOutApp]
    def __init__(self, sequence: _Optional[int] = ..., apps: _Optional[int] = ..., left_out: _Optional[_Iterable[_Union[LeftOutApp, _Mapping]]] = ...) -> None: ...
