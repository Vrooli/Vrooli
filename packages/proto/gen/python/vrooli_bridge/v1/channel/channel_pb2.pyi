import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from common.v1 import surface_pb2 as _surface_pb2
from vrooli_bridge.v1.shared import shared_pb2 as _shared_pb2
from vrooli_bridge.v1.companion import companion_pb2 as _companion_pb2
from vrooli_bridge.v1.interactive import interactive_pb2 as _interactive_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ClosureShipmentAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLOSURE_SHIPMENT_ACTION_UNSPECIFIED: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_BEGIN: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_FILE_CHUNK: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_VERIFY: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_ACTIVATE: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_ROLLBACK: _ClassVar[ClosureShipmentAction]
    CLOSURE_SHIPMENT_ACTION_RESUME: _ClassVar[ClosureShipmentAction]

class ClosureShipmentReceiptState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLOSURE_SHIPMENT_RECEIPT_STATE_UNSPECIFIED: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_STAGED: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_VERIFIED: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_ACTIVATED: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_ROLLED_BACK: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_REJECTED: _ClassVar[ClosureShipmentReceiptState]
    CLOSURE_SHIPMENT_RECEIPT_STATE_UNCERTAIN: _ClassVar[ClosureShipmentReceiptState]

class FolderAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FOLDER_ACTION_UNSPECIFIED: _ClassVar[FolderAction]
    FOLDER_ACTION_TAKE: _ClassVar[FolderAction]
    FOLDER_ACTION_GIVE: _ClassVar[FolderAction]
    FOLDER_ACTION_GIVE_LATER: _ClassVar[FolderAction]
    FOLDER_ACTION_HOLD: _ClassVar[FolderAction]
    FOLDER_ACTION_FORGET: _ClassVar[FolderAction]
    FOLDER_ACTION_REMOVE: _ClassVar[FolderAction]

