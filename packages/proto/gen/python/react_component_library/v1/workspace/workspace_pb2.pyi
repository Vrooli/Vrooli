from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class WorkspaceProvenance(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORKSPACE_PROVENANCE_UNSPECIFIED: _ClassVar[WorkspaceProvenance]
    WORKSPACE_PROVENANCE_AUTHORED: _ClassVar[WorkspaceProvenance]
    WORKSPACE_PROVENANCE_CURATED: _ClassVar[WorkspaceProvenance]
    WORKSPACE_PROVENANCE_IMPORTED: _ClassVar[WorkspaceProvenance]
    WORKSPACE_PROVENANCE_FORKED: _ClassVar[WorkspaceProvenance]

class DisplayDevice(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DISPLAY_DEVICE_UNSPECIFIED: _ClassVar[DisplayDevice]
    DISPLAY_DEVICE_DESKTOP: _ClassVar[DisplayDevice]
    DISPLAY_DEVICE_TABLET: _ClassVar[DisplayDevice]
    DISPLAY_DEVICE_PHONE: _ClassVar[DisplayDevice]

class StateStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STATE_STATUS_UNSPECIFIED: _ClassVar[StateStatus]
    STATE_STATUS_DRAFT: _ClassVar[StateStatus]
    STATE_STATUS_READY: _ClassVar[StateStatus]
    STATE_STATUS_CAPTURED: _ClassVar[StateStatus]

class WorkspacePageSourceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORKSPACE_PAGE_SOURCE_KIND_UNSPECIFIED: _ClassVar[WorkspacePageSourceKind]
    WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL: _ClassVar[WorkspacePageSourceKind]

class WorkspaceAssetRightsStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED: _ClassVar[WorkspaceAssetRightsStatus]
    WORKSPACE_ASSET_RIGHTS_STATUS_REFERENCE_ONLY: _ClassVar[WorkspaceAssetRightsStatus]
    WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO: _ClassVar[WorkspaceAssetRightsStatus]
    WORKSPACE_ASSET_RIGHTS_STATUS_PROHIBITED: _ClassVar[WorkspaceAssetRightsStatus]
WORKSPACE_PROVENANCE_UNSPECIFIED: WorkspaceProvenance
WORKSPACE_PROVENANCE_AUTHORED: WorkspaceProvenance
WORKSPACE_PROVENANCE_CURATED: WorkspaceProvenance
WORKSPACE_PROVENANCE_IMPORTED: WorkspaceProvenance
WORKSPACE_PROVENANCE_FORKED: WorkspaceProvenance
DISPLAY_DEVICE_UNSPECIFIED: DisplayDevice
DISPLAY_DEVICE_DESKTOP: DisplayDevice
DISPLAY_DEVICE_TABLET: DisplayDevice
DISPLAY_DEVICE_PHONE: DisplayDevice
STATE_STATUS_UNSPECIFIED: StateStatus
STATE_STATUS_DRAFT: StateStatus
STATE_STATUS_READY: StateStatus
STATE_STATUS_CAPTURED: StateStatus
WORKSPACE_PAGE_SOURCE_KIND_UNSPECIFIED: WorkspacePageSourceKind
WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL: WorkspacePageSourceKind
WORKSPACE_ASSET_RIGHTS_STATUS_UNSPECIFIED: WorkspaceAssetRightsStatus
WORKSPACE_ASSET_RIGHTS_STATUS_REFERENCE_ONLY: WorkspaceAssetRightsStatus
WORKSPACE_ASSET_RIGHTS_STATUS_CLEARED_FOR_SCENARIO: WorkspaceAssetRightsStatus
WORKSPACE_ASSET_RIGHTS_STATUS_PROHIBITED: WorkspaceAssetRightsStatus

class Workspace(_message.Message):
    __slots__ = ("id", "name", "summary", "provenance", "tags", "binding_scenario", "binding_page", "theme_json", "options_json", "revision", "created_at", "updated_at", "pages", "origin_workspace_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    BINDING_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    BINDING_PAGE_FIELD_NUMBER: _ClassVar[int]
    THEME_JSON_FIELD_NUMBER: _ClassVar[int]
    OPTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    PAGES_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    summary: str
    provenance: WorkspaceProvenance
    tags: _containers.RepeatedScalarFieldContainer[str]
    binding_scenario: str
    binding_page: str
    theme_json: str
    options_json: str
    revision: int
    created_at: str
    updated_at: str
    pages: _containers.RepeatedCompositeFieldContainer[WorkspacePage]
    origin_workspace_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., summary: _Optional[str] = ..., provenance: _Optional[_Union[WorkspaceProvenance, str]] = ..., tags: _Optional[_Iterable[str]] = ..., binding_scenario: _Optional[str] = ..., binding_page: _Optional[str] = ..., theme_json: _Optional[str] = ..., options_json: _Optional[str] = ..., revision: _Optional[int] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ..., pages: _Optional[_Iterable[_Union[WorkspacePage, _Mapping]]] = ..., origin_workspace_id: _Optional[str] = ...) -> None: ...

class WorkspaceSummary(_message.Message):
    __slots__ = ("id", "name", "summary", "provenance", "tags", "binding_scenario", "binding_page", "page_count", "display_count", "state_count", "revision", "created_at", "updated_at", "origin_workspace_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    BINDING_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    BINDING_PAGE_FIELD_NUMBER: _ClassVar[int]
    PAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    STATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    summary: str
    provenance: WorkspaceProvenance
    tags: _containers.RepeatedScalarFieldContainer[str]
    binding_scenario: str
    binding_page: str
    page_count: int
    display_count: int
    state_count: int
    revision: int
    created_at: str
    updated_at: str
    origin_workspace_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., summary: _Optional[str] = ..., provenance: _Optional[_Union[WorkspaceProvenance, str]] = ..., tags: _Optional[_Iterable[str]] = ..., binding_scenario: _Optional[str] = ..., binding_page: _Optional[str] = ..., page_count: _Optional[int] = ..., display_count: _Optional[int] = ..., state_count: _Optional[int] = ..., revision: _Optional[int] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ..., origin_workspace_id: _Optional[str] = ...) -> None: ...

class WorkspacePage(_message.Message):
    __slots__ = ("id", "name", "route", "page_type_id", "sort_order", "spec_json", "displays", "source_identity")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    SORT_ORDER_FIELD_NUMBER: _ClassVar[int]
    SPEC_JSON_FIELD_NUMBER: _ClassVar[int]
    DISPLAYS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_IDENTITY_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    route: str
    page_type_id: str
    sort_order: int
    spec_json: str
    displays: _containers.RepeatedCompositeFieldContainer[WorkspaceDisplay]
    source_identity: WorkspacePageSourceIdentity
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., route: _Optional[str] = ..., page_type_id: _Optional[str] = ..., sort_order: _Optional[int] = ..., spec_json: _Optional[str] = ..., displays: _Optional[_Iterable[_Union[WorkspaceDisplay, _Mapping]]] = ..., source_identity: _Optional[_Union[WorkspacePageSourceIdentity, _Mapping]] = ...) -> None: ...

class WorkspacePageSourceIdentity(_message.Message):
    __slots__ = ("schema_version", "kind", "source_uri", "source_revision", "source_digest_sha256", "capture_id", "capture_manifest_sha256", "captured_at", "source_build_id", "mapped_page_digest_sha256")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URI_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_BUILD_ID_FIELD_NUMBER: _ClassVar[int]
    MAPPED_PAGE_DIGEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    kind: WorkspacePageSourceKind
    source_uri: str
    source_revision: str
    source_digest_sha256: str
    capture_id: str
    capture_manifest_sha256: str
    captured_at: str
    source_build_id: str
    mapped_page_digest_sha256: str
    def __init__(self, schema_version: _Optional[str] = ..., kind: _Optional[_Union[WorkspacePageSourceKind, str]] = ..., source_uri: _Optional[str] = ..., source_revision: _Optional[str] = ..., source_digest_sha256: _Optional[str] = ..., capture_id: _Optional[str] = ..., capture_manifest_sha256: _Optional[str] = ..., captured_at: _Optional[str] = ..., source_build_id: _Optional[str] = ..., mapped_page_digest_sha256: _Optional[str] = ...) -> None: ...

class WorkspaceDisplay(_message.Message):
    __slots__ = ("id", "device", "width", "height", "sort_order", "states")
    ID_FIELD_NUMBER: _ClassVar[int]
    DEVICE_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SORT_ORDER_FIELD_NUMBER: _ClassVar[int]
    STATES_FIELD_NUMBER: _ClassVar[int]
    id: str
    device: DisplayDevice
    width: int
    height: int
    sort_order: int
    states: _containers.RepeatedCompositeFieldContainer[WorkspaceState]
    def __init__(self, id: _Optional[str] = ..., device: _Optional[_Union[DisplayDevice, str]] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., sort_order: _Optional[int] = ..., states: _Optional[_Iterable[_Union[WorkspaceState, _Mapping]]] = ...) -> None: ...

class WorkspaceState(_message.Message):
    __slots__ = ("id", "name", "args_json", "scenario_data_json", "status", "capture_id", "sort_order")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ARGS_JSON_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_DATA_JSON_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    SORT_ORDER_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    args_json: str
    scenario_data_json: str
    status: StateStatus
    capture_id: str
    sort_order: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., args_json: _Optional[str] = ..., scenario_data_json: _Optional[str] = ..., status: _Optional[_Union[StateStatus, str]] = ..., capture_id: _Optional[str] = ..., sort_order: _Optional[int] = ...) -> None: ...

