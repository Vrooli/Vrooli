import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.house import house_pb2 as _house_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class BringState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    BRING_STATE_UNSPECIFIED: _ClassVar[BringState]
    BRING_STATE_WAITING: _ClassVar[BringState]
    BRING_STATE_COMING: _ClassVar[BringState]
    BRING_STATE_ARRIVED: _ClassVar[BringState]
    BRING_STATE_STAYS: _ClassVar[BringState]

class Presence(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PRESENCE_UNSPECIFIED: _ClassVar[Presence]
    PRESENCE_HERE: _ClassVar[Presence]
    PRESENCE_ONLINE: _ClassVar[Presence]
    PRESENCE_ASLEEP: _ClassVar[Presence]

class Level(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LEVEL_UNSPECIFIED: _ClassVar[Level]
    LEVEL_LOOK_ONLY: _ClassVar[Level]
    LEVEL_RUN_JOBS: _ClassVar[Level]
    LEVEL_ANYTHING: _ClassVar[Level]

class JoinUse(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    JOIN_USE_UNSPECIFIED: _ClassVar[JoinUse]
    JOIN_USE_OPEN_FROM_HERE: _ClassVar[JoinUse]
    JOIN_USE_LEND_POWER: _ClassVar[JoinUse]
    JOIN_USE_SOME_APPS: _ClassVar[JoinUse]
    JOIN_USE_OWN_HOUSE: _ClassVar[JoinUse]

class AskState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ASK_STATE_UNSPECIFIED: _ClassVar[AskState]
    ASK_STATE_WAITING: _ClassVar[AskState]
    ASK_STATE_YES: _ClassVar[AskState]
    ASK_STATE_NO: _ClassVar[AskState]
    ASK_STATE_EXPIRED: _ClassVar[AskState]

class JoinState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    JOIN_STATE_UNSPECIFIED: _ClassVar[JoinState]
    JOIN_STATE_WAITING: _ClassVar[JoinState]
    JOIN_STATE_APPROVED: _ClassVar[JoinState]
    JOIN_STATE_REFUSED: _ClassVar[JoinState]
    JOIN_STATE_EXPIRED: _ClassVar[JoinState]
    JOIN_STATE_FAILED: _ClassVar[JoinState]
    JOIN_STATE_CANCELLED: _ClassVar[JoinState]
BRING_STATE_UNSPECIFIED: BringState
BRING_STATE_WAITING: BringState
BRING_STATE_COMING: BringState
BRING_STATE_ARRIVED: BringState
BRING_STATE_STAYS: BringState
PRESENCE_UNSPECIFIED: Presence
PRESENCE_HERE: Presence
PRESENCE_ONLINE: Presence
PRESENCE_ASLEEP: Presence
LEVEL_UNSPECIFIED: Level
LEVEL_LOOK_ONLY: Level
LEVEL_RUN_JOBS: Level
LEVEL_ANYTHING: Level
JOIN_USE_UNSPECIFIED: JoinUse
JOIN_USE_OPEN_FROM_HERE: JoinUse
JOIN_USE_LEND_POWER: JoinUse
JOIN_USE_SOME_APPS: JoinUse
JOIN_USE_OWN_HOUSE: JoinUse
ASK_STATE_UNSPECIFIED: AskState
ASK_STATE_WAITING: AskState
ASK_STATE_YES: AskState
ASK_STATE_NO: AskState
ASK_STATE_EXPIRED: AskState
JOIN_STATE_UNSPECIFIED: JoinState
JOIN_STATE_WAITING: JoinState
JOIN_STATE_APPROVED: JoinState
JOIN_STATE_REFUSED: JoinState
JOIN_STATE_EXPIRED: JoinState
JOIN_STATE_FAILED: JoinState
JOIN_STATE_CANCELLED: JoinState

class BringApp(_message.Message):
    __slots__ = ("app_id", "name", "state", "why", "kept_bytes")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    WHY_FIELD_NUMBER: _ClassVar[int]
    KEPT_BYTES_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    name: str
    state: BringState
    why: str
    kept_bytes: int
    def __init__(self, app_id: _Optional[str] = ..., name: _Optional[str] = ..., state: _Optional[_Union[BringState, str]] = ..., why: _Optional[str] = ..., kept_bytes: _Optional[int] = ...) -> None: ...

class PlanBringRequest(_message.Message):
    __slots__ = ()
    FROM_FIELD_NUMBER: _ClassVar[int]
    def __init__(self, **kwargs) -> None: ...

class PlanBringResponse(_message.Message):
    __slots__ = ("plan_id", "plan_digest", "from_name", "apps", "missing_keys", "blockers", "keys_along", "keys_here", "key_addresses")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    FROM_NAME_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    MISSING_KEYS_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    KEYS_ALONG_FIELD_NUMBER: _ClassVar[int]
    KEYS_HERE_FIELD_NUMBER: _ClassVar[int]
    KEY_ADDRESSES_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    plan_digest: str
    from_name: str
    apps: _containers.RepeatedCompositeFieldContainer[BringApp]
    missing_keys: _containers.RepeatedScalarFieldContainer[str]
    blockers: _containers.RepeatedScalarFieldContainer[str]
    keys_along: _containers.RepeatedScalarFieldContainer[str]
    keys_here: _containers.RepeatedScalarFieldContainer[str]
    key_addresses: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., from_name: _Optional[str] = ..., apps: _Optional[_Iterable[_Union[BringApp, _Mapping]]] = ..., missing_keys: _Optional[_Iterable[str]] = ..., blockers: _Optional[_Iterable[str]] = ..., keys_along: _Optional[_Iterable[str]] = ..., keys_here: _Optional[_Iterable[str]] = ..., key_addresses: _Optional[_Iterable[str]] = ...) -> None: ...

class StartBringRequest(_message.Message):
    __slots__ = ("plan_id", "plan_digest", "idempotency_key", "keys_file", "words")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    KEYS_FILE_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    plan_digest: str
    idempotency_key: str
    keys_file: bytes
    words: str
    def __init__(self, plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., keys_file: _Optional[bytes] = ..., words: _Optional[str] = ...) -> None: ...

class StartBringResponse(_message.Message):
    __slots__ = ("bring_id",)
    BRING_ID_FIELD_NUMBER: _ClassVar[int]
    bring_id: str
    def __init__(self, bring_id: _Optional[str] = ...) -> None: ...

class GetBringRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetBringResponse(_message.Message):
    __slots__ = ("bring_id", "from_name", "apps", "finished", "stopped", "waiting", "missing_keys", "keys_along", "keys_here")
    BRING_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    FROM_NAME_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    STOPPED_FIELD_NUMBER: _ClassVar[int]
    WAITING_FIELD_NUMBER: _ClassVar[int]
    MISSING_KEYS_FIELD_NUMBER: _ClassVar[int]
    KEYS_ALONG_FIELD_NUMBER: _ClassVar[int]
    KEYS_HERE_FIELD_NUMBER: _ClassVar[int]
    bring_id: str
    from_name: str
    apps: _containers.RepeatedCompositeFieldContainer[BringApp]
    finished: bool
    stopped: bool
    waiting: str
    missing_keys: _containers.RepeatedScalarFieldContainer[str]
    keys_along: _containers.RepeatedScalarFieldContainer[str]
    keys_here: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, bring_id: _Optional[str] = ..., from_name: _Optional[str] = ..., apps: _Optional[_Iterable[_Union[BringApp, _Mapping]]] = ..., finished: _Optional[bool] = ..., stopped: _Optional[bool] = ..., waiting: _Optional[str] = ..., missing_keys: _Optional[_Iterable[str]] = ..., keys_along: _Optional[_Iterable[str]] = ..., keys_here: _Optional[_Iterable[str]] = ..., **kwargs) -> None: ...

class StopBringRequest(_message.Message):
    __slots__ = ("bring_id",)
    BRING_ID_FIELD_NUMBER: _ClassVar[int]
    bring_id: str
    def __init__(self, bring_id: _Optional[str] = ...) -> None: ...

class StopBringResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ContinueBringRequest(_message.Message):
    __slots__ = ("bring_id",)
    BRING_ID_FIELD_NUMBER: _ClassVar[int]
    bring_id: str
    def __init__(self, bring_id: _Optional[str] = ...) -> None: ...

class ContinueBringResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class Rental(_message.Message):
    __slots__ = ("provider", "rental_id", "cost_per_hour", "cost_so_far", "switches_off_at", "still_costs_when_off")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    COST_PER_HOUR_FIELD_NUMBER: _ClassVar[int]
    COST_SO_FAR_FIELD_NUMBER: _ClassVar[int]
    SWITCHES_OFF_AT_FIELD_NUMBER: _ClassVar[int]
    STILL_COSTS_WHEN_OFF_FIELD_NUMBER: _ClassVar[int]
    provider: str
    rental_id: str
    cost_per_hour: str
    cost_so_far: str
    switches_off_at: _timestamp_pb2.Timestamp
    still_costs_when_off: bool
    def __init__(self, provider: _Optional[str] = ..., rental_id: _Optional[str] = ..., cost_per_hour: _Optional[str] = ..., cost_so_far: _Optional[str] = ..., switches_off_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., still_costs_when_off: _Optional[bool] = ...) -> None: ...

class ComputerCard(_message.Message):
    __slots__ = ("target", "name", "os", "presence", "last_heard_at", "level", "world", "rental", "group", "waiting_count", "has_house", "app_count", "can_restart", "vrooli", "limited_there")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    PRESENCE_FIELD_NUMBER: _ClassVar[int]
    LAST_HEARD_AT_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    WORLD_FIELD_NUMBER: _ClassVar[int]
    RENTAL_FIELD_NUMBER: _ClassVar[int]
    GROUP_FIELD_NUMBER: _ClassVar[int]
    WAITING_COUNT_FIELD_NUMBER: _ClassVar[int]
    HAS_HOUSE_FIELD_NUMBER: _ClassVar[int]
    APP_COUNT_FIELD_NUMBER: _ClassVar[int]
    CAN_RESTART_FIELD_NUMBER: _ClassVar[int]
    VROOLI_FIELD_NUMBER: _ClassVar[int]
    LIMITED_THERE_FIELD_NUMBER: _ClassVar[int]
    target: str
    name: str
    os: str
    presence: Presence
    last_heard_at: _timestamp_pb2.Timestamp
    level: Level
    world: _house_pb2.World
    rental: Rental
    group: str
    waiting_count: int
    has_house: bool
    app_count: int
    can_restart: bool
    vrooli: str
    limited_there: bool
    def __init__(self, target: _Optional[str] = ..., name: _Optional[str] = ..., os: _Optional[str] = ..., presence: _Optional[_Union[Presence, str]] = ..., last_heard_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., level: _Optional[_Union[Level, str]] = ..., world: _Optional[_Union[_house_pb2.World, _Mapping]] = ..., rental: _Optional[_Union[Rental, _Mapping]] = ..., group: _Optional[str] = ..., waiting_count: _Optional[int] = ..., has_house: _Optional[bool] = ..., app_count: _Optional[int] = ..., can_restart: _Optional[bool] = ..., vrooli: _Optional[str] = ..., limited_there: _Optional[bool] = ...) -> None: ...

class ListComputersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListComputersResponse(_message.Message):
    __slots__ = ("computers", "unavailable", "costs_unknown", "phones", "can_discover")
    COMPUTERS_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    COSTS_UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    PHONES_FIELD_NUMBER: _ClassVar[int]
    CAN_DISCOVER_FIELD_NUMBER: _ClassVar[int]
    computers: _containers.RepeatedCompositeFieldContainer[ComputerCard]
    unavailable: str
    costs_unknown: str
    phones: _containers.RepeatedCompositeFieldContainer[Phone]
    can_discover: bool
    def __init__(self, computers: _Optional[_Iterable[_Union[ComputerCard, _Mapping]]] = ..., unavailable: _Optional[str] = ..., costs_unknown: _Optional[str] = ..., phones: _Optional[_Iterable[_Union[Phone, _Mapping]]] = ..., can_discover: _Optional[bool] = ...) -> None: ...

class Phone(_message.Message):
    __slots__ = ("name", "last_used_at")
    NAME_FIELD_NUMBER: _ClassVar[int]
    LAST_USED_AT_FIELD_NUMBER: _ClassVar[int]
    name: str
    last_used_at: _timestamp_pb2.Timestamp
    def __init__(self, name: _Optional[str] = ..., last_used_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CreateInviteRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class JoinInvitation(_message.Message):
    __slots__ = ("control_plane_url", "controller_public_key", "release_version", "install_base_url", "profile", "limit", "scopes", "components", "target", "expires_at")
    CONTROL_PLANE_URL_FIELD_NUMBER: _ClassVar[int]
    CONTROLLER_PUBLIC_KEY_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    INSTALL_BASE_URL_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    COMPONENTS_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    control_plane_url: str
    controller_public_key: str
    release_version: str
    install_base_url: str
    profile: str
    limit: str
    scopes: _containers.RepeatedScalarFieldContainer[str]
    components: _containers.RepeatedScalarFieldContainer[str]
    target: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, control_plane_url: _Optional[str] = ..., controller_public_key: _Optional[str] = ..., release_version: _Optional[str] = ..., install_base_url: _Optional[str] = ..., profile: _Optional[str] = ..., limit: _Optional[str] = ..., scopes: _Optional[_Iterable[str]] = ..., components: _Optional[_Iterable[str]] = ..., target: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CreateInviteResponse(_message.Message):
    __slots__ = ("command", "expires_at", "windows_command", "release_version", "control_plane_url", "profile", "limit", "install_base_url", "invitation")
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    WINDOWS_COMMAND_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTROL_PLANE_URL_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    INSTALL_BASE_URL_FIELD_NUMBER: _ClassVar[int]
    INVITATION_FIELD_NUMBER: _ClassVar[int]
    command: str
    expires_at: _timestamp_pb2.Timestamp
    windows_command: str
    release_version: str
    control_plane_url: str
    profile: str
    limit: str
    install_base_url: str
    invitation: JoinInvitation
    def __init__(self, command: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., windows_command: _Optional[str] = ..., release_version: _Optional[str] = ..., control_plane_url: _Optional[str] = ..., profile: _Optional[str] = ..., limit: _Optional[str] = ..., install_base_url: _Optional[str] = ..., invitation: _Optional[_Union[JoinInvitation, _Mapping]] = ...) -> None: ...

class Knock(_message.Message):
    __slots__ = ("id", "name", "os", "words", "expires_at", "key_fingerprint")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    OS_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    KEY_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    os: str
    words: _containers.RepeatedScalarFieldContainer[str]
    expires_at: _timestamp_pb2.Timestamp
    key_fingerprint: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., os: _Optional[str] = ..., words: _Optional[_Iterable[str]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., key_fingerprint: _Optional[str] = ...) -> None: ...

class ListKnocksRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListKnocksResponse(_message.Message):
    __slots__ = ("knocks",)
    KNOCKS_FIELD_NUMBER: _ClassVar[int]
    knocks: _containers.RepeatedCompositeFieldContainer[Knock]
    def __init__(self, knocks: _Optional[_Iterable[_Union[Knock, _Mapping]]] = ...) -> None: ...

class AnswerKnockRequest(_message.Message):
    __slots__ = ("id", "yes", "level")
    ID_FIELD_NUMBER: _ClassVar[int]
    YES_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    id: str
    yes: bool
    level: Level
    def __init__(self, id: _Optional[str] = ..., yes: _Optional[bool] = ..., level: _Optional[_Union[Level, str]] = ...) -> None: ...

class AnswerKnockResponse(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class Waiting(_message.Message):
    __slots__ = ("id", "target", "sentence", "queued_at", "dropped_at", "trouble", "dropped")
    ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    QUEUED_AT_FIELD_NUMBER: _ClassVar[int]
    DROPPED_AT_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    DROPPED_FIELD_NUMBER: _ClassVar[int]
    id: str
    target: str
    sentence: str
    queued_at: _timestamp_pb2.Timestamp
    dropped_at: _timestamp_pb2.Timestamp
    trouble: str
    dropped: bool
    def __init__(self, id: _Optional[str] = ..., target: _Optional[str] = ..., sentence: _Optional[str] = ..., queued_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., dropped_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., trouble: _Optional[str] = ..., dropped: _Optional[bool] = ...) -> None: ...

class ListWaitingRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ListWaitingResponse(_message.Message):
    __slots__ = ("waiting",)
    WAITING_FIELD_NUMBER: _ClassVar[int]
    waiting: _containers.RepeatedCompositeFieldContainer[Waiting]
    def __init__(self, waiting: _Optional[_Iterable[_Union[Waiting, _Mapping]]] = ...) -> None: ...

class QueueChangeRequest(_message.Message):
    __slots__ = ("target", "wishes", "idempotency_key")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WISHES_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    wishes: _containers.RepeatedCompositeFieldContainer[_library_pb2.Wish]
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., wishes: _Optional[_Iterable[_Union[_library_pb2.Wish, _Mapping]]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class QueueChangeResponse(_message.Message):
    __slots__ = ("waiting",)
    WAITING_FIELD_NUMBER: _ClassVar[int]
    waiting: Waiting
    def __init__(self, waiting: _Optional[_Union[Waiting, _Mapping]] = ...) -> None: ...

class CancelWaitingRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class CancelWaitingResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PlanMoveRequest(_message.Message):
    __slots__ = ("app_id", "to")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    to: str
    def __init__(self, app_id: _Optional[str] = ..., to: _Optional[str] = ..., **kwargs) -> None: ...

class PlanMoveResponse(_message.Message):
    __slots__ = ("plan_id", "plan_digest", "goes_along", "missing_there", "blockers", "warnings", "keys_along")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    GOES_ALONG_FIELD_NUMBER: _ClassVar[int]
    MISSING_THERE_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    KEYS_ALONG_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    plan_digest: str
    goes_along: _containers.RepeatedScalarFieldContainer[str]
    missing_there: _containers.RepeatedScalarFieldContainer[str]
    blockers: _containers.RepeatedScalarFieldContainer[str]
    warnings: _containers.RepeatedScalarFieldContainer[str]
    keys_along: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., goes_along: _Optional[_Iterable[str]] = ..., missing_there: _Optional[_Iterable[str]] = ..., blockers: _Optional[_Iterable[str]] = ..., warnings: _Optional[_Iterable[str]] = ..., keys_along: _Optional[_Iterable[str]] = ...) -> None: ...

class StartMoveRequest(_message.Message):
    __slots__ = ("plan_id", "plan_digest", "idempotency_key")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    plan_digest: str
    idempotency_key: str
    def __init__(self, plan_id: _Optional[str] = ..., plan_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class StartMoveResponse(_message.Message):
    __slots__ = ("move_id",)
    MOVE_ID_FIELD_NUMBER: _ClassVar[int]
    move_id: str
    def __init__(self, move_id: _Optional[str] = ...) -> None: ...

class GetMoveRequest(_message.Message):
    __slots__ = ("move_id",)
    MOVE_ID_FIELD_NUMBER: _ClassVar[int]
    move_id: str
    def __init__(self, move_id: _Optional[str] = ...) -> None: ...

class GetMoveResponse(_message.Message):
    __slots__ = ("steps", "finished", "old_copy_kept", "went_back", "sentence")
    STEPS_FIELD_NUMBER: _ClassVar[int]
    FINISHED_FIELD_NUMBER: _ClassVar[int]
    OLD_COPY_KEPT_FIELD_NUMBER: _ClassVar[int]
    WENT_BACK_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    steps: _containers.RepeatedCompositeFieldContainer[_library_pb2.Step]
    finished: bool
    old_copy_kept: bool
    went_back: bool
    sentence: str
    def __init__(self, steps: _Optional[_Iterable[_Union[_library_pb2.Step, _Mapping]]] = ..., finished: _Optional[bool] = ..., old_copy_kept: _Optional[bool] = ..., went_back: _Optional[bool] = ..., sentence: _Optional[str] = ...) -> None: ...

class GiveBackRequest(_message.Message):
    __slots__ = ("target", "confirm_name")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_NAME_FIELD_NUMBER: _ClassVar[int]
    target: str
    confirm_name: str
    def __init__(self, target: _Optional[str] = ..., confirm_name: _Optional[str] = ...) -> None: ...

class GiveBackResponse(_message.Message):
    __slots__ = ("provider_confirmed", "status", "cost", "gone_at", "files")
    PROVIDER_CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    COST_FIELD_NUMBER: _ClassVar[int]
    GONE_AT_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    provider_confirmed: bool
    status: str
    cost: str
    gone_at: _timestamp_pb2.Timestamp
    files: str
    def __init__(self, provider_confirmed: _Optional[bool] = ..., status: _Optional[str] = ..., cost: _Optional[str] = ..., gone_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., files: _Optional[str] = ...) -> None: ...

class Nearby(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class ListNearbyRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListNearbyResponse(_message.Message):
    __slots__ = ("nearby",)
    NEARBY_FIELD_NUMBER: _ClassVar[int]
    nearby: _containers.RepeatedCompositeFieldContainer[Nearby]
    def __init__(self, nearby: _Optional[_Iterable[_Union[Nearby, _Mapping]]] = ...) -> None: ...

class AskToJoinRequest(_message.Message):
    __slots__ = ("nearby_id", "use")
    NEARBY_ID_FIELD_NUMBER: _ClassVar[int]
    USE_FIELD_NUMBER: _ClassVar[int]
    nearby_id: str
    use: JoinUse
    def __init__(self, nearby_id: _Optional[str] = ..., use: _Optional[_Union[JoinUse, str]] = ...) -> None: ...

class AskToJoinResponse(_message.Message):
    __slots__ = ("ask_id", "words", "expires_at")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    words: _containers.RepeatedScalarFieldContainer[str]
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, ask_id: _Optional[str] = ..., words: _Optional[_Iterable[str]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetAskRequest(_message.Message):
    __slots__ = ("ask_id",)
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    def __init__(self, ask_id: _Optional[str] = ...) -> None: ...

class GetAskResponse(_message.Message):
    __slots__ = ("state", "level")
    STATE_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    state: AskState
    level: Level
    def __init__(self, state: _Optional[_Union[AskState, str]] = ..., level: _Optional[_Union[Level, str]] = ...) -> None: ...

class ReviewJoinRequest(_message.Message):
    __slots__ = ("invitation",)
    INVITATION_FIELD_NUMBER: _ClassVar[int]
    invitation: JoinInvitation
    def __init__(self, invitation: _Optional[_Union[JoinInvitation, _Mapping]] = ...) -> None: ...

class ReviewJoinResponse(_message.Message):
    __slots__ = ("ready", "reason", "target", "release_version", "already_connected", "controller_matches", "components", "controller_fingerprint", "expires_at")
    READY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    ALREADY_CONNECTED_FIELD_NUMBER: _ClassVar[int]
    CONTROLLER_MATCHES_FIELD_NUMBER: _ClassVar[int]
    COMPONENTS_FIELD_NUMBER: _ClassVar[int]
    CONTROLLER_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ready: bool
    reason: str
    target: str
    release_version: str
    already_connected: bool
    controller_matches: bool
    components: _containers.RepeatedScalarFieldContainer[str]
    controller_fingerprint: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, ready: _Optional[bool] = ..., reason: _Optional[str] = ..., target: _Optional[str] = ..., release_version: _Optional[str] = ..., already_connected: _Optional[bool] = ..., controller_matches: _Optional[bool] = ..., components: _Optional[_Iterable[str]] = ..., controller_fingerprint: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class StartJoinRequest(_message.Message):
    __slots__ = ("invitation",)
    INVITATION_FIELD_NUMBER: _ClassVar[int]
    invitation: JoinInvitation
    def __init__(self, invitation: _Optional[_Union[JoinInvitation, _Mapping]] = ...) -> None: ...

class StartJoinResponse(_message.Message):
    __slots__ = ("join_id", "request_id", "words", "key_fingerprint", "expires_at", "controller_public_key", "state")
    JOIN_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    KEY_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CONTROLLER_PUBLIC_KEY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    join_id: str
    request_id: str
    words: _containers.RepeatedScalarFieldContainer[str]
    key_fingerprint: str
    expires_at: _timestamp_pb2.Timestamp
    controller_public_key: str
    state: JoinState
    def __init__(self, join_id: _Optional[str] = ..., request_id: _Optional[str] = ..., words: _Optional[_Iterable[str]] = ..., key_fingerprint: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., controller_public_key: _Optional[str] = ..., state: _Optional[_Union[JoinState, str]] = ...) -> None: ...

class GetJoinRequest(_message.Message):
    __slots__ = ("join_id",)
    JOIN_ID_FIELD_NUMBER: _ClassVar[int]
    join_id: str
    def __init__(self, join_id: _Optional[str] = ...) -> None: ...

class GetJoinResponse(_message.Message):
    __slots__ = ("join_id", "state", "node_id", "detail", "connected", "expires_at", "words", "key_fingerprint")
    JOIN_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    CONNECTED_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    KEY_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    join_id: str
    state: JoinState
    node_id: str
    detail: str
    connected: bool
    expires_at: _timestamp_pb2.Timestamp
    words: _containers.RepeatedScalarFieldContainer[str]
    key_fingerprint: str
    def __init__(self, join_id: _Optional[str] = ..., state: _Optional[_Union[JoinState, str]] = ..., node_id: _Optional[str] = ..., detail: _Optional[str] = ..., connected: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., words: _Optional[_Iterable[str]] = ..., key_fingerprint: _Optional[str] = ...) -> None: ...

class CancelJoinRequest(_message.Message):
    __slots__ = ("join_id",)
    JOIN_ID_FIELD_NUMBER: _ClassVar[int]
    join_id: str
    def __init__(self, join_id: _Optional[str] = ...) -> None: ...

class CancelJoinResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetLevelRequest(_message.Message):
    __slots__ = ("target", "level")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    target: str
    level: Level
    def __init__(self, target: _Optional[str] = ..., level: _Optional[_Union[Level, str]] = ...) -> None: ...

class SetLevelResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class AskForMoreRequest(_message.Message):
    __slots__ = ("target", "level")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    target: str
    level: Level
    def __init__(self, target: _Optional[str] = ..., level: _Optional[_Union[Level, str]] = ...) -> None: ...

class AskForMoreResponse(_message.Message):
    __slots__ = ("ask_id",)
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    def __init__(self, ask_id: _Optional[str] = ...) -> None: ...

class RestartComputerRequest(_message.Message):
    __slots__ = ("target", "confirm_name")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_NAME_FIELD_NUMBER: _ClassVar[int]
    target: str
    confirm_name: str
    def __init__(self, target: _Optional[str] = ..., confirm_name: _Optional[str] = ...) -> None: ...

class RestartComputerResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ForgetComputerRequest(_message.Message):
    __slots__ = ("target", "confirm_name")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_NAME_FIELD_NUMBER: _ClassVar[int]
    target: str
    confirm_name: str
    def __init__(self, target: _Optional[str] = ..., confirm_name: _Optional[str] = ...) -> None: ...

class ForgetComputerResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class PackKeysRequest(_message.Message):
    __slots__ = ("target", "keys", "words")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    KEYS_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    target: str
    keys: _containers.RepeatedScalarFieldContainer[str]
    words: str
    def __init__(self, target: _Optional[str] = ..., keys: _Optional[_Iterable[str]] = ..., words: _Optional[str] = ...) -> None: ...

class PackKeysResponse(_message.Message):
    __slots__ = ("computer", "file")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    FILE_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    file: bytes
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., file: _Optional[bytes] = ...) -> None: ...

class KeptSizesRequest(_message.Message):
    __slots__ = ("target", "app_ids")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_IDS_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, target: _Optional[str] = ..., app_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class KeptSizesResponse(_message.Message):
    __slots__ = ("computer", "bytes")
    class BytesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    bytes: _containers.ScalarMap[str, int]
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., bytes: _Optional[_Mapping[str, int]] = ...) -> None: ...

class HandOverRequest(_message.Message):
    __slots__ = ("target", "app_id", "idempotency_key", "done")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    DONE_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    idempotency_key: str
    done: bool
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., done: _Optional[bool] = ...) -> None: ...

class HandOverResponse(_message.Message):
    __slots__ = ("computer", "folder", "digest", "bytes")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    folder: str
    digest: str
    bytes: int
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., folder: _Optional[str] = ..., digest: _Optional[str] = ..., bytes: _Optional[int] = ...) -> None: ...

class TakeInRequest(_message.Message):
    __slots__ = ("target", "app_id", "folder", "digest", "idempotency_key")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    FOLDER_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    folder: str
    digest: str
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ..., folder: _Optional[str] = ..., digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class TakeInResponse(_message.Message):
    __slots__ = ("computer",)
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...
