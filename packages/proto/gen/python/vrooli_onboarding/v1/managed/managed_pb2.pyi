from buf.validate import validate_pb2 as _validate_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ManagedRuntimeState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MANAGED_RUNTIME_STATE_UNSPECIFIED: _ClassVar[ManagedRuntimeState]
    MANAGED_RUNTIME_STATE_NONE: _ClassVar[ManagedRuntimeState]
    MANAGED_RUNTIME_STATE_INSTALLED: _ClassVar[ManagedRuntimeState]
    MANAGED_RUNTIME_STATE_DAMAGED: _ClassVar[ManagedRuntimeState]
    MANAGED_RUNTIME_STATE_EXTERNAL: _ClassVar[ManagedRuntimeState]
    MANAGED_RUNTIME_STATE_UNSUPPORTED: _ClassVar[ManagedRuntimeState]

class CompanionChoiceState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    COMPANION_CHOICE_STATE_UNSPECIFIED: _ClassVar[CompanionChoiceState]
    COMPANION_CHOICE_STATE_OFF: _ClassVar[CompanionChoiceState]
    COMPANION_CHOICE_STATE_AVAILABLE: _ClassVar[CompanionChoiceState]
    COMPANION_CHOICE_STATE_BLOCKED: _ClassVar[CompanionChoiceState]
    COMPANION_CHOICE_STATE_UNSUPPORTED: _ClassVar[CompanionChoiceState]

class ReleaseCheckOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RELEASE_CHECK_OUTCOME_UNSPECIFIED: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_FOUND: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_NO_STABLE_RELEASE: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_UNSUPPORTED: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_OFFLINE: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_STALE: _ClassVar[ReleaseCheckOutcome]
    RELEASE_CHECK_OUTCOME_REFUSED: _ClassVar[ReleaseCheckOutcome]

class FullSetupRecoveryState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FULL_SETUP_RECOVERY_STATE_UNSPECIFIED: _ClassVar[FullSetupRecoveryState]
    FULL_SETUP_RECOVERY_STATE_NONE: _ClassVar[FullSetupRecoveryState]
    FULL_SETUP_RECOVERY_STATE_RETAINED: _ClassVar[FullSetupRecoveryState]
    FULL_SETUP_RECOVERY_STATE_PENDING: _ClassVar[FullSetupRecoveryState]
    FULL_SETUP_RECOVERY_STATE_PROBLEM: _ClassVar[FullSetupRecoveryState]
MANAGED_RUNTIME_STATE_UNSPECIFIED: ManagedRuntimeState
MANAGED_RUNTIME_STATE_NONE: ManagedRuntimeState
MANAGED_RUNTIME_STATE_INSTALLED: ManagedRuntimeState
MANAGED_RUNTIME_STATE_DAMAGED: ManagedRuntimeState
MANAGED_RUNTIME_STATE_EXTERNAL: ManagedRuntimeState
MANAGED_RUNTIME_STATE_UNSUPPORTED: ManagedRuntimeState
COMPANION_CHOICE_STATE_UNSPECIFIED: CompanionChoiceState
COMPANION_CHOICE_STATE_OFF: CompanionChoiceState
COMPANION_CHOICE_STATE_AVAILABLE: CompanionChoiceState
COMPANION_CHOICE_STATE_BLOCKED: CompanionChoiceState
COMPANION_CHOICE_STATE_UNSUPPORTED: CompanionChoiceState
RELEASE_CHECK_OUTCOME_UNSPECIFIED: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_FOUND: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_NO_STABLE_RELEASE: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_UNSUPPORTED: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_OFFLINE: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_STALE: ReleaseCheckOutcome
RELEASE_CHECK_OUTCOME_REFUSED: ReleaseCheckOutcome
FULL_SETUP_RECOVERY_STATE_UNSPECIFIED: FullSetupRecoveryState
FULL_SETUP_RECOVERY_STATE_NONE: FullSetupRecoveryState
FULL_SETUP_RECOVERY_STATE_RETAINED: FullSetupRecoveryState
FULL_SETUP_RECOVERY_STATE_PENDING: FullSetupRecoveryState
FULL_SETUP_RECOVERY_STATE_PROBLEM: FullSetupRecoveryState

