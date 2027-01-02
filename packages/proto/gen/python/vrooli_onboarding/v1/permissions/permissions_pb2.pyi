import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PermissionTarget(_message.Message):
    __slots__ = ("machine_id", "node_id", "enrollment_generation")
    MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    machine_id: str
    node_id: str
    enrollment_generation: int
    def __init__(self, machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ...) -> None: ...

class PermissionDescriptor(_message.Message):
    __slots__ = ("version", "id", "owner", "principal_kind", "principal_id", "scope", "subject_kind", "subject_id", "target_bound", "target", "source", "schema_version", "can_read", "can_write", "sensitivity")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_KIND_FIELD_NUMBER: _ClassVar[int]
    PRINCIPAL_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_BOUND_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    CAN_READ_FIELD_NUMBER: _ClassVar[int]
    CAN_WRITE_FIELD_NUMBER: _ClassVar[int]
    SENSITIVITY_FIELD_NUMBER: _ClassVar[int]
    version: str
    id: str
    owner: str
    principal_kind: str
    principal_id: str
    scope: str
    subject_kind: str
    subject_id: str
    target_bound: bool
    target: PermissionTarget
    source: str
    schema_version: str
    can_read: bool
    can_write: bool
    sensitivity: str
    def __init__(self, version: _Optional[str] = ..., id: _Optional[str] = ..., owner: _Optional[str] = ..., principal_kind: _Optional[str] = ..., principal_id: _Optional[str] = ..., scope: _Optional[str] = ..., subject_kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., target_bound: _Optional[bool] = ..., target: _Optional[_Union[PermissionTarget, _Mapping]] = ..., source: _Optional[str] = ..., schema_version: _Optional[str] = ..., can_read: _Optional[bool] = ..., can_write: _Optional[bool] = ..., sensitivity: _Optional[str] = ...) -> None: ...

class ListPermissionsRequest(_message.Message):
    __slots__ = ("target", "owner")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    target: PermissionTarget
    owner: str
    def __init__(self, target: _Optional[_Union[PermissionTarget, _Mapping]] = ..., owner: _Optional[str] = ...) -> None: ...

class ListPermissionsResponse(_message.Message):
    __slots__ = ("permissions",)
    PERMISSIONS_FIELD_NUMBER: _ClassVar[int]
    permissions: _containers.RepeatedCompositeFieldContainer[PermissionDescriptor]
    def __init__(self, permissions: _Optional[_Iterable[_Union[PermissionDescriptor, _Mapping]]] = ...) -> None: ...

class ReadPermissionRequest(_message.Message):
    __slots__ = ("permission_id", "owner", "target")
    PERMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    permission_id: str
    owner: str
    target: PermissionTarget
    def __init__(self, permission_id: _Optional[str] = ..., owner: _Optional[str] = ..., target: _Optional[_Union[PermissionTarget, _Mapping]] = ...) -> None: ...

class ReadPermissionResponse(_message.Message):
    __slots__ = ("permission_id", "owner", "target", "revision", "value_json", "value_digest", "observed_at")
    PERMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    VALUE_JSON_FIELD_NUMBER: _ClassVar[int]
    VALUE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    permission_id: str
    owner: str
    target: PermissionTarget
    revision: str
    value_json: bytes
    value_digest: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, permission_id: _Optional[str] = ..., owner: _Optional[str] = ..., target: _Optional[_Union[PermissionTarget, _Mapping]] = ..., revision: _Optional[str] = ..., value_json: _Optional[bytes] = ..., value_digest: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class WritePermissionRequest(_message.Message):
    __slots__ = ("permission_id", "owner", "target", "expected_revision", "idempotency_key", "value_json")
    PERMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_JSON_FIELD_NUMBER: _ClassVar[int]
    permission_id: str
    owner: str
    target: PermissionTarget
    expected_revision: str
    idempotency_key: str
    value_json: bytes
    def __init__(self, permission_id: _Optional[str] = ..., owner: _Optional[str] = ..., target: _Optional[_Union[PermissionTarget, _Mapping]] = ..., expected_revision: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., value_json: _Optional[bytes] = ...) -> None: ...

class WritePermissionResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: PermissionReceipt
    def __init__(self, receipt: _Optional[_Union[PermissionReceipt, _Mapping]] = ...) -> None: ...

class PermissionReceipt(_message.Message):
    __slots__ = ("id", "permission_id", "owner", "actor_id", "target", "expected_revision", "result_revision", "idempotency_key", "request_digest", "decision_ref", "outcome", "at", "owner_state")
    ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    ACTOR_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    RESULT_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    REQUEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_REF_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    OWNER_STATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    permission_id: str
    owner: str
    actor_id: str
    target: PermissionTarget
    expected_revision: str
    result_revision: str
    idempotency_key: str
    request_digest: str
    decision_ref: str
    outcome: str
    at: _timestamp_pb2.Timestamp
    owner_state: str
    def __init__(self, id: _Optional[str] = ..., permission_id: _Optional[str] = ..., owner: _Optional[str] = ..., actor_id: _Optional[str] = ..., target: _Optional[_Union[PermissionTarget, _Mapping]] = ..., expected_revision: _Optional[str] = ..., result_revision: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., request_digest: _Optional[str] = ..., decision_ref: _Optional[str] = ..., outcome: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., owner_state: _Optional[str] = ...) -> None: ...
