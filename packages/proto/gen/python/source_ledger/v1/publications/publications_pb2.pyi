import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from source_ledger.v1.shared import provenance_pb2 as _provenance_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PublicationState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PUBLICATION_STATE_UNSPECIFIED: _ClassVar[PublicationState]
    PUBLICATION_STATE_AVAILABLE: _ClassVar[PublicationState]
    PUBLICATION_STATE_WITHDRAWN: _ClassVar[PublicationState]
    PUBLICATION_STATE_UNAVAILABLE: _ClassVar[PublicationState]
PUBLICATION_STATE_UNSPECIFIED: PublicationState
PUBLICATION_STATE_AVAILABLE: PublicationState
PUBLICATION_STATE_WITHDRAWN: PublicationState
PUBLICATION_STATE_UNAVAILABLE: PublicationState

class PublishRequest(_message.Message):
    __slots__ = ("scope", "entry_id", "publication_id", "expected_revision", "request_key", "expected_body_sha256", "reuse_terms", "rights_basis", "include_source_reference")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    REUSE_TERMS_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_BASIS_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_SOURCE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    scope: str
    entry_id: str
    publication_id: str
    expected_revision: int
    request_key: str
    expected_body_sha256: str
    reuse_terms: str
    rights_basis: str
    include_source_reference: bool
    def __init__(self, scope: _Optional[str] = ..., entry_id: _Optional[str] = ..., publication_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., request_key: _Optional[str] = ..., expected_body_sha256: _Optional[str] = ..., reuse_terms: _Optional[str] = ..., rights_basis: _Optional[str] = ..., include_source_reference: _Optional[bool] = ...) -> None: ...

class PublishResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: PublicationReceipt
    def __init__(self, receipt: _Optional[_Union[PublicationReceipt, _Mapping]] = ...) -> None: ...

class GetCurrentRequest(_message.Message):
    __slots__ = ("publication_id",)
    PUBLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    publication_id: str
    def __init__(self, publication_id: _Optional[str] = ...) -> None: ...

class GetCurrentResponse(_message.Message):
    __slots__ = ("receipt", "artifact")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    receipt: PublicationReceipt
    artifact: PublishedArtifact
    def __init__(self, receipt: _Optional[_Union[PublicationReceipt, _Mapping]] = ..., artifact: _Optional[_Union[PublishedArtifact, _Mapping]] = ...) -> None: ...

class WithdrawRequest(_message.Message):
    __slots__ = ("scope", "publication_id", "expected_revision", "request_key", "reason")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    scope: str
    publication_id: str
    expected_revision: int
    request_key: str
    reason: str
    def __init__(self, scope: _Optional[str] = ..., publication_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., request_key: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class WithdrawResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: PublicationReceipt
    def __init__(self, receipt: _Optional[_Union[PublicationReceipt, _Mapping]] = ...) -> None: ...

class PublicationReceipt(_message.Message):
    __slots__ = ("publication_id", "revision", "artifact_version", "state", "changed_at")
    PUBLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CHANGED_AT_FIELD_NUMBER: _ClassVar[int]
    publication_id: str
    revision: int
    artifact_version: int
    state: PublicationState
    changed_at: _timestamp_pb2.Timestamp
    def __init__(self, publication_id: _Optional[str] = ..., revision: _Optional[int] = ..., artifact_version: _Optional[int] = ..., state: _Optional[_Union[PublicationState, str]] = ..., changed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class PublishedArtifact(_message.Message):
    __slots__ = ("body", "body_sha256", "reuse_terms", "rights_basis", "publisher", "source")
    BODY_FIELD_NUMBER: _ClassVar[int]
    BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    REUSE_TERMS_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_BASIS_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    body: str
    body_sha256: str
    reuse_terms: str
    rights_basis: str
    publisher: _provenance_pb2.Submitter
    source: _provenance_pb2.SourceReference
    def __init__(self, body: _Optional[str] = ..., body_sha256: _Optional[str] = ..., reuse_terms: _Optional[str] = ..., rights_basis: _Optional[str] = ..., publisher: _Optional[_Union[_provenance_pb2.Submitter, _Mapping]] = ..., source: _Optional[_Union[_provenance_pb2.SourceReference, _Mapping]] = ...) -> None: ...