class ManagedAction(_message.Message):
    __slots__ = ("id", "available", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    available: bool
    reason: str
    def __init__(self, id: _Optional[str] = ..., available: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class ManagedReleaseSource(_message.Message):
    __slots__ = ("id", "name", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    detail: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class ManagedVersion(_message.Message):
    __slots__ = ("version", "revision", "manifest_sha256", "installed_at", "binary_path", "previous_sha256", "agent_sha256")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_AT_FIELD_NUMBER: _ClassVar[int]
    BINARY_PATH_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_SHA256_FIELD_NUMBER: _ClassVar[int]
    AGENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    version: str
    revision: str
    manifest_sha256: str
    installed_at: str
    binary_path: str
    previous_sha256: str
    agent_sha256: str
    def __init__(self, version: _Optional[str] = ..., revision: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., installed_at: _Optional[str] = ..., binary_path: _Optional[str] = ..., previous_sha256: _Optional[str] = ..., agent_sha256: _Optional[str] = ...) -> None: ...

class ManagedVolume(_message.Message):
    __slots__ = ("id", "uses", "drive", "free_bytes", "peak_bytes", "reserve_bytes")
    ID_FIELD_NUMBER: _ClassVar[int]
    USES_FIELD_NUMBER: _ClassVar[int]
    DRIVE_FIELD_NUMBER: _ClassVar[int]
    FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    PEAK_BYTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_BYTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    uses: _containers.RepeatedScalarFieldContainer[str]
    drive: str
    free_bytes: int
    peak_bytes: int
    reserve_bytes: int
    def __init__(self, id: _Optional[str] = ..., uses: _Optional[_Iterable[str]] = ..., drive: _Optional[str] = ..., free_bytes: _Optional[int] = ..., peak_bytes: _Optional[int] = ..., reserve_bytes: _Optional[int] = ...) -> None: ...

class ManagedPlan(_message.Message):
    __slots__ = ("target_os", "target_arch", "profile", "version", "revision", "manifest_sha256", "previous_sha256", "acquired_bytes", "local_bytes", "download_bytes", "retained_bytes", "reuse_bytes", "repair", "volumes", "review_sha256", "installed_at", "binary_path")
    TARGET_OS_FIELD_NUMBER: _ClassVar[int]
    TARGET_ARCH_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_SHA256_FIELD_NUMBER: _ClassVar[int]
    ACQUIRED_BYTES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    REUSE_BYTES_FIELD_NUMBER: _ClassVar[int]
    REPAIR_FIELD_NUMBER: _ClassVar[int]
    VOLUMES_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_AT_FIELD_NUMBER: _ClassVar[int]
    BINARY_PATH_FIELD_NUMBER: _ClassVar[int]
    target_os: str
    target_arch: str
    profile: str
    version: str
    revision: str
    manifest_sha256: str
    previous_sha256: str
    acquired_bytes: int
    local_bytes: int
    download_bytes: int
    retained_bytes: int
    reuse_bytes: int
    repair: bool
    volumes: _containers.RepeatedCompositeFieldContainer[ManagedVolume]
    review_sha256: str
    installed_at: str
    binary_path: str
    def __init__(self, target_os: _Optional[str] = ..., target_arch: _Optional[str] = ..., profile: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., previous_sha256: _Optional[str] = ..., acquired_bytes: _Optional[int] = ..., local_bytes: _Optional[int] = ..., download_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., reuse_bytes: _Optional[int] = ..., repair: _Optional[bool] = ..., volumes: _Optional[_Iterable[_Union[ManagedVolume, _Mapping]]] = ..., review_sha256: _Optional[str] = ..., installed_at: _Optional[str] = ..., binary_path: _Optional[str] = ...) -> None: ...

class ManagedRollbackPlan(_message.Message):
    __slots__ = ("current_version", "current_manifest_sha256", "previous_version", "previous_manifest_sha256", "review_sha256")
    CURRENT_VERSION_FIELD_NUMBER: _ClassVar[int]
    CURRENT_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_VERSION_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    current_version: str
    current_manifest_sha256: str
    previous_version: str
    previous_manifest_sha256: str
    review_sha256: str
    def __init__(self, current_version: _Optional[str] = ..., current_manifest_sha256: _Optional[str] = ..., previous_version: _Optional[str] = ..., previous_manifest_sha256: _Optional[str] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class GetManagedRuntimeRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetManagedRuntimeResponse(_message.Message):
    __slots__ = ("computer", "state", "current", "previous", "supported", "target_os", "target_arch", "detail", "actions", "sources", "default_source_id", "rollback_available", "suggested_version")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    TARGET_OS_FIELD_NUMBER: _ClassVar[int]
    TARGET_ARCH_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    ROLLBACK_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    state: ManagedRuntimeState
    current: ManagedVersion
    previous: ManagedVersion
    supported: bool
    target_os: str
    target_arch: str
    detail: str
    actions: _containers.RepeatedCompositeFieldContainer[ManagedAction]
    sources: _containers.RepeatedCompositeFieldContainer[ManagedReleaseSource]
    default_source_id: str
    rollback_available: bool
    suggested_version: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., state: _Optional[_Union[ManagedRuntimeState, str]] = ..., current: _Optional[_Union[ManagedVersion, _Mapping]] = ..., previous: _Optional[_Union[ManagedVersion, _Mapping]] = ..., supported: _Optional[bool] = ..., target_os: _Optional[str] = ..., target_arch: _Optional[str] = ..., detail: _Optional[str] = ..., actions: _Optional[_Iterable[_Union[ManagedAction, _Mapping]]] = ..., sources: _Optional[_Iterable[_Union[ManagedReleaseSource, _Mapping]]] = ..., default_source_id: _Optional[str] = ..., rollback_available: _Optional[bool] = ..., suggested_version: _Optional[str] = ...) -> None: ...

class ReviewManagedRuntimeRequest(_message.Message):
    __slots__ = ("target", "version", "repair", "source_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REPAIR_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    version: str
    repair: bool
    source_id: str
    def __init__(self, target: _Optional[str] = ..., version: _Optional[str] = ..., repair: _Optional[bool] = ..., source_id: _Optional[str] = ...) -> None: ...

class ReviewManagedRuntimeResponse(_message.Message):
    __slots__ = ("computer", "plan", "source_id")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: ManagedPlan
    source_id: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[ManagedPlan, _Mapping]] = ..., source_id: _Optional[str] = ...) -> None: ...

class ConfirmManagedRuntimeRequest(_message.Message):
    __slots__ = ("target", "version", "repair", "source_id", "review_sha256")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REPAIR_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    target: str
    version: str
    repair: bool
    source_id: str
    review_sha256: str
    def __init__(self, target: _Optional[str] = ..., version: _Optional[str] = ..., repair: _Optional[bool] = ..., source_id: _Optional[str] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ConfirmManagedRuntimeResponse(_message.Message):
    __slots__ = ("computer", "plan", "installed", "state")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: ManagedPlan
    installed: ManagedVersion
    state: ManagedRuntimeState
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[ManagedPlan, _Mapping]] = ..., installed: _Optional[_Union[ManagedVersion, _Mapping]] = ..., state: _Optional[_Union[ManagedRuntimeState, str]] = ...) -> None: ...

class ReviewManagedRollbackRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ReviewManagedRollbackResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: ManagedRollbackPlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[ManagedRollbackPlan, _Mapping]] = ...) -> None: ...

class ConfirmManagedRollbackRequest(_message.Message):
    __slots__ = ("target", "current_manifest_sha256", "previous_manifest_sha256", "review_sha256")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CURRENT_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    target: str
    current_manifest_sha256: str
    previous_manifest_sha256: str
    review_sha256: str
    def __init__(self, target: _Optional[str] = ..., current_manifest_sha256: _Optional[str] = ..., previous_manifest_sha256: _Optional[str] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ConfirmManagedRollbackResponse(_message.Message):
    __slots__ = ("computer", "installed", "state")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    installed: ManagedVersion
    state: ManagedRuntimeState
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., installed: _Optional[_Union[ManagedVersion, _Mapping]] = ..., state: _Optional[_Union[ManagedRuntimeState, str]] = ...) -> None: ...

