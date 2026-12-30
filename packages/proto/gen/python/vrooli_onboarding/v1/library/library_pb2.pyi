import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PackageSourceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PACKAGE_SOURCE_KIND_UNSPECIFIED: _ClassVar[PackageSourceKind]
    PACKAGE_SOURCE_KIND_OFFICIAL: _ClassVar[PackageSourceKind]
    PACKAGE_SOURCE_KIND_LOCAL_FILE: _ClassVar[PackageSourceKind]
    PACKAGE_SOURCE_KIND_HTTPS_LINK: _ClassVar[PackageSourceKind]

class Mode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MODE_UNSPECIFIED: _ClassVar[Mode]
    MODE_ALWAYS_ON: _ClassVar[Mode]
    MODE_WHEN_NEEDED: _ClassVar[Mode]
    MODE_PUT_AWAY: _ClassVar[Mode]

class AppState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APP_STATE_UNSPECIFIED: _ClassVar[AppState]
    APP_STATE_ON: _ClassVar[AppState]
    APP_STATE_STARTING: _ClassVar[AppState]
    APP_STATE_ASLEEP: _ClassVar[AppState]
    APP_STATE_STOPPED: _ClassVar[AppState]
    APP_STATE_TROUBLE: _ClassVar[AppState]

class Shelf(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SHELF_UNSPECIFIED: _ClassVar[Shelf]
    SHELF_YOURS: _ClassVar[Shelf]
    SHELF_HELPER: _ClassVar[Shelf]
    SHELF_PUT_AWAY: _ClassVar[Shelf]
    SHELF_CORE: _ClassVar[Shelf]
    SHELF_AVAILABLE: _ClassVar[Shelf]
    SHELF_UNFINISHED: _ClassVar[Shelf]

class Origin(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ORIGIN_UNSPECIFIED: _ClassVar[Origin]
    ORIGIN_BUNDLED: _ClassVar[Origin]
    ORIGIN_PACKAGE: _ClassVar[Origin]
    ORIGIN_OWN: _ClassVar[Origin]
    ORIGIN_SITE: _ClassVar[Origin]

class UpdateState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    UPDATE_STATE_UNSPECIFIED: _ClassVar[UpdateState]
    UPDATE_STATE_CURRENT: _ClassVar[UpdateState]
    UPDATE_STATE_AVAILABLE: _ClassVar[UpdateState]
    UPDATE_STATE_CHANGED_HERE: _ClassVar[UpdateState]
    UPDATE_STATE_WITHDRAWN: _ClassVar[UpdateState]
    UPDATE_STATE_OTHER_PUBLISHER: _ClassVar[UpdateState]

class Availability(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    AVAILABILITY_UNSPECIFIED: _ClassVar[Availability]
    AVAILABILITY_READY: _ClassVar[Availability]
    AVAILABILITY_NEEDS_APPROVAL: _ClassVar[Availability]
    AVAILABILITY_UNKNOWN: _ClassVar[Availability]
    AVAILABILITY_OFFLINE: _ClassVar[Availability]
    AVAILABILITY_UNSUPPORTED: _ClassVar[Availability]
    AVAILABILITY_INCOMPATIBLE: _ClassVar[Availability]
    AVAILABILITY_UNVERIFIED: _ClassVar[Availability]
    AVAILABILITY_UNAVAILABLE: _ClassVar[Availability]
    AVAILABILITY_MISSING_REQUIREMENT: _ClassVar[Availability]
    AVAILABILITY_NEEDS_CHECK: _ClassVar[Availability]

class PartState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PART_STATE_UNSPECIFIED: _ClassVar[PartState]
    PART_STATE_AWAKE: _ClassVar[PartState]
    PART_STATE_ASLEEP: _ClassVar[PartState]
    PART_STATE_OFF: _ClassVar[PartState]
    PART_STATE_TROUBLE: _ClassVar[PartState]
    PART_STATE_NOT_INSTALLED: _ClassVar[PartState]
    PART_STATE_SLOW: _ClassVar[PartState]

class ChangeKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CHANGE_KIND_UNSPECIFIED: _ClassVar[ChangeKind]
    CHANGE_KIND_ADD_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_REMOVE_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_START_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_STOP_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_RESTART_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_SET_MODE: _ClassVar[ChangeKind]
    CHANGE_KIND_INSTALL_PART: _ClassVar[ChangeKind]
    CHANGE_KIND_START_PART: _ClassVar[ChangeKind]
    CHANGE_KIND_STOP_PART: _ClassVar[ChangeKind]
    CHANGE_KIND_UPDATE_APP: _ClassVar[ChangeKind]
    CHANGE_KIND_GO_BACK: _ClassVar[ChangeKind]
    CHANGE_KIND_CHANGE_COMPUTER: _ClassVar[ChangeKind]
    CHANGE_KIND_SET_ROOM: _ClassVar[ChangeKind]
    CHANGE_KIND_SET_RULE: _ClassVar[ChangeKind]
    CHANGE_KIND_REMOVE_PART: _ClassVar[ChangeKind]
    CHANGE_KIND_KEEP_MINE: _ClassVar[ChangeKind]
    CHANGE_KIND_TIDY_HOUSE: _ClassVar[ChangeKind]
    CHANGE_KIND_RESET_APP: _ClassVar[ChangeKind]

class KeptWhy(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    KEPT_WHY_UNSPECIFIED: _ClassVar[KeptWhy]
    KEPT_WHY_TRIED: _ClassVar[KeptWhy]
    KEPT_WHY_CUT_OFF: _ClassVar[KeptWhy]
    KEPT_WHY_MADE_MEANWHILE: _ClassVar[KeptWhy]
    KEPT_WHY_REPLACED: _ClassVar[KeptWhy]
    KEPT_WHY_BEFORE_ARRIVAL: _ClassVar[KeptWhy]
    KEPT_WHY_RESET: _ClassVar[KeptWhy]

class LiftKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIFT_KIND_UNSPECIFIED: _ClassVar[LiftKind]
    LIFT_KIND_SET_MINE_ASIDE: _ClassVar[LiftKind]
    LIFT_KIND_WITHOUT_COPY: _ClassVar[LiftKind]
    LIFT_KIND_TRY_AGAIN: _ClassVar[LiftKind]

class StepState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STEP_STATE_UNSPECIFIED: _ClassVar[StepState]
    STEP_STATE_WAITING: _ClassVar[StepState]
    STEP_STATE_WORKING: _ClassVar[StepState]
    STEP_STATE_DONE: _ClassVar[StepState]
    STEP_STATE_FAILED: _ClassVar[StepState]
    STEP_STATE_BLOCKED: _ClassVar[StepState]
PACKAGE_SOURCE_KIND_UNSPECIFIED: PackageSourceKind
PACKAGE_SOURCE_KIND_OFFICIAL: PackageSourceKind
PACKAGE_SOURCE_KIND_LOCAL_FILE: PackageSourceKind
PACKAGE_SOURCE_KIND_HTTPS_LINK: PackageSourceKind
MODE_UNSPECIFIED: Mode
MODE_ALWAYS_ON: Mode
MODE_WHEN_NEEDED: Mode
MODE_PUT_AWAY: Mode
APP_STATE_UNSPECIFIED: AppState
APP_STATE_ON: AppState
APP_STATE_STARTING: AppState
APP_STATE_ASLEEP: AppState
APP_STATE_STOPPED: AppState
APP_STATE_TROUBLE: AppState
SHELF_UNSPECIFIED: Shelf
SHELF_YOURS: Shelf
SHELF_HELPER: Shelf
SHELF_PUT_AWAY: Shelf
SHELF_CORE: Shelf
SHELF_AVAILABLE: Shelf
SHELF_UNFINISHED: Shelf
ORIGIN_UNSPECIFIED: Origin
ORIGIN_BUNDLED: Origin
ORIGIN_PACKAGE: Origin
ORIGIN_OWN: Origin
ORIGIN_SITE: Origin
UPDATE_STATE_UNSPECIFIED: UpdateState
UPDATE_STATE_CURRENT: UpdateState
UPDATE_STATE_AVAILABLE: UpdateState
UPDATE_STATE_CHANGED_HERE: UpdateState
UPDATE_STATE_WITHDRAWN: UpdateState
UPDATE_STATE_OTHER_PUBLISHER: UpdateState
AVAILABILITY_UNSPECIFIED: Availability
AVAILABILITY_READY: Availability
AVAILABILITY_NEEDS_APPROVAL: Availability
AVAILABILITY_UNKNOWN: Availability
AVAILABILITY_OFFLINE: Availability
AVAILABILITY_UNSUPPORTED: Availability
AVAILABILITY_INCOMPATIBLE: Availability
AVAILABILITY_UNVERIFIED: Availability
AVAILABILITY_UNAVAILABLE: Availability
AVAILABILITY_MISSING_REQUIREMENT: Availability
AVAILABILITY_NEEDS_CHECK: Availability
PART_STATE_UNSPECIFIED: PartState
PART_STATE_AWAKE: PartState
PART_STATE_ASLEEP: PartState
PART_STATE_OFF: PartState
PART_STATE_TROUBLE: PartState
PART_STATE_NOT_INSTALLED: PartState
PART_STATE_SLOW: PartState
CHANGE_KIND_UNSPECIFIED: ChangeKind
CHANGE_KIND_ADD_APP: ChangeKind
CHANGE_KIND_REMOVE_APP: ChangeKind
CHANGE_KIND_START_APP: ChangeKind
CHANGE_KIND_STOP_APP: ChangeKind
CHANGE_KIND_RESTART_APP: ChangeKind
CHANGE_KIND_SET_MODE: ChangeKind
CHANGE_KIND_INSTALL_PART: ChangeKind
CHANGE_KIND_START_PART: ChangeKind
CHANGE_KIND_STOP_PART: ChangeKind
CHANGE_KIND_UPDATE_APP: ChangeKind
CHANGE_KIND_GO_BACK: ChangeKind
CHANGE_KIND_CHANGE_COMPUTER: ChangeKind
CHANGE_KIND_SET_ROOM: ChangeKind
CHANGE_KIND_SET_RULE: ChangeKind
CHANGE_KIND_REMOVE_PART: ChangeKind
CHANGE_KIND_KEEP_MINE: ChangeKind
CHANGE_KIND_TIDY_HOUSE: ChangeKind
CHANGE_KIND_RESET_APP: ChangeKind
KEPT_WHY_UNSPECIFIED: KeptWhy
KEPT_WHY_TRIED: KeptWhy
KEPT_WHY_CUT_OFF: KeptWhy
KEPT_WHY_MADE_MEANWHILE: KeptWhy
KEPT_WHY_REPLACED: KeptWhy
KEPT_WHY_BEFORE_ARRIVAL: KeptWhy
KEPT_WHY_RESET: KeptWhy
LIFT_KIND_UNSPECIFIED: LiftKind
LIFT_KIND_SET_MINE_ASIDE: LiftKind
LIFT_KIND_WITHOUT_COPY: LiftKind
LIFT_KIND_TRY_AGAIN: LiftKind
STEP_STATE_UNSPECIFIED: StepState
STEP_STATE_WAITING: StepState
STEP_STATE_WORKING: StepState
STEP_STATE_DONE: StepState
STEP_STATE_FAILED: StepState
STEP_STATE_BLOCKED: StepState

class InspectPackageSourceRequest(_message.Message):
    __slots__ = ("target", "app_id", "location")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    location: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ..., location: _Optional[str] = ...) -> None: ...

class InspectPackageSourceResponse(_message.Message):
    __slots__ = ("computer", "offer")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    offer: PackageSourceOffer
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., offer: _Optional[_Union[PackageSourceOffer, _Mapping]] = ...) -> None: ...

class PackageSourceOffer(_message.Message):
    __slots__ = ("app_id", "name", "publisher", "version", "kind", "fingerprint", "released_at", "download_bytes", "expanded_bytes", "compatible", "proof", "installed", "can_update")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    RELEASED_AT_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    EXPANDED_BYTES_FIELD_NUMBER: _ClassVar[int]
    COMPATIBLE_FIELD_NUMBER: _ClassVar[int]
    PROOF_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    CAN_UPDATE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    name: str
    publisher: str
    version: str
    kind: PackageSourceKind
    fingerprint: str
    released_at: _timestamp_pb2.Timestamp
    download_bytes: int
    expanded_bytes: int
    compatible: bool
    proof: bool
    installed: bool
    can_update: bool
    def __init__(self, app_id: _Optional[str] = ..., name: _Optional[str] = ..., publisher: _Optional[str] = ..., version: _Optional[str] = ..., kind: _Optional[_Union[PackageSourceKind, str]] = ..., fingerprint: _Optional[str] = ..., released_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., download_bytes: _Optional[int] = ..., expanded_bytes: _Optional[int] = ..., compatible: _Optional[bool] = ..., proof: _Optional[bool] = ..., installed: _Optional[bool] = ..., can_update: _Optional[bool] = ...) -> None: ...

class GetPackageProvenanceRequest(_message.Message):
    __slots__ = ("target", "app_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ...) -> None: ...

class GetPackageProvenanceResponse(_message.Message):
    __slots__ = ("computer", "provenance")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    provenance: PackageProvenance
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., provenance: _Optional[_Union[PackageProvenance, _Mapping]] = ...) -> None: ...

class PackageProvenance(_message.Message):
    __slots__ = ("kind", "fingerprint", "publisher", "version", "release_id", "installed")
    KIND_FIELD_NUMBER: _ClassVar[int]
    FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    kind: PackageSourceKind
    fingerprint: str
    publisher: str
    version: str
    release_id: str
    installed: bool
    def __init__(self, kind: _Optional[_Union[PackageSourceKind, str]] = ..., fingerprint: _Optional[str] = ..., publisher: _Optional[str] = ..., version: _Optional[str] = ..., release_id: _Optional[str] = ..., installed: _Optional[bool] = ...) -> None: ...

class Room(_message.Message):
    __slots__ = ("kind", "alternatives", "chosen_here", "column", "floor")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ALTERNATIVES_FIELD_NUMBER: _ClassVar[int]
    CHOSEN_HERE_FIELD_NUMBER: _ClassVar[int]
    COLUMN_FIELD_NUMBER: _ClassVar[int]
    FLOOR_FIELD_NUMBER: _ClassVar[int]
    kind: str
    alternatives: _containers.RepeatedScalarFieldContainer[str]
    chosen_here: bool
    column: int
    floor: int
    def __init__(self, kind: _Optional[str] = ..., alternatives: _Optional[_Iterable[str]] = ..., chosen_here: _Optional[bool] = ..., column: _Optional[int] = ..., floor: _Optional[int] = ...) -> None: ...

class Lock(_message.Message):
    __slots__ = ("reason",)
    REASON_FIELD_NUMBER: _ClassVar[int]
    reason: str
    def __init__(self, reason: _Optional[str] = ...) -> None: ...

class Eligibility(_message.Message):
    __slots__ = ("state", "reason", "included", "native_verified", "supported_modes", "can_restart", "can_go_back", "requires_desktop_window")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    INCLUDED_FIELD_NUMBER: _ClassVar[int]
    NATIVE_VERIFIED_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_MODES_FIELD_NUMBER: _ClassVar[int]
    CAN_RESTART_FIELD_NUMBER: _ClassVar[int]
    CAN_GO_BACK_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_DESKTOP_WINDOW_FIELD_NUMBER: _ClassVar[int]
    state: Availability
    reason: str
    included: bool
    native_verified: bool
    supported_modes: _containers.RepeatedScalarFieldContainer[Mode]
    can_restart: bool
    can_go_back: bool
    requires_desktop_window: bool
    def __init__(self, state: _Optional[_Union[Availability, str]] = ..., reason: _Optional[str] = ..., included: _Optional[bool] = ..., native_verified: _Optional[bool] = ..., supported_modes: _Optional[_Iterable[_Union[Mode, str]]] = ..., can_restart: _Optional[bool] = ..., can_go_back: _Optional[bool] = ..., requires_desktop_window: _Optional[bool] = ...) -> None: ...

class App(_message.Message):
    __slots__ = ("id", "name", "line", "shelf", "mode", "state", "origin", "room", "memory_bytes", "last_opened_at", "lock", "icon_path", "update", "download_bytes", "trouble", "cause_part", "has_screen", "came_with", "eligibility")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    SHELF_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    ROOM_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    LAST_OPENED_AT_FIELD_NUMBER: _ClassVar[int]
    LOCK_FIELD_NUMBER: _ClassVar[int]
    ICON_PATH_FIELD_NUMBER: _ClassVar[int]
    UPDATE_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    CAUSE_PART_FIELD_NUMBER: _ClassVar[int]
    HAS_SCREEN_FIELD_NUMBER: _ClassVar[int]
    CAME_WITH_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    line: str
    shelf: Shelf
    mode: Mode
    state: AppState
    origin: Origin
    room: Room
    memory_bytes: int
    last_opened_at: _timestamp_pb2.Timestamp
    lock: Lock
    icon_path: str
    update: UpdateState
    download_bytes: int
    trouble: str
    cause_part: str
    has_screen: bool
    came_with: _containers.RepeatedScalarFieldContainer[str]
    eligibility: Eligibility
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., line: _Optional[str] = ..., shelf: _Optional[_Union[Shelf, str]] = ..., mode: _Optional[_Union[Mode, str]] = ..., state: _Optional[_Union[AppState, str]] = ..., origin: _Optional[_Union[Origin, str]] = ..., room: _Optional[_Union[Room, _Mapping]] = ..., memory_bytes: _Optional[int] = ..., last_opened_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., lock: _Optional[_Union[Lock, _Mapping]] = ..., icon_path: _Optional[str] = ..., update: _Optional[_Union[UpdateState, str]] = ..., download_bytes: _Optional[int] = ..., trouble: _Optional[str] = ..., cause_part: _Optional[str] = ..., has_screen: _Optional[bool] = ..., came_with: _Optional[_Iterable[str]] = ..., eligibility: _Optional[_Union[Eligibility, _Mapping]] = ...) -> None: ...

class Link(_message.Message):
    __slots__ = ("id", "name", "required")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    required: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., required: _Optional[bool] = ...) -> None: ...

