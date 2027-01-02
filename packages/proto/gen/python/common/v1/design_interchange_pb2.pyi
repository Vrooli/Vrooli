from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class DesignNodeKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESIGN_NODE_KIND_UNSPECIFIED: _ClassVar[DesignNodeKind]
    DESIGN_NODE_KIND_CONTAINER: _ClassVar[DesignNodeKind]
    DESIGN_NODE_KIND_TEXT: _ClassVar[DesignNodeKind]
    DESIGN_NODE_KIND_IMAGE: _ClassVar[DesignNodeKind]
    DESIGN_NODE_KIND_LINK: _ClassVar[DesignNodeKind]
    DESIGN_NODE_KIND_BUTTON: _ClassVar[DesignNodeKind]

class DesignFidelity(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESIGN_FIDELITY_UNSPECIFIED: _ClassVar[DesignFidelity]
    DESIGN_FIDELITY_SKETCH: _ClassVar[DesignFidelity]
    DESIGN_FIDELITY_ESTIMATE: _ClassVar[DesignFidelity]
    DESIGN_FIDELITY_CAPTURED: _ClassVar[DesignFidelity]
    DESIGN_FIDELITY_COMPOSITED: _ClassVar[DesignFidelity]
    DESIGN_FIDELITY_RENDERED: _ClassVar[DesignFidelity]

class DesignUseStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESIGN_USE_STATUS_UNSPECIFIED: _ClassVar[DesignUseStatus]
    DESIGN_USE_STATUS_UNKNOWN: _ClassVar[DesignUseStatus]
    DESIGN_USE_STATUS_REFERENCE_ONLY: _ClassVar[DesignUseStatus]
    DESIGN_USE_STATUS_LOCAL_RENDER: _ClassVar[DesignUseStatus]
    DESIGN_USE_STATUS_SHIPPING_AUTHORIZED: _ClassVar[DesignUseStatus]
    DESIGN_USE_STATUS_SCENARIO_RUNTIME: _ClassVar[DesignUseStatus]

class DesignApplyResult(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESIGN_APPLY_RESULT_UNSPECIFIED: _ClassVar[DesignApplyResult]
    DESIGN_APPLY_RESULT_APPLIED: _ClassVar[DesignApplyResult]
    DESIGN_APPLY_RESULT_CONFLICT: _ClassVar[DesignApplyResult]
    DESIGN_APPLY_RESULT_UNSUPPORTED: _ClassVar[DesignApplyResult]
    DESIGN_APPLY_RESULT_REFUSED: _ClassVar[DesignApplyResult]

class DesignDispositionStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESIGN_DISPOSITION_STATUS_UNSPECIFIED: _ClassVar[DesignDispositionStatus]
    DESIGN_DISPOSITION_STATUS_MAPPED: _ClassVar[DesignDispositionStatus]
    DESIGN_DISPOSITION_STATUS_NORMALIZED: _ClassVar[DesignDispositionStatus]
    DESIGN_DISPOSITION_STATUS_PRESERVED: _ClassVar[DesignDispositionStatus]
    DESIGN_DISPOSITION_STATUS_UNSUPPORTED: _ClassVar[DesignDispositionStatus]
DESIGN_NODE_KIND_UNSPECIFIED: DesignNodeKind
DESIGN_NODE_KIND_CONTAINER: DesignNodeKind
DESIGN_NODE_KIND_TEXT: DesignNodeKind
DESIGN_NODE_KIND_IMAGE: DesignNodeKind
DESIGN_NODE_KIND_LINK: DesignNodeKind
DESIGN_NODE_KIND_BUTTON: DesignNodeKind
DESIGN_FIDELITY_UNSPECIFIED: DesignFidelity
DESIGN_FIDELITY_SKETCH: DesignFidelity
DESIGN_FIDELITY_ESTIMATE: DesignFidelity
DESIGN_FIDELITY_CAPTURED: DesignFidelity
DESIGN_FIDELITY_COMPOSITED: DesignFidelity
DESIGN_FIDELITY_RENDERED: DesignFidelity
DESIGN_USE_STATUS_UNSPECIFIED: DesignUseStatus
DESIGN_USE_STATUS_UNKNOWN: DesignUseStatus
DESIGN_USE_STATUS_REFERENCE_ONLY: DesignUseStatus
DESIGN_USE_STATUS_LOCAL_RENDER: DesignUseStatus
DESIGN_USE_STATUS_SHIPPING_AUTHORIZED: DesignUseStatus
DESIGN_USE_STATUS_SCENARIO_RUNTIME: DesignUseStatus
DESIGN_APPLY_RESULT_UNSPECIFIED: DesignApplyResult
DESIGN_APPLY_RESULT_APPLIED: DesignApplyResult
DESIGN_APPLY_RESULT_CONFLICT: DesignApplyResult
DESIGN_APPLY_RESULT_UNSUPPORTED: DesignApplyResult
DESIGN_APPLY_RESULT_REFUSED: DesignApplyResult
DESIGN_DISPOSITION_STATUS_UNSPECIFIED: DesignDispositionStatus
DESIGN_DISPOSITION_STATUS_MAPPED: DesignDispositionStatus
DESIGN_DISPOSITION_STATUS_NORMALIZED: DesignDispositionStatus
DESIGN_DISPOSITION_STATUS_PRESERVED: DesignDispositionStatus
DESIGN_DISPOSITION_STATUS_UNSUPPORTED: DesignDispositionStatus

class DesignInterchangePacket(_message.Message):
    __slots__ = ("schema", "packet_id", "source", "target", "native_payload", "regions", "variants", "artifacts", "materials", "lineage", "receipt", "observation", "token_set")
    SCHEMA_FIELD_NUMBER: _ClassVar[int]
    PACKET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NATIVE_PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    VARIANTS_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    MATERIALS_FIELD_NUMBER: _ClassVar[int]
    LINEAGE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_FIELD_NUMBER: _ClassVar[int]
    TOKEN_SET_FIELD_NUMBER: _ClassVar[int]
    schema: str
    packet_id: str
    source: DesignOwnerIdentity
    target: DesignTargetIdentity
    native_payload: DesignPayloadRef
    regions: _containers.RepeatedCompositeFieldContainer[DesignRegion]
    variants: _containers.RepeatedCompositeFieldContainer[DesignVariant]
    artifacts: _containers.RepeatedCompositeFieldContainer[DesignArtifact]
    materials: _containers.RepeatedCompositeFieldContainer[DesignMaterial]
    lineage: DesignLineage
    receipt: DesignAdapterReceipt
    observation: DesignObservation
    token_set: DesignTokenSet
    def __init__(self, schema: _Optional[str] = ..., packet_id: _Optional[str] = ..., source: _Optional[_Union[DesignOwnerIdentity, _Mapping]] = ..., target: _Optional[_Union[DesignTargetIdentity, _Mapping]] = ..., native_payload: _Optional[_Union[DesignPayloadRef, _Mapping]] = ..., regions: _Optional[_Iterable[_Union[DesignRegion, _Mapping]]] = ..., variants: _Optional[_Iterable[_Union[DesignVariant, _Mapping]]] = ..., artifacts: _Optional[_Iterable[_Union[DesignArtifact, _Mapping]]] = ..., materials: _Optional[_Iterable[_Union[DesignMaterial, _Mapping]]] = ..., lineage: _Optional[_Union[DesignLineage, _Mapping]] = ..., receipt: _Optional[_Union[DesignAdapterReceipt, _Mapping]] = ..., observation: _Optional[_Union[DesignObservation, _Mapping]] = ..., token_set: _Optional[_Union[DesignTokenSet, _Mapping]] = ...) -> None: ...

class DesignOwnerIdentity(_message.Message):
    __slots__ = ("owner", "document_id", "revision", "content_sha256", "source_uri")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URI_FIELD_NUMBER: _ClassVar[int]
    owner: str
    document_id: str
    revision: str
    content_sha256: str
    source_uri: str
    def __init__(self, owner: _Optional[str] = ..., document_id: _Optional[str] = ..., revision: _Optional[str] = ..., content_sha256: _Optional[str] = ..., source_uri: _Optional[str] = ...) -> None: ...

class DesignTargetIdentity(_message.Message):
    __slots__ = ("owner", "document_id", "revision", "content_sha256", "region_id")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    REGION_ID_FIELD_NUMBER: _ClassVar[int]
    owner: str
    document_id: str
    revision: str
    content_sha256: str
    region_id: str
    def __init__(self, owner: _Optional[str] = ..., document_id: _Optional[str] = ..., revision: _Optional[str] = ..., content_sha256: _Optional[str] = ..., region_id: _Optional[str] = ...) -> None: ...

class DesignPayloadRef(_message.Message):
    __slots__ = ("path", "media_type", "format", "schema", "content_sha256", "size_bytes")
    PATH_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    path: str
    media_type: str
    format: str
    schema: str
    content_sha256: str
    size_bytes: int
    def __init__(self, path: _Optional[str] = ..., media_type: _Optional[str] = ..., format: _Optional[str] = ..., schema: _Optional[str] = ..., content_sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class DesignRegion(_message.Message):
    __slots__ = ("id", "selector_format", "selector", "base_sha256", "nodes")
    ID_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FORMAT_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    BASE_SHA256_FIELD_NUMBER: _ClassVar[int]
    NODES_FIELD_NUMBER: _ClassVar[int]
    id: str
    selector_format: str
    selector: str
    base_sha256: str
    nodes: _containers.RepeatedCompositeFieldContainer[DesignNode]
    def __init__(self, id: _Optional[str] = ..., selector_format: _Optional[str] = ..., selector: _Optional[str] = ..., base_sha256: _Optional[str] = ..., nodes: _Optional[_Iterable[_Union[DesignNode, _Mapping]]] = ...) -> None: ...

class DesignNode(_message.Message):
    __slots__ = ("id", "kind", "text", "asset_ref", "destination", "tokens", "attributes", "children")
    class TokensEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    class AttributesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    ASSET_REF_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    TOKENS_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    CHILDREN_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: DesignNodeKind
    text: str
    asset_ref: str
    destination: str
    tokens: _containers.ScalarMap[str, str]
    attributes: _containers.ScalarMap[str, str]
    children: _containers.RepeatedCompositeFieldContainer[DesignNode]
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[DesignNodeKind, str]] = ..., text: _Optional[str] = ..., asset_ref: _Optional[str] = ..., destination: _Optional[str] = ..., tokens: _Optional[_Mapping[str, str]] = ..., attributes: _Optional[_Mapping[str, str]] = ..., children: _Optional[_Iterable[_Union[DesignNode, _Mapping]]] = ...) -> None: ...

class DesignVariant(_message.Message):
    __slots__ = ("kind", "id", "label", "viewport_width", "viewport_height")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    label: str
    viewport_width: int
    viewport_height: int
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., label: _Optional[str] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ...) -> None: ...

