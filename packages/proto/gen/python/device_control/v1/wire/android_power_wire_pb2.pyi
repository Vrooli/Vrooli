from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class AndroidPowerDump(_message.Message):
    __slots__ = ("wakefulness", "is_wakefulness_changing", "is_interactive", "is_display_ready")
    WAKEFULNESS_FIELD_NUMBER: _ClassVar[int]
    IS_WAKEFULNESS_CHANGING_FIELD_NUMBER: _ClassVar[int]
    IS_INTERACTIVE_FIELD_NUMBER: _ClassVar[int]
    IS_DISPLAY_READY_FIELD_NUMBER: _ClassVar[int]
    wakefulness: int
    is_wakefulness_changing: int
    is_interactive: int
    is_display_ready: int
    def __init__(self, wakefulness: _Optional[int] = ..., is_wakefulness_changing: _Optional[int] = ..., is_interactive: _Optional[int] = ..., is_display_ready: _Optional[int] = ...) -> None: ...
