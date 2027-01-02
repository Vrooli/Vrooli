import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CredentialGrant(_message.Message):
    __slots__ = ("id", "node_id", "logical_id", "field", "retention", "generation", "acked_generation", "granted_at", "revoked_at", "receipt_at", "receipt_accepted", "receipt_reason", "purge_state", "purge_receipt_at", "purge_receipt_accepted", "purge_receipt_reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    ACKED_GENERATION_FIELD_NUMBER: _ClassVar[int]
    GRANTED_AT_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_AT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_REASON_FIELD_NUMBER: _ClassVar[int]
    PURGE_STATE_FIELD_NUMBER: _ClassVar[int]
    PURGE_RECEIPT_AT_FIELD_NUMBER: _ClassVar[int]
    PURGE_RECEIPT_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    PURGE_RECEIPT_REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    logical_id: str
    field: str
    retention: str
    generation: int
    acked_generation: int
    granted_at: _timestamp_pb2.Timestamp
    revoked_at: _timestamp_pb2.Timestamp
    receipt_at: _timestamp_pb2.Timestamp
    receipt_accepted: bool
    receipt_reason: str
    purge_state: str
    purge_receipt_at: _timestamp_pb2.Timestamp
    purge_receipt_accepted: bool
    purge_receipt_reason: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., generation: _Optional[int] = ..., acked_generation: _Optional[int] = ..., granted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revoked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., receipt_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., receipt_accepted: _Optional[bool] = ..., receipt_reason: _Optional[str] = ..., purge_state: _Optional[str] = ..., purge_receipt_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., purge_receipt_accepted: _Optional[bool] = ..., purge_receipt_reason: _Optional[str] = ..., **kwargs) -> None: ...

class CreateGrantRequest(_message.Message):
    __slots__ = ("node_id", "logical_id", "field", "retention", "generation")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    logical_id: str
    field: str
    retention: str
    generation: int
    def __init__(self, node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., generation: _Optional[int] = ..., **kwargs) -> None: ...

class AnswerSecretRequest(_message.Message):
    __slots__ = ("node_id", "logical_id", "field", "retention", "value")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    logical_id: str
    field: str
    retention: str
    value: str
    def __init__(self, node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., value: _Optional[str] = ..., **kwargs) -> None: ...

class ListGrantsRequest(_message.Message):
    __slots__ = ("node_id",)
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    def __init__(self, node_id: _Optional[str] = ...) -> None: ...

class GetGrantRequest(_message.Message):
    __slots__ = ("node_id", "logical_id", "field")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    logical_id: str
    field: str
    def __init__(self, node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ...) -> None: ...

class ListGrantMetadataRequest(_message.Message):
    __slots__ = ("node_id", "enrollment_generation")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    enrollment_generation: int
    def __init__(self, node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ...) -> None: ...

class ListGrantMetadataResponse(_message.Message):
    __slots__ = ("node_id", "enrollment_generation", "grants")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    enrollment_generation: int
    grants: _containers.RepeatedCompositeFieldContainer[CredentialGrantMetadata]
    def __init__(self, node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., grants: _Optional[_Iterable[_Union[CredentialGrantMetadata, _Mapping]]] = ...) -> None: ...

class GetGrantMetadataRequest(_message.Message):
    __slots__ = ("id", "node_id", "enrollment_generation")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    enrollment_generation: int
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ...) -> None: ...

class CreateGrantWithReceiptRequest(_message.Message):
    __slots__ = ("node_id", "enrollment_generation", "logical_id", "field", "retention", "generation", "expected_revision", "request_id")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    enrollment_generation: int
    logical_id: str
    field: str
    retention: str
    generation: int
    expected_revision: int
    request_id: str
    def __init__(self, node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., generation: _Optional[int] = ..., expected_revision: _Optional[int] = ..., request_id: _Optional[str] = ..., **kwargs) -> None: ...

class RevokeGrantWithReceiptRequest(_message.Message):
    __slots__ = ("id", "node_id", "enrollment_generation", "expected_revision", "request_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    enrollment_generation: int
    expected_revision: int
    request_id: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., expected_revision: _Optional[int] = ..., request_id: _Optional[str] = ...) -> None: ...