class AppDetail(_message.Message):
    __slots__ = ("app", "uses_parts", "uses_apps", "needed_by", "keys", "platforms", "publisher", "description", "version", "warnings", "suggested_mode", "suggestion_reason", "changed_files", "changed_file_count", "new_version", "logs_url", "kept_data", "retained_bytes", "can_open_shared_dataset")
    APP_FIELD_NUMBER: _ClassVar[int]
    USES_PARTS_FIELD_NUMBER: _ClassVar[int]
    USES_APPS_FIELD_NUMBER: _ClassVar[int]
    NEEDED_BY_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    PLATFORMS_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_MODE_FIELD_NUMBER: _ClassVar[int]
    SUGGESTION_REASON_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FILES_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FILE_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    LOGS_URL_FIELD_NUMBER: _ClassVar[int]
    KEPT_DATA_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    CAN_OPEN_SHARED_DATASET_FIELD_NUMBER: _ClassVar[int]
    app: App
    uses_parts: _containers.RepeatedCompositeFieldContainer[Link]
    uses_apps: _containers.RepeatedCompositeFieldContainer[Link]
    needed_by: _containers.RepeatedCompositeFieldContainer[Link]
    keys: _containers.RepeatedScalarFieldContainer[str]
    platforms: _containers.RepeatedScalarFieldContainer[str]
    publisher: str
    description: str
    version: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    suggested_mode: Mode
    suggestion_reason: str
    changed_files: _containers.RepeatedScalarFieldContainer[str]
    changed_file_count: int
    new_version: str
    logs_url: str
    kept_data: _containers.RepeatedCompositeFieldContainer[KeptData]
    retained_bytes: int
    can_open_shared_dataset: bool
    def __init__(self, app: _Optional[_Union[App, _Mapping]] = ..., uses_parts: _Optional[_Iterable[_Union[Link, _Mapping]]] = ..., uses_apps: _Optional[_Iterable[_Union[Link, _Mapping]]] = ..., needed_by: _Optional[_Iterable[_Union[Link, _Mapping]]] = ..., keys: _Optional[_Iterable[str]] = ..., platforms: _Optional[_Iterable[str]] = ..., publisher: _Optional[str] = ..., description: _Optional[str] = ..., version: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ..., suggested_mode: _Optional[_Union[Mode, str]] = ..., suggestion_reason: _Optional[str] = ..., changed_files: _Optional[_Iterable[str]] = ..., changed_file_count: _Optional[int] = ..., new_version: _Optional[str] = ..., logs_url: _Optional[str] = ..., kept_data: _Optional[_Iterable[_Union[KeptData, _Mapping]]] = ..., retained_bytes: _Optional[int] = ..., can_open_shared_dataset: _Optional[bool] = ...) -> None: ...

