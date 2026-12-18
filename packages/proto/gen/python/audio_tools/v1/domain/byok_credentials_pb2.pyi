from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class BYOKCredential(_message.Message):
    __slots__ = ("provider_id", "capability", "created_at")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    capability: str
    created_at: str
    def __init__(self, provider_id: _Optional[str] = ..., capability: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...