class WorkspaceSourceBaseline(_message.Message):
    __slots__ = ("id", "workspace_id", "state_id", "asset_id", "sha256", "source_locator", "created_at", "accepted_at", "accepted_by")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LOCATOR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_AT_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_BY_FIELD_NUMBER: _ClassVar[int]
    id: str
    workspace_id: str
    state_id: str
    asset_id: str
    sha256: str
    source_locator: str
    created_at: str
    accepted_at: str
    accepted_by: str
    def __init__(self, id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., sha256: _Optional[str] = ..., source_locator: _Optional[str] = ..., created_at: _Optional[str] = ..., accepted_at: _Optional[str] = ..., accepted_by: _Optional[str] = ...) -> None: ...

class ListWorkspaceSourceBaselinesRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class ListWorkspaceSourceBaselinesResponse(_message.Message):
    __slots__ = ("candidates", "accepted")
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    candidates: _containers.RepeatedCompositeFieldContainer[WorkspaceSourceBaseline]
    accepted: WorkspaceSourceBaseline
    def __init__(self, candidates: _Optional[_Iterable[_Union[WorkspaceSourceBaseline, _Mapping]]] = ..., accepted: _Optional[_Union[WorkspaceSourceBaseline, _Mapping]] = ...) -> None: ...

class CreateWorkspaceSourceBaselineRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id", "asset_id", "source_locator")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LOCATOR_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    asset_id: str
    source_locator: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., source_locator: _Optional[str] = ...) -> None: ...

class AcceptWorkspaceSourceBaselineRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id", "baseline_id", "accepted_by")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    BASELINE_ID_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_BY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    baseline_id: str
    accepted_by: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., baseline_id: _Optional[str] = ..., accepted_by: _Optional[str] = ...) -> None: ...

class ListWorkspacesRequest(_message.Message):
    __slots__ = ("provenance", "query", "limit")
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    provenance: WorkspaceProvenance
    query: str
    limit: int
    def __init__(self, provenance: _Optional[_Union[WorkspaceProvenance, str]] = ..., query: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListWorkspacesResponse(_message.Message):
    __slots__ = ("workspaces",)
    WORKSPACES_FIELD_NUMBER: _ClassVar[int]
    workspaces: _containers.RepeatedCompositeFieldContainer[WorkspaceSummary]
    def __init__(self, workspaces: _Optional[_Iterable[_Union[WorkspaceSummary, _Mapping]]] = ...) -> None: ...

class GetWorkspaceRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetWorkspaceResponse(_message.Message):
    __slots__ = ("workspace",)
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ...) -> None: ...

class CreateWorkspaceRequest(_message.Message):
    __slots__ = ("name", "summary", "provenance", "tags", "binding_scenario", "binding_page", "pages", "theme_json", "options_json")
    NAME_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    BINDING_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    BINDING_PAGE_FIELD_NUMBER: _ClassVar[int]
    PAGES_FIELD_NUMBER: _ClassVar[int]
    THEME_JSON_FIELD_NUMBER: _ClassVar[int]
    OPTIONS_JSON_FIELD_NUMBER: _ClassVar[int]
    name: str
    summary: str
    provenance: WorkspaceProvenance
    tags: _containers.RepeatedScalarFieldContainer[str]
    binding_scenario: str
    binding_page: str
    pages: _containers.RepeatedCompositeFieldContainer[WorkspacePage]
    theme_json: str
    options_json: str
    def __init__(self, name: _Optional[str] = ..., summary: _Optional[str] = ..., provenance: _Optional[_Union[WorkspaceProvenance, str]] = ..., tags: _Optional[_Iterable[str]] = ..., binding_scenario: _Optional[str] = ..., binding_page: _Optional[str] = ..., pages: _Optional[_Iterable[_Union[WorkspacePage, _Mapping]]] = ..., theme_json: _Optional[str] = ..., options_json: _Optional[str] = ...) -> None: ...