class Part(_message.Message):
    __slots__ = ("id", "name", "product", "job", "state", "memory_bytes", "memory_limit_bytes", "needed_by", "trouble", "observed_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_FIELD_NUMBER: _ClassVar[int]
    JOB_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_LIMIT_BYTES_FIELD_NUMBER: _ClassVar[int]
    NEEDED_BY_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    product: str
    job: str
    state: PartState
    memory_bytes: int
    memory_limit_bytes: int
    needed_by: _containers.RepeatedCompositeFieldContainer[Link]
    trouble: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., product: _Optional[str] = ..., job: _Optional[str] = ..., state: _Optional[_Union[PartState, str]] = ..., memory_bytes: _Optional[int] = ..., memory_limit_bytes: _Optional[int] = ..., needed_by: _Optional[_Iterable[_Union[Link, _Mapping]]] = ..., trouble: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class JobInfo(_message.Message):
    __slots__ = ("id", "label")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ...) -> None: ...

class KindInfo(_message.Message):
    __slots__ = ("id", "label", "count")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    count: int
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class Memory(_message.Message):
    __slots__ = ("total_bytes", "yours_bytes", "parts_bytes", "apps_bytes", "free_bytes", "measured_at")
    TOTAL_BYTES_FIELD_NUMBER: _ClassVar[int]
    YOURS_BYTES_FIELD_NUMBER: _ClassVar[int]
    PARTS_BYTES_FIELD_NUMBER: _ClassVar[int]
    APPS_BYTES_FIELD_NUMBER: _ClassVar[int]
    FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    MEASURED_AT_FIELD_NUMBER: _ClassVar[int]
    total_bytes: int
    yours_bytes: int
    parts_bytes: int
    apps_bytes: int
    free_bytes: int
    measured_at: _timestamp_pb2.Timestamp
    def __init__(self, total_bytes: _Optional[int] = ..., yours_bytes: _Optional[int] = ..., parts_bytes: _Optional[int] = ..., apps_bytes: _Optional[int] = ..., free_bytes: _Optional[int] = ..., measured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Computer(_message.Message):
    __slots__ = ("target", "name", "os", "can_change", "id", "via_tunnel")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    CAN_CHANGE_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    VIA_TUNNEL_FIELD_NUMBER: _ClassVar[int]
    target: str
    name: str
    os: str
    can_change: bool
    id: str
    via_tunnel: bool
    def __init__(self, target: _Optional[str] = ..., name: _Optional[str] = ..., os: _Optional[str] = ..., can_change: _Optional[bool] = ..., id: _Optional[str] = ..., via_tunnel: _Optional[bool] = ...) -> None: ...

class Attention(_message.Message):
    __slots__ = ("id", "title", "detail", "app_ids", "part_id", "since", "actions")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    APP_IDS_FIELD_NUMBER: _ClassVar[int]
    PART_ID_FIELD_NUMBER: _ClassVar[int]
    SINCE_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    detail: str
    app_ids: _containers.RepeatedScalarFieldContainer[str]
    part_id: str
    since: _timestamp_pb2.Timestamp
    actions: _containers.RepeatedCompositeFieldContainer[AttentionAction]
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., detail: _Optional[str] = ..., app_ids: _Optional[_Iterable[str]] = ..., part_id: _Optional[str] = ..., since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., actions: _Optional[_Iterable[_Union[AttentionAction, _Mapping]]] = ...) -> None: ...