class PrivilegedOperation(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PRIVILEGED_OPERATION_UNSPECIFIED: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_PROVISION: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_INVENTORY_INSTALLATION: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_PLAN_UNINSTALL: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_PROVISION_BREAK_GLASS: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_ISSUE_CLEANUP_CAPABILITY: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_APPLY_FROZEN_PLAN: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_VERIFY_RESULT: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_ROTATE_BREAK_GLASS: _ClassVar[PrivilegedOperation]
    PRIVILEGED_OPERATION_RESET_BREAK_GLASS: _ClassVar[PrivilegedOperation]

class CallerKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALLER_KIND_UNSPECIFIED: _ClassVar[CallerKind]
    CALLER_KIND_PERSON: _ClassVar[CallerKind]
    CALLER_KIND_APP: _ClassVar[CallerKind]
CLOSURE_SHIPMENT_ACTION_UNSPECIFIED: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_BEGIN: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_FILE_CHUNK: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_VERIFY: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_ACTIVATE: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_ROLLBACK: ClosureShipmentAction
CLOSURE_SHIPMENT_ACTION_RESUME: ClosureShipmentAction
CLOSURE_SHIPMENT_RECEIPT_STATE_UNSPECIFIED: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_STAGED: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_VERIFIED: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_ACTIVATED: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_ROLLED_BACK: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_REJECTED: ClosureShipmentReceiptState
CLOSURE_SHIPMENT_RECEIPT_STATE_UNCERTAIN: ClosureShipmentReceiptState
FOLDER_ACTION_UNSPECIFIED: FolderAction
FOLDER_ACTION_TAKE: FolderAction
FOLDER_ACTION_GIVE: FolderAction
FOLDER_ACTION_GIVE_LATER: FolderAction
FOLDER_ACTION_HOLD: FolderAction
FOLDER_ACTION_FORGET: FolderAction
FOLDER_ACTION_REMOVE: FolderAction
PRIVILEGED_OPERATION_UNSPECIFIED: PrivilegedOperation
PRIVILEGED_OPERATION_PROVISION: PrivilegedOperation
PRIVILEGED_OPERATION_INVENTORY_INSTALLATION: PrivilegedOperation
PRIVILEGED_OPERATION_PLAN_UNINSTALL: PrivilegedOperation
PRIVILEGED_OPERATION_PROVISION_BREAK_GLASS: PrivilegedOperation
PRIVILEGED_OPERATION_ISSUE_CLEANUP_CAPABILITY: PrivilegedOperation
PRIVILEGED_OPERATION_APPLY_FROZEN_PLAN: PrivilegedOperation
PRIVILEGED_OPERATION_VERIFY_RESULT: PrivilegedOperation
PRIVILEGED_OPERATION_ROTATE_BREAK_GLASS: PrivilegedOperation
PRIVILEGED_OPERATION_RESET_BREAK_GLASS: PrivilegedOperation
CALLER_KIND_UNSPECIFIED: CallerKind
CALLER_KIND_PERSON: CallerKind
CALLER_KIND_APP: CallerKind

class Handshake(_message.Message):
    __slots__ = ("protocol_version", "node_id", "agent_version", "os", "arch", "capabilities", "supports_websocket", "machine_arch", "binary_arch")
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_VERSION_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    SUPPORTS_WEBSOCKET_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ARCH_FIELD_NUMBER: _ClassVar[int]
    BINARY_ARCH_FIELD_NUMBER: _ClassVar[int]
    protocol_version: int
    node_id: str
    agent_version: str
    os: str
    arch: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    supports_websocket: bool
    machine_arch: str
    binary_arch: str
    def __init__(self, protocol_version: _Optional[int] = ..., node_id: _Optional[str] = ..., agent_version: _Optional[str] = ..., os: _Optional[str] = ..., arch: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., supports_websocket: _Optional[bool] = ..., machine_arch: _Optional[str] = ..., binary_arch: _Optional[str] = ...) -> None: ...

class HandshakeAck(_message.Message):
    __slots__ = ("accepted", "compatibility", "control_plane_protocol_version", "session_id", "reason")
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    COMPATIBILITY_FIELD_NUMBER: _ClassVar[int]
    CONTROL_PLANE_PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    accepted: bool
    compatibility: _shared_pb2.CompatibilityStatus
    control_plane_protocol_version: int
    session_id: str
    reason: str
    def __init__(self, accepted: _Optional[bool] = ..., compatibility: _Optional[_Union[_shared_pb2.CompatibilityStatus, str]] = ..., control_plane_protocol_version: _Optional[int] = ..., session_id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class JobPush(_message.Message):
    __slots__ = ("run_id", "scenario", "verb", "args", "timeout_seconds", "outputs", "credential_injections")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    VERB_FIELD_NUMBER: _ClassVar[int]
    ARGS_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_INJECTIONS_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    scenario: str
    verb: str
    args: _containers.RepeatedScalarFieldContainer[str]
    timeout_seconds: int
    outputs: _containers.RepeatedCompositeFieldContainer[ArtifactOutput]
    credential_injections: _containers.RepeatedCompositeFieldContainer[CredentialInjection]
    def __init__(self, run_id: _Optional[str] = ..., scenario: _Optional[str] = ..., verb: _Optional[str] = ..., args: _Optional[_Iterable[str]] = ..., timeout_seconds: _Optional[int] = ..., outputs: _Optional[_Iterable[_Union[ArtifactOutput, _Mapping]]] = ..., credential_injections: _Optional[_Iterable[_Union[CredentialInjection, _Mapping]]] = ...) -> None: ...

class ReviewedJob(_message.Message):
    __slots__ = ("job", "subject", "request_id", "scope", "enrollment_generation")
    JOB_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    job: JobPush
    subject: str
    request_id: str
    scope: str
    enrollment_generation: int
    def __init__(self, job: _Optional[_Union[JobPush, _Mapping]] = ..., subject: _Optional[str] = ..., request_id: _Optional[str] = ..., scope: _Optional[str] = ..., enrollment_generation: _Optional[int] = ...) -> None: ...

class ArtifactDelivery(_message.Message):
    __slots__ = ("distribution_id", "item_id", "name", "destination_path", "device_sync_url", "executable", "companion_artifact")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PATH_FIELD_NUMBER: _ClassVar[int]
    DEVICE_SYNC_URL_FIELD_NUMBER: _ClassVar[int]
    EXECUTABLE_FIELD_NUMBER: _ClassVar[int]
    COMPANION_ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    item_id: str
    name: str
    destination_path: str
    device_sync_url: str
    executable: bool
    companion_artifact: bool
    def __init__(self, distribution_id: _Optional[str] = ..., item_id: _Optional[str] = ..., name: _Optional[str] = ..., destination_path: _Optional[str] = ..., device_sync_url: _Optional[str] = ..., executable: _Optional[bool] = ..., companion_artifact: _Optional[bool] = ...) -> None: ...

class ClosureComponentID(_message.Message):
    __slots__ = ("kind", "name")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    kind: str
    name: str
    def __init__(self, kind: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class ClosureReason(_message.Message):
    __slots__ = ("to", "relation", "declared_by", "detail", "required", "policy")
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    RELATION_FIELD_NUMBER: _ClassVar[int]
    DECLARED_BY_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    to: ClosureComponentID
    relation: str
    declared_by: str
    detail: str
    required: bool
    policy: str
    def __init__(self, to: _Optional[_Union[ClosureComponentID, _Mapping]] = ..., relation: _Optional[str] = ..., declared_by: _Optional[str] = ..., detail: _Optional[str] = ..., required: _Optional[bool] = ..., policy: _Optional[str] = ..., **kwargs) -> None: ...

class ClosureMember(_message.Message):
    __slots__ = ("component", "selected", "root", "path", "reasons")
    COMPONENT_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    ROOT_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    component: ClosureComponentID
    selected: bool
    root: ClosureComponentID
    path: _containers.RepeatedCompositeFieldContainer[ClosureReason]
    reasons: _containers.RepeatedCompositeFieldContainer[ClosureReason]
    def __init__(self, component: _Optional[_Union[ClosureComponentID, _Mapping]] = ..., selected: _Optional[bool] = ..., root: _Optional[_Union[ClosureComponentID, _Mapping]] = ..., path: _Optional[_Iterable[_Union[ClosureReason, _Mapping]]] = ..., reasons: _Optional[_Iterable[_Union[ClosureReason, _Mapping]]] = ...) -> None: ...

class DependencyClosure(_message.Message):
    __slots__ = ("schema_version", "members", "digest")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    members: _containers.RepeatedCompositeFieldContainer[ClosureMember]
    digest: str
    def __init__(self, schema_version: _Optional[int] = ..., members: _Optional[_Iterable[_Union[ClosureMember, _Mapping]]] = ..., digest: _Optional[str] = ...) -> None: ...

class ClosureFile(_message.Message):
    __slots__ = ("path", "sha256", "mode", "size_bytes")
    PATH_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    path: str
    sha256: str
    mode: int
    size_bytes: int
    def __init__(self, path: _Optional[str] = ..., sha256: _Optional[str] = ..., mode: _Optional[int] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class ClosureShipmentRequest(_message.Message):
    __slots__ = ("shipment_id", "idempotency_key", "target_id", "source_ref", "destination", "closure", "inventory_digest", "prior_revision", "new_revision", "files", "selection_receipt_ref", "selection_digest", "deployment_id", "machine_id", "node_id", "enrollment_generation", "desired_revision")
    SHIPMENT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PRIOR_REVISION_FIELD_NUMBER: _ClassVar[int]
    NEW_REVISION_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    SELECTION_RECEIPT_REF_FIELD_NUMBER: _ClassVar[int]
    SELECTION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    DESIRED_REVISION_FIELD_NUMBER: _ClassVar[int]
    shipment_id: str
    idempotency_key: str
    target_id: str
    source_ref: str
    destination: str
    closure: DependencyClosure
    inventory_digest: str
    prior_revision: str
    new_revision: str
    files: _containers.RepeatedCompositeFieldContainer[ClosureFile]
    selection_receipt_ref: str
    selection_digest: str
    deployment_id: str
    machine_id: str
    node_id: str
    enrollment_generation: int
    desired_revision: int
    def __init__(self, shipment_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., target_id: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination: _Optional[str] = ..., closure: _Optional[_Union[DependencyClosure, _Mapping]] = ..., inventory_digest: _Optional[str] = ..., prior_revision: _Optional[str] = ..., new_revision: _Optional[str] = ..., files: _Optional[_Iterable[_Union[ClosureFile, _Mapping]]] = ..., selection_receipt_ref: _Optional[str] = ..., selection_digest: _Optional[str] = ..., deployment_id: _Optional[str] = ..., machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., desired_revision: _Optional[int] = ...) -> None: ...

class ClosureShipmentCommand(_message.Message):
    __slots__ = ("action", "request", "file_index", "offset_bytes", "content", "chunk_sha256", "stage_ref", "shipment_id", "idempotency_key", "target_id", "source_ref", "destination", "closure_digest", "inventory_digest", "prior_revision", "new_revision", "selection_receipt_ref", "selection_digest", "deployment_id", "machine_id", "node_id", "enrollment_generation", "desired_revision")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    FILE_INDEX_FIELD_NUMBER: _ClassVar[int]
    OFFSET_BYTES_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CHUNK_SHA256_FIELD_NUMBER: _ClassVar[int]
    STAGE_REF_FIELD_NUMBER: _ClassVar[int]
    SHIPMENT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PRIOR_REVISION_FIELD_NUMBER: _ClassVar[int]
    NEW_REVISION_FIELD_NUMBER: _ClassVar[int]
    SELECTION_RECEIPT_REF_FIELD_NUMBER: _ClassVar[int]
    SELECTION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    DESIRED_REVISION_FIELD_NUMBER: _ClassVar[int]
    action: ClosureShipmentAction
    request: ClosureShipmentRequest
    file_index: int
    offset_bytes: int
    content: bytes
    chunk_sha256: str
    stage_ref: str
    shipment_id: str
    idempotency_key: str
    target_id: str
    source_ref: str
    destination: str
    closure_digest: str
    inventory_digest: str
    prior_revision: str
    new_revision: str
    selection_receipt_ref: str
    selection_digest: str
    deployment_id: str
    machine_id: str
    node_id: str
    enrollment_generation: int
    desired_revision: int
    def __init__(self, action: _Optional[_Union[ClosureShipmentAction, str]] = ..., request: _Optional[_Union[ClosureShipmentRequest, _Mapping]] = ..., file_index: _Optional[int] = ..., offset_bytes: _Optional[int] = ..., content: _Optional[bytes] = ..., chunk_sha256: _Optional[str] = ..., stage_ref: _Optional[str] = ..., shipment_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., target_id: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination: _Optional[str] = ..., closure_digest: _Optional[str] = ..., inventory_digest: _Optional[str] = ..., prior_revision: _Optional[str] = ..., new_revision: _Optional[str] = ..., selection_receipt_ref: _Optional[str] = ..., selection_digest: _Optional[str] = ..., deployment_id: _Optional[str] = ..., machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., desired_revision: _Optional[int] = ...) -> None: ...

class ClosureShipmentReceipt(_message.Message):
    __slots__ = ("shipment_id", "idempotency_key", "target_id", "source_ref", "destination", "closure_digest", "inventory_digest", "actual_inventory_digest", "prior_revision", "new_revision", "active_revision", "stage_ref", "state", "result", "error", "actual_files", "selection_receipt_ref", "selection_digest", "deployment_id", "machine_id", "node_id", "enrollment_generation", "desired_revision")
    SHIPMENT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_INVENTORY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PRIOR_REVISION_FIELD_NUMBER: _ClassVar[int]
    NEW_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_REVISION_FIELD_NUMBER: _ClassVar[int]
    STAGE_REF_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_FILES_FIELD_NUMBER: _ClassVar[int]
    SELECTION_RECEIPT_REF_FIELD_NUMBER: _ClassVar[int]
    SELECTION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_ID_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    DESIRED_REVISION_FIELD_NUMBER: _ClassVar[int]
    shipment_id: str
    idempotency_key: str
    target_id: str
    source_ref: str
    destination: str
    closure_digest: str
    inventory_digest: str
    actual_inventory_digest: str
    prior_revision: str
    new_revision: str
    active_revision: str
    stage_ref: str
    state: ClosureShipmentReceiptState
    result: str
    error: str
    actual_files: _containers.RepeatedCompositeFieldContainer[ClosureFile]
    selection_receipt_ref: str
    selection_digest: str
    deployment_id: str
    machine_id: str
    node_id: str
    enrollment_generation: int
    desired_revision: int
    def __init__(self, shipment_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., target_id: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination: _Optional[str] = ..., closure_digest: _Optional[str] = ..., inventory_digest: _Optional[str] = ..., actual_inventory_digest: _Optional[str] = ..., prior_revision: _Optional[str] = ..., new_revision: _Optional[str] = ..., active_revision: _Optional[str] = ..., stage_ref: _Optional[str] = ..., state: _Optional[_Union[ClosureShipmentReceiptState, str]] = ..., result: _Optional[str] = ..., error: _Optional[str] = ..., actual_files: _Optional[_Iterable[_Union[ClosureFile, _Mapping]]] = ..., selection_receipt_ref: _Optional[str] = ..., selection_digest: _Optional[str] = ..., deployment_id: _Optional[str] = ..., machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., desired_revision: _Optional[int] = ...) -> None: ...

class FolderDescription(_message.Message):
    __slots__ = ("piece_size", "files", "dirs", "links", "bytes", "root_mode", "manifest_bytes", "manifest_sha256", "pieces_sha256", "contents")
    PIECE_SIZE_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    DIRS_FIELD_NUMBER: _ClassVar[int]
    LINKS_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    ROOT_MODE_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_BYTES_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    PIECES_SHA256_FIELD_NUMBER: _ClassVar[int]
    CONTENTS_FIELD_NUMBER: _ClassVar[int]
    piece_size: int
    files: int
    dirs: int
    links: int
    bytes: int
    root_mode: int
    manifest_bytes: int
    manifest_sha256: str
    pieces_sha256: str
    contents: str
    def __init__(self, piece_size: _Optional[int] = ..., files: _Optional[int] = ..., dirs: _Optional[int] = ..., links: _Optional[int] = ..., bytes: _Optional[int] = ..., root_mode: _Optional[int] = ..., manifest_bytes: _Optional[int] = ..., manifest_sha256: _Optional[str] = ..., pieces_sha256: _Optional[str] = ..., contents: _Optional[str] = ...) -> None: ...

class FolderPeer(_message.Message):
    __slots__ = ("node_id", "public_key", "addresses")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_KEY_FIELD_NUMBER: _ClassVar[int]
    ADDRESSES_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    public_key: bytes
    addresses: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, node_id: _Optional[str] = ..., public_key: _Optional[bytes] = ..., addresses: _Optional[_Iterable[str]] = ...) -> None: ...

class FolderCommand(_message.Message):
    __slots__ = ("action", "transfer_id", "path", "if_there", "description", "settings", "leave_at", "peer", "expect_bytes", "leave_out_home")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    TRANSFER_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    IF_THERE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    LEAVE_AT_FIELD_NUMBER: _ClassVar[int]
    PEER_FIELD_NUMBER: _ClassVar[int]
    EXPECT_BYTES_FIELD_NUMBER: _ClassVar[int]
    LEAVE_OUT_HOME_FIELD_NUMBER: _ClassVar[int]
    action: FolderAction
    transfer_id: str
    path: str
    if_there: str
    description: FolderDescription
    settings: int
    leave_at: _timestamp_pb2.Timestamp
    peer: FolderPeer
    expect_bytes: int
    leave_out_home: bool
    def __init__(self, action: _Optional[_Union[FolderAction, str]] = ..., transfer_id: _Optional[str] = ..., path: _Optional[str] = ..., if_there: _Optional[str] = ..., description: _Optional[_Union[FolderDescription, _Mapping]] = ..., settings: _Optional[int] = ..., leave_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., peer: _Optional[_Union[FolderPeer, _Mapping]] = ..., expect_bytes: _Optional[int] = ..., leave_out_home: _Optional[bool] = ...) -> None: ...

class CredentialInjection(_message.Message):
    __slots__ = ("logical_id", "field", "env_name")
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    ENV_NAME_FIELD_NUMBER: _ClassVar[int]
    logical_id: str
    field: str
    env_name: str
    def __init__(self, logical_id: _Optional[str] = ..., field: _Optional[str] = ..., env_name: _Optional[str] = ...) -> None: ...

class CleanupCommand(_message.Message):
    __slots__ = ("operation", "op_id", "machine_id", "node_id", "target", "scope", "plan_id", "plan_hash", "sealed_passphrase", "capability", "operator_confirmed", "operator_id")
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    OP_ID_FIELD_NUMBER: _ClassVar[int]
    MACHINE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    SEALED_PASSPHRASE_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_ID_FIELD_NUMBER: _ClassVar[int]
    operation: PrivilegedOperation
    op_id: str
    machine_id: str
    node_id: str
    target: str
    scope: str
    plan_id: str
    plan_hash: str
    sealed_passphrase: bytes
    capability: bytes
    operator_confirmed: bool
    operator_id: str
    def __init__(self, operation: _Optional[_Union[PrivilegedOperation, str]] = ..., op_id: _Optional[str] = ..., machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., target: _Optional[str] = ..., scope: _Optional[str] = ..., plan_id: _Optional[str] = ..., plan_hash: _Optional[str] = ..., sealed_passphrase: _Optional[bytes] = ..., capability: _Optional[bytes] = ..., operator_confirmed: _Optional[bool] = ..., operator_id: _Optional[str] = ...) -> None: ...

class CredentialPush(_message.Message):
    __slots__ = ("grant_id", "node_id", "logical_id", "field", "generation", "retention", "sealed_value", "aad")
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    SEALED_VALUE_FIELD_NUMBER: _ClassVar[int]
    AAD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    node_id: str
    logical_id: str
    field: str
    generation: int
    retention: str
    sealed_value: bytes
    aad: bytes
    def __init__(self, grant_id: _Optional[str] = ..., node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., generation: _Optional[int] = ..., retention: _Optional[str] = ..., sealed_value: _Optional[bytes] = ..., aad: _Optional[bytes] = ..., **kwargs) -> None: ...

class CredentialPurge(_message.Message):
    __slots__ = ("node_id", "addresses", "grant_id", "generation")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ADDRESSES_FIELD_NUMBER: _ClassVar[int]
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    addresses: _containers.RepeatedScalarFieldContainer[str]
    grant_id: str
    generation: int
    def __init__(self, node_id: _Optional[str] = ..., addresses: _Optional[_Iterable[str]] = ..., grant_id: _Optional[str] = ..., generation: _Optional[int] = ...) -> None: ...

class CredentialGrant(_message.Message):
    __slots__ = ("grant_id", "node_id", "logical_id", "field", "retention", "generation", "revoked")
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    RETENTION_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    REVOKED_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    node_id: str
    logical_id: str
    field: str
    retention: str
    generation: int
    revoked: bool
    def __init__(self, grant_id: _Optional[str] = ..., node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., retention: _Optional[str] = ..., generation: _Optional[int] = ..., revoked: _Optional[bool] = ..., **kwargs) -> None: ...

class CredentialReceipt(_message.Message):
    __slots__ = ("grant_id", "node_id", "logical_id", "field", "generation", "accepted", "reason", "operation")
    GRANT_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    grant_id: str
    node_id: str
    logical_id: str
    field: str
    generation: int
    accepted: bool
    reason: str
    operation: str
    def __init__(self, grant_id: _Optional[str] = ..., node_id: _Optional[str] = ..., logical_id: _Optional[str] = ..., field: _Optional[str] = ..., generation: _Optional[int] = ..., accepted: _Optional[bool] = ..., reason: _Optional[str] = ..., operation: _Optional[str] = ...) -> None: ...

class ScenarioRequest(_message.Message):
    __slots__ = ("correlation_id", "scenario", "service", "method", "request", "timeout_seconds", "max_response_bytes", "http_method", "http_path", "caller")
    CORRELATION_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SERVICE_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MAX_RESPONSE_BYTES_FIELD_NUMBER: _ClassVar[int]
    HTTP_METHOD_FIELD_NUMBER: _ClassVar[int]
    HTTP_PATH_FIELD_NUMBER: _ClassVar[int]
    CALLER_FIELD_NUMBER: _ClassVar[int]
    correlation_id: str
    scenario: str
    service: str
    method: str
    request: bytes
    timeout_seconds: int
    max_response_bytes: int
    http_method: str
    http_path: str
    caller: SignedCaller
    def __init__(self, correlation_id: _Optional[str] = ..., scenario: _Optional[str] = ..., service: _Optional[str] = ..., method: _Optional[str] = ..., request: _Optional[bytes] = ..., timeout_seconds: _Optional[int] = ..., max_response_bytes: _Optional[int] = ..., http_method: _Optional[str] = ..., http_path: _Optional[str] = ..., caller: _Optional[_Union[SignedCaller, _Mapping]] = ...) -> None: ...

class SignedCaller(_message.Message):
    __slots__ = ("caller", "signature")
    CALLER_FIELD_NUMBER: _ClassVar[int]
    SIGNATURE_FIELD_NUMBER: _ClassVar[int]
    caller: bytes
    signature: bytes
    def __init__(self, caller: _Optional[bytes] = ..., signature: _Optional[bytes] = ...) -> None: ...

class Caller(_message.Message):
    __slots__ = ("node_id", "scenario", "procedure", "request_sha256", "subject", "issued_at", "expires_at", "nonce", "kind")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PROCEDURE_FIELD_NUMBER: _ClassVar[int]
    REQUEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    ISSUED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    NONCE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    scenario: str
    procedure: str
    request_sha256: bytes
    subject: str
    issued_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    nonce: str
    kind: CallerKind
    def __init__(self, node_id: _Optional[str] = ..., scenario: _Optional[str] = ..., procedure: _Optional[str] = ..., request_sha256: _Optional[bytes] = ..., subject: _Optional[str] = ..., issued_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., nonce: _Optional[str] = ..., kind: _Optional[_Union[CallerKind, str]] = ...) -> None: ...

class AccessAsk(_message.Message):
    __slots__ = ("ask_id", "level", "reason", "asked_by", "asked_at", "expires_at", "withdrawn")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_FIELD_NUMBER: _ClassVar[int]
    ASKED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    WITHDRAWN_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    level: str
    reason: str
    asked_by: str
    asked_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    withdrawn: bool
    def __init__(self, ask_id: _Optional[str] = ..., level: _Optional[str] = ..., reason: _Optional[str] = ..., asked_by: _Optional[str] = ..., asked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., withdrawn: _Optional[bool] = ...) -> None: ...

class AccessAnswer(_message.Message):
    __slots__ = ("ask_id", "node_id", "allowed", "scopes", "answered_by", "answered_at")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_BY_FIELD_NUMBER: _ClassVar[int]
    ANSWERED_AT_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    node_id: str
    allowed: bool
    scopes: _containers.RepeatedScalarFieldContainer[str]
    answered_by: str
    answered_at: _timestamp_pb2.Timestamp
    def __init__(self, ask_id: _Optional[str] = ..., node_id: _Optional[str] = ..., allowed: _Optional[bool] = ..., scopes: _Optional[_Iterable[str]] = ..., answered_by: _Optional[str] = ..., answered_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ArtifactOutput(_message.Message):
    __slots__ = ("name", "media_type", "output_flag", "max_bytes")
    NAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_FLAG_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    name: str
    media_type: str
    output_flag: str
    max_bytes: int
    def __init__(self, name: _Optional[str] = ..., media_type: _Optional[str] = ..., output_flag: _Optional[str] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class ProvisionCommand(_message.Message):
    __slots__ = ("op_id", "target_revision", "rollback_revision")
    OP_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_REVISION_FIELD_NUMBER: _ClassVar[int]
    ROLLBACK_REVISION_FIELD_NUMBER: _ClassVar[int]
    op_id: str
    target_revision: str
    rollback_revision: str
    def __init__(self, op_id: _Optional[str] = ..., target_revision: _Optional[str] = ..., rollback_revision: _Optional[str] = ...) -> None: ...

class ControlPing(_message.Message):
    __slots__ = ("sent_at",)
    SENT_AT_FIELD_NUMBER: _ClassVar[int]
    sent_at: _timestamp_pb2.Timestamp
    def __init__(self, sent_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class AbortJob(_message.Message):
    __slots__ = ("run_id", "reason")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    reason: str
    def __init__(self, run_id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class RelayRequest(_message.Message):
    __slots__ = ("correlation_id", "scenario", "command", "args", "timeout_seconds", "max_response_bytes")
    CORRELATION_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    ARGS_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MAX_RESPONSE_BYTES_FIELD_NUMBER: _ClassVar[int]
    correlation_id: str
    scenario: str
    command: str
    args: _containers.RepeatedScalarFieldContainer[str]
    timeout_seconds: int
    max_response_bytes: int
    def __init__(self, correlation_id: _Optional[str] = ..., scenario: _Optional[str] = ..., command: _Optional[str] = ..., args: _Optional[_Iterable[str]] = ..., timeout_seconds: _Optional[int] = ..., max_response_bytes: _Optional[int] = ...) -> None: ...

class RelayCancel(_message.Message):
    __slots__ = ("correlation_id", "reason")
    CORRELATION_ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    correlation_id: str
    reason: str
    def __init__(self, correlation_id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class InteractiveSignal(_message.Message):
    __slots__ = ("channel_id", "node_id", "lease_epoch", "kind", "generation", "payload", "request_id", "session_id", "lease_id", "routes")
    CHANNEL_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ROUTES_FIELD_NUMBER: _ClassVar[int]
    channel_id: str
    node_id: str
    lease_epoch: int
    kind: int
    generation: str
    payload: bytes
    request_id: str
    session_id: str
    lease_id: str
    routes: _containers.RepeatedCompositeFieldContainer[_interactive_pb2.RouteCandidate]
    def __init__(self, channel_id: _Optional[str] = ..., node_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., kind: _Optional[int] = ..., generation: _Optional[str] = ..., payload: _Optional[bytes] = ..., request_id: _Optional[str] = ..., session_id: _Optional[str] = ..., lease_id: _Optional[str] = ..., routes: _Optional[_Iterable[_Union[_interactive_pb2.RouteCandidate, _Mapping]]] = ...) -> None: ...

class InteractiveSignalResponse(_message.Message):
    __slots__ = ("channel_id", "lease_epoch", "kind", "generation", "payload", "accepted", "reason_code", "request_id", "node_id")
    CHANNEL_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    channel_id: str
    lease_epoch: int
    kind: int
    generation: str
    payload: bytes
    accepted: bool
    reason_code: str
    request_id: str
    node_id: str
    def __init__(self, channel_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., kind: _Optional[int] = ..., generation: _Optional[str] = ..., payload: _Optional[bytes] = ..., accepted: _Optional[bool] = ..., reason_code: _Optional[str] = ..., request_id: _Optional[str] = ..., node_id: _Optional[str] = ...) -> None: ...

class InteractiveRevoke(_message.Message):
    __slots__ = ("channel_id", "node_id", "session_id", "lease_id", "lease_epoch", "reason", "surface")
    CHANNEL_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    channel_id: str
    node_id: str
    session_id: str
    lease_id: str
    lease_epoch: int
    reason: str
    surface: _surface_pb2.SurfaceRef
    def __init__(self, channel_id: _Optional[str] = ..., node_id: _Optional[str] = ..., session_id: _Optional[str] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., reason: _Optional[str] = ..., surface: _Optional[_Union[_surface_pb2.SurfaceRef, _Mapping]] = ...) -> None: ...

class ServerFrame(_message.Message):
    __slots__ = ("frame_id", "ack", "job", "provision", "ping", "abort", "session", "relay", "relay_cancel", "cleanup", "credential_push", "credential_purge", "credential_grant", "scenario_request", "artifact_delivery", "interactive_signal", "companion_command", "interactive_revoke", "closure_shipment", "folder", "service_command", "access_ask", "reviewed_job")
    FRAME_ID_FIELD_NUMBER: _ClassVar[int]
    ACK_FIELD_NUMBER: _ClassVar[int]
    JOB_FIELD_NUMBER: _ClassVar[int]
    PROVISION_FIELD_NUMBER: _ClassVar[int]
    PING_FIELD_NUMBER: _ClassVar[int]
    ABORT_FIELD_NUMBER: _ClassVar[int]
    SESSION_FIELD_NUMBER: _ClassVar[int]
    RELAY_FIELD_NUMBER: _ClassVar[int]
    RELAY_CANCEL_FIELD_NUMBER: _ClassVar[int]
    CLEANUP_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_PUSH_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_PURGE_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_GRANT_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_REQUEST_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DELIVERY_FIELD_NUMBER: _ClassVar[int]
    INTERACTIVE_SIGNAL_FIELD_NUMBER: _ClassVar[int]
    COMPANION_COMMAND_FIELD_NUMBER: _ClassVar[int]
    INTERACTIVE_REVOKE_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_SHIPMENT_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    SERVICE_COMMAND_FIELD_NUMBER: _ClassVar[int]
    ACCESS_ASK_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_JOB_FIELD_NUMBER: _ClassVar[int]
    frame_id: str
    ack: HandshakeAck
    job: JobPush
    provision: ProvisionCommand
    ping: ControlPing
    abort: AbortJob
    session: _shared_pb2.SessionFrame
    relay: RelayRequest
    relay_cancel: RelayCancel
    cleanup: CleanupCommand
    credential_push: CredentialPush
    credential_purge: CredentialPurge
    credential_grant: CredentialGrant
    scenario_request: ScenarioRequest
    artifact_delivery: ArtifactDelivery
    interactive_signal: InteractiveSignal
    companion_command: _companion_pb2.CompanionCommand
    interactive_revoke: InteractiveRevoke
    closure_shipment: ClosureShipmentCommand
    folder: FolderCommand
    service_command: _companion_pb2.CompanionCommand
    access_ask: AccessAsk
    reviewed_job: ReviewedJob
    def __init__(self, frame_id: _Optional[str] = ..., ack: _Optional[_Union[HandshakeAck, _Mapping]] = ..., job: _Optional[_Union[JobPush, _Mapping]] = ..., provision: _Optional[_Union[ProvisionCommand, _Mapping]] = ..., ping: _Optional[_Union[ControlPing, _Mapping]] = ..., abort: _Optional[_Union[AbortJob, _Mapping]] = ..., session: _Optional[_Union[_shared_pb2.SessionFrame, _Mapping]] = ..., relay: _Optional[_Union[RelayRequest, _Mapping]] = ..., relay_cancel: _Optional[_Union[RelayCancel, _Mapping]] = ..., cleanup: _Optional[_Union[CleanupCommand, _Mapping]] = ..., credential_push: _Optional[_Union[CredentialPush, _Mapping]] = ..., credential_purge: _Optional[_Union[CredentialPurge, _Mapping]] = ..., credential_grant: _Optional[_Union[CredentialGrant, _Mapping]] = ..., scenario_request: _Optional[_Union[ScenarioRequest, _Mapping]] = ..., artifact_delivery: _Optional[_Union[ArtifactDelivery, _Mapping]] = ..., interactive_signal: _Optional[_Union[InteractiveSignal, _Mapping]] = ..., companion_command: _Optional[_Union[_companion_pb2.CompanionCommand, _Mapping]] = ..., interactive_revoke: _Optional[_Union[InteractiveRevoke, _Mapping]] = ..., closure_shipment: _Optional[_Union[ClosureShipmentCommand, _Mapping]] = ..., folder: _Optional[_Union[FolderCommand, _Mapping]] = ..., service_command: _Optional[_Union[_companion_pb2.CompanionCommand, _Mapping]] = ..., access_ask: _Optional[_Union[AccessAsk, _Mapping]] = ..., reviewed_job: _Optional[_Union[ReviewedJob, _Mapping]] = ...) -> None: ...

class SignedServerFrame(_message.Message):
    __slots__ = ("frame", "signature")
    FRAME_FIELD_NUMBER: _ClassVar[int]
    SIGNATURE_FIELD_NUMBER: _ClassVar[int]
    frame: bytes
    signature: bytes
    def __init__(self, frame: _Optional[bytes] = ..., signature: _Optional[bytes] = ...) -> None: ...

class NodeFrame(_message.Message):
    __slots__ = ("handshake", "heartbeat", "run_event", "delivery_ack", "session", "relay_response", "credential_receipt", "scenario_response", "artifact_receipt", "interactive_signal_response", "companion_response", "closure_shipment_receipt", "access_answer")
    HANDSHAKE_FIELD_NUMBER: _ClassVar[int]
    HEARTBEAT_FIELD_NUMBER: _ClassVar[int]
    RUN_EVENT_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_ACK_FIELD_NUMBER: _ClassVar[int]
    SESSION_FIELD_NUMBER: _ClassVar[int]
    RELAY_RESPONSE_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_RESPONSE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    INTERACTIVE_SIGNAL_RESPONSE_FIELD_NUMBER: _ClassVar[int]
    COMPANION_RESPONSE_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_SHIPMENT_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    ACCESS_ANSWER_FIELD_NUMBER: _ClassVar[int]
    handshake: Handshake
    heartbeat: _shared_pb2.Heartbeat
    run_event: _shared_pb2.RunEvent
    delivery_ack: _shared_pb2.DeliveryAck
    session: _shared_pb2.SessionFrame
    relay_response: _shared_pb2.RelayResponse
    credential_receipt: CredentialReceipt
    scenario_response: _shared_pb2.ScenarioResponse
    artifact_receipt: _shared_pb2.ArtifactReceipt
    interactive_signal_response: InteractiveSignalResponse
    companion_response: _companion_pb2.CompanionResponse
    closure_shipment_receipt: ClosureShipmentReceipt
    access_answer: AccessAnswer
    def __init__(self, handshake: _Optional[_Union[Handshake, _Mapping]] = ..., heartbeat: _Optional[_Union[_shared_pb2.Heartbeat, _Mapping]] = ..., run_event: _Optional[_Union[_shared_pb2.RunEvent, _Mapping]] = ..., delivery_ack: _Optional[_Union[_shared_pb2.DeliveryAck, _Mapping]] = ..., session: _Optional[_Union[_shared_pb2.SessionFrame, _Mapping]] = ..., relay_response: _Optional[_Union[_shared_pb2.RelayResponse, _Mapping]] = ..., credential_receipt: _Optional[_Union[CredentialReceipt, _Mapping]] = ..., scenario_response: _Optional[_Union[_shared_pb2.ScenarioResponse, _Mapping]] = ..., artifact_receipt: _Optional[_Union[_shared_pb2.ArtifactReceipt, _Mapping]] = ..., interactive_signal_response: _Optional[_Union[InteractiveSignalResponse, _Mapping]] = ..., companion_response: _Optional[_Union[_companion_pb2.CompanionResponse, _Mapping]] = ..., closure_shipment_receipt: _Optional[_Union[ClosureShipmentReceipt, _Mapping]] = ..., access_answer: _Optional[_Union[AccessAnswer, _Mapping]] = ...) -> None: ...