class ManagedRemovalItem(_message.Message):
    __slots__ = ("label", "detail", "bytes")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    label: str
    detail: str
    bytes: int
    def __init__(self, label: _Optional[str] = ..., detail: _Optional[str] = ..., bytes: _Optional[int] = ...) -> None: ...

class ManagedRemovalPlan(_message.Message):
    __slots__ = ("version", "revision", "manifest_sha256", "previous_sha256", "binary_path", "install_dir", "previous_dir", "receipt_path", "removed_bytes", "retained_bytes", "goes", "retained", "review_sha256")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_SHA256_FIELD_NUMBER: _ClassVar[int]
    BINARY_PATH_FIELD_NUMBER: _ClassVar[int]
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_DIR_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    REMOVED_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    GOES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    version: str
    revision: str
    manifest_sha256: str
    previous_sha256: str
    binary_path: str
    install_dir: str
    previous_dir: str
    receipt_path: str
    removed_bytes: int
    retained_bytes: int
    goes: _containers.RepeatedCompositeFieldContainer[ManagedRemovalItem]
    retained: _containers.RepeatedCompositeFieldContainer[ManagedRemovalItem]
    review_sha256: str
    def __init__(self, version: _Optional[str] = ..., revision: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., previous_sha256: _Optional[str] = ..., binary_path: _Optional[str] = ..., install_dir: _Optional[str] = ..., previous_dir: _Optional[str] = ..., receipt_path: _Optional[str] = ..., removed_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., goes: _Optional[_Iterable[_Union[ManagedRemovalItem, _Mapping]]] = ..., retained: _Optional[_Iterable[_Union[ManagedRemovalItem, _Mapping]]] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ReviewManagedRemovalRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ReviewManagedRemovalResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: ManagedRemovalPlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[ManagedRemovalPlan, _Mapping]] = ...) -> None: ...

class ConfirmManagedRemovalRequest(_message.Message):
    __slots__ = ("target", "review_sha256", "approve_irreversible")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    APPROVE_IRREVERSIBLE_FIELD_NUMBER: _ClassVar[int]
    target: str
    review_sha256: str
    approve_irreversible: bool
    def __init__(self, target: _Optional[str] = ..., review_sha256: _Optional[str] = ..., approve_irreversible: _Optional[bool] = ...) -> None: ...

class ConfirmManagedRemovalResponse(_message.Message):
    __slots__ = ("computer", "plan", "complete", "retryable", "message", "removed", "remaining", "retained")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: ManagedRemovalPlan
    complete: bool
    retryable: bool
    message: str
    removed: _containers.RepeatedCompositeFieldContainer[ManagedRemovalItem]
    remaining: _containers.RepeatedCompositeFieldContainer[ManagedRemovalItem]
    retained: _containers.RepeatedCompositeFieldContainer[ManagedRemovalItem]
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[ManagedRemovalPlan, _Mapping]] = ..., complete: _Optional[bool] = ..., retryable: _Optional[bool] = ..., message: _Optional[str] = ..., removed: _Optional[_Iterable[_Union[ManagedRemovalItem, _Mapping]]] = ..., remaining: _Optional[_Iterable[_Union[ManagedRemovalItem, _Mapping]]] = ..., retained: _Optional[_Iterable[_Union[ManagedRemovalItem, _Mapping]]] = ...) -> None: ...

class CompanionBlocker(_message.Message):
    __slots__ = ("code", "detail", "setup_path", "retryable")
    CODE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    SETUP_PATH_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    code: str
    detail: str
    setup_path: str
    retryable: bool
    def __init__(self, code: _Optional[str] = ..., detail: _Optional[str] = ..., setup_path: _Optional[str] = ..., retryable: _Optional[bool] = ...) -> None: ...

class CompanionChoiceStatus(_message.Message):
    __slots__ = ("supported", "state", "selected", "policy_revision", "companion_verified", "companion_version", "companion_sha256", "release_version", "agent_service_installed", "agent_service_running", "agent_service_opted_in", "agent_service_name", "managed_connection", "blockers", "can_enable", "can_disable", "requires_local_owner_prompt", "grants_access", "detail")
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    POLICY_REVISION_FIELD_NUMBER: _ClassVar[int]
    COMPANION_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    COMPANION_VERSION_FIELD_NUMBER: _ClassVar[int]
    COMPANION_SHA256_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    AGENT_SERVICE_INSTALLED_FIELD_NUMBER: _ClassVar[int]
    AGENT_SERVICE_RUNNING_FIELD_NUMBER: _ClassVar[int]
    AGENT_SERVICE_OPTED_IN_FIELD_NUMBER: _ClassVar[int]
    AGENT_SERVICE_NAME_FIELD_NUMBER: _ClassVar[int]
    MANAGED_CONNECTION_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    CAN_ENABLE_FIELD_NUMBER: _ClassVar[int]
    CAN_DISABLE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_LOCAL_OWNER_PROMPT_FIELD_NUMBER: _ClassVar[int]
    GRANTS_ACCESS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    supported: bool
    state: CompanionChoiceState
    selected: bool
    policy_revision: str
    companion_verified: bool
    companion_version: str
    companion_sha256: str
    release_version: str
    agent_service_installed: bool
    agent_service_running: bool
    agent_service_opted_in: bool
    agent_service_name: str
    managed_connection: bool
    blockers: _containers.RepeatedCompositeFieldContainer[CompanionBlocker]
    can_enable: bool
    can_disable: bool
    requires_local_owner_prompt: bool
    grants_access: bool
    detail: str
    def __init__(self, supported: _Optional[bool] = ..., state: _Optional[_Union[CompanionChoiceState, str]] = ..., selected: _Optional[bool] = ..., policy_revision: _Optional[str] = ..., companion_verified: _Optional[bool] = ..., companion_version: _Optional[str] = ..., companion_sha256: _Optional[str] = ..., release_version: _Optional[str] = ..., agent_service_installed: _Optional[bool] = ..., agent_service_running: _Optional[bool] = ..., agent_service_opted_in: _Optional[bool] = ..., agent_service_name: _Optional[str] = ..., managed_connection: _Optional[bool] = ..., blockers: _Optional[_Iterable[_Union[CompanionBlocker, _Mapping]]] = ..., can_enable: _Optional[bool] = ..., can_disable: _Optional[bool] = ..., requires_local_owner_prompt: _Optional[bool] = ..., grants_access: _Optional[bool] = ..., detail: _Optional[str] = ...) -> None: ...

class GetCompanionChoiceRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetCompanionChoiceResponse(_message.Message):
    __slots__ = ("computer", "status")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    status: CompanionChoiceStatus
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., status: _Optional[_Union[CompanionChoiceStatus, _Mapping]] = ...) -> None: ...

class ReviewCompanionChoiceRequest(_message.Message):
    __slots__ = ("target", "available")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    target: str
    available: bool
    def __init__(self, target: _Optional[str] = ..., available: _Optional[bool] = ...) -> None: ...

class CompanionChoicePlan(_message.Message):
    __slots__ = ("available", "action", "summary", "state", "blockers", "review_sha256", "restarts_agent_service", "requires_local_owner_prompt", "grants_access", "companion_verified", "companion_sha256", "companion_version", "policy_revision")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    RESTARTS_AGENT_SERVICE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_LOCAL_OWNER_PROMPT_FIELD_NUMBER: _ClassVar[int]
    GRANTS_ACCESS_FIELD_NUMBER: _ClassVar[int]
    COMPANION_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    COMPANION_SHA256_FIELD_NUMBER: _ClassVar[int]
    COMPANION_VERSION_FIELD_NUMBER: _ClassVar[int]
    POLICY_REVISION_FIELD_NUMBER: _ClassVar[int]
    available: bool
    action: str
    summary: str
    state: CompanionChoiceState
    blockers: _containers.RepeatedCompositeFieldContainer[CompanionBlocker]
    review_sha256: str
    restarts_agent_service: bool
    requires_local_owner_prompt: bool
    grants_access: bool
    companion_verified: bool
    companion_sha256: str
    companion_version: str
    policy_revision: str
    def __init__(self, available: _Optional[bool] = ..., action: _Optional[str] = ..., summary: _Optional[str] = ..., state: _Optional[_Union[CompanionChoiceState, str]] = ..., blockers: _Optional[_Iterable[_Union[CompanionBlocker, _Mapping]]] = ..., review_sha256: _Optional[str] = ..., restarts_agent_service: _Optional[bool] = ..., requires_local_owner_prompt: _Optional[bool] = ..., grants_access: _Optional[bool] = ..., companion_verified: _Optional[bool] = ..., companion_sha256: _Optional[str] = ..., companion_version: _Optional[str] = ..., policy_revision: _Optional[str] = ...) -> None: ...

class ReviewCompanionChoiceResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: CompanionChoicePlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[CompanionChoicePlan, _Mapping]] = ...) -> None: ...

class ConfirmCompanionChoiceRequest(_message.Message):
    __slots__ = ("target", "available", "review_sha256")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    target: str
    available: bool
    review_sha256: str
    def __init__(self, target: _Optional[str] = ..., available: _Optional[bool] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ConfirmCompanionChoiceResponse(_message.Message):
    __slots__ = ("computer", "plan", "status", "changed")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: CompanionChoicePlan
    status: CompanionChoiceStatus
    changed: bool
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[CompanionChoicePlan, _Mapping]] = ..., status: _Optional[_Union[CompanionChoiceStatus, _Mapping]] = ..., changed: _Optional[bool] = ...) -> None: ...

class CheckReleaseRequest(_message.Message):
    __slots__ = ("target", "source_id", "profile", "version")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    target: str
    source_id: str
    profile: str
    version: str
    def __init__(self, target: _Optional[str] = ..., source_id: _Optional[str] = ..., profile: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class CheckedRelease(_message.Message):
    __slots__ = ("source_id", "version", "revision", "channel", "built_at", "source_digest", "publisher", "manifest_sha256", "target_os", "target_arch", "profile", "targets")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    BUILT_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_OS_FIELD_NUMBER: _ClassVar[int]
    TARGET_ARCH_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    version: str
    revision: str
    channel: str
    built_at: str
    source_digest: str
    publisher: str
    manifest_sha256: str
    target_os: str
    target_arch: str
    profile: str
    targets: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, source_id: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., channel: _Optional[str] = ..., built_at: _Optional[str] = ..., source_digest: _Optional[str] = ..., publisher: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., target_os: _Optional[str] = ..., target_arch: _Optional[str] = ..., profile: _Optional[str] = ..., targets: _Optional[_Iterable[str]] = ...) -> None: ...

class CheckReleaseResponse(_message.Message):
    __slots__ = ("computer", "outcome", "release", "advice_only", "detail")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    ADVICE_ONLY_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    outcome: ReleaseCheckOutcome
    release: CheckedRelease
    advice_only: bool
    detail: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., outcome: _Optional[_Union[ReleaseCheckOutcome, str]] = ..., release: _Optional[_Union[CheckedRelease, _Mapping]] = ..., advice_only: _Optional[bool] = ..., detail: _Optional[str] = ...) -> None: ...