class AttentionAction(_message.Message):
    __slots__ = ("label", "detail", "recommended", "wish", "href")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDED_FIELD_NUMBER: _ClassVar[int]
    WISH_FIELD_NUMBER: _ClassVar[int]
    HREF_FIELD_NUMBER: _ClassVar[int]
    label: str
    detail: str
    recommended: bool
    wish: Wish
    href: str
    def __init__(self, label: _Optional[str] = ..., detail: _Optional[str] = ..., recommended: _Optional[bool] = ..., wish: _Optional[_Union[Wish, _Mapping]] = ..., href: _Optional[str] = ...) -> None: ...

class GetOverviewRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetOverviewResponse(_message.Message):
    __slots__ = ("computer", "revision", "attention", "recent", "memory", "rooms", "parts", "on_count", "asleep_count", "seen_at", "installation")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ATTENTION_FIELD_NUMBER: _ClassVar[int]
    RECENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    ROOMS_FIELD_NUMBER: _ClassVar[int]
    PARTS_FIELD_NUMBER: _ClassVar[int]
    ON_COUNT_FIELD_NUMBER: _ClassVar[int]
    ASLEEP_COUNT_FIELD_NUMBER: _ClassVar[int]
    SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    INSTALLATION_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    revision: str
    attention: _containers.RepeatedCompositeFieldContainer[Attention]
    recent: _containers.RepeatedCompositeFieldContainer[App]
    memory: Memory
    rooms: _containers.RepeatedCompositeFieldContainer[App]
    parts: _containers.RepeatedCompositeFieldContainer[Part]
    on_count: int
    asleep_count: int
    seen_at: _timestamp_pb2.Timestamp
    installation: InstallationRoots
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., revision: _Optional[str] = ..., attention: _Optional[_Iterable[_Union[Attention, _Mapping]]] = ..., recent: _Optional[_Iterable[_Union[App, _Mapping]]] = ..., memory: _Optional[_Union[Memory, _Mapping]] = ..., rooms: _Optional[_Iterable[_Union[App, _Mapping]]] = ..., parts: _Optional[_Iterable[_Union[Part, _Mapping]]] = ..., on_count: _Optional[int] = ..., asleep_count: _Optional[int] = ..., seen_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., installation: _Optional[_Union[InstallationRoots, _Mapping]] = ...) -> None: ...

