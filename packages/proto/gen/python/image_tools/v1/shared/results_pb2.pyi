from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class OpResult(_message.Message):
    __slots__ = ("ref", "format", "mime", "width", "height", "size_bytes", "resolved_params")
    class ResolvedParamsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: float
        def __init__(self, key: _Optional[str] = ..., value: _Optional[float] = ...) -> None: ...
    REF_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    MIME_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_PARAMS_FIELD_NUMBER: _ClassVar[int]
    ref: str
    format: str
    mime: str
    width: int
    height: int
    size_bytes: int
    resolved_params: _containers.ScalarMap[str, float]
    def __init__(self, ref: _Optional[str] = ..., format: _Optional[str] = ..., mime: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., size_bytes: _Optional[int] = ..., resolved_params: _Optional[_Mapping[str, float]] = ...) -> None: ...

class RunOpResponse(_message.Message):
    __slots__ = ("job_id", "result")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    result: OpResult
    def __init__(self, job_id: _Optional[str] = ..., result: _Optional[_Union[OpResult, _Mapping]] = ...) -> None: ...
