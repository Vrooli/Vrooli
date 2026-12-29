import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_bridge.v1.channel import channel_pb2 as _channel_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DeliveryStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DELIVERY_STATUS_UNSPECIFIED: _ClassVar[DeliveryStatus]
    DELIVERY_STATUS_PENDING: _ClassVar[DeliveryStatus]
    DELIVERY_STATUS_DELIVERED: _ClassVar[DeliveryStatus]
    DELIVERY_STATUS_FAILED: _ClassVar[DeliveryStatus]

class FolderState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FOLDER_STATE_UNSPECIFIED: _ClassVar[FolderState]
    FOLDER_STATE_SENDING: _ClassVar[FolderState]
    FOLDER_STATE_SENT: _ClassVar[FolderState]
    FOLDER_STATE_RETURNING: _ClassVar[FolderState]
    FOLDER_STATE_HOME: _ClassVar[FolderState]
    FOLDER_STATE_WAITING: _ClassVar[FolderState]
    FOLDER_STATE_FAILED: _ClassVar[FolderState]
DELIVERY_STATUS_UNSPECIFIED: DeliveryStatus
DELIVERY_STATUS_PENDING: DeliveryStatus
DELIVERY_STATUS_DELIVERED: DeliveryStatus
DELIVERY_STATUS_FAILED: DeliveryStatus
FOLDER_STATE_UNSPECIFIED: FolderState
FOLDER_STATE_SENDING: FolderState
FOLDER_STATE_SENT: FolderState
FOLDER_STATE_RETURNING: FolderState
FOLDER_STATE_HOME: FolderState
FOLDER_STATE_WAITING: FolderState
FOLDER_STATE_FAILED: FolderState

