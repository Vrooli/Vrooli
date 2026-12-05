import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class BeginRecordingUploadRequest(_message.Message):
    __slots__ = ("request_key", "total_bytes", "sha256")
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    request_key: str
    total_bytes: int
    sha256: bytes
    def __init__(self, request_key: _Optional[str] = ..., total_bytes: _Optional[int] = ..., sha256: _Optional[bytes] = ...) -> None: ...

class GetRecordingUploadRequest(_message.Message):
    __slots__ = ("upload_id",)
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    upload_id: str
    def __init__(self, upload_id: _Optional[str] = ...) -> None: ...

class AppendRecordingUploadChunkRequest(_message.Message):
    __slots__ = ("upload_id", "sequence", "data", "sha256")
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    upload_id: str
    sequence: int
    data: bytes
    sha256: bytes
    def __init__(self, upload_id: _Optional[str] = ..., sequence: _Optional[int] = ..., data: _Optional[bytes] = ..., sha256: _Optional[bytes] = ...) -> None: ...

class SealRecordingUploadRequest(_message.Message):
    __slots__ = ("upload_id",)
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    upload_id: str
    def __init__(self, upload_id: _Optional[str] = ...) -> None: ...

class DeleteRecordingUploadRequest(_message.Message):
    __slots__ = ("upload_id",)
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    upload_id: str
    def __init__(self, upload_id: _Optional[str] = ...) -> None: ...

class DeleteRecordingUploadResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RecordingUpload(_message.Message):
    __slots__ = ("upload_id", "total_bytes", "received_bytes", "next_sequence", "sealed", "expires_at", "sha256", "consumed")
    UPLOAD_ID_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_BYTES_FIELD_NUMBER: _ClassVar[int]
    NEXT_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    SEALED_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    CONSUMED_FIELD_NUMBER: _ClassVar[int]
    upload_id: str
    total_bytes: int
    received_bytes: int
    next_sequence: int
    sealed: bool
    expires_at: _timestamp_pb2.Timestamp
    sha256: bytes
    consumed: bool
    def __init__(self, upload_id: _Optional[str] = ..., total_bytes: _Optional[int] = ..., received_bytes: _Optional[int] = ..., next_sequence: _Optional[int] = ..., sealed: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., sha256: _Optional[bytes] = ..., consumed: _Optional[bool] = ...) -> None: ...
