from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AssessReleaseRequest(_message.Message):
    __slots__ = ("world_id", "revision", "target", "as_of")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    AS_OF_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    revision: int
    target: str
    as_of: str
    def __init__(self, world_id: _Optional[str] = ..., revision: _Optional[int] = ..., target: _Optional[str] = ..., as_of: _Optional[str] = ...) -> None: ...

class Reader(_message.Message):
    __slots__ = ("id", "owner", "operation", "revision", "joint")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    JOINT_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    operation: str
    revision: str
    joint: bool
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ..., operation: _Optional[str] = ..., revision: _Optional[str] = ..., joint: _Optional[bool] = ...) -> None: ...

class EvidenceScope(_message.Message):
    __slots__ = ("target", "producer", "operation", "readers")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    READERS_FIELD_NUMBER: _ClassVar[int]
    target: str
    producer: str
    operation: str
    readers: _containers.RepeatedCompositeFieldContainer[Reader]
    def __init__(self, target: _Optional[str] = ..., producer: _Optional[str] = ..., operation: _Optional[str] = ..., readers: _Optional[_Iterable[_Union[Reader, _Mapping]]] = ...) -> None: ...

class Observation(_message.Message):
    __slots__ = ("reader_id", "revision", "subject", "environment", "source", "known_at", "expires_at", "result", "detail", "scope")
    READER_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    KNOWN_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    reader_id: str
    revision: str
    subject: str
    environment: str
    source: str
    known_at: str
    expires_at: str
    result: str
    detail: str
    scope: EvidenceScope
    def __init__(self, reader_id: _Optional[str] = ..., revision: _Optional[str] = ..., subject: _Optional[str] = ..., environment: _Optional[str] = ..., source: _Optional[str] = ..., known_at: _Optional[str] = ..., expires_at: _Optional[str] = ..., result: _Optional[str] = ..., detail: _Optional[str] = ..., scope: _Optional[_Union[EvidenceScope, _Mapping]] = ...) -> None: ...

class ReaderResult(_message.Message):
    __slots__ = ("reader", "state", "considered", "excluded")
    READER_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CONSIDERED_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_FIELD_NUMBER: _ClassVar[int]
    reader: Reader
    state: str
    considered: _containers.RepeatedCompositeFieldContainer[Observation]
    excluded: _containers.RepeatedCompositeFieldContainer[Observation]
    def __init__(self, reader: _Optional[_Union[Reader, _Mapping]] = ..., state: _Optional[str] = ..., considered: _Optional[_Iterable[_Union[Observation, _Mapping]]] = ..., excluded: _Optional[_Iterable[_Union[Observation, _Mapping]]] = ...) -> None: ...

class AssessReleaseResponse(_message.Message):
    __slots__ = ("world_id", "revision", "target", "subject", "producer", "operation", "environment", "as_of", "coverage", "readers", "outcome", "next", "limitations", "receipt_sha256", "replay_json")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    AS_OF_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    READERS_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    NEXT_FIELD_NUMBER: _ClassVar[int]
    LIMITATIONS_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    REPLAY_JSON_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    revision: int
    target: str
    subject: str
    producer: str
    operation: str
    environment: str
    as_of: str
    coverage: str
    readers: _containers.RepeatedCompositeFieldContainer[ReaderResult]
    outcome: str
    next: str
    limitations: _containers.RepeatedScalarFieldContainer[str]
    receipt_sha256: str
    replay_json: str
    def __init__(self, world_id: _Optional[str] = ..., revision: _Optional[int] = ..., target: _Optional[str] = ..., subject: _Optional[str] = ..., producer: _Optional[str] = ..., operation: _Optional[str] = ..., environment: _Optional[str] = ..., as_of: _Optional[str] = ..., coverage: _Optional[str] = ..., readers: _Optional[_Iterable[_Union[ReaderResult, _Mapping]]] = ..., outcome: _Optional[str] = ..., next: _Optional[str] = ..., limitations: _Optional[_Iterable[str]] = ..., receipt_sha256: _Optional[str] = ..., replay_json: _Optional[str] = ...) -> None: ...