class DesignObservation(_message.Message):
    __slots__ = ("route", "state_id", "data_ref", "capture_id", "viewport_width", "viewport_height", "device_kind", "backend", "chrome_status", "data_sha256", "data_media_type", "requested_capabilities", "observed_capabilities", "id", "data_path", "data_size_bytes")
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    DATA_REF_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    DEVICE_KIND_FIELD_NUMBER: _ClassVar[int]
    BACKEND_FIELD_NUMBER: _ClassVar[int]
    CHROME_STATUS_FIELD_NUMBER: _ClassVar[int]
    DATA_SHA256_FIELD_NUMBER: _ClassVar[int]
    DATA_MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    DATA_PATH_FIELD_NUMBER: _ClassVar[int]
    DATA_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    route: str
    state_id: str
    data_ref: str
    capture_id: str
    viewport_width: int
    viewport_height: int
    device_kind: str
    backend: str
    chrome_status: str
    data_sha256: str
    data_media_type: str
    requested_capabilities: _containers.RepeatedScalarFieldContainer[str]
    observed_capabilities: _containers.RepeatedScalarFieldContainer[str]
    id: str
    data_path: str
    data_size_bytes: int
    def __init__(self, route: _Optional[str] = ..., state_id: _Optional[str] = ..., data_ref: _Optional[str] = ..., capture_id: _Optional[str] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ..., device_kind: _Optional[str] = ..., backend: _Optional[str] = ..., chrome_status: _Optional[str] = ..., data_sha256: _Optional[str] = ..., data_media_type: _Optional[str] = ..., requested_capabilities: _Optional[_Iterable[str]] = ..., observed_capabilities: _Optional[_Iterable[str]] = ..., id: _Optional[str] = ..., data_path: _Optional[str] = ..., data_size_bytes: _Optional[int] = ...) -> None: ...

