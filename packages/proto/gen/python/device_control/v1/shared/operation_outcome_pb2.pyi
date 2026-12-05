from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class OperationOutcome(_message.Message):
    __slots__ = ("action", "dispatch_status", "observation_status", "observation_source", "observed_state", "postcondition_status", "causality_status")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    DISPATCH_STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_SOURCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_STATE_FIELD_NUMBER: _ClassVar[int]
    POSTCONDITION_STATUS_FIELD_NUMBER: _ClassVar[int]
    CAUSALITY_STATUS_FIELD_NUMBER: _ClassVar[int]
    action: str
    dispatch_status: str
    observation_status: str
    observation_source: str
    observed_state: str
    postcondition_status: str
    causality_status: str
    def __init__(self, action: _Optional[str] = ..., dispatch_status: _Optional[str] = ..., observation_status: _Optional[str] = ..., observation_source: _Optional[str] = ..., observed_state: _Optional[str] = ..., postcondition_status: _Optional[str] = ..., causality_status: _Optional[str] = ...) -> None: ...