class FullSetupReleaseSource(_message.Message):
    __slots__ = ("id", "name", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    detail: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class FullSetupTarget(_message.Message):
    __slots__ = ("os", "arch")
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    os: str
    arch: str
    def __init__(self, os: _Optional[str] = ..., arch: _Optional[str] = ...) -> None: ...

class FullSetupRelease(_message.Message):
    __slots__ = ("version", "revision", "channel", "dirty", "built_at", "source_digest", "publisher", "manifest_sha256", "targets")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    DIRTY_FIELD_NUMBER: _ClassVar[int]
    BUILT_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    version: str
    revision: str
    channel: str
    dirty: bool
    built_at: str
    source_digest: str
    publisher: str
    manifest_sha256: str
    targets: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, version: _Optional[str] = ..., revision: _Optional[str] = ..., channel: _Optional[str] = ..., dirty: _Optional[bool] = ..., built_at: _Optional[str] = ..., source_digest: _Optional[str] = ..., publisher: _Optional[str] = ..., manifest_sha256: _Optional[str] = ..., targets: _Optional[_Iterable[str]] = ...) -> None: ...

class FullSetupLocation(_message.Message):
    __slots__ = ("source_id", "release_url", "files", "install_dir", "source_dir")
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_URL_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIR_FIELD_NUMBER: _ClassVar[int]
    source_id: str
    release_url: str
    files: str
    install_dir: str
    source_dir: str
    def __init__(self, source_id: _Optional[str] = ..., release_url: _Optional[str] = ..., files: _Optional[str] = ..., install_dir: _Optional[str] = ..., source_dir: _Optional[str] = ...) -> None: ...

class FullSetupSelection(_message.Message):
    __slots__ = ("profile", "environment", "install_source", "install_node_bundle", "resource_artifacts", "run_setup", "bootstrap_tools", "skip_generated_packages", "skip_scenario_clis", "skip_resource_artifacts")
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_FIELD_NUMBER: _ClassVar[int]
    INSTALL_SOURCE_FIELD_NUMBER: _ClassVar[int]
    INSTALL_NODE_BUNDLE_FIELD_NUMBER: _ClassVar[int]
    RESOURCE_ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    RUN_SETUP_FIELD_NUMBER: _ClassVar[int]
    BOOTSTRAP_TOOLS_FIELD_NUMBER: _ClassVar[int]
    SKIP_GENERATED_PACKAGES_FIELD_NUMBER: _ClassVar[int]
    SKIP_SCENARIO_CLIS_FIELD_NUMBER: _ClassVar[int]
    SKIP_RESOURCE_ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    profile: str
    environment: str
    install_source: bool
    install_node_bundle: bool
    resource_artifacts: bool
    run_setup: bool
    bootstrap_tools: _containers.RepeatedScalarFieldContainer[str]
    skip_generated_packages: bool
    skip_scenario_clis: bool
    skip_resource_artifacts: bool
    def __init__(self, profile: _Optional[str] = ..., environment: _Optional[str] = ..., install_source: _Optional[bool] = ..., install_node_bundle: _Optional[bool] = ..., resource_artifacts: _Optional[bool] = ..., run_setup: _Optional[bool] = ..., bootstrap_tools: _Optional[_Iterable[str]] = ..., skip_generated_packages: _Optional[bool] = ..., skip_scenario_clis: _Optional[bool] = ..., skip_resource_artifacts: _Optional[bool] = ...) -> None: ...

class FullSetupAcquisition(_message.Message):
    __slots__ = ("acquired_bytes", "download_bytes", "local_bytes", "reuse_bytes", "total_bytes")
    ACQUIRED_BYTES_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    REUSE_BYTES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    acquired_bytes: int
    download_bytes: int
    local_bytes: int
    reuse_bytes: int
    total_bytes: int
    def __init__(self, acquired_bytes: _Optional[int] = ..., download_bytes: _Optional[int] = ..., local_bytes: _Optional[int] = ..., reuse_bytes: _Optional[int] = ..., total_bytes: _Optional[int] = ...) -> None: ...

class FullSetupUnknown(_message.Message):
    __slots__ = ("item", "why")
    ITEM_FIELD_NUMBER: _ClassVar[int]
    WHY_FIELD_NUMBER: _ClassVar[int]
    item: str
    why: str
    def __init__(self, item: _Optional[str] = ..., why: _Optional[str] = ...) -> None: ...

class FullSetupFootprint(_message.Message):
    __slots__ = ("source_archive_bytes", "source_expanded_bytes", "installed_bytes", "reserve_bytes", "volumes", "unknowns")
    SOURCE_ARCHIVE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_EXPANDED_BYTES_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_BYTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_BYTES_FIELD_NUMBER: _ClassVar[int]
    VOLUMES_FIELD_NUMBER: _ClassVar[int]
    UNKNOWNS_FIELD_NUMBER: _ClassVar[int]
    source_archive_bytes: int
    source_expanded_bytes: int
    installed_bytes: int
    reserve_bytes: int
    volumes: _containers.RepeatedCompositeFieldContainer[ManagedVolume]
    unknowns: _containers.RepeatedCompositeFieldContainer[FullSetupUnknown]
    def __init__(self, source_archive_bytes: _Optional[int] = ..., source_expanded_bytes: _Optional[int] = ..., installed_bytes: _Optional[int] = ..., reserve_bytes: _Optional[int] = ..., volumes: _Optional[_Iterable[_Union[ManagedVolume, _Mapping]]] = ..., unknowns: _Optional[_Iterable[_Union[FullSetupUnknown, _Mapping]]] = ...) -> None: ...

class FullSetupDependency(_message.Message):
    __slots__ = ("name", "required_by", "present", "detail", "required_version")
    NAME_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_BY_FIELD_NUMBER: _ClassVar[int]
    PRESENT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_VERSION_FIELD_NUMBER: _ClassVar[int]
    name: str
    required_by: str
    present: bool
    detail: str
    required_version: str
    def __init__(self, name: _Optional[str] = ..., required_by: _Optional[str] = ..., present: _Optional[bool] = ..., detail: _Optional[str] = ..., required_version: _Optional[str] = ...) -> None: ...