class CredentialGrantMutationReceipt(_message.Message):
    __slots__ = ("id", "operation", "request_id", "actor_id", "target_node_id", "enrollment_generation", "subject", "expected_revision", "result_revision", "payload_digest", "outcome", "created_at", "grant", "delivery_state")
    ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    RESULT_REVISION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_DIGEST_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    GRANT_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_STATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    operation: str
    request_id: str
    actor_id: str
    target_node_id: str
    enrollment_generation: int
    subject: str
    expected_revision: int
    result_revision: int
    payload_digest: str
    outcome: str
    created_at: _timestamp_pb2.Timestamp
    grant: CredentialGrantMetadata
    delivery_state: str
    def __init__(self, id: _Optional[str] = ..., operation: _Optional[str] = ..., request_id: _Optional[str] = ..., actor_id: _Optional[str] = ..., target_node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., subject: _Optional[str] = ..., expected_revision: _Optional[int] = ..., result_revision: _Optional[int] = ..., payload_digest: _Optional[str] = ..., outcome: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., grant: _Optional[_Union[CredentialGrantMetadata, _Mapping]] = ..., delivery_state: _Optional[str] = ...) -> None: ...

class CredentialGrantMetadata(_message.Message):
    __slots__ = ("id", "node_id", "logical_id", "field", "retention", "generation", "acked_generation", "granted_at", "revoked_at", "receipt_at", "receipt_accepted", "purge_state", "purge_receipt_at", "purge_receipt_accepted", "version")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    ACKED_GENERATION_FIELD_NUMBER: _ClassVar[int]
    GRANTED_AT_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_AT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    PURGE_STATE_FIELD_NUMBER: _ClassVar[int]
    PURGE_RECEIPT_AT_FIELD_NUMBER: _ClassVar[int]
    PURGE_RECEIPT_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    logical_id: str
    field: str
    retention: str
    generation: int
    acked_generation: int
    granted_at: _timestamp_pb2.Timestamp
    revoked_at: _timestamp_pb2.Timestamp
    receipt_at: _timestamp_pb2.Timestamp
    receipt_accepted: bool
    purge_state: str
    purge_receipt_at: _timestamp_pb2.Timestamp
    purge_receipt_accepted: bool
    version: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., generation: _Optional[int] = ..., acked_generation: _Optional[int] = ..., granted_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revoked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., receipt_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., receipt_accepted: _Optional[bool] = ..., purge_state: _Optional[str] = ..., purge_receipt_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., purge_receipt_accepted: _Optional[bool] = ..., version: _Optional[str] = ..., **kwargs) -> None: ...

class ListGrantsResponse(_message.Message):
    __slots__ = ("grants",)
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    grants: _containers.RepeatedCompositeFieldContainer[CredentialGrant]
    def __init__(self, grants: _Optional[_Iterable[_Union[CredentialGrant, _Mapping]]] = ...) -> None: ...

class RevokeGrantRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class SyncNodeGrantsRequest(_message.Message):
    __slots__ = ("node_id",)
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    def __init__(self, node_id: _Optional[str] = ...) -> None: ...

class RotateAddressRequest(_message.Message):
    __slots__ = ("logical_id", "field")
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    logical_id: str
    field: str
    def __init__(self, logical_id: _Optional[str] = ..., field: _Optional[str] = ...) -> None: ...

class RotationResponse(_message.Message):
    __slots__ = ("logical_id", "field", "generation", "grants", "rotation_scope")
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    ROTATION_SCOPE_FIELD_NUMBER: _ClassVar[int]
    logical_id: str
    field: str
    generation: int
    grants: _containers.RepeatedCompositeFieldContainer[CredentialGrant]
    rotation_scope: str
    def __init__(self, logical_id: _Optional[str] = ..., field: _Optional[str] = ..., generation: _Optional[int] = ..., grants: _Optional[_Iterable[_Union[CredentialGrant, _Mapping]]] = ..., rotation_scope: _Optional[str] = ...) -> None: ...