class Distribution(_message.Message):
    __slots__ = ("id", "node_id", "name", "source_ref", "destination_path", "executable", "status", "delivery_ref", "detail", "created_at", "updated_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PATH_FIELD_NUMBER: _ClassVar[int]
    EXECUTABLE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_REF_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    name: str
    source_ref: str
    destination_path: str
    executable: bool
    status: DeliveryStatus
    delivery_ref: str
    detail: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., name: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination_path: _Optional[str] = ..., executable: _Optional[bool] = ..., status: _Optional[_Union[DeliveryStatus, str]] = ..., delivery_ref: _Optional[str] = ..., detail: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class FolderLeftOut(_message.Message):
    __slots__ = ("path", "why")
    PATH_FIELD_NUMBER: _ClassVar[int]
    WHY_FIELD_NUMBER: _ClassVar[int]
    path: str
    why: str
    def __init__(self, path: _Optional[str] = ..., why: _Optional[str] = ...) -> None: ...

class FolderStandby(_message.Message):
    __slots__ = ("node_id", "node_name", "ready", "reason", "reason_detail")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_NAME_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    node_name: str
    ready: bool
    reason: str
    reason_detail: str
    def __init__(self, node_id: _Optional[str] = ..., node_name: _Optional[str] = ..., ready: _Optional[bool] = ..., reason: _Optional[str] = ..., reason_detail: _Optional[str] = ...) -> None: ...

class FolderTransfer(_message.Message):
    __slots__ = ("id", "node_id", "state", "reason", "reason_detail", "here_path", "there_path", "place_node_id", "place_name", "files", "bytes", "done_bytes", "left_out_count", "left_out", "leave_at", "standby", "created_at", "updated_at", "finished_at", "digest", "measured_at", "remove_asked_at", "removed_at", "stays_because")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    HERE_PATH_FIELD_NUMBER: _ClassVar[int]
    THERE_PATH_FIELD_NUMBER: _ClassVar[int]
    PLACE_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    PLACE_NAME_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    DONE_BYTES_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_COUNT_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    LEAVE_AT_FIELD_NUMBER: _ClassVar[int]
    STANDBY_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    MEASURED_AT_FIELD_NUMBER: _ClassVar[int]
    REMOVE_ASKED_AT_FIELD_NUMBER: _ClassVar[int]
    REMOVED_AT_FIELD_NUMBER: _ClassVar[int]
    STAYS_BECAUSE_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    state: FolderState
    reason: str
    reason_detail: str
    here_path: str
    there_path: str
    place_node_id: str
    place_name: str
    files: int
    bytes: int
    done_bytes: int
    left_out_count: int
    left_out: _containers.RepeatedCompositeFieldContainer[FolderLeftOut]
    leave_at: _timestamp_pb2.Timestamp
    standby: FolderStandby
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    digest: str
    measured_at: _timestamp_pb2.Timestamp
    remove_asked_at: _timestamp_pb2.Timestamp
    removed_at: _timestamp_pb2.Timestamp
    stays_because: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., state: _Optional[_Union[FolderState, str]] = ..., reason: _Optional[str] = ..., reason_detail: _Optional[str] = ..., here_path: _Optional[str] = ..., there_path: _Optional[str] = ..., place_node_id: _Optional[str] = ..., place_name: _Optional[str] = ..., files: _Optional[int] = ..., bytes: _Optional[int] = ..., done_bytes: _Optional[int] = ..., left_out_count: _Optional[int] = ..., left_out: _Optional[_Iterable[_Union[FolderLeftOut, _Mapping]]] = ..., leave_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., standby: _Optional[_Union[FolderStandby, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., digest: _Optional[str] = ..., measured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., remove_asked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., removed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., stays_because: _Optional[str] = ...) -> None: ...

class SendFolderRequest(_message.Message):
    __slots__ = ("idempotency_key", "node_id", "here_path", "there_path", "if_there")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    HERE_PATH_FIELD_NUMBER: _ClassVar[int]
    THERE_PATH_FIELD_NUMBER: _ClassVar[int]
    IF_THERE_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    node_id: str
    here_path: str
    there_path: str
    if_there: str
    def __init__(self, idempotency_key: _Optional[str] = ..., node_id: _Optional[str] = ..., here_path: _Optional[str] = ..., there_path: _Optional[str] = ..., if_there: _Optional[str] = ...) -> None: ...

class ReturnFolderRequest(_message.Message):
    __slots__ = ("idempotency_key", "node_id", "there_path", "here_path", "if_there", "leave_at", "standby_node_id", "expect_bytes", "leave_out_home")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    THERE_PATH_FIELD_NUMBER: _ClassVar[int]
    HERE_PATH_FIELD_NUMBER: _ClassVar[int]
    IF_THERE_FIELD_NUMBER: _ClassVar[int]
    LEAVE_AT_FIELD_NUMBER: _ClassVar[int]
    STANDBY_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECT_BYTES_FIELD_NUMBER: _ClassVar[int]
    LEAVE_OUT_HOME_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    node_id: str
    there_path: str
    here_path: str
    if_there: str
    leave_at: _timestamp_pb2.Timestamp
    standby_node_id: str
    expect_bytes: int
    leave_out_home: bool
    def __init__(self, idempotency_key: _Optional[str] = ..., node_id: _Optional[str] = ..., there_path: _Optional[str] = ..., here_path: _Optional[str] = ..., if_there: _Optional[str] = ..., leave_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., standby_node_id: _Optional[str] = ..., expect_bytes: _Optional[int] = ..., leave_out_home: _Optional[bool] = ...) -> None: ...

class ChangeFolderReturnRequest(_message.Message):
    __slots__ = ("id", "leave_at", "standby_node_id", "expect_bytes")
    ID_FIELD_NUMBER: _ClassVar[int]
    LEAVE_AT_FIELD_NUMBER: _ClassVar[int]
    STANDBY_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECT_BYTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    leave_at: _timestamp_pb2.Timestamp
    standby_node_id: str
    expect_bytes: int
    def __init__(self, id: _Optional[str] = ..., leave_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., standby_node_id: _Optional[str] = ..., expect_bytes: _Optional[int] = ...) -> None: ...

class FolderTransferRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class FolderTransferResponse(_message.Message):
    __slots__ = ("transfer",)
    TRANSFER_FIELD_NUMBER: _ClassVar[int]
    transfer: FolderTransfer
    def __init__(self, transfer: _Optional[_Union[FolderTransfer, _Mapping]] = ...) -> None: ...

class ListFolderTransfersRequest(_message.Message):
    __slots__ = ("node_id", "unfinished", "limit")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    UNFINISHED_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    unfinished: bool
    limit: int
    def __init__(self, node_id: _Optional[str] = ..., unfinished: _Optional[bool] = ..., limit: _Optional[int] = ...) -> None: ...

class ListFolderTransfersResponse(_message.Message):
    __slots__ = ("transfers",)
    TRANSFERS_FIELD_NUMBER: _ClassVar[int]
    transfers: _containers.RepeatedCompositeFieldContainer[FolderTransfer]
    def __init__(self, transfers: _Optional[_Iterable[_Union[FolderTransfer, _Mapping]]] = ...) -> None: ...

class CheckFolderPlacesRequest(_message.Message):
    __slots__ = ("bytes", "here_path", "standby_node_id")
    BYTES_FIELD_NUMBER: _ClassVar[int]
    HERE_PATH_FIELD_NUMBER: _ClassVar[int]
    STANDBY_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    bytes: int
    here_path: str
    standby_node_id: str
    def __init__(self, bytes: _Optional[int] = ..., here_path: _Optional[str] = ..., standby_node_id: _Optional[str] = ...) -> None: ...

class FolderPlace(_message.Message):
    __slots__ = ("kind", "node_id", "name", "usable", "reason", "needs_bytes", "has_bytes", "reason_detail")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    USABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NEEDS_BYTES_FIELD_NUMBER: _ClassVar[int]
    HAS_BYTES_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    node_id: str
    name: str
    usable: bool
    reason: str
    needs_bytes: int
    has_bytes: int
    reason_detail: str
    def __init__(self, kind: _Optional[str] = ..., node_id: _Optional[str] = ..., name: _Optional[str] = ..., usable: _Optional[bool] = ..., reason: _Optional[str] = ..., needs_bytes: _Optional[int] = ..., has_bytes: _Optional[int] = ..., reason_detail: _Optional[str] = ...) -> None: ...

class CheckFolderPlacesResponse(_message.Message):
    __slots__ = ("places",)
    PLACES_FIELD_NUMBER: _ClassVar[int]
    places: _containers.RepeatedCompositeFieldContainer[FolderPlace]
    def __init__(self, places: _Optional[_Iterable[_Union[FolderPlace, _Mapping]]] = ...) -> None: ...

class StartClosureShipmentRequest(_message.Message):
    __slots__ = ("idempotency_key", "target_id", "source_ref", "destination", "closure", "inventory_digest", "prior_revision", "new_revision", "files", "selection_receipt_ref", "selection_digest", "deployment_id", "machine_id", "node_id", "enrollment_generation", "desired_revision")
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
    idempotency_key: str
    target_id: str
    source_ref: str
    destination: str
    closure: _channel_pb2.DependencyClosure
    inventory_digest: str
    prior_revision: str
    new_revision: str
    files: _containers.RepeatedCompositeFieldContainer[_channel_pb2.ClosureFile]
    selection_receipt_ref: str
    selection_digest: str
    deployment_id: str
    machine_id: str
    node_id: str
    enrollment_generation: int
    desired_revision: int
    def __init__(self, idempotency_key: _Optional[str] = ..., target_id: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination: _Optional[str] = ..., closure: _Optional[_Union[_channel_pb2.DependencyClosure, _Mapping]] = ..., inventory_digest: _Optional[str] = ..., prior_revision: _Optional[str] = ..., new_revision: _Optional[str] = ..., files: _Optional[_Iterable[_Union[_channel_pb2.ClosureFile, _Mapping]]] = ..., selection_receipt_ref: _Optional[str] = ..., selection_digest: _Optional[str] = ..., deployment_id: _Optional[str] = ..., machine_id: _Optional[str] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., desired_revision: _Optional[int] = ...) -> None: ...

class StartClosureShipmentResponse(_message.Message):
    __slots__ = ("shipment_id", "state", "closure_digest", "inventory_digest")
    SHIPMENT_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    INVENTORY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    shipment_id: str
    state: str
    closure_digest: str
    inventory_digest: str
    def __init__(self, shipment_id: _Optional[str] = ..., state: _Optional[str] = ..., closure_digest: _Optional[str] = ..., inventory_digest: _Optional[str] = ...) -> None: ...

class GetClosureShipmentRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetClosureShipmentResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: _channel_pb2.ClosureShipmentReceipt
    def __init__(self, receipt: _Optional[_Union[_channel_pb2.ClosureShipmentReceipt, _Mapping]] = ...) -> None: ...

class ClosureShipmentControlResponse(_message.Message):
    __slots__ = ("shipment_id", "action", "queued", "observed_state")
    SHIPMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    QUEUED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_STATE_FIELD_NUMBER: _ClassVar[int]
    shipment_id: str
    action: str
    queued: bool
    observed_state: str
    def __init__(self, shipment_id: _Optional[str] = ..., action: _Optional[str] = ..., queued: _Optional[bool] = ..., observed_state: _Optional[str] = ...) -> None: ...

class DistributeArtifactRequest(_message.Message):
    __slots__ = ("node_id", "name", "source_ref", "destination_path")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_PATH_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    name: str
    source_ref: str
    destination_path: str
    def __init__(self, node_id: _Optional[str] = ..., name: _Optional[str] = ..., source_ref: _Optional[str] = ..., destination_path: _Optional[str] = ...) -> None: ...

class DistributeArtifactResponse(_message.Message):
    __slots__ = ("distribution_id", "dry_run", "status", "delivery_ref")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_REF_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    dry_run: bool
    status: DeliveryStatus
    delivery_ref: str
    def __init__(self, distribution_id: _Optional[str] = ..., dry_run: _Optional[bool] = ..., status: _Optional[_Union[DeliveryStatus, str]] = ..., delivery_ref: _Optional[str] = ...) -> None: ...

class GetDistributionRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetDistributionResponse(_message.Message):
    __slots__ = ("distribution",)
    DISTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    distribution: Distribution
    def __init__(self, distribution: _Optional[_Union[Distribution, _Mapping]] = ...) -> None: ...

class ListDistributionsRequest(_message.Message):
    __slots__ = ("node_id", "limit")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    limit: int
    def __init__(self, node_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListDistributionsResponse(_message.Message):
    __slots__ = ("distributions",)
    DISTRIBUTIONS_FIELD_NUMBER: _ClassVar[int]
    distributions: _containers.RepeatedCompositeFieldContainer[Distribution]
    def __init__(self, distributions: _Optional[_Iterable[_Union[Distribution, _Mapping]]] = ...) -> None: ...

class UploadRunArtifactRequest(_message.Message):
    __slots__ = ("run_id", "name", "media_type", "data")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    name: str
    media_type: str
    data: bytes
    def __init__(self, run_id: _Optional[str] = ..., name: _Optional[str] = ..., media_type: _Optional[str] = ..., data: _Optional[bytes] = ...) -> None: ...

class UploadRunArtifactResponse(_message.Message):
    __slots__ = ("artifact_ref", "size_bytes")
    ARTIFACT_REF_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    artifact_ref: str
    size_bytes: int
    def __init__(self, artifact_ref: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class GetRunArtifactRequest(_message.Message):
    __slots__ = ("run_id", "name")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    name: str
    def __init__(self, run_id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class GetRunArtifactResponse(_message.Message):
    __slots__ = ("run_id", "name", "media_type", "data", "artifact_ref")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_REF_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    name: str
    media_type: str
    data: bytes
    artifact_ref: str
    def __init__(self, run_id: _Optional[str] = ..., name: _Optional[str] = ..., media_type: _Optional[str] = ..., data: _Optional[bytes] = ..., artifact_ref: _Optional[str] = ...) -> None: ...
