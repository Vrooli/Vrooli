from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AnalysisOperationInfo(_message.Message):
    __slots__ = ("name", "summary", "model_backed", "default_model_id")
    NAME_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    MODEL_BACKED_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    name: str
    summary: str
    model_backed: bool
    default_model_id: str
    def __init__(self, name: _Optional[str] = ..., summary: _Optional[str] = ..., model_backed: _Optional[bool] = ..., default_model_id: _Optional[str] = ...) -> None: ...

class ListAnalysisOperationsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAnalysisOperationsResponse(_message.Message):
    __slots__ = ("operations",)
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    operations: _containers.RepeatedCompositeFieldContainer[AnalysisOperationInfo]
    def __init__(self, operations: _Optional[_Iterable[_Union[AnalysisOperationInfo, _Mapping]]] = ...) -> None: ...
