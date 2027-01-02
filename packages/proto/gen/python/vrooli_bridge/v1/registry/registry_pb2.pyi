import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_bridge.v1.shared import shared_pb2 as _shared_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class NodeKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NODE_KIND_UNSPECIFIED: _ClassVar[NodeKind]
    NODE_KIND_AGENT: _ClassVar[NodeKind]
    NODE_KIND_SSH: _ClassVar[NodeKind]
    NODE_KIND_ATTACHED: _ClassVar[NodeKind]
    NODE_KIND_CONTROL_PLANE: _ClassVar[NodeKind]

class NodeStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NODE_STATUS_UNSPECIFIED: _ClassVar[NodeStatus]
    NODE_STATUS_OFFLINE: _ClassVar[NodeStatus]
    NODE_STATUS_ONLINE: _ClassVar[NodeStatus]
    NODE_STATUS_NEEDS_UPDATE: _ClassVar[NodeStatus]
    NODE_STATUS_REVOKED: _ClassVar[NodeStatus]
NODE_KIND_UNSPECIFIED: NodeKind
NODE_KIND_AGENT: NodeKind
NODE_KIND_SSH: NodeKind
NODE_KIND_ATTACHED: NodeKind
NODE_KIND_CONTROL_PLANE: NodeKind
NODE_STATUS_UNSPECIFIED: NodeStatus
NODE_STATUS_OFFLINE: NodeStatus
NODE_STATUS_ONLINE: NodeStatus
NODE_STATUS_NEEDS_UPDATE: NodeStatus
NODE_STATUS_REVOKED: NodeStatus

class Node(_message.Message):
    __slots__ = ("id", "name", "os", "arch", "revision", "endpoint", "capabilities", "scopes", "status", "online", "created_at", "updated_at", "last_seen_at", "revoked_at", "registry_record_present", "heartbeat_fresh", "heartbeat_age_seconds", "channel_held", "protocol_compatible", "dispatchable", "kind", "machine_arch", "binary_arch", "capability_inventory", "capability_probed_at", "configuration_op_id", "configuration_state", "configuration_at", "configuration_unmet", "deployment_tier", "enrollment_generation", "owner_revision", "looks_like_node_id", "own_limit", "enrollment_key_digest")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ENDPOINT_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ONLINE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    REVOKED_AT_FIELD_NUMBER: _ClassVar[int]
    REGISTRY_RECORD_PRESENT_FIELD_NUMBER: _ClassVar[int]
    HEARTBEAT_FRESH_FIELD_NUMBER: _ClassVar[int]
    HEARTBEAT_AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_HELD_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_COMPATIBLE_FIELD_NUMBER: _ClassVar[int]
    DISPATCHABLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ARCH_FIELD_NUMBER: _ClassVar[int]
    BINARY_ARCH_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_INVENTORY_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_PROBED_AT_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_OP_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_STATE_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_AT_FIELD_NUMBER: _ClassVar[int]
    CONFIGURATION_UNMET_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_TIER_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    OWNER_REVISION_FIELD_NUMBER: _ClassVar[int]
    LOOKS_LIKE_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    OWN_LIMIT_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_KEY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    os: str
    arch: str
    revision: str
    endpoint: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    scopes: _containers.RepeatedScalarFieldContainer[str]
    status: NodeStatus
    online: bool
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    last_seen_at: _timestamp_pb2.Timestamp
    revoked_at: _timestamp_pb2.Timestamp
    registry_record_present: bool
    heartbeat_fresh: bool
    heartbeat_age_seconds: int
    channel_held: bool
    protocol_compatible: bool
    dispatchable: bool
    kind: NodeKind
    machine_arch: str
    binary_arch: str
    capability_inventory: _containers.RepeatedCompositeFieldContainer[_shared_pb2.CapabilityObservation]
    capability_probed_at: _timestamp_pb2.Timestamp
    configuration_op_id: str
    configuration_state: str
    configuration_at: _timestamp_pb2.Timestamp
    configuration_unmet: _containers.RepeatedScalarFieldContainer[str]
    deployment_tier: str
    enrollment_generation: int
    owner_revision: int
    looks_like_node_id: str
    own_limit: str
    enrollment_key_digest: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., os: _Optional[str] = ..., arch: _Optional[str] = ..., revision: _Optional[str] = ..., endpoint: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., scopes: _Optional[_Iterable[str]] = ..., status: _Optional[_Union[NodeStatus, str]] = ..., online: _Optional[bool] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_seen_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revoked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., registry_record_present: _Optional[bool] = ..., heartbeat_fresh: _Optional[bool] = ..., heartbeat_age_seconds: _Optional[int] = ..., channel_held: _Optional[bool] = ..., protocol_compatible: _Optional[bool] = ..., dispatchable: _Optional[bool] = ..., kind: _Optional[_Union[NodeKind, str]] = ..., machine_arch: _Optional[str] = ..., binary_arch: _Optional[str] = ..., capability_inventory: _Optional[_Iterable[_Union[_shared_pb2.CapabilityObservation, _Mapping]]] = ..., capability_probed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., configuration_op_id: _Optional[str] = ..., configuration_state: _Optional[str] = ..., configuration_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., configuration_unmet: _Optional[_Iterable[str]] = ..., deployment_tier: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., owner_revision: _Optional[int] = ..., looks_like_node_id: _Optional[str] = ..., own_limit: _Optional[str] = ..., enrollment_key_digest: _Optional[str] = ...) -> None: ...