class DesignTokenSet(_message.Message):
    __slots__ = ("owner", "id", "revision", "content_sha256", "tokens")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    TOKENS_FIELD_NUMBER: _ClassVar[int]
    owner: str
    id: str
    revision: str
    content_sha256: str
    tokens: _containers.RepeatedCompositeFieldContainer[DesignToken]
    def __init__(self, owner: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[str] = ..., content_sha256: _Optional[str] = ..., tokens: _Optional[_Iterable[_Union[DesignToken, _Mapping]]] = ...) -> None: ...

class DesignToken(_message.Message):
    __slots__ = ("name", "value", "value_kind")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    VALUE_KIND_FIELD_NUMBER: _ClassVar[int]
    name: str
    value: str
    value_kind: str
    def __init__(self, name: _Optional[str] = ..., value: _Optional[str] = ..., value_kind: _Optional[str] = ...) -> None: ...

class DesignArtifact(_message.Message):
    __slots__ = ("role", "path", "media_type", "content_sha256", "size_bytes", "fidelity", "observation_id")
    ROLE_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    FIDELITY_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_ID_FIELD_NUMBER: _ClassVar[int]
    role: str
    path: str
    media_type: str
    content_sha256: str
    size_bytes: int
    fidelity: DesignFidelity
    observation_id: str
    def __init__(self, role: _Optional[str] = ..., path: _Optional[str] = ..., media_type: _Optional[str] = ..., content_sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ..., fidelity: _Optional[_Union[DesignFidelity, str]] = ..., observation_id: _Optional[str] = ...) -> None: ...

