from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class HostedSpeechFeature(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    HOSTED_SPEECH_FEATURE_UNSPECIFIED: _ClassVar[HostedSpeechFeature]
    HOSTED_SPEECH_FEATURE_TRANSCRIPTION: _ClassVar[HostedSpeechFeature]
    HOSTED_SPEECH_FEATURE_PRESET_SYNTHESIS: _ClassVar[HostedSpeechFeature]
HOSTED_SPEECH_FEATURE_UNSPECIFIED: HostedSpeechFeature
HOSTED_SPEECH_FEATURE_TRANSCRIPTION: HostedSpeechFeature
HOSTED_SPEECH_FEATURE_PRESET_SYNTHESIS: HostedSpeechFeature

class CancelBatchRequest(_message.Message):
    __slots__ = ("feature", "operation_id")
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    feature: HostedSpeechFeature
    operation_id: str
    def __init__(self, feature: _Optional[_Union[HostedSpeechFeature, str]] = ..., operation_id: _Optional[str] = ...) -> None: ...

class CancelBatchResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetOptionsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetOptionsResponse(_message.Message):
    __slots__ = ("transcription_available", "preset_voice_ids")
    TRANSCRIPTION_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    PRESET_VOICE_IDS_FIELD_NUMBER: _ClassVar[int]
    transcription_available: bool
    preset_voice_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, transcription_available: _Optional[bool] = ..., preset_voice_ids: _Optional[_Iterable[str]] = ...) -> None: ...