class InstallationRoots(_message.Message):
    __slots__ = ("state_root", "source")
    STATE_ROOT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    state_root: str
    source: str
    def __init__(self, state_root: _Optional[str] = ..., source: _Optional[str] = ...) -> None: ...

class ListAppsRequest(_message.Message):
    __slots__ = ("target", "shelves", "kind", "query", "page_size", "page_token", "refresh")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SHELVES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    REFRESH_FIELD_NUMBER: _ClassVar[int]
    target: str
    shelves: _containers.RepeatedScalarFieldContainer[Shelf]
    kind: str
    query: str
    page_size: int
    page_token: str
    refresh: bool
    def __init__(self, target: _Optional[str] = ..., shelves: _Optional[_Iterable[_Union[Shelf, str]]] = ..., kind: _Optional[str] = ..., query: _Optional[str] = ..., page_size: _Optional[int] = ..., page_token: _Optional[str] = ..., refresh: _Optional[bool] = ...) -> None: ...

class ListAppsResponse(_message.Message):
    __slots__ = ("computer", "revision", "apps", "kinds", "total", "next_page_token", "site", "unreadable", "kept_apps")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    SITE_FIELD_NUMBER: _ClassVar[int]
    UNREADABLE_FIELD_NUMBER: _ClassVar[int]
    KEPT_APPS_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    revision: str
    apps: _containers.RepeatedCompositeFieldContainer[App]
    kinds: _containers.RepeatedCompositeFieldContainer[KindInfo]
    total: int
    next_page_token: str
    site: SiteStatus
    unreadable: _containers.RepeatedCompositeFieldContainer[Unreadable]
    kept_apps: _containers.RepeatedCompositeFieldContainer[KeptApp]
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., revision: _Optional[str] = ..., apps: _Optional[_Iterable[_Union[App, _Mapping]]] = ..., kinds: _Optional[_Iterable[_Union[KindInfo, _Mapping]]] = ..., total: _Optional[int] = ..., next_page_token: _Optional[str] = ..., site: _Optional[_Union[SiteStatus, _Mapping]] = ..., unreadable: _Optional[_Iterable[_Union[Unreadable, _Mapping]]] = ..., kept_apps: _Optional[_Iterable[_Union[KeptApp, _Mapping]]] = ...) -> None: ...

class Unreadable(_message.Message):
    __slots__ = ("id", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    reason: str
    def __init__(self, id: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class SiteStatus(_message.Message):
    __slots__ = ("reachable", "listed_at", "refused_reason", "can_refresh", "tried_at", "refreshing", "fresh", "included", "sequence", "desktop", "view_only")
    REACHABLE_FIELD_NUMBER: _ClassVar[int]
    LISTED_AT_FIELD_NUMBER: _ClassVar[int]
    REFUSED_REASON_FIELD_NUMBER: _ClassVar[int]
    CAN_REFRESH_FIELD_NUMBER: _ClassVar[int]
    TRIED_AT_FIELD_NUMBER: _ClassVar[int]
    REFRESHING_FIELD_NUMBER: _ClassVar[int]
    FRESH_FIELD_NUMBER: _ClassVar[int]
    INCLUDED_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_FIELD_NUMBER: _ClassVar[int]
    VIEW_ONLY_FIELD_NUMBER: _ClassVar[int]
    reachable: bool
    listed_at: _timestamp_pb2.Timestamp
    refused_reason: str
    can_refresh: bool
    tried_at: _timestamp_pb2.Timestamp
    refreshing: bool
    fresh: bool
    included: bool
    sequence: int
    desktop: bool
    view_only: bool
    def __init__(self, reachable: _Optional[bool] = ..., listed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., refused_reason: _Optional[str] = ..., can_refresh: _Optional[bool] = ..., tried_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., refreshing: _Optional[bool] = ..., fresh: _Optional[bool] = ..., included: _Optional[bool] = ..., sequence: _Optional[int] = ..., desktop: _Optional[bool] = ..., view_only: _Optional[bool] = ...) -> None: ...

class GetAppRequest(_message.Message):
    __slots__ = ("target", "app_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ...) -> None: ...

class GetAppResponse(_message.Message):
    __slots__ = ("computer", "revision", "detail")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    revision: str
    detail: AppDetail
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., revision: _Optional[str] = ..., detail: _Optional[_Union[AppDetail, _Mapping]] = ...) -> None: ...

class ListPartsRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ListPartsResponse(_message.Message):
    __slots__ = ("computer", "revision", "parts", "jobs", "toolbox_count", "memory", "toolbox")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PARTS_FIELD_NUMBER: _ClassVar[int]
    JOBS_FIELD_NUMBER: _ClassVar[int]
    TOOLBOX_COUNT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    TOOLBOX_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    revision: str
    parts: _containers.RepeatedCompositeFieldContainer[Part]
    jobs: _containers.RepeatedCompositeFieldContainer[JobInfo]
    toolbox_count: int
    memory: Memory
    toolbox: _containers.RepeatedCompositeFieldContainer[Tool]
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., revision: _Optional[str] = ..., parts: _Optional[_Iterable[_Union[Part, _Mapping]]] = ..., jobs: _Optional[_Iterable[_Union[JobInfo, _Mapping]]] = ..., toolbox_count: _Optional[int] = ..., memory: _Optional[_Union[Memory, _Mapping]] = ..., toolbox: _Optional[_Iterable[_Union[Tool, _Mapping]]] = ...) -> None: ...

class Tool(_message.Message):
    __slots__ = ("id", "name", "line", "installed", "needed_by")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    INSTALLED_FIELD_NUMBER: _ClassVar[int]
    NEEDED_BY_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    line: str
    installed: bool
    needed_by: _containers.RepeatedCompositeFieldContainer[Link]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., line: _Optional[str] = ..., installed: _Optional[bool] = ..., needed_by: _Optional[_Iterable[_Union[Link, _Mapping]]] = ...) -> None: ...