class FullSetupApprovalBoundary(_message.Message):
    __slots__ = ("code", "scope", "detail", "included", "requires_separate_approval")
    CODE_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    INCLUDED_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_SEPARATE_APPROVAL_FIELD_NUMBER: _ClassVar[int]
    code: str
    scope: str
    detail: str
    included: bool
    requires_separate_approval: bool
    def __init__(self, code: _Optional[str] = ..., scope: _Optional[str] = ..., detail: _Optional[str] = ..., included: _Optional[bool] = ..., requires_separate_approval: _Optional[bool] = ...) -> None: ...

class FullSetupRemoval(_message.Message):
    __slots__ = ("owner", "compatible", "missing_ownership", "detail", "separate_approval", "keeps_app_data")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    COMPATIBLE_FIELD_NUMBER: _ClassVar[int]
    MISSING_OWNERSHIP_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    SEPARATE_APPROVAL_FIELD_NUMBER: _ClassVar[int]
    KEEPS_APP_DATA_FIELD_NUMBER: _ClassVar[int]
    owner: str
    compatible: bool
    missing_ownership: _containers.RepeatedScalarFieldContainer[str]
    detail: str
    separate_approval: bool
    keeps_app_data: bool
    def __init__(self, owner: _Optional[str] = ..., compatible: _Optional[bool] = ..., missing_ownership: _Optional[_Iterable[str]] = ..., detail: _Optional[str] = ..., separate_approval: _Optional[bool] = ..., keeps_app_data: _Optional[bool] = ...) -> None: ...

class FullSetupBlocker(_message.Message):
    __slots__ = ("code", "detail", "owner", "recoverable")
    CODE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    RECOVERABLE_FIELD_NUMBER: _ClassVar[int]
    code: str
    detail: str
    owner: str
    recoverable: bool
    def __init__(self, code: _Optional[str] = ..., detail: _Optional[str] = ..., owner: _Optional[str] = ..., recoverable: _Optional[bool] = ...) -> None: ...

class FullSetupPlan(_message.Message):
    __slots__ = ("schema_version", "operation", "supported", "release", "target", "account", "profile", "location", "selection", "acquisition", "footprint", "dependencies", "approval_boundaries", "removal", "state", "blockers", "review_sha256")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    SELECTION_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_FIELD_NUMBER: _ClassVar[int]
    FOOTPRINT_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_BOUNDARIES_FIELD_NUMBER: _ClassVar[int]
    REMOVAL_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    operation: str
    supported: bool
    release: FullSetupRelease
    target: FullSetupTarget
    account: str
    profile: str
    location: FullSetupLocation
    selection: FullSetupSelection
    acquisition: FullSetupAcquisition
    footprint: FullSetupFootprint
    dependencies: _containers.RepeatedCompositeFieldContainer[FullSetupDependency]
    approval_boundaries: _containers.RepeatedCompositeFieldContainer[FullSetupApprovalBoundary]
    removal: FullSetupRemoval
    state: str
    blockers: _containers.RepeatedCompositeFieldContainer[FullSetupBlocker]
    review_sha256: str
    def __init__(self, schema_version: _Optional[int] = ..., operation: _Optional[str] = ..., supported: _Optional[bool] = ..., release: _Optional[_Union[FullSetupRelease, _Mapping]] = ..., target: _Optional[_Union[FullSetupTarget, _Mapping]] = ..., account: _Optional[str] = ..., profile: _Optional[str] = ..., location: _Optional[_Union[FullSetupLocation, _Mapping]] = ..., selection: _Optional[_Union[FullSetupSelection, _Mapping]] = ..., acquisition: _Optional[_Union[FullSetupAcquisition, _Mapping]] = ..., footprint: _Optional[_Union[FullSetupFootprint, _Mapping]] = ..., dependencies: _Optional[_Iterable[_Union[FullSetupDependency, _Mapping]]] = ..., approval_boundaries: _Optional[_Iterable[_Union[FullSetupApprovalBoundary, _Mapping]]] = ..., removal: _Optional[_Union[FullSetupRemoval, _Mapping]] = ..., state: _Optional[str] = ..., blockers: _Optional[_Iterable[_Union[FullSetupBlocker, _Mapping]]] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class FullSetupCheck(_message.Message):
    __slots__ = ("id", "label", "required", "ok", "detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    OK_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    required: bool
    ok: bool
    detail: str
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., required: _Optional[bool] = ..., ok: _Optional[bool] = ..., detail: _Optional[str] = ...) -> None: ...

class FullSetupReadiness(_message.Message):
    __slots__ = ("schema_version", "state", "full_host", "ready", "account", "version", "revision", "channel", "source_digest", "profile", "install_dir", "binary_path", "source_root", "receipt_path", "checks", "dependencies", "missing_dependencies", "approval_boundaries", "removal", "blockers", "message")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    FULL_HOST_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    BINARY_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ROOT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    MISSING_DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_BOUNDARIES_FIELD_NUMBER: _ClassVar[int]
    REMOVAL_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    state: str
    full_host: bool
    ready: bool
    account: str
    version: str
    revision: str
    channel: str
    source_digest: str
    profile: str
    install_dir: str
    binary_path: str
    source_root: str
    receipt_path: str
    checks: _containers.RepeatedCompositeFieldContainer[FullSetupCheck]
    dependencies: _containers.RepeatedCompositeFieldContainer[FullSetupDependency]
    missing_dependencies: _containers.RepeatedScalarFieldContainer[str]
    approval_boundaries: _containers.RepeatedCompositeFieldContainer[FullSetupApprovalBoundary]
    removal: FullSetupRemoval
    blockers: _containers.RepeatedCompositeFieldContainer[FullSetupBlocker]
    message: str
    def __init__(self, schema_version: _Optional[int] = ..., state: _Optional[str] = ..., full_host: _Optional[bool] = ..., ready: _Optional[bool] = ..., account: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., channel: _Optional[str] = ..., source_digest: _Optional[str] = ..., profile: _Optional[str] = ..., install_dir: _Optional[str] = ..., binary_path: _Optional[str] = ..., source_root: _Optional[str] = ..., receipt_path: _Optional[str] = ..., checks: _Optional[_Iterable[_Union[FullSetupCheck, _Mapping]]] = ..., dependencies: _Optional[_Iterable[_Union[FullSetupDependency, _Mapping]]] = ..., missing_dependencies: _Optional[_Iterable[str]] = ..., approval_boundaries: _Optional[_Iterable[_Union[FullSetupApprovalBoundary, _Mapping]]] = ..., removal: _Optional[_Union[FullSetupRemoval, _Mapping]] = ..., blockers: _Optional[_Iterable[_Union[FullSetupBlocker, _Mapping]]] = ..., message: _Optional[str] = ...) -> None: ...

class FullSetupResult(_message.Message):
    __slots__ = ("install_dir", "binary_path", "source_root", "receipt_path", "release")
    INSTALL_DIR_FIELD_NUMBER: _ClassVar[int]
    BINARY_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ROOT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    install_dir: str
    binary_path: str
    source_root: str
    receipt_path: str
    release: FullSetupRelease
    def __init__(self, install_dir: _Optional[str] = ..., binary_path: _Optional[str] = ..., source_root: _Optional[str] = ..., receipt_path: _Optional[str] = ..., release: _Optional[_Union[FullSetupRelease, _Mapping]] = ...) -> None: ...

class FullSetupOutcome(_message.Message):
    __slots__ = ("plan", "result", "receipt_path", "setup_ran", "setup_exit_code", "verification", "complete", "message")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    SETUP_RAN_FIELD_NUMBER: _ClassVar[int]
    SETUP_EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    plan: FullSetupPlan
    result: FullSetupResult
    receipt_path: str
    setup_ran: bool
    setup_exit_code: int
    verification: FullSetupReadiness
    complete: bool
    message: str
    def __init__(self, plan: _Optional[_Union[FullSetupPlan, _Mapping]] = ..., result: _Optional[_Union[FullSetupResult, _Mapping]] = ..., receipt_path: _Optional[str] = ..., setup_ran: _Optional[bool] = ..., setup_exit_code: _Optional[int] = ..., verification: _Optional[_Union[FullSetupReadiness, _Mapping]] = ..., complete: _Optional[bool] = ..., message: _Optional[str] = ...) -> None: ...

class GetFullSetupRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetFullSetupResponse(_message.Message):
    __slots__ = ("computer", "readiness", "supported", "target_os", "target_arch", "sources", "default_source_id", "profiles", "suggested_version", "detail", "recovery")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    TARGET_OS_FIELD_NUMBER: _ClassVar[int]
    TARGET_ARCH_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    PROFILES_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    readiness: FullSetupReadiness
    supported: bool
    target_os: str
    target_arch: str
    sources: _containers.RepeatedCompositeFieldContainer[FullSetupReleaseSource]
    default_source_id: str
    profiles: _containers.RepeatedScalarFieldContainer[str]
    suggested_version: str
    detail: str
    recovery: FullSetupRecoveryStatus
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., readiness: _Optional[_Union[FullSetupReadiness, _Mapping]] = ..., supported: _Optional[bool] = ..., target_os: _Optional[str] = ..., target_arch: _Optional[str] = ..., sources: _Optional[_Iterable[_Union[FullSetupReleaseSource, _Mapping]]] = ..., default_source_id: _Optional[str] = ..., profiles: _Optional[_Iterable[str]] = ..., suggested_version: _Optional[str] = ..., detail: _Optional[str] = ..., recovery: _Optional[_Union[FullSetupRecoveryStatus, _Mapping]] = ...) -> None: ...