class RegisterNodeRequest(_message.Message):
    __slots__ = ("name", "os", "arch", "endpoint", "capabilities", "scopes", "kind", "machine_arch", "binary_arch", "deployment_tier")
    NAME_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    ENDPOINT_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ARCH_FIELD_NUMBER: _ClassVar[int]
    BINARY_ARCH_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_TIER_FIELD_NUMBER: _ClassVar[int]
    name: str
    os: str
    arch: str
    endpoint: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    scopes: _containers.RepeatedScalarFieldContainer[str]
    kind: NodeKind
    machine_arch: str
    binary_arch: str
    deployment_tier: str
    def __init__(self, name: _Optional[str] = ..., os: _Optional[str] = ..., arch: _Optional[str] = ..., endpoint: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., scopes: _Optional[_Iterable[str]] = ..., kind: _Optional[_Union[NodeKind, str]] = ..., machine_arch: _Optional[str] = ..., binary_arch: _Optional[str] = ..., deployment_tier: _Optional[str] = ...) -> None: ...

class RegisterNodeResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class ListNodesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListNodesResponse(_message.Message):
    __slots__ = ("nodes",)
    NODES_FIELD_NUMBER: _ClassVar[int]
    nodes: _containers.RepeatedCompositeFieldContainer[Node]
    def __init__(self, nodes: _Optional[_Iterable[_Union[Node, _Mapping]]] = ...) -> None: ...

class GetNodeRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetNodeResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class UpdateNodeRequest(_message.Message):
    __slots__ = ("id", "name", "endpoint", "capabilities", "scopes", "revision", "kind", "deployment_tier", "expected_revision", "request_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ENDPOINT_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_TIER_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    endpoint: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    scopes: _containers.RepeatedScalarFieldContainer[str]
    revision: str
    kind: NodeKind
    deployment_tier: str
    expected_revision: int
    request_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., endpoint: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., scopes: _Optional[_Iterable[str]] = ..., revision: _Optional[str] = ..., kind: _Optional[_Union[NodeKind, str]] = ..., deployment_tier: _Optional[str] = ..., expected_revision: _Optional[int] = ..., request_id: _Optional[str] = ...) -> None: ...

class NodeUpdateReceipt(_message.Message):
    __slots__ = ("request_id", "actor_id", "target_id", "subject", "expected_revision", "new_revision", "payload_digest", "created_at")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    NEW_REVISION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    actor_id: str
    target_id: str
    subject: str
    expected_revision: int
    new_revision: int
    payload_digest: str
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, request_id: _Optional[str] = ..., actor_id: _Optional[str] = ..., target_id: _Optional[str] = ..., subject: _Optional[str] = ..., expected_revision: _Optional[int] = ..., new_revision: _Optional[int] = ..., payload_digest: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class UpdateNodeResponse(_message.Message):
    __slots__ = ("node", "receipt")
    NODE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    node: Node
    receipt: NodeUpdateReceipt
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., receipt: _Optional[_Union[NodeUpdateReceipt, _Mapping]] = ...) -> None: ...

class RevokeNodeRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class RevokeNodeResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class RemoveNodeRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class RemoveNodeResponse(_message.Message):
    __slots__ = ("removed_node_id",)
    REMOVED_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    removed_node_id: str
    def __init__(self, removed_node_id: _Optional[str] = ...) -> None: ...

class GetNodeReadinessResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...