class AwaitChangeRequest(_message.Message):
    __slots__ = ("target", "revision", "wait_seconds")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    WAIT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    target: str
    revision: str
    wait_seconds: int
    def __init__(self, target: _Optional[str] = ..., revision: _Optional[str] = ..., wait_seconds: _Optional[int] = ...) -> None: ...

class AwaitChangeResponse(_message.Message):
    __slots__ = ("computer", "revision", "changed")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    revision: str
    changed: bool
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., revision: _Optional[str] = ..., changed: _Optional[bool] = ...) -> None: ...

class OpenAppRequest(_message.Message):
    __slots__ = ("target", "app_id", "shared_dataset")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    SHARED_DATASET_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    shared_dataset: bool
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ..., shared_dataset: _Optional[bool] = ...) -> None: ...

class OpenAppResponse(_message.Message):
    __slots__ = ("computer", "state", "url", "desktop_window")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_WINDOW_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    state: AppState
    url: str
    desktop_window: bool
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., state: _Optional[_Union[AppState, str]] = ..., url: _Optional[str] = ..., desktop_window: _Optional[bool] = ...) -> None: ...

class Wish(_message.Message):
    __slots__ = ("set_mode", "add_app", "remove_app", "set_part", "update_app", "go_back", "restart_app", "set_room", "set_rule", "keep_mine", "tidy_house", "remove_part", "clear_mode", "reset_app")
    SET_MODE_FIELD_NUMBER: _ClassVar[int]
    ADD_APP_FIELD_NUMBER: _ClassVar[int]
    REMOVE_APP_FIELD_NUMBER: _ClassVar[int]
    SET_PART_FIELD_NUMBER: _ClassVar[int]
    UPDATE_APP_FIELD_NUMBER: _ClassVar[int]
    GO_BACK_FIELD_NUMBER: _ClassVar[int]
    RESTART_APP_FIELD_NUMBER: _ClassVar[int]
    SET_ROOM_FIELD_NUMBER: _ClassVar[int]
    SET_RULE_FIELD_NUMBER: _ClassVar[int]
    KEEP_MINE_FIELD_NUMBER: _ClassVar[int]
    TIDY_HOUSE_FIELD_NUMBER: _ClassVar[int]
    REMOVE_PART_FIELD_NUMBER: _ClassVar[int]
    CLEAR_MODE_FIELD_NUMBER: _ClassVar[int]
    RESET_APP_FIELD_NUMBER: _ClassVar[int]
    set_mode: SetMode
    add_app: AddApp
    remove_app: RemoveApp
    set_part: SetPart
    update_app: UpdateApp
    go_back: GoBack
    restart_app: RestartApp
    set_room: SetRoom
    set_rule: SetRule
    keep_mine: KeepMine
    tidy_house: TidyHouse
    remove_part: RemovePart
    clear_mode: ClearMode
    reset_app: ResetApp
    def __init__(self, set_mode: _Optional[_Union[SetMode, _Mapping]] = ..., add_app: _Optional[_Union[AddApp, _Mapping]] = ..., remove_app: _Optional[_Union[RemoveApp, _Mapping]] = ..., set_part: _Optional[_Union[SetPart, _Mapping]] = ..., update_app: _Optional[_Union[UpdateApp, _Mapping]] = ..., go_back: _Optional[_Union[GoBack, _Mapping]] = ..., restart_app: _Optional[_Union[RestartApp, _Mapping]] = ..., set_room: _Optional[_Union[SetRoom, _Mapping]] = ..., set_rule: _Optional[_Union[SetRule, _Mapping]] = ..., keep_mine: _Optional[_Union[KeepMine, _Mapping]] = ..., tidy_house: _Optional[_Union[TidyHouse, _Mapping]] = ..., remove_part: _Optional[_Union[RemovePart, _Mapping]] = ..., clear_mode: _Optional[_Union[ClearMode, _Mapping]] = ..., reset_app: _Optional[_Union[ResetApp, _Mapping]] = ...) -> None: ...

class ResetApp(_message.Message):
    __slots__ = ("app_id", "delete_data")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    DELETE_DATA_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    delete_data: bool
    def __init__(self, app_id: _Optional[str] = ..., delete_data: _Optional[bool] = ...) -> None: ...

class SetMode(_message.Message):
    __slots__ = ("app_id", "mode")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    mode: Mode
    def __init__(self, app_id: _Optional[str] = ..., mode: _Optional[_Union[Mode, str]] = ...) -> None: ...

class AddApp(_message.Message):
    __slots__ = ("app_id", "mode", "without_copy", "try_again", "source")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_COPY_FIELD_NUMBER: _ClassVar[int]
    TRY_AGAIN_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    mode: Mode
    without_copy: bool
    try_again: bool
    source: str
    def __init__(self, app_id: _Optional[str] = ..., mode: _Optional[_Union[Mode, str]] = ..., without_copy: _Optional[bool] = ..., try_again: _Optional[bool] = ..., source: _Optional[str] = ...) -> None: ...

class ClearMode(_message.Message):
    __slots__ = ("app_id",)
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    def __init__(self, app_id: _Optional[str] = ...) -> None: ...

class RemoveApp(_message.Message):
    __slots__ = ("app_id", "delete_data", "release", "data_copy", "delete_copy")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    DELETE_DATA_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    DATA_COPY_FIELD_NUMBER: _ClassVar[int]
    DELETE_COPY_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    delete_data: bool
    release: str
    data_copy: str
    delete_copy: str
    def __init__(self, app_id: _Optional[str] = ..., delete_data: _Optional[bool] = ..., release: _Optional[str] = ..., data_copy: _Optional[str] = ..., delete_copy: _Optional[str] = ...) -> None: ...

