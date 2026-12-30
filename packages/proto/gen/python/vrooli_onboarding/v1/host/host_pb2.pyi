from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SafeguardDisposition(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SAFEGUARD_DISPOSITION_UNSPECIFIED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_READY: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_MISSING: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_PERMISSION_DENIED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_CONTENT_MISMATCH: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_DEFERRED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_UNSUPPORTED: _ClassVar[SafeguardDisposition]
    SAFEGUARD_DISPOSITION_NOT_APPLICABLE: _ClassVar[SafeguardDisposition]

class HostCatalogKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    HOST_CATALOG_KIND_UNSPECIFIED: _ClassVar[HostCatalogKind]
    HOST_CATALOG_KIND_TOOL: _ClassVar[HostCatalogKind]
    HOST_CATALOG_KIND_RESOURCE: _ClassVar[HostCatalogKind]
    HOST_CATALOG_KIND_SAFEGUARD: _ClassVar[HostCatalogKind]

class HostCatalogState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    HOST_CATALOG_STATE_UNSPECIFIED: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_READY: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_MISSING: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_DEFERRED: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_NOT_APPLICABLE: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_UNSUPPORTED: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_PERMISSION_DENIED: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_CONTENT_MISMATCH: _ClassVar[HostCatalogState]
    HOST_CATALOG_STATE_NOT_KNOWN: _ClassVar[HostCatalogState]

class HostCatalogOperation(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    HOST_CATALOG_OPERATION_UNSPECIFIED: _ClassVar[HostCatalogOperation]
    HOST_CATALOG_OPERATION_PORTABLE_MEDIA: _ClassVar[HostCatalogOperation]
    HOST_CATALOG_OPERATION_SAFEGUARD_CONFIG: _ClassVar[HostCatalogOperation]
    HOST_CATALOG_OPERATION_ACCOUNT_TOOL: _ClassVar[HostCatalogOperation]

class PortableMediaSource(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PORTABLE_MEDIA_SOURCE_UNSPECIFIED: _ClassVar[PortableMediaSource]
    PORTABLE_MEDIA_SOURCE_PINNED: _ClassVar[PortableMediaSource]
    PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE: _ClassVar[PortableMediaSource]

class PortableMediaOperation(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PORTABLE_MEDIA_OPERATION_UNSPECIFIED: _ClassVar[PortableMediaOperation]
    PORTABLE_MEDIA_OPERATION_INSTALL: _ClassVar[PortableMediaOperation]
    PORTABLE_MEDIA_OPERATION_REMOVE: _ClassVar[PortableMediaOperation]
SAFEGUARD_DISPOSITION_UNSPECIFIED: SafeguardDisposition
SAFEGUARD_DISPOSITION_READY: SafeguardDisposition
SAFEGUARD_DISPOSITION_MISSING: SafeguardDisposition
SAFEGUARD_DISPOSITION_PERMISSION_DENIED: SafeguardDisposition
SAFEGUARD_DISPOSITION_CONTENT_MISMATCH: SafeguardDisposition
SAFEGUARD_DISPOSITION_DEFERRED: SafeguardDisposition
SAFEGUARD_DISPOSITION_UNSUPPORTED: SafeguardDisposition
SAFEGUARD_DISPOSITION_NOT_APPLICABLE: SafeguardDisposition
HOST_CATALOG_KIND_UNSPECIFIED: HostCatalogKind
HOST_CATALOG_KIND_TOOL: HostCatalogKind
HOST_CATALOG_KIND_RESOURCE: HostCatalogKind
HOST_CATALOG_KIND_SAFEGUARD: HostCatalogKind
HOST_CATALOG_STATE_UNSPECIFIED: HostCatalogState
HOST_CATALOG_STATE_READY: HostCatalogState
HOST_CATALOG_STATE_MISSING: HostCatalogState
HOST_CATALOG_STATE_DEFERRED: HostCatalogState
HOST_CATALOG_STATE_NOT_APPLICABLE: HostCatalogState
HOST_CATALOG_STATE_UNSUPPORTED: HostCatalogState
HOST_CATALOG_STATE_PERMISSION_DENIED: HostCatalogState
HOST_CATALOG_STATE_CONTENT_MISMATCH: HostCatalogState
HOST_CATALOG_STATE_NOT_KNOWN: HostCatalogState
HOST_CATALOG_OPERATION_UNSPECIFIED: HostCatalogOperation
HOST_CATALOG_OPERATION_PORTABLE_MEDIA: HostCatalogOperation
HOST_CATALOG_OPERATION_SAFEGUARD_CONFIG: HostCatalogOperation
HOST_CATALOG_OPERATION_ACCOUNT_TOOL: HostCatalogOperation
PORTABLE_MEDIA_SOURCE_UNSPECIFIED: PortableMediaSource
PORTABLE_MEDIA_SOURCE_PINNED: PortableMediaSource
PORTABLE_MEDIA_SOURCE_LOCAL_ARCHIVE: PortableMediaSource
PORTABLE_MEDIA_OPERATION_UNSPECIFIED: PortableMediaOperation
PORTABLE_MEDIA_OPERATION_INSTALL: PortableMediaOperation
PORTABLE_MEDIA_OPERATION_REMOVE: PortableMediaOperation

class ListHostRequirementsRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class HostRequirement(_message.Message):
    __slots__ = ("name", "required", "reason", "notes", "description", "risk", "privilege", "bundling", "platforms", "commands", "config_schema", "config", "status", "disposition", "detail", "remediation", "plain_name", "plain_line")
    NAME_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    PRIVILEGE_FIELD_NUMBER: _ClassVar[int]
    BUNDLING_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    COMMANDS_FIELD_NUMBER: _ClassVar[int]
    CONFIG_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    PLAIN_NAME_FIELD_NUMBER: _ClassVar[int]
    PLAIN_LINE_FIELD_NUMBER: _ClassVar[int]
    name: str
    required: bool
    reason: str
    notes: str
    description: str
    risk: str
    privilege: str
    bundling: str
    platforms: _containers.RepeatedScalarFieldContainer[str]
    commands: _containers.RepeatedScalarFieldContainer[str]
    config_schema: _struct_pb2.Struct
    config: _struct_pb2.Struct
    status: str
    disposition: SafeguardDisposition
    detail: str
    remediation: str
    plain_name: str
    plain_line: str
    def __init__(self, name: _Optional[str] = ..., required: _Optional[bool] = ..., reason: _Optional[str] = ..., notes: _Optional[str] = ..., description: _Optional[str] = ..., risk: _Optional[str] = ..., privilege: _Optional[str] = ..., bundling: _Optional[str] = ..., platforms: _Optional[_Iterable[str]] = ..., commands: _Optional[_Iterable[str]] = ..., config_schema: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., config: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., status: _Optional[str] = ..., disposition: _Optional[_Union[SafeguardDisposition, str]] = ..., detail: _Optional[str] = ..., remediation: _Optional[str] = ..., plain_name: _Optional[str] = ..., plain_line: _Optional[str] = ...) -> None: ...

class ListHostRequirementsResponse(_message.Message):
    __slots__ = ("tools", "safeguards", "computer")
    TOOLS_FIELD_NUMBER: _ClassVar[int]
    SAFEGUARDS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    tools: _containers.RepeatedCompositeFieldContainer[HostRequirement]
    safeguards: _containers.RepeatedCompositeFieldContainer[HostRequirement]
    computer: _library_pb2.Computer
    def __init__(self, tools: _Optional[_Iterable[_Union[HostRequirement, _Mapping]]] = ..., safeguards: _Optional[_Iterable[_Union[HostRequirement, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class ListHostCatalogRequest(_message.Message):
    __slots__ = ("target", "query")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    target: str
    query: str
    def __init__(self, target: _Optional[str] = ..., query: _Optional[str] = ...) -> None: ...

class HostCatalogItem(_message.Message):
    __slots__ = ("id", "kind", "name", "plain_name", "plain_line", "description", "reason", "notes", "required", "selected", "state", "state_detail", "remediation", "risk", "privilege", "bundling", "platforms", "cost_known", "download_bytes", "install_bytes", "cost_note", "operations", "actionability", "source", "config_schema", "config")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PLAIN_NAME_FIELD_NUMBER: _ClassVar[int]
    PLAIN_LINE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    STATE_DETAIL_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    PRIVILEGE_FIELD_NUMBER: _ClassVar[int]
    BUNDLING_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    COST_KNOWN_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    INSTALL_BYTES_FIELD_NUMBER: _ClassVar[int]
    COST_NOTE_FIELD_NUMBER: _ClassVar[int]
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    ACTIONABILITY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CONFIG_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: HostCatalogKind
    name: str
    plain_name: str
    plain_line: str
    description: str
    reason: str
    notes: str
    required: bool
    selected: bool
    state: HostCatalogState
    state_detail: str
    remediation: str
    risk: str
    privilege: str
    bundling: str
    platforms: _containers.RepeatedScalarFieldContainer[str]
    cost_known: bool
    download_bytes: int
    install_bytes: int
    cost_note: str
    operations: _containers.RepeatedScalarFieldContainer[HostCatalogOperation]
    actionability: str
    source: str
    config_schema: _struct_pb2.Struct
    config: _struct_pb2.Struct
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[HostCatalogKind, str]] = ..., name: _Optional[str] = ..., plain_name: _Optional[str] = ..., plain_line: _Optional[str] = ..., description: _Optional[str] = ..., reason: _Optional[str] = ..., notes: _Optional[str] = ..., required: _Optional[bool] = ..., selected: _Optional[bool] = ..., state: _Optional[_Union[HostCatalogState, str]] = ..., state_detail: _Optional[str] = ..., remediation: _Optional[str] = ..., risk: _Optional[str] = ..., privilege: _Optional[str] = ..., bundling: _Optional[str] = ..., platforms: _Optional[_Iterable[str]] = ..., cost_known: _Optional[bool] = ..., download_bytes: _Optional[int] = ..., install_bytes: _Optional[int] = ..., cost_note: _Optional[str] = ..., operations: _Optional[_Iterable[_Union[HostCatalogOperation, str]]] = ..., actionability: _Optional[str] = ..., source: _Optional[str] = ..., config_schema: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., config: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class ListHostCatalogResponse(_message.Message):
    __slots__ = ("items", "computer", "catalog_note")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    CATALOG_NOTE_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[HostCatalogItem]
    computer: _library_pb2.Computer
    catalog_note: str
    def __init__(self, items: _Optional[_Iterable[_Union[HostCatalogItem, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., catalog_note: _Optional[str] = ...) -> None: ...

class PortableMediaStatus(_message.Message):
    __slots__ = ("status", "detail", "remediation", "ffmpeg_ready", "ffprobe_ready", "ffmpeg_version", "ffprobe_version", "install_dir", "license", "system_changes", "path_changes")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    FFMPEG_READY_FIELD_NUMBER: _ClassVar[int]
    FFPROBE_READY_FIELD_NUMBER: _ClassVar[int]
    FFMPEG_VERSION_FIELD_NUMBER: _ClassVar[int]
    FFPROBE_VERSION_FIELD_NUMBER: _ClassVar[int]
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    LICENSE_FIELD_NUMBER: _ClassVar[int]
    SYSTEM_CHANGES_FIELD_NUMBER: _ClassVar[int]
    PATH_CHANGES_FIELD_NUMBER: _ClassVar[int]
    status: str
    detail: str
    remediation: str
    ffmpeg_ready: bool
    ffprobe_ready: bool
    ffmpeg_version: str
    ffprobe_version: str
    install_dir: str
    license: str
    system_changes: bool
    path_changes: bool
    def __init__(self, status: _Optional[str] = ..., detail: _Optional[str] = ..., remediation: _Optional[str] = ..., ffmpeg_ready: _Optional[bool] = ..., ffprobe_ready: _Optional[bool] = ..., ffmpeg_version: _Optional[str] = ..., ffprobe_version: _Optional[str] = ..., install_dir: _Optional[str] = ..., license: _Optional[str] = ..., system_changes: _Optional[bool] = ..., path_changes: _Optional[bool] = ...) -> None: ...

class PortableMediaPlan(_message.Message):
    __slots__ = ("review_sha256", "action", "source", "version", "archive_sha256", "license", "download_bytes", "install_bytes", "cost_known", "install_dir", "files", "summary", "risk", "privilege", "system_changes", "path_changes", "network_required", "blocked_reason", "source_note")
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_SHA256_FIELD_NUMBER: _ClassVar[int]
    LICENSE_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    INSTALL_BYTES_FIELD_NUMBER: _ClassVar[int]
    COST_KNOWN_FIELD_NUMBER: _ClassVar[int]
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    PRIVILEGE_FIELD_NUMBER: _ClassVar[int]
    SYSTEM_CHANGES_FIELD_NUMBER: _ClassVar[int]
    PATH_CHANGES_FIELD_NUMBER: _ClassVar[int]
    NETWORK_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_REASON_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NOTE_FIELD_NUMBER: _ClassVar[int]
    review_sha256: str
    action: str
    source: PortableMediaSource
    version: str
    archive_sha256: str
    license: str
    download_bytes: int
    install_bytes: int
    cost_known: bool
    install_dir: str
    files: _containers.RepeatedScalarFieldContainer[str]
    summary: str
    risk: str
    privilege: str
    system_changes: bool
    path_changes: bool
    network_required: bool
    blocked_reason: str
    source_note: str
    def __init__(self, review_sha256: _Optional[str] = ..., action: _Optional[str] = ..., source: _Optional[_Union[PortableMediaSource, str]] = ..., version: _Optional[str] = ..., archive_sha256: _Optional[str] = ..., license: _Optional[str] = ..., download_bytes: _Optional[int] = ..., install_bytes: _Optional[int] = ..., cost_known: _Optional[bool] = ..., install_dir: _Optional[str] = ..., files: _Optional[_Iterable[str]] = ..., summary: _Optional[str] = ..., risk: _Optional[str] = ..., privilege: _Optional[str] = ..., system_changes: _Optional[bool] = ..., path_changes: _Optional[bool] = ..., network_required: _Optional[bool] = ..., blocked_reason: _Optional[str] = ..., source_note: _Optional[str] = ...) -> None: ...

class PlanPortableMediaRequest(_message.Message):
    __slots__ = ("target", "source", "archive_path", "operation")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_PATH_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    target: str
    source: PortableMediaSource
    archive_path: str
    operation: PortableMediaOperation
    def __init__(self, target: _Optional[str] = ..., source: _Optional[_Union[PortableMediaSource, str]] = ..., archive_path: _Optional[str] = ..., operation: _Optional[_Union[PortableMediaOperation, str]] = ...) -> None: ...

class PlanPortableMediaResponse(_message.Message):
    __slots__ = ("plan", "current")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    plan: PortableMediaPlan
    current: PortableMediaStatus
    def __init__(self, plan: _Optional[_Union[PortableMediaPlan, _Mapping]] = ..., current: _Optional[_Union[PortableMediaStatus, _Mapping]] = ...) -> None: ...

class ApplyPortableMediaRequest(_message.Message):
    __slots__ = ("target", "source", "archive_path", "review_sha256", "approve", "operation")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    ARCHIVE_PATH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    APPROVE_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    target: str
    source: PortableMediaSource
    archive_path: str
    review_sha256: str
    approve: bool
    operation: PortableMediaOperation
    def __init__(self, target: _Optional[str] = ..., source: _Optional[_Union[PortableMediaSource, str]] = ..., archive_path: _Optional[str] = ..., review_sha256: _Optional[str] = ..., approve: _Optional[bool] = ..., operation: _Optional[_Union[PortableMediaOperation, str]] = ...) -> None: ...

class ApplyPortableMediaResponse(_message.Message):
    __slots__ = ("status", "current")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    status: str
    current: PortableMediaStatus
    def __init__(self, status: _Optional[str] = ..., current: _Optional[_Union[PortableMediaStatus, _Mapping]] = ...) -> None: ...

class RecheckPortableMediaRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class RecheckPortableMediaResponse(_message.Message):
    __slots__ = ("current",)
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    current: PortableMediaStatus
    def __init__(self, current: _Optional[_Union[PortableMediaStatus, _Mapping]] = ...) -> None: ...

class PatchHostSafeguardConfigRequest(_message.Message):
    __slots__ = ("target", "safeguard_name", "config_key", "value")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SAFEGUARD_NAME_FIELD_NUMBER: _ClassVar[int]
    CONFIG_KEY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    target: str
    safeguard_name: str
    config_key: str
    value: _struct_pb2.Value
    def __init__(self, target: _Optional[str] = ..., safeguard_name: _Optional[str] = ..., config_key: _Optional[str] = ..., value: _Optional[_Union[_struct_pb2.Value, _Mapping]] = ...) -> None: ...

class PatchHostSafeguardConfigResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...

class SetNotificationRecipientRequest(_message.Message):
    __slots__ = ("target", "subject")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    target: str
    subject: str
    def __init__(self, target: _Optional[str] = ..., subject: _Optional[str] = ...) -> None: ...

class SetNotificationRecipientResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...

class AccountToolPlan(_message.Message):
    __slots__ = ("name", "version", "action", "sha256", "review_sha256", "reason", "download_bytes", "installed_bytes", "required_bytes")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_BYTES_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_BYTES_FIELD_NUMBER: _ClassVar[int]
    name: str
    version: str
    action: str
    sha256: str
    review_sha256: str
    reason: str
    download_bytes: int
    installed_bytes: int
    required_bytes: int
    def __init__(self, name: _Optional[str] = ..., version: _Optional[str] = ..., action: _Optional[str] = ..., sha256: _Optional[str] = ..., review_sha256: _Optional[str] = ..., reason: _Optional[str] = ..., download_bytes: _Optional[int] = ..., installed_bytes: _Optional[int] = ..., required_bytes: _Optional[int] = ...) -> None: ...

class PlanAccountToolRequest(_message.Message):
    __slots__ = ("target", "name")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    target: str
    name: str
    def __init__(self, target: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class PlanAccountToolResponse(_message.Message):
    __slots__ = ("plan",)
    PLAN_FIELD_NUMBER: _ClassVar[int]
    plan: AccountToolPlan
    def __init__(self, plan: _Optional[_Union[AccountToolPlan, _Mapping]] = ...) -> None: ...

class ApplyAccountToolRequest(_message.Message):
    __slots__ = ("target", "name", "review_sha256", "approve")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    APPROVE_FIELD_NUMBER: _ClassVar[int]
    target: str
    name: str
    review_sha256: str
    approve: bool
    def __init__(self, target: _Optional[str] = ..., name: _Optional[str] = ..., review_sha256: _Optional[str] = ..., approve: _Optional[bool] = ...) -> None: ...

class ApplyAccountToolResponse(_message.Message):
    __slots__ = ("current",)
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    current: AccountToolPlan
    def __init__(self, current: _Optional[_Union[AccountToolPlan, _Mapping]] = ...) -> None: ...
