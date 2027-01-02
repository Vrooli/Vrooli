from image_tools.v1.models import models_pb2 as _models_pb2
from image_tools.v1.shared import generation_pb2 as _generation_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AIOperationInfo(_message.Message):
    __slots__ = ("name", "category", "summary", "requires_image", "requires_mask", "prompt_driven", "default_model_id", "default_verdict", "default_unavailable", "requires_reference")
    NAME_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_IMAGE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_MASK_FIELD_NUMBER: _ClassVar[int]
    PROMPT_DRIVEN_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_VERDICT_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    name: str
    category: str
    summary: str
    requires_image: bool
    requires_mask: bool
    prompt_driven: bool
    default_model_id: str
    default_verdict: _models_pb2.Verdict
    default_unavailable: str
    requires_reference: bool
    def __init__(self, name: _Optional[str] = ..., category: _Optional[str] = ..., summary: _Optional[str] = ..., requires_image: _Optional[bool] = ..., requires_mask: _Optional[bool] = ..., prompt_driven: _Optional[bool] = ..., default_model_id: _Optional[str] = ..., default_verdict: _Optional[_Union[_models_pb2.Verdict, _Mapping]] = ..., default_unavailable: _Optional[str] = ..., requires_reference: _Optional[bool] = ...) -> None: ...

class ListAIOperationsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAIOperationsResponse(_message.Message):
    __slots__ = ("operations",)
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    operations: _containers.RepeatedCompositeFieldContainer[AIOperationInfo]
    def __init__(self, operations: _Optional[_Iterable[_Union[AIOperationInfo, _Mapping]]] = ...) -> None: ...

class SubmitStoredAIRequest(_message.Message):
    __slots__ = ("operation", "params", "input_ref", "mask_ref", "operation_id", "reference_ref")
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    PARAMS_FIELD_NUMBER: _ClassVar[int]
    INPUT_REF_FIELD_NUMBER: _ClassVar[int]
    MASK_REF_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_REF_FIELD_NUMBER: _ClassVar[int]
    operation: str
    params: _generation_pb2.AIParams
    input_ref: str
    mask_ref: str
    operation_id: str
    reference_ref: str
    def __init__(self, operation: _Optional[str] = ..., params: _Optional[_Union[_generation_pb2.AIParams, _Mapping]] = ..., input_ref: _Optional[str] = ..., mask_ref: _Optional[str] = ..., operation_id: _Optional[str] = ..., reference_ref: _Optional[str] = ...) -> None: ...