class DesignMaterial(_message.Message):
    __slots__ = ("ref", "content_sha256", "source_uri", "license_id", "attribution", "use_status", "evidence_ref", "path", "media_type", "license_uri")
    REF_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URI_FIELD_NUMBER: _ClassVar[int]
    LICENSE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    USE_STATUS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REF_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    LICENSE_URI_FIELD_NUMBER: _ClassVar[int]
    ref: str
    content_sha256: str
    source_uri: str
    license_id: str
    attribution: str
    use_status: DesignUseStatus
    evidence_ref: str
    path: str
    media_type: str
    license_uri: str
    def __init__(self, ref: _Optional[str] = ..., content_sha256: _Optional[str] = ..., source_uri: _Optional[str] = ..., license_id: _Optional[str] = ..., attribution: _Optional[str] = ..., use_status: _Optional[_Union[DesignUseStatus, str]] = ..., evidence_ref: _Optional[str] = ..., path: _Optional[str] = ..., media_type: _Optional[str] = ..., license_uri: _Optional[str] = ...) -> None: ...

class DesignLineage(_message.Message):
    __slots__ = ("parent_packet_id", "source_base_sha256", "target_base_revision", "target_base_sha256")
    PARENT_PACKET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_BASE_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    TARGET_BASE_SHA256_FIELD_NUMBER: _ClassVar[int]
    parent_packet_id: str
    source_base_sha256: str
    target_base_revision: str
    target_base_sha256: str
    def __init__(self, parent_packet_id: _Optional[str] = ..., source_base_sha256: _Optional[str] = ..., target_base_revision: _Optional[str] = ..., target_base_sha256: _Optional[str] = ...) -> None: ...

class DesignAdapterReceipt(_message.Message):
    __slots__ = ("adapter", "adapter_version", "source_sha256", "target_revision", "target_sha256", "result", "dispositions", "conflicts")
    ADAPTER_FIELD_NUMBER: _ClassVar[int]
    ADAPTER_VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_REVISION_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    DISPOSITIONS_FIELD_NUMBER: _ClassVar[int]
    CONFLICTS_FIELD_NUMBER: _ClassVar[int]
    adapter: str
    adapter_version: str
    source_sha256: str
    target_revision: str
    target_sha256: str
    result: DesignApplyResult
    dispositions: _containers.RepeatedCompositeFieldContainer[DesignDisposition]
    conflicts: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, adapter: _Optional[str] = ..., adapter_version: _Optional[str] = ..., source_sha256: _Optional[str] = ..., target_revision: _Optional[str] = ..., target_sha256: _Optional[str] = ..., result: _Optional[_Union[DesignApplyResult, str]] = ..., dispositions: _Optional[_Iterable[_Union[DesignDisposition, _Mapping]]] = ..., conflicts: _Optional[_Iterable[str]] = ...) -> None: ...

class DesignDisposition(_message.Message):
    __slots__ = ("source_path", "target_path", "status", "reason")
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    TARGET_PATH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    source_path: str
    target_path: str
    status: DesignDispositionStatus
    reason: str
    def __init__(self, source_path: _Optional[str] = ..., target_path: _Optional[str] = ..., status: _Optional[_Union[DesignDispositionStatus, str]] = ..., reason: _Optional[str] = ...) -> None: ...
