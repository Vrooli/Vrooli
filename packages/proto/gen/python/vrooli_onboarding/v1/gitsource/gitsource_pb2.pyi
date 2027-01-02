from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RepositoryKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REPOSITORY_KIND_UNSPECIFIED: _ClassVar[RepositoryKind]
    REPOSITORY_KIND_OFFICIAL: _ClassVar[RepositoryKind]
    REPOSITORY_KIND_PERSONAL: _ClassVar[RepositoryKind]

class ReferenceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REFERENCE_KIND_UNSPECIFIED: _ClassVar[ReferenceKind]
    REFERENCE_KIND_DEFAULT: _ClassVar[ReferenceKind]
    REFERENCE_KIND_BRANCH: _ClassVar[ReferenceKind]
    REFERENCE_KIND_TAG: _ClassVar[ReferenceKind]
    REFERENCE_KIND_COMMIT: _ClassVar[ReferenceKind]

class GitBuildTarget(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    GIT_BUILD_TARGET_UNSPECIFIED: _ClassVar[GitBuildTarget]
    GIT_BUILD_TARGET_PACKAGE: _ClassVar[GitBuildTarget]
    GIT_BUILD_TARGET_DESKTOP: _ClassVar[GitBuildTarget]
REPOSITORY_KIND_UNSPECIFIED: RepositoryKind
REPOSITORY_KIND_OFFICIAL: RepositoryKind
REPOSITORY_KIND_PERSONAL: RepositoryKind
REFERENCE_KIND_UNSPECIFIED: ReferenceKind
REFERENCE_KIND_DEFAULT: ReferenceKind
REFERENCE_KIND_BRANCH: ReferenceKind
REFERENCE_KIND_TAG: ReferenceKind
REFERENCE_KIND_COMMIT: ReferenceKind
GIT_BUILD_TARGET_UNSPECIFIED: GitBuildTarget
GIT_BUILD_TARGET_PACKAGE: GitBuildTarget
GIT_BUILD_TARGET_DESKTOP: GitBuildTarget

class InspectGitSourceRequest(_message.Message):
    __slots__ = ("target", "repository_kind", "repository", "branch", "tag", "commit", "scenario", "version", "build_target", "platform")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_KIND_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_FIELD_NUMBER: _ClassVar[int]
    BRANCH_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    COMMIT_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    BUILD_TARGET_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    target: str
    repository_kind: RepositoryKind
    repository: str
    branch: str
    tag: str
    commit: str
    scenario: str
    version: str
    build_target: GitBuildTarget
    platform: str
    def __init__(self, target: _Optional[str] = ..., repository_kind: _Optional[_Union[RepositoryKind, str]] = ..., repository: _Optional[str] = ..., branch: _Optional[str] = ..., tag: _Optional[str] = ..., commit: _Optional[str] = ..., scenario: _Optional[str] = ..., version: _Optional[str] = ..., build_target: _Optional[_Union[GitBuildTarget, str]] = ..., platform: _Optional[str] = ...) -> None: ...

class GitSourceReference(_message.Message):
    __slots__ = ("kind", "name", "commit")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    COMMIT_FIELD_NUMBER: _ClassVar[int]
    kind: ReferenceKind
    name: str
    commit: str
    def __init__(self, kind: _Optional[_Union[ReferenceKind, str]] = ..., name: _Optional[str] = ..., commit: _Optional[str] = ...) -> None: ...

class GitSourceRequirement(_message.Message):
    __slots__ = ("id", "satisfied", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    SATISFIED_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    satisfied: bool
    detail: str
    def __init__(self, id: _Optional[str] = ..., satisfied: _Optional[bool] = ..., detail: _Optional[str] = ...) -> None: ...

class GitSourceInspection(_message.Message):
    __slots__ = ("repository_kind", "reference", "source_snapshot", "content_manifest_sha256", "scenario_tree_sha256", "scenario_root", "file_count", "scenario_version", "build_target", "platform", "os", "arch", "builder", "packaging", "signing", "requires_startup_proof", "trust", "isolation", "requirements")
    REPOSITORY_KIND_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_TREE_SHA256_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_ROOT_FIELD_NUMBER: _ClassVar[int]
    FILE_COUNT_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_VERSION_FIELD_NUMBER: _ClassVar[int]
    BUILD_TARGET_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    BUILDER_FIELD_NUMBER: _ClassVar[int]
    PACKAGING_FIELD_NUMBER: _ClassVar[int]
    SIGNING_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_STARTUP_PROOF_FIELD_NUMBER: _ClassVar[int]
    TRUST_FIELD_NUMBER: _ClassVar[int]
    ISOLATION_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    repository_kind: RepositoryKind
    reference: GitSourceReference
    source_snapshot: str
    content_manifest_sha256: str
    scenario_tree_sha256: str
    scenario_root: str
    file_count: int
    scenario_version: str
    build_target: str
    platform: str
    os: str
    arch: str
    builder: str
    packaging: str
    signing: str
    requires_startup_proof: bool
    trust: str
    isolation: str
    requirements: _containers.RepeatedCompositeFieldContainer[GitSourceRequirement]
    def __init__(self, repository_kind: _Optional[_Union[RepositoryKind, str]] = ..., reference: _Optional[_Union[GitSourceReference, _Mapping]] = ..., source_snapshot: _Optional[str] = ..., content_manifest_sha256: _Optional[str] = ..., scenario_tree_sha256: _Optional[str] = ..., scenario_root: _Optional[str] = ..., file_count: _Optional[int] = ..., scenario_version: _Optional[str] = ..., build_target: _Optional[str] = ..., platform: _Optional[str] = ..., os: _Optional[str] = ..., arch: _Optional[str] = ..., builder: _Optional[str] = ..., packaging: _Optional[str] = ..., signing: _Optional[str] = ..., requires_startup_proof: _Optional[bool] = ..., trust: _Optional[str] = ..., isolation: _Optional[str] = ..., requirements: _Optional[_Iterable[_Union[GitSourceRequirement, _Mapping]]] = ...) -> None: ...

class InspectGitSourceResponse(_message.Message):
    __slots__ = ("review_handle", "inspection")
    REVIEW_HANDLE_FIELD_NUMBER: _ClassVar[int]
    INSPECTION_FIELD_NUMBER: _ClassVar[int]
    review_handle: str
    inspection: GitSourceInspection
    def __init__(self, review_handle: _Optional[str] = ..., inspection: _Optional[_Union[GitSourceInspection, _Mapping]] = ...) -> None: ...

class ExecuteGitSourceRequest(_message.Message):
    __slots__ = ("target", "review_handle")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVIEW_HANDLE_FIELD_NUMBER: _ClassVar[int]
    target: str
    review_handle: str
    def __init__(self, target: _Optional[str] = ..., review_handle: _Optional[str] = ...) -> None: ...

class BindGitSourceRequest(_message.Message):
    __slots__ = ("target", "review_handle", "entry_signed_json", "component_archive_base64", "startup_json")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVIEW_HANDLE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_SIGNED_JSON_FIELD_NUMBER: _ClassVar[int]
    COMPONENT_ARCHIVE_BASE64_FIELD_NUMBER: _ClassVar[int]
    STARTUP_JSON_FIELD_NUMBER: _ClassVar[int]
    target: str
    review_handle: str
    entry_signed_json: str
    component_archive_base64: str
    startup_json: str
    def __init__(self, target: _Optional[str] = ..., review_handle: _Optional[str] = ..., entry_signed_json: _Optional[str] = ..., component_archive_base64: _Optional[str] = ..., startup_json: _Optional[str] = ...) -> None: ...

class GitSourceArtifact(_message.Message):
    __slots__ = ("kind", "name", "sha256", "size_bytes", "entry_name", "entry_sha256", "signed", "app_id", "app_version", "app_os", "app_arch", "app_sha256", "app_tree_sha256", "app_size_bytes", "startup_proof")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    ENTRY_NAME_FIELD_NUMBER: _ClassVar[int]
    ENTRY_SHA256_FIELD_NUMBER: _ClassVar[int]
    SIGNED_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    APP_VERSION_FIELD_NUMBER: _ClassVar[int]
    APP_OS_FIELD_NUMBER: _ClassVar[int]
    APP_ARCH_FIELD_NUMBER: _ClassVar[int]
    APP_SHA256_FIELD_NUMBER: _ClassVar[int]
    APP_TREE_SHA256_FIELD_NUMBER: _ClassVar[int]
    APP_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    STARTUP_PROOF_FIELD_NUMBER: _ClassVar[int]
    kind: str
    name: str
    sha256: str
    size_bytes: int
    entry_name: str
    entry_sha256: str
    signed: bool
    app_id: str
    app_version: str
    app_os: str
    app_arch: str
    app_sha256: str
    app_tree_sha256: str
    app_size_bytes: int
    startup_proof: bool
    def __init__(self, kind: _Optional[str] = ..., name: _Optional[str] = ..., sha256: _Optional[str] = ..., size_bytes: _Optional[int] = ..., entry_name: _Optional[str] = ..., entry_sha256: _Optional[str] = ..., signed: _Optional[bool] = ..., app_id: _Optional[str] = ..., app_version: _Optional[str] = ..., app_os: _Optional[str] = ..., app_arch: _Optional[str] = ..., app_sha256: _Optional[str] = ..., app_tree_sha256: _Optional[str] = ..., app_size_bytes: _Optional[int] = ..., startup_proof: _Optional[bool] = ...) -> None: ...

class ExecuteGitSourceResponse(_message.Message):
    __slots__ = ("status", "package_handle", "app_id", "app_name", "version", "reference", "artifact", "isolation", "outstanding", "trust", "guidance", "requirements")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_HANDLE_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    APP_NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    ISOLATION_FIELD_NUMBER: _ClassVar[int]
    OUTSTANDING_FIELD_NUMBER: _ClassVar[int]
    TRUST_FIELD_NUMBER: _ClassVar[int]
    GUIDANCE_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    status: str
    package_handle: str
    app_id: str
    app_name: str
    version: str
    reference: GitSourceReference
    artifact: GitSourceArtifact
    isolation: str
    outstanding: _containers.RepeatedScalarFieldContainer[str]
    trust: str
    guidance: str
    requirements: _containers.RepeatedCompositeFieldContainer[GitSourceRequirement]
    def __init__(self, status: _Optional[str] = ..., package_handle: _Optional[str] = ..., app_id: _Optional[str] = ..., app_name: _Optional[str] = ..., version: _Optional[str] = ..., reference: _Optional[_Union[GitSourceReference, _Mapping]] = ..., artifact: _Optional[_Union[GitSourceArtifact, _Mapping]] = ..., isolation: _Optional[str] = ..., outstanding: _Optional[_Iterable[str]] = ..., trust: _Optional[str] = ..., guidance: _Optional[str] = ..., requirements: _Optional[_Iterable[_Union[GitSourceRequirement, _Mapping]]] = ...) -> None: ...

class PlanGitSourceRequest(_message.Message):
    __slots__ = ("target", "package_handle")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_HANDLE_FIELD_NUMBER: _ClassVar[int]
    target: str
    package_handle: str
    def __init__(self, target: _Optional[str] = ..., package_handle: _Optional[str] = ...) -> None: ...

class PlanGitSourceResponse(_message.Message):
    __slots__ = ("plan_id", "app_id", "app_name", "version", "source_fingerprint")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    APP_NAME_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    app_id: str
    app_name: str
    version: str
    source_fingerprint: str
    def __init__(self, plan_id: _Optional[str] = ..., app_id: _Optional[str] = ..., app_name: _Optional[str] = ..., version: _Optional[str] = ..., source_fingerprint: _Optional[str] = ...) -> None: ...
