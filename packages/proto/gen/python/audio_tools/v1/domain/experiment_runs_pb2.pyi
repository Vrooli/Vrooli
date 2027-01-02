from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class ExperimentRun(_message.Message):
    __slots__ = ("id", "experiment_id", "strategy", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENT_ID_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    experiment_id: str
    strategy: str
    created_at: str
    def __init__(self, id: _Optional[str] = ..., experiment_id: _Optional[str] = ..., strategy: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...