class SetPart(_message.Message):
    __slots__ = ("part_id", "on")
    PART_ID_FIELD_NUMBER: _ClassVar[int]
    ON_FIELD_NUMBER: _ClassVar[int]
    part_id: str
    on: bool
    def __init__(self, part_id: _Optional[str] = ..., on: _Optional[bool] = ...) -> None: ...

class UpdateApp(_message.Message):
    __slots__ = ("app_id", "set_mine_aside", "without_copy", "try_again", "source")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    SET_MINE_ASIDE_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_COPY_FIELD_NUMBER: _ClassVar[int]
    TRY_AGAIN_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    set_mine_aside: bool
    without_copy: bool
    try_again: bool
    source: str
    def __init__(self, app_id: _Optional[str] = ..., set_mine_aside: _Optional[bool] = ..., without_copy: _Optional[bool] = ..., try_again: _Optional[bool] = ..., source: _Optional[str] = ...) -> None: ...

class GoBack(_message.Message):
    __slots__ = ("app_id", "release", "data_copy", "without_copy")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    DATA_COPY_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_COPY_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    release: str
    data_copy: str
    without_copy: bool
    def __init__(self, app_id: _Optional[str] = ..., release: _Optional[str] = ..., data_copy: _Optional[str] = ..., without_copy: _Optional[bool] = ...) -> None: ...

class RestartApp(_message.Message):
    __slots__ = ("app_id",)
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    def __init__(self, app_id: _Optional[str] = ...) -> None: ...

class SetRoom(_message.Message):
    __slots__ = ("app_id", "kind")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    kind: str
    def __init__(self, app_id: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class KeepMine(_message.Message):
    __slots__ = ("app_id", "version")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    version: str
    def __init__(self, app_id: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class TidyHouse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RemovePart(_message.Message):
    __slots__ = ("part_id", "delete_data")
    PART_ID_FIELD_NUMBER: _ClassVar[int]
    DELETE_DATA_FIELD_NUMBER: _ClassVar[int]
    part_id: str
    delete_data: bool
    def __init__(self, part_id: _Optional[str] = ..., delete_data: _Optional[bool] = ...) -> None: ...

class SetRule(_message.Message):
    __slots__ = ("rule_id", "value")
    RULE_ID_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    rule_id: str
    value: str
    def __init__(self, rule_id: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class Change(_message.Message):
    __slots__ = ("id", "kind", "subject_id", "subject_name", "sentence", "brought_along", "download_bytes", "lasting", "data", "kept_releases", "space", "included", "reused", "version", "source_kind", "source_fingerprint", "publisher")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_NAME_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    BROUGHT_ALONG_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    LASTING_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    KEPT_RELEASES_FIELD_NUMBER: _ClassVar[int]
    SPACE_FIELD_NUMBER: _ClassVar[int]
    INCLUDED_FIELD_NUMBER: _ClassVar[int]
    REUSED_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHER_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: ChangeKind
    subject_id: str
    subject_name: str
    sentence: str
    brought_along: bool
    download_bytes: int
    lasting: bool
    data: AppData
    kept_releases: _containers.RepeatedCompositeFieldContainer[KeptRelease]
    space: _containers.RepeatedCompositeFieldContainer[VolumeCost]
    included: bool
    reused: bool
    version: str
    source_kind: PackageSourceKind
    source_fingerprint: str
    publisher: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[ChangeKind, str]] = ..., subject_id: _Optional[str] = ..., subject_name: _Optional[str] = ..., sentence: _Optional[str] = ..., brought_along: _Optional[bool] = ..., download_bytes: _Optional[int] = ..., lasting: _Optional[bool] = ..., data: _Optional[_Union[AppData, _Mapping]] = ..., kept_releases: _Optional[_Iterable[_Union[KeptRelease, _Mapping]]] = ..., space: _Optional[_Iterable[_Union[VolumeCost, _Mapping]]] = ..., included: _Optional[bool] = ..., reused: _Optional[bool] = ..., version: _Optional[str] = ..., source_kind: _Optional[_Union[PackageSourceKind, str]] = ..., source_fingerprint: _Optional[str] = ..., publisher: _Optional[str] = ...) -> None: ...

class VolumeCost(_message.Message):
    __slots__ = ("id", "uses", "free_bytes", "download_bytes", "reuse_bytes", "retained_bytes", "recovery_bytes", "allowance_bytes", "peak_bytes", "reserve_bytes", "estimated", "drive")
    ID_FIELD_NUMBER: _ClassVar[int]
    USES_FIELD_NUMBER: _ClassVar[int]
    FREE_BYTES_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    REUSE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_BYTES_FIELD_NUMBER: _ClassVar[int]
    ALLOWANCE_BYTES_FIELD_NUMBER: _ClassVar[int]
    PEAK_BYTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_BYTES_FIELD_NUMBER: _ClassVar[int]
    ESTIMATED_FIELD_NUMBER: _ClassVar[int]
    DRIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    uses: _containers.RepeatedScalarFieldContainer[str]
    free_bytes: int
    download_bytes: int
    reuse_bytes: int
    retained_bytes: int
    recovery_bytes: int
    allowance_bytes: int
    peak_bytes: int
    reserve_bytes: int
    estimated: bool
    drive: str
    def __init__(self, id: _Optional[str] = ..., uses: _Optional[_Iterable[str]] = ..., free_bytes: _Optional[int] = ..., download_bytes: _Optional[int] = ..., reuse_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., recovery_bytes: _Optional[int] = ..., allowance_bytes: _Optional[int] = ..., peak_bytes: _Optional[int] = ..., reserve_bytes: _Optional[int] = ..., estimated: _Optional[bool] = ..., drive: _Optional[str] = ...) -> None: ...

class AppData(_message.Message):
    __slots__ = ("bytes", "copy_first", "copies")
    BYTES_FIELD_NUMBER: _ClassVar[int]
    COPY_FIRST_FIELD_NUMBER: _ClassVar[int]
    COPIES_FIELD_NUMBER: _ClassVar[int]
    bytes: int
    copy_first: bool
    copies: _containers.RepeatedCompositeFieldContainer[KeptData]
    def __init__(self, bytes: _Optional[int] = ..., copy_first: _Optional[bool] = ..., copies: _Optional[_Iterable[_Union[KeptData, _Mapping]]] = ...) -> None: ...

class KeptData(_message.Message):
    __slots__ = ("id", "release", "kept_at", "bytes", "why", "folder")
    ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    KEPT_AT_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    WHY_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    id: str
    release: str
    kept_at: _timestamp_pb2.Timestamp
    bytes: int
    why: KeptWhy
    folder: str
    def __init__(self, id: _Optional[str] = ..., release: _Optional[str] = ..., kept_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., bytes: _Optional[int] = ..., why: _Optional[_Union[KeptWhy, str]] = ..., folder: _Optional[str] = ...) -> None: ...

class KeptApp(_message.Message):
    __slots__ = ("id", "name", "copies", "bytes", "retained_bytes")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    COPIES_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    copies: int
    bytes: int
    retained_bytes: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., copies: _Optional[int] = ..., bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ...) -> None: ...

