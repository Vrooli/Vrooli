from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional

DESCRIPTOR: _descriptor.FileDescriptor

class GetAudioToolsEndpointRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetAudioToolsEndpointResponse(_message.Message):
    __slots__ = ("available", "base_url", "ws_base_url", "unavailable_reason", "feature_status", "feature_reason")
    class FeatureStatusEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class FeatureReasonEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    BASE_URL_FIELD_NUMBER: _ClassVar[int]
    WS_BASE_URL_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    FEATURE_STATUS_FIELD_NUMBER: _ClassVar[int]
    FEATURE_REASON_FIELD_NUMBER: _ClassVar[int]
    available: bool
    base_url: str
    ws_base_url: str
    unavailable_reason: str
    feature_status: _containers.ScalarMap[str, str]
    feature_reason: _containers.ScalarMap[str, str]
    def __init__(self, available: _Optional[bool] = ..., base_url: _Optional[str] = ..., ws_base_url: _Optional[str] = ..., unavailable_reason: _Optional[str] = ..., feature_status: _Optional[_Mapping[str, str]] = ..., feature_reason: _Optional[_Mapping[str, str]] = ...) -> None: ...
