from google.protobuf import wrappers_pb2 as _wrappers_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CheckRequest(_message.Message):
    __slots__ = ("package_id",)
    PACKAGE_ID_FIELD_NUMBER: _ClassVar[int]
    package_id: str
    def __init__(self, package_id: _Optional[str] = ...) -> None: ...

class CheckResponse(_message.Message):
    __slots__ = ("passed", "manifest_revision", "findings")
    PASSED_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_REVISION_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    passed: bool
    manifest_revision: str
    findings: _containers.RepeatedCompositeFieldContainer[Finding]
    def __init__(self, passed: _Optional[bool] = ..., manifest_revision: _Optional[str] = ..., findings: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ...) -> None: ...

class Finding(_message.Message):
    __slots__ = ("code", "message", "path")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    code: str
    message: str
    path: str
    def __init__(self, code: _Optional[str] = ..., message: _Optional[str] = ..., path: _Optional[str] = ...) -> None: ...

class GetHistoryRequest(_message.Message):
    __slots__ = ("package_id",)
    PACKAGE_ID_FIELD_NUMBER: _ClassVar[int]
    package_id: str
    def __init__(self, package_id: _Optional[str] = ...) -> None: ...

class GetHistoryResponse(_message.Message):
    __slots__ = ("package_id", "runs")
    PACKAGE_ID_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    package_id: str
    runs: _containers.RepeatedCompositeFieldContainer[ConformanceRun]
    def __init__(self, package_id: _Optional[str] = ..., runs: _Optional[_Iterable[_Union[ConformanceRun, _Mapping]]] = ...) -> None: ...

class ConformanceRun(_message.Message):
    __slots__ = ("id", "artifact_digest", "manifest_revision", "availability", "passed", "unavailable_reason", "created_at", "findings")
    ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_REVISION_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    PASSED_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    id: int
    artifact_digest: str
    manifest_revision: str
    availability: str
    passed: _wrappers_pb2.BoolValue
    unavailable_reason: str
    created_at: str
    findings: _containers.RepeatedCompositeFieldContainer[Finding]
    def __init__(self, id: _Optional[int] = ..., artifact_digest: _Optional[str] = ..., manifest_revision: _Optional[str] = ..., availability: _Optional[str] = ..., passed: _Optional[_Union[_wrappers_pb2.BoolValue, _Mapping]] = ..., unavailable_reason: _Optional[str] = ..., created_at: _Optional[str] = ..., findings: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ...) -> None: ...
