from common.v1 import media_operations_pb2 as _media_operations_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from image_tools.v1.shared import generation_pb2 as _generation_pb2
from image_tools.v1.shared import reports_pb2 as _reports_pb2
from image_tools.v1.shared import results_pb2 as _results_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetOperationCatalogRequest(_message.Message):
    __slots__ = ("family",)
    FAMILY_FIELD_NUMBER: _ClassVar[int]
    family: str
    def __init__(self, family: _Optional[str] = ...) -> None: ...

class RunToolRequest(_message.Message):
    __slots__ = ("operation", "inputs", "settings", "operation_id", "ai")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    AI_FIELD_NUMBER: _ClassVar[int]
    operation: str
    inputs: _containers.ScalarMap[str, str]
    settings: _struct_pb2.Struct
    operation_id: str
    ai: _generation_pb2.AIParams
    def __init__(self, operation: _Optional[str] = ..., inputs: _Optional[_Mapping[str, str]] = ..., settings: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., operation_id: _Optional[str] = ..., ai: _Optional[_Union[_generation_pb2.AIParams, _Mapping]] = ...) -> None: ...

class RunToolResponse(_message.Message):
    __slots__ = ("result", "job", "analysis", "steps")
    RESULT_FIELD_NUMBER: _ClassVar[int]
    JOB_FIELD_NUMBER: _ClassVar[int]
    ANALYSIS_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    result: _results_pb2.RunOpResponse
    job: _generation_pb2.SubmitAIResponse
    analysis: _reports_pb2.AnalyzeResponse
    steps: ToolRun
    def __init__(self, result: _Optional[_Union[_results_pb2.RunOpResponse, _Mapping]] = ..., job: _Optional[_Union[_generation_pb2.SubmitAIResponse, _Mapping]] = ..., analysis: _Optional[_Union[_reports_pb2.AnalyzeResponse, _Mapping]] = ..., steps: _Optional[_Union[ToolRun, _Mapping]] = ...) -> None: ...

class GetToolRunRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class ToolRun(_message.Message):
    __slots__ = ("id", "revision", "status", "current_stage", "step_count", "final_result_ref", "error", "operation_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CURRENT_STAGE_FIELD_NUMBER: _ClassVar[int]
    STEP_COUNT_FIELD_NUMBER: _ClassVar[int]
    FINAL_RESULT_REF_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: str
    status: str
    current_stage: int
    step_count: int
    final_result_ref: str
    error: str
    operation_id: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[str] = ..., status: _Optional[str] = ..., current_stage: _Optional[int] = ..., step_count: _Optional[int] = ..., final_result_ref: _Optional[str] = ..., error: _Optional[str] = ..., operation_id: _Optional[str] = ...) -> None: ...
