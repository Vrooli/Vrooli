from buf.validate import validate_pb2 as _validate_pb2
from swarm_manager.v1.domain import backlog_pb2 as _backlog_pb2
from swarm_manager.v1.domain import execution_pb2 as _execution_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListExecutionsRequest(_message.Message):
    __slots__ = ("limit", "offset")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    limit: int
    offset: int
    def __init__(self, limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListExecutionsResponse(_message.Message):
    __slots__ = ("items", "total_count", "limit", "offset", "has_more", "observed_at")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[_execution_pb2.ExecutionRecord]
    total_count: int
    limit: int
    offset: int
    has_more: bool
    observed_at: str
    def __init__(self, items: _Optional[_Iterable[_Union[_execution_pb2.ExecutionRecord, _Mapping]]] = ..., total_count: _Optional[int] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ..., has_more: _Optional[bool] = ..., observed_at: _Optional[str] = ...) -> None: ...

class ListExecutionResponse(_message.Message):
    __slots__ = ("items",)
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[_execution_pb2.ExecutionRecord]
    def __init__(self, items: _Optional[_Iterable[_Union[_execution_pb2.ExecutionRecord, _Mapping]]] = ...) -> None: ...

class ExecutionResponse(_message.Message):
    __slots__ = ("execution",)
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    execution: _execution_pb2.ExecutionRecord
    def __init__(self, execution: _Optional[_Union[_execution_pb2.ExecutionRecord, _Mapping]] = ...) -> None: ...

class ExecutionPolicyResponse(_message.Message):
    __slots__ = ("policy",)
    POLICY_FIELD_NUMBER: _ClassVar[int]
    policy: _execution_pb2.ExecutionPolicy
    def __init__(self, policy: _Optional[_Union[_execution_pb2.ExecutionPolicy, _Mapping]] = ...) -> None: ...

class CreateExecutionRequest(_message.Message):
    __slots__ = ("backlog_kind", "backlog_name", "mode", "started_by", "operation", "execution_mode", "max_slices", "execution_preferences", "operator_note")
    BACKLOG_KIND_FIELD_NUMBER: _ClassVar[int]
    BACKLOG_NAME_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    STARTED_BY_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_MODE_FIELD_NUMBER: _ClassVar[int]
    MAX_SLICES_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_NOTE_FIELD_NUMBER: _ClassVar[int]
    backlog_kind: str
    backlog_name: str
    mode: str
    started_by: str
    operation: str
    execution_mode: str
    max_slices: int
    execution_preferences: _backlog_pb2.ExecutionPreferences
    operator_note: str
    def __init__(self, backlog_kind: _Optional[str] = ..., backlog_name: _Optional[str] = ..., mode: _Optional[str] = ..., started_by: _Optional[str] = ..., operation: _Optional[str] = ..., execution_mode: _Optional[str] = ..., max_slices: _Optional[int] = ..., execution_preferences: _Optional[_Union[_backlog_pb2.ExecutionPreferences, _Mapping]] = ..., operator_note: _Optional[str] = ...) -> None: ...

class FollowUpExecutionRequest(_message.Message):
    __slots__ = ("execution_id", "follow_up_type", "context", "run_mode")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    FOLLOW_UP_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_FIELD_NUMBER: _ClassVar[int]
    RUN_MODE_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    follow_up_type: str
    context: str
    run_mode: str
    def __init__(self, execution_id: _Optional[str] = ..., follow_up_type: _Optional[str] = ..., context: _Optional[str] = ..., run_mode: _Optional[str] = ...) -> None: ...