class ReviewFullSetupRequest(_message.Message):
    __slots__ = ("target", "source_id", "version", "revision", "publisher", "profile", "no_resources", "run_setup")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    NO_RESOURCES_FIELD_NUMBER: _ClassVar[int]
    RUN_SETUP_FIELD_NUMBER: _ClassVar[int]
    target: str
    source_id: str
    version: str
    revision: str
    publisher: str
    profile: str
    no_resources: bool
    run_setup: bool
    def __init__(self, target: _Optional[str] = ..., source_id: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., publisher: _Optional[str] = ..., profile: _Optional[str] = ..., no_resources: _Optional[bool] = ..., run_setup: _Optional[bool] = ...) -> None: ...

class ReviewFullSetupResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: FullSetupPlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[FullSetupPlan, _Mapping]] = ...) -> None: ...

class ConfirmFullSetupRequest(_message.Message):
    __slots__ = ("target", "source_id", "version", "revision", "publisher", "profile", "no_resources", "run_setup", "review_sha256")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    NO_RESOURCES_FIELD_NUMBER: _ClassVar[int]
    RUN_SETUP_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    target: str
    source_id: str
    version: str
    revision: str
    publisher: str
    profile: str
    no_resources: bool
    run_setup: bool
    review_sha256: str
    def __init__(self, target: _Optional[str] = ..., source_id: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., publisher: _Optional[str] = ..., profile: _Optional[str] = ..., no_resources: _Optional[bool] = ..., run_setup: _Optional[bool] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ConfirmFullSetupResponse(_message.Message):
    __slots__ = ("computer", "outcome")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    outcome: FullSetupOutcome
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., outcome: _Optional[_Union[FullSetupOutcome, _Mapping]] = ...) -> None: ...

class VerifyFullSetupRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class VerifyFullSetupResponse(_message.Message):
    __slots__ = ("computer", "readiness")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    readiness: FullSetupReadiness
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., readiness: _Optional[_Union[FullSetupReadiness, _Mapping]] = ...) -> None: ...

class FullSetupGenerationRef(_message.Message):
    __slots__ = ("manifest_sha256", "version", "revision", "channel", "source_digest", "publisher", "profile", "target", "source_tree_digest", "bytes", "snapshot_sha256")
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TREE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_SHA256_FIELD_NUMBER: _ClassVar[int]
    manifest_sha256: str
    version: str
    revision: str
    channel: str
    source_digest: str
    publisher: str
    profile: str
    target: FullSetupTarget
    source_tree_digest: str
    bytes: int
    snapshot_sha256: str
    def __init__(self, manifest_sha256: _Optional[str] = ..., version: _Optional[str] = ..., revision: _Optional[str] = ..., channel: _Optional[str] = ..., source_digest: _Optional[str] = ..., publisher: _Optional[str] = ..., profile: _Optional[str] = ..., target: _Optional[_Union[FullSetupTarget, _Mapping]] = ..., source_tree_digest: _Optional[str] = ..., bytes: _Optional[int] = ..., snapshot_sha256: _Optional[str] = ...) -> None: ...