class CreateWorkspaceResponse(_message.Message):
    __slots__ = ("workspace",)
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ...) -> None: ...

class CreateWorkspaceWithAssetRequest(_message.Message):
    __slots__ = ("workspace", "asset_name", "asset_mime", "asset_data", "asset_fidelity", "idempotency_key")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    ASSET_NAME_FIELD_NUMBER: _ClassVar[int]
    ASSET_MIME_FIELD_NUMBER: _ClassVar[int]
    ASSET_DATA_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIDELITY_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    workspace: CreateWorkspaceRequest
    asset_name: str
    asset_mime: str
    asset_data: bytes
    asset_fidelity: str
    idempotency_key: str
    def __init__(self, workspace: _Optional[_Union[CreateWorkspaceRequest, _Mapping]] = ..., asset_name: _Optional[str] = ..., asset_mime: _Optional[str] = ..., asset_data: _Optional[bytes] = ..., asset_fidelity: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class CreateWorkspaceWithAssetResponse(_message.Message):
    __slots__ = ("workspace", "asset")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    asset: WorkspaceAsset
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ..., asset: _Optional[_Union[WorkspaceAsset, _Mapping]] = ...) -> None: ...

class SaveWorkspaceRequest(_message.Message):
    __slots__ = ("workspace", "base_revision", "actor")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    base_revision: int
    actor: str
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ..., base_revision: _Optional[int] = ..., actor: _Optional[str] = ...) -> None: ...

class SaveWorkspaceResponse(_message.Message):
    __slots__ = ("workspace",)
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ...) -> None: ...

class SaveWorkspaceWithAssetRequest(_message.Message):
    __slots__ = ("workspace", "base_revision", "actor", "asset_name", "asset_mime", "asset_data", "asset_fidelity")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    ASSET_NAME_FIELD_NUMBER: _ClassVar[int]
    ASSET_MIME_FIELD_NUMBER: _ClassVar[int]
    ASSET_DATA_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIDELITY_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    base_revision: int
    actor: str
    asset_name: str
    asset_mime: str
    asset_data: bytes
    asset_fidelity: str
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ..., base_revision: _Optional[int] = ..., actor: _Optional[str] = ..., asset_name: _Optional[str] = ..., asset_mime: _Optional[str] = ..., asset_data: _Optional[bytes] = ..., asset_fidelity: _Optional[str] = ...) -> None: ...

class SaveWorkspaceWithAssetResponse(_message.Message):
    __slots__ = ("workspace", "asset")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    asset: WorkspaceAsset
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ..., asset: _Optional[_Union[WorkspaceAsset, _Mapping]] = ...) -> None: ...

class DeleteWorkspaceRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteWorkspaceResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: bool
    def __init__(self, deleted: _Optional[bool] = ...) -> None: ...

class ForkWorkspaceRequest(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class ForkWorkspaceResponse(_message.Message):
    __slots__ = ("workspace",)
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ...) -> None: ...

class ValidateWorkspaceRequest(_message.Message):
    __slots__ = ("workspace",)
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    workspace: Workspace
    def __init__(self, workspace: _Optional[_Union[Workspace, _Mapping]] = ...) -> None: ...

class ValidationIssue(_message.Message):
    __slots__ = ("path", "message")
    PATH_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    path: str
    message: str
    def __init__(self, path: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

class ValidateWorkspaceResponse(_message.Message):
    __slots__ = ("valid", "issues")
    VALID_FIELD_NUMBER: _ClassVar[int]
    ISSUES_FIELD_NUMBER: _ClassVar[int]
    valid: bool
    issues: _containers.RepeatedCompositeFieldContainer[ValidationIssue]
    def __init__(self, valid: _Optional[bool] = ..., issues: _Optional[_Iterable[_Union[ValidationIssue, _Mapping]]] = ...) -> None: ...

class WorkspaceRevision(_message.Message):
    __slots__ = ("revision", "snapshot_json", "actor", "created_at")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_JSON_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    revision: int
    snapshot_json: str
    actor: str
    created_at: str
    def __init__(self, revision: _Optional[int] = ..., snapshot_json: _Optional[str] = ..., actor: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...

class ListWorkspaceRevisionsRequest(_message.Message):
    __slots__ = ("id", "limit")
    ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    id: str
    limit: int
    def __init__(self, id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListWorkspaceRevisionsResponse(_message.Message):
    __slots__ = ("revisions",)
    REVISIONS_FIELD_NUMBER: _ClassVar[int]
    revisions: _containers.RepeatedCompositeFieldContainer[WorkspaceRevision]
    def __init__(self, revisions: _Optional[_Iterable[_Union[WorkspaceRevision, _Mapping]]] = ...) -> None: ...

class WorkspaceAssistState(_message.Message):
    __slots__ = ("display_id", "state_id")
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    display_id: str
    state_id: str
    def __init__(self, display_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class WorkspaceAssistScope(_message.Message):
    __slots__ = ("kind", "display_id", "node_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    kind: str
    display_id: str
    node_id: str
    def __init__(self, kind: _Optional[str] = ..., display_id: _Optional[str] = ..., node_id: _Optional[str] = ...) -> None: ...

class AssistWorkspaceRequest(_message.Message):
    __slots__ = ("id", "base_revision", "page_id", "active_states", "prompt", "scope", "idempotency_key")
    ID_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PAGE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STATES_FIELD_NUMBER: _ClassVar[int]
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    id: str
    base_revision: int
    page_id: str
    active_states: _containers.RepeatedCompositeFieldContainer[WorkspaceAssistState]
    prompt: str
    scope: WorkspaceAssistScope
    idempotency_key: str
    def __init__(self, id: _Optional[str] = ..., base_revision: _Optional[int] = ..., page_id: _Optional[str] = ..., active_states: _Optional[_Iterable[_Union[WorkspaceAssistState, _Mapping]]] = ..., prompt: _Optional[str] = ..., scope: _Optional[_Union[WorkspaceAssistScope, _Mapping]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class WorkspaceAssistOperation(_message.Message):
    __slots__ = ("id", "state", "provider", "model", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    provider: str
    model: str
    detail: str
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., provider: _Optional[str] = ..., model: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class AssistWorkspaceResponse(_message.Message):
    __slots__ = ("revision", "operation", "proposal_json")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_JSON_FIELD_NUMBER: _ClassVar[int]
    revision: int
    operation: WorkspaceAssistOperation
    proposal_json: str
    def __init__(self, revision: _Optional[int] = ..., operation: _Optional[_Union[WorkspaceAssistOperation, _Mapping]] = ..., proposal_json: _Optional[str] = ...) -> None: ...

class WorkspaceAsset(_message.Message):
    __slots__ = ("id", "workspace_id", "name", "mime", "bytes", "width", "height", "fidelity", "added_at", "url", "rights", "sha256", "rights_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    MIME_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    FIDELITY_FIELD_NUMBER: _ClassVar[int]
    ADDED_AT_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    workspace_id: str
    name: str
    mime: str
    bytes: int
    width: int
    height: int
    fidelity: str
    added_at: str
    url: str
    rights: WorkspaceAssetRights
    sha256: str
    rights_revision: int
    def __init__(self, id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., name: _Optional[str] = ..., mime: _Optional[str] = ..., bytes: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., fidelity: _Optional[str] = ..., added_at: _Optional[str] = ..., url: _Optional[str] = ..., rights: _Optional[_Union[WorkspaceAssetRights, _Mapping]] = ..., sha256: _Optional[str] = ..., rights_revision: _Optional[int] = ...) -> None: ...

class WorkspaceAssetRights(_message.Message):
    __slots__ = ("status", "source_locator", "source_revision", "license_id", "license_url", "attribution", "allowed_uses", "recorded_by", "recorded_at", "schema_version")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LOCATOR_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    LICENSE_ID_FIELD_NUMBER: _ClassVar[int]
    LICENSE_URL_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_USES_FIELD_NUMBER: _ClassVar[int]
    RECORDED_BY_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    status: WorkspaceAssetRightsStatus
    source_locator: str
    source_revision: str
    license_id: str
    license_url: str
    attribution: str
    allowed_uses: _containers.RepeatedScalarFieldContainer[str]
    recorded_by: str
    recorded_at: str
    schema_version: str
    def __init__(self, status: _Optional[_Union[WorkspaceAssetRightsStatus, str]] = ..., source_locator: _Optional[str] = ..., source_revision: _Optional[str] = ..., license_id: _Optional[str] = ..., license_url: _Optional[str] = ..., attribution: _Optional[str] = ..., allowed_uses: _Optional[_Iterable[str]] = ..., recorded_by: _Optional[str] = ..., recorded_at: _Optional[str] = ..., schema_version: _Optional[str] = ...) -> None: ...

class ListWorkspaceAssetsRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListWorkspaceAssetsResponse(_message.Message):
    __slots__ = ("assets",)
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[WorkspaceAsset]
    def __init__(self, assets: _Optional[_Iterable[_Union[WorkspaceAsset, _Mapping]]] = ...) -> None: ...

class ListAllWorkspaceAssetsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAllWorkspaceAssetsResponse(_message.Message):
    __slots__ = ("assets",)
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[WorkspaceAsset]
    def __init__(self, assets: _Optional[_Iterable[_Union[WorkspaceAsset, _Mapping]]] = ...) -> None: ...

class CreateWorkspaceAssetRequest(_message.Message):
    __slots__ = ("workspace_id", "name", "mime", "data", "fidelity")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    MIME_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    FIDELITY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    name: str
    mime: str
    data: bytes
    fidelity: str
    def __init__(self, workspace_id: _Optional[str] = ..., name: _Optional[str] = ..., mime: _Optional[str] = ..., data: _Optional[bytes] = ..., fidelity: _Optional[str] = ...) -> None: ...

class CreateWorkspaceAssetResponse(_message.Message):
    __slots__ = ("asset",)
    ASSET_FIELD_NUMBER: _ClassVar[int]
    asset: WorkspaceAsset
    def __init__(self, asset: _Optional[_Union[WorkspaceAsset, _Mapping]] = ...) -> None: ...

class SetWorkspaceAssetRightsRequest(_message.Message):
    __slots__ = ("workspace_id", "asset_id", "base_revision", "actor", "rights")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    asset_id: str
    base_revision: int
    actor: str
    rights: WorkspaceAssetRights
    def __init__(self, workspace_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., base_revision: _Optional[int] = ..., actor: _Optional[str] = ..., rights: _Optional[_Union[WorkspaceAssetRights, _Mapping]] = ...) -> None: ...

class SetWorkspaceAssetRightsResponse(_message.Message):
    __slots__ = ("asset",)
    ASSET_FIELD_NUMBER: _ClassVar[int]
    asset: WorkspaceAsset
    def __init__(self, asset: _Optional[_Union[WorkspaceAsset, _Mapping]] = ...) -> None: ...

class DeleteWorkspaceAssetRequest(_message.Message):
    __slots__ = ("workspace_id", "asset_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    asset_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., asset_id: _Optional[str] = ...) -> None: ...

class DeleteWorkspaceAssetResponse(_message.Message):
    __slots__ = ("deleted",)
    DELETED_FIELD_NUMBER: _ClassVar[int]
    deleted: bool
    def __init__(self, deleted: _Optional[bool] = ...) -> None: ...

class CaptureWorkspaceStateRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "page_id", "display_id", "state_id", "attempt_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    PAGE_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    page_id: str
    display_id: str
    state_id: str
    attempt_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., page_id: _Optional[str] = ..., display_id: _Optional[str] = ..., state_id: _Optional[str] = ..., attempt_id: _Optional[str] = ...) -> None: ...

class WorkspaceCaptureEvidence(_message.Message):
    __slots__ = ("schema_version", "request_token", "attempt_id", "source_revision", "page_id", "display_id", "state_id", "execution_id", "captured_at", "screenshot", "accessibility")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_TOKEN_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PAGE_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_FIELD_NUMBER: _ClassVar[int]
    ACCESSIBILITY_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    request_token: str
    attempt_id: str
    source_revision: int
    page_id: str
    display_id: str
    state_id: str
    execution_id: str
    captured_at: str
    screenshot: WorkspaceCaptureArtifact
    accessibility: WorkspaceCaptureArtifact
    def __init__(self, schema_version: _Optional[str] = ..., request_token: _Optional[str] = ..., attempt_id: _Optional[str] = ..., source_revision: _Optional[int] = ..., page_id: _Optional[str] = ..., display_id: _Optional[str] = ..., state_id: _Optional[str] = ..., execution_id: _Optional[str] = ..., captured_at: _Optional[str] = ..., screenshot: _Optional[_Union[WorkspaceCaptureArtifact, _Mapping]] = ..., accessibility: _Optional[_Union[WorkspaceCaptureArtifact, _Mapping]] = ...) -> None: ...

class WorkspaceCaptureArtifact(_message.Message):
    __slots__ = ("reference", "width", "height", "scope")
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    reference: str
    width: int
    height: int
    scope: str
    def __init__(self, reference: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., scope: _Optional[str] = ...) -> None: ...

class CaptureWorkspaceStateResponse(_message.Message):
    __slots__ = ("workspace_revision", "capture_id", "evidence")
    WORKSPACE_REVISION_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    workspace_revision: int
    capture_id: str
    evidence: WorkspaceCaptureEvidence
    def __init__(self, workspace_revision: _Optional[int] = ..., capture_id: _Optional[str] = ..., evidence: _Optional[_Union[WorkspaceCaptureEvidence, _Mapping]] = ...) -> None: ...

class GetWorkspaceStateCaptureRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class WorkspaceCaptureReceipt(_message.Message):
    __slots__ = ("id", "workspace_id", "state_id", "source_revision", "capture_id", "attempt_id", "captured_at", "evidence")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    workspace_id: str
    state_id: str
    source_revision: int
    capture_id: str
    attempt_id: str
    captured_at: str
    evidence: WorkspaceCaptureEvidence
    def __init__(self, id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., source_revision: _Optional[int] = ..., capture_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., captured_at: _Optional[str] = ..., evidence: _Optional[_Union[WorkspaceCaptureEvidence, _Mapping]] = ...) -> None: ...

class ListWorkspaceCaptureReceiptsRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class ListWorkspaceCaptureReceiptsResponse(_message.Message):
    __slots__ = ("receipts",)
    RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    receipts: _containers.RepeatedCompositeFieldContainer[WorkspaceCaptureReceipt]
    def __init__(self, receipts: _Optional[_Iterable[_Union[WorkspaceCaptureReceipt, _Mapping]]] = ...) -> None: ...
