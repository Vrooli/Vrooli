import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class TrustState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TRUST_STATE_UNSPECIFIED: _ClassVar[TrustState]
    TRUST_STATE_UNREVIEWED: _ClassVar[TrustState]
    TRUST_STATE_ACCEPTED: _ClassVar[TrustState]
    TRUST_STATE_DISPUTED: _ClassVar[TrustState]
    TRUST_STATE_QUARANTINED: _ClassVar[TrustState]
TRUST_STATE_UNSPECIFIED: TrustState
TRUST_STATE_UNREVIEWED: TrustState
TRUST_STATE_ACCEPTED: TrustState
TRUST_STATE_DISPUTED: TrustState
TRUST_STATE_QUARANTINED: TrustState

class SourceReference(_message.Message):
    __slots__ = ("source_id", "author", "artifact_uri", "artifact_version", "evidence_chain_id", "artifact_sha256")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_URI_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_CHAIN_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_SHA256_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    author: str
    artifact_uri: str
    artifact_version: str
    evidence_chain_id: str
    artifact_sha256: str
    def __init__(self, source_id: _Optional[str] = ..., author: _Optional[str] = ..., artifact_uri: _Optional[str] = ..., artifact_version: _Optional[str] = ..., evidence_chain_id: _Optional[str] = ..., artifact_sha256: _Optional[str] = ...) -> None: ...

class TrustTarget(_message.Message):
    __slots__ = ("source_id", "artifact", "evidence_chain_id", "entry_id")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_CHAIN_ID_FIELD_NUMBER: _ClassVar[int]
    ENTRY_ID_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    artifact: ArtifactTarget
    evidence_chain_id: str
    entry_id: str
    def __init__(self, source_id: _Optional[str] = ..., artifact: _Optional[_Union[ArtifactTarget, _Mapping]] = ..., evidence_chain_id: _Optional[str] = ..., entry_id: _Optional[str] = ...) -> None: ...

class ArtifactTarget(_message.Message):
    __slots__ = ("uri", "version")
    URI_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    uri: str
    version: str
    def __init__(self, uri: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class TrustDecision(_message.Message):
    __slots__ = ("target", "state", "reason", "reviewer_id", "recorded_at", "revision")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_ID_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    target: TrustTarget
    state: TrustState
    reason: str
    reviewer_id: str
    recorded_at: _timestamp_pb2.Timestamp
    revision: int
    def __init__(self, target: _Optional[_Union[TrustTarget, _Mapping]] = ..., state: _Optional[_Union[TrustState, str]] = ..., reason: _Optional[str] = ..., reviewer_id: _Optional[str] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revision: _Optional[int] = ...) -> None: ...

class Submitter(_message.Message):
    __slots__ = ("principal_id", "subject", "actor_kind", "identity_source", "issuer", "realm")
    PRINCIPAL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    ACTOR_KIND_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_SOURCE_FIELD_NUMBER: _ClassVar[int]
    ISSUER_FIELD_NUMBER: _ClassVar[int]
    REALM_FIELD_NUMBER: _ClassVar[int]
    principal_id: str
    subject: str
    actor_kind: str
    identity_source: str
    issuer: str
    realm: str
    def __init__(self, principal_id: _Optional[str] = ..., subject: _Optional[str] = ..., actor_kind: _Optional[str] = ..., identity_source: _Optional[str] = ..., issuer: _Optional[str] = ..., realm: _Optional[str] = ...) -> None: ...