class FullSetupTransitionPlan(_message.Message):
    __slots__ = ("schema_version", "operation", "supported", "state", "release", "target", "account", "profile", "location", "selection", "acquisition", "footprint", "dependencies", "approval_boundaries", "current_generation", "retained_generation", "blockers", "review_sha256")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    SELECTION_FIELD_NUMBER: _ClassVar[int]
    ACQUISITION_FIELD_NUMBER: _ClassVar[int]
    FOOTPRINT_FIELD_NUMBER: _ClassVar[int]
    DEPENDENCIES_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_BOUNDARIES_FIELD_NUMBER: _ClassVar[int]
    CURRENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    RETAINED_GENERATION_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    operation: str
    supported: bool
    state: str
    release: FullSetupRelease
    target: FullSetupTarget
    account: str
    profile: str
    location: FullSetupLocation
    selection: FullSetupSelection
    acquisition: FullSetupAcquisition
    footprint: FullSetupFootprint
    dependencies: _containers.RepeatedCompositeFieldContainer[FullSetupDependency]
    approval_boundaries: _containers.RepeatedCompositeFieldContainer[FullSetupApprovalBoundary]
    current_generation: FullSetupGenerationRef
    retained_generation: FullSetupGenerationRef
    blockers: _containers.RepeatedCompositeFieldContainer[FullSetupBlocker]
    review_sha256: str
    def __init__(self, schema_version: _Optional[int] = ..., operation: _Optional[str] = ..., supported: _Optional[bool] = ..., state: _Optional[str] = ..., release: _Optional[_Union[FullSetupRelease, _Mapping]] = ..., target: _Optional[_Union[FullSetupTarget, _Mapping]] = ..., account: _Optional[str] = ..., profile: _Optional[str] = ..., location: _Optional[_Union[FullSetupLocation, _Mapping]] = ..., selection: _Optional[_Union[FullSetupSelection, _Mapping]] = ..., acquisition: _Optional[_Union[FullSetupAcquisition, _Mapping]] = ..., footprint: _Optional[_Union[FullSetupFootprint, _Mapping]] = ..., dependencies: _Optional[_Iterable[_Union[FullSetupDependency, _Mapping]]] = ..., approval_boundaries: _Optional[_Iterable[_Union[FullSetupApprovalBoundary, _Mapping]]] = ..., current_generation: _Optional[_Union[FullSetupGenerationRef, _Mapping]] = ..., retained_generation: _Optional[_Union[FullSetupGenerationRef, _Mapping]] = ..., blockers: _Optional[_Iterable[_Union[FullSetupBlocker, _Mapping]]] = ..., review_sha256: _Optional[str] = ..., **kwargs) -> None: ...

class FullSetupTransitionOutcome(_message.Message):
    __slots__ = ("plan", "result", "receipt_path", "verification", "complete", "message")
    PLAN_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    plan: FullSetupTransitionPlan
    result: FullSetupResult
    receipt_path: str
    verification: FullSetupReadiness
    complete: bool
    message: str
    def __init__(self, plan: _Optional[_Union[FullSetupTransitionPlan, _Mapping]] = ..., result: _Optional[_Union[FullSetupResult, _Mapping]] = ..., receipt_path: _Optional[str] = ..., verification: _Optional[_Union[FullSetupReadiness, _Mapping]] = ..., complete: _Optional[bool] = ..., message: _Optional[str] = ...) -> None: ...

class ReviewFullSetupUpgradeResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: FullSetupTransitionPlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[FullSetupTransitionPlan, _Mapping]] = ...) -> None: ...

class ConfirmFullSetupUpgradeResponse(_message.Message):
    __slots__ = ("computer", "outcome")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    outcome: FullSetupTransitionOutcome
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., outcome: _Optional[_Union[FullSetupTransitionOutcome, _Mapping]] = ...) -> None: ...

class ReviewFullSetupRollbackRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ReviewFullSetupRollbackResponse(_message.Message):
    __slots__ = ("computer", "plan")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan: FullSetupTransitionPlan
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan: _Optional[_Union[FullSetupTransitionPlan, _Mapping]] = ...) -> None: ...

class ConfirmFullSetupRollbackRequest(_message.Message):
    __slots__ = ("target", "review_sha256")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVIEW_SHA256_FIELD_NUMBER: _ClassVar[int]
    target: str
    review_sha256: str
    def __init__(self, target: _Optional[str] = ..., review_sha256: _Optional[str] = ...) -> None: ...

class ConfirmFullSetupRollbackResponse(_message.Message):
    __slots__ = ("computer", "outcome")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    outcome: FullSetupTransitionOutcome
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., outcome: _Optional[_Union[FullSetupTransitionOutcome, _Mapping]] = ...) -> None: ...

class FullSetupRecoveryStatus(_message.Message):
    __slots__ = ("state", "pending", "pending_operation", "rollback_available", "problem")
    STATE_FIELD_NUMBER: _ClassVar[int]
    PENDING_FIELD_NUMBER: _ClassVar[int]
    PENDING_OPERATION_FIELD_NUMBER: _ClassVar[int]
    ROLLBACK_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    PROBLEM_FIELD_NUMBER: _ClassVar[int]
    state: FullSetupRecoveryState
    pending: bool
    pending_operation: str
    rollback_available: bool
    problem: str
    def __init__(self, state: _Optional[_Union[FullSetupRecoveryState, str]] = ..., pending: _Optional[bool] = ..., pending_operation: _Optional[str] = ..., rollback_available: _Optional[bool] = ..., problem: _Optional[str] = ...) -> None: ...
