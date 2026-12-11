import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class IngestOwnedRequest(_message.Message):
    __slots__ = ("content", "source_name", "privacy_class", "grant_expires_at")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    GRANT_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    content: bytes
    source_name: str
    privacy_class: str
    grant_expires_at: _timestamp_pb2.Timestamp
    def __init__(self, content: _Optional[bytes] = ..., source_name: _Optional[str] = ..., privacy_class: _Optional[str] = ..., grant_expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class IngestOwnedResponse(_message.Message):
    __slots__ = ("document_id", "content_sha256", "media_type")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    content_sha256: str
    media_type: str
    def __init__(self, document_id: _Optional[str] = ..., content_sha256: _Optional[str] = ..., media_type: _Optional[str] = ...) -> None: ...

class ReadOriginalRequest(_message.Message):
    __slots__ = ("document_id",)
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    def __init__(self, document_id: _Optional[str] = ...) -> None: ...

class ReadOriginalResponse(_message.Message):
    __slots__ = ("document_id", "content_sha256", "media_type", "content")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    content_sha256: str
    media_type: str
    content: bytes
    def __init__(self, document_id: _Optional[str] = ..., content_sha256: _Optional[str] = ..., media_type: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class DelegateReadRequest(_message.Message):
    __slots__ = ("document_id", "agent_run_id", "expires_at")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    agent_run_id: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, document_id: _Optional[str] = ..., agent_run_id: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DelegateReadResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RevokeReadRequest(_message.Message):
    __slots__ = ("document_id", "agent_run_id")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    agent_run_id: str
    def __init__(self, document_id: _Optional[str] = ..., agent_run_id: _Optional[str] = ...) -> None: ...

class RevokeReadResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
