import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PrepareMirrorRequest(_message.Message):
    __slots__ = ("distribution_id", "repository_id", "destination_prefix")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PREFIX_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    repository_id: str
    destination_prefix: str
    def __init__(self, distribution_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., destination_prefix: _Optional[str] = ...) -> None: ...

class GetMirrorOperationRequest(_message.Message):
    __slots__ = ("operation_id",)
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    def __init__(self, operation_id: _Optional[str] = ...) -> None: ...

class ListMirrorOperationsRequest(_message.Message):
    __slots__ = ("distribution_id", "repository_id", "page_size", "page_token")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    repository_id: str
    page_size: int
    page_token: str
    def __init__(self, distribution_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., page_size: _Optional[int] = ..., page_token: _Optional[str] = ...) -> None: ...

class MirrorOperationSummary(_message.Message):
    __slots__ = ("operation_id", "state", "distribution_id", "repository_id", "destination_prefix", "artifact_digest", "error_category", "safe_error", "created_at", "updated_at", "source_target_kind", "source_target_id")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PREFIX_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ERROR_CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SAFE_ERROR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TARGET_KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    state: str
    distribution_id: str
    repository_id: str
    destination_prefix: str
    artifact_digest: str
    error_category: str
    safe_error: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    source_target_kind: str
    source_target_id: str
    def __init__(self, operation_id: _Optional[str] = ..., state: _Optional[str] = ..., distribution_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., destination_prefix: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., error_category: _Optional[str] = ..., safe_error: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source_target_kind: _Optional[str] = ..., source_target_id: _Optional[str] = ...) -> None: ...

class ListMirrorOperationsResponse(_message.Message):
    __slots__ = ("operations", "next_page_token")
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    operations: _containers.RepeatedCompositeFieldContainer[MirrorOperationSummary]
    next_page_token: str
    def __init__(self, operations: _Optional[_Iterable[_Union[MirrorOperationSummary, _Mapping]]] = ..., next_page_token: _Optional[str] = ...) -> None: ...

class ConfirmMirrorRequest(_message.Message):
    __slots__ = ("operation_id", "acknowledge_unresolved")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGE_UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    acknowledge_unresolved: bool
    def __init__(self, operation_id: _Optional[str] = ..., acknowledge_unresolved: _Optional[bool] = ...) -> None: ...

class ApplyMirrorRequest(_message.Message):
    __slots__ = ("operation_id", "intent_id")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    intent_id: str
    def __init__(self, operation_id: _Optional[str] = ..., intent_id: _Optional[str] = ...) -> None: ...

class MirrorIntent(_message.Message):
    __slots__ = ("intent_id", "operation_id", "expires_at", "single_use")
    INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    SINGLE_USE_FIELD_NUMBER: _ClassVar[int]
    intent_id: str
    operation_id: str
    expires_at: str
    single_use: bool
    def __init__(self, intent_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., expires_at: _Optional[str] = ..., single_use: _Optional[bool] = ...) -> None: ...

class MirrorFile(_message.Message):
    __slots__ = ("path", "change", "sha256", "mode", "size_bytes", "preimage_sha256", "preimage_mode")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    PREIMAGE_SHA256_FIELD_NUMBER: _ClassVar[int]
    PREIMAGE_MODE_FIELD_NUMBER: _ClassVar[int]
    path: str
    change: str
    sha256: str
    mode: int
    size_bytes: int
    preimage_sha256: str
    preimage_mode: int
    def __init__(self, path: _Optional[str] = ..., change: _Optional[str] = ..., sha256: _Optional[str] = ..., mode: _Optional[int] = ..., size_bytes: _Optional[int] = ..., preimage_sha256: _Optional[str] = ..., preimage_mode: _Optional[int] = ...) -> None: ...

class MirrorOperation(_message.Message):
    __slots__ = ("operation_id", "state", "distribution_id", "repository_id", "target_identity", "destination_prefix", "plan_digest", "files", "add_count", "identical_count", "conflict_count", "unresolved_obligations", "runtime_requirements", "artifact_digest", "manifest_digest", "applied_paths", "error_category", "safe_error", "created_at", "updated_at", "source_scenario", "source_digest", "closure_digest", "recipe_digest", "policy_digest", "artifact_id", "approval_digest", "source_target_kind", "source_target_id")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_IDENTITY_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PREFIX_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    ADD_COUNT_FIELD_NUMBER: _ClassVar[int]
    IDENTICAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    CONFLICT_COUNT_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_OBLIGATIONS_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    APPLIED_PATHS_FIELD_NUMBER: _ClassVar[int]
    ERROR_CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SAFE_ERROR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECIPE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_DIGEST_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TARGET_KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    state: str
    distribution_id: str
    repository_id: str
    target_identity: str
    destination_prefix: str
    plan_digest: str
    files: _containers.RepeatedCompositeFieldContainer[MirrorFile]
    add_count: int
    identical_count: int
    conflict_count: int
    unresolved_obligations: _containers.RepeatedScalarFieldContainer[str]
    runtime_requirements: _containers.RepeatedScalarFieldContainer[str]
    artifact_digest: str
    manifest_digest: str
    applied_paths: _containers.RepeatedScalarFieldContainer[str]
    error_category: str
    safe_error: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    source_scenario: str
    source_digest: str
    closure_digest: str
    recipe_digest: str
    policy_digest: str
    artifact_id: str
    approval_digest: str
    source_target_kind: str
    source_target_id: str
    def __init__(self, operation_id: _Optional[str] = ..., state: _Optional[str] = ..., distribution_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., target_identity: _Optional[str] = ..., destination_prefix: _Optional[str] = ..., plan_digest: _Optional[str] = ..., files: _Optional[_Iterable[_Union[MirrorFile, _Mapping]]] = ..., add_count: _Optional[int] = ..., identical_count: _Optional[int] = ..., conflict_count: _Optional[int] = ..., unresolved_obligations: _Optional[_Iterable[str]] = ..., runtime_requirements: _Optional[_Iterable[str]] = ..., artifact_digest: _Optional[str] = ..., manifest_digest: _Optional[str] = ..., applied_paths: _Optional[_Iterable[str]] = ..., error_category: _Optional[str] = ..., safe_error: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source_scenario: _Optional[str] = ..., source_digest: _Optional[str] = ..., closure_digest: _Optional[str] = ..., recipe_digest: _Optional[str] = ..., policy_digest: _Optional[str] = ..., artifact_id: _Optional[str] = ..., approval_digest: _Optional[str] = ..., source_target_kind: _Optional[str] = ..., source_target_id: _Optional[str] = ...) -> None: ...