class KeptRelease(_message.Message):
    __slots__ = ("release", "version", "kept_at", "changed_files")
    RELEASE_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    KEPT_AT_FIELD_NUMBER: _ClassVar[int]
    CHANGED_FILES_FIELD_NUMBER: _ClassVar[int]
    release: str
    version: str
    kept_at: _timestamp_pb2.Timestamp
    changed_files: int
    def __init__(self, release: _Optional[str] = ..., version: _Optional[str] = ..., kept_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., changed_files: _Optional[int] = ...) -> None: ...

class PlanChangeRequest(_message.Message):
    __slots__ = ("target", "wishes", "review_handle", "lifts")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WISHES_FIELD_NUMBER: _ClassVar[int]
    REVIEW_HANDLE_FIELD_NUMBER: _ClassVar[int]
    LIFTS_FIELD_NUMBER: _ClassVar[int]
    target: str
    wishes: _containers.RepeatedCompositeFieldContainer[Wish]
    review_handle: str
    lifts: _containers.RepeatedCompositeFieldContainer[Lift]
    def __init__(self, target: _Optional[str] = ..., wishes: _Optional[_Iterable[_Union[Wish, _Mapping]]] = ..., review_handle: _Optional[str] = ..., lifts: _Optional[_Iterable[_Union[Lift, _Mapping]]] = ...) -> None: ...

class PlanChangeResponse(_message.Message):
    __slots__ = ("computer", "plan_id", "plan_digest", "revision", "expires_at", "changes", "blockers", "warnings", "page", "lifts", "desktop", "blocked_space")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    LIFTS_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_SPACE_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    plan_id: str
    plan_digest: str
    revision: str
    expires_at: _timestamp_pb2.Timestamp
    changes: _containers.RepeatedCompositeFieldContainer[Change]
    blockers: _containers.RepeatedScalarFieldContainer[str]
    warnings: _containers.RepeatedScalarFieldContainer[str]
    page: str
    lifts: _containers.RepeatedCompositeFieldContainer[Lift]
    desktop: bool
    blocked_space: _containers.RepeatedCompositeFieldContainer[VolumeCost]
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., revision: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., changes: _Optional[_Iterable[_Union[Change, _Mapping]]] = ..., blockers: _Optional[_Iterable[str]] = ..., warnings: _Optional[_Iterable[str]] = ..., page: _Optional[str] = ..., lifts: _Optional[_Iterable[_Union[Lift, _Mapping]]] = ..., desktop: _Optional[bool] = ..., blocked_space: _Optional[_Iterable[_Union[VolumeCost, _Mapping]]] = ...) -> None: ...

class Lift(_message.Message):
    __slots__ = ("app_id", "kind", "sentence")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    kind: LiftKind
    sentence: str
    def __init__(self, app_id: _Optional[str] = ..., kind: _Optional[_Union[LiftKind, str]] = ..., sentence: _Optional[str] = ...) -> None: ...

class ApplyChangeRequest(_message.Message):
    __slots__ = ("target", "plan_id", "plan_digest", "idempotency_key")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    plan_id: str
    plan_digest: str
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ApplyChangeResponse(_message.Message):
    __slots__ = ("computer", "change_id")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    CHANGE_ID_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    change_id: str
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., change_id: _Optional[str] = ...) -> None: ...

class Step(_message.Message):
    __slots__ = ("change", "state", "error", "next_action")
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    change: Change
    state: StepState
    error: str
    next_action: str
    def __init__(self, change: _Optional[_Union[Change, _Mapping]] = ..., state: _Optional[_Union[StepState, str]] = ..., error: _Optional[str] = ..., next_action: _Optional[str] = ...) -> None: ...

class GetChangeRequest(_message.Message):
    __slots__ = ("target", "change_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CHANGE_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    change_id: str
    def __init__(self, target: _Optional[str] = ..., change_id: _Optional[str] = ...) -> None: ...

class GetChangeResponse(_message.Message):
    __slots__ = ("computer", "change_id", "finished", "steps", "started_at", "finished_at", "undo", "desktop")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    CHANGE_ID_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    UNDO_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    change_id: str
    finished: bool
    steps: _containers.RepeatedCompositeFieldContainer[Step]
    started_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    undo: _containers.RepeatedCompositeFieldContainer[Wish]
    desktop: bool
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., change_id: _Optional[str] = ..., finished: _Optional[bool] = ..., steps: _Optional[_Iterable[_Union[Step, _Mapping]]] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., undo: _Optional[_Iterable[_Union[Wish, _Mapping]]] = ..., desktop: _Optional[bool] = ...) -> None: ...

class ListChangesRequest(_message.Message):
    __slots__ = ("target", "page_size", "page_token")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    target: str
    page_size: int
    page_token: str
    def __init__(self, target: _Optional[str] = ..., page_size: _Optional[int] = ..., page_token: _Optional[str] = ...) -> None: ...

class Past(_message.Message):
    __slots__ = ("change_id", "sentence", "at", "finished", "failed_count", "can_undo")
    CHANGE_ID_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    FAILED_COUNT_FIELD_NUMBER: _ClassVar[int]
    CAN_UNDO_FIELD_NUMBER: _ClassVar[int]
    change_id: str
    sentence: str
    at: _timestamp_pb2.Timestamp
    finished: bool
    failed_count: int
    can_undo: bool
    def __init__(self, change_id: _Optional[str] = ..., sentence: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished: _Optional[bool] = ..., failed_count: _Optional[int] = ..., can_undo: _Optional[bool] = ...) -> None: ...

class ListChangesResponse(_message.Message):
    __slots__ = ("computer", "changes", "next_page_token")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    changes: _containers.RepeatedCompositeFieldContainer[Past]
    next_page_token: str
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., changes: _Optional[_Iterable[_Union[Past, _Mapping]]] = ..., next_page_token: _Optional[str] = ...) -> None: ...
