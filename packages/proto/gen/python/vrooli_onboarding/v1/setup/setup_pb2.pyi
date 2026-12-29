import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SetupStanding(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SETUP_STANDING_UNSPECIFIED: _ClassVar[SetupStanding]
    SETUP_STANDING_NEW: _ClassVar[SetupStanding]
    SETUP_STANDING_SET_UP: _ClassVar[SetupStanding]
    SETUP_STANDING_INTERRUPTED: _ClassVar[SetupStanding]

class LeavingExecutionOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LEAVING_EXECUTION_OUTCOME_UNSPECIFIED: _ClassVar[LeavingExecutionOutcome]
    LEAVING_EXECUTION_OUTCOME_REMOVED: _ClassVar[LeavingExecutionOutcome]
    LEAVING_EXECUTION_OUTCOME_PARTIAL: _ClassVar[LeavingExecutionOutcome]
    LEAVING_EXECUTION_OUTCOME_BLOCKED: _ClassVar[LeavingExecutionOutcome]
SETUP_STANDING_UNSPECIFIED: SetupStanding
SETUP_STANDING_NEW: SetupStanding
SETUP_STANDING_SET_UP: SetupStanding
SETUP_STANDING_INTERRUPTED: SetupStanding
LEAVING_EXECUTION_OUTCOME_UNSPECIFIED: LeavingExecutionOutcome
LEAVING_EXECUTION_OUTCOME_REMOVED: LeavingExecutionOutcome
LEAVING_EXECUTION_OUTCOME_PARTIAL: LeavingExecutionOutcome
LEAVING_EXECUTION_OUTCOME_BLOCKED: LeavingExecutionOutcome

class Finding(_message.Message):
    __slots__ = ("id", "label", "detail", "known")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    KNOWN_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    detail: str
    known: bool
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., detail: _Optional[str] = ..., known: _Optional[bool] = ...) -> None: ...

class Helper(_message.Message):
    __slots__ = ("id", "name", "signed_in", "cost", "missing", "mend_url", "costs_extra")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SIGNED_IN_FIELD_NUMBER: _ClassVar[int]
    COST_FIELD_NUMBER: _ClassVar[int]
    MISSING_FIELD_NUMBER: _ClassVar[int]
    MEND_URL_FIELD_NUMBER: _ClassVar[int]
    COSTS_EXTRA_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    signed_in: bool
    cost: str
    missing: str
    mend_url: str
    costs_extra: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., signed_in: _Optional[bool] = ..., cost: _Optional[str] = ..., missing: _Optional[str] = ..., mend_url: _Optional[str] = ..., costs_extra: _Optional[bool] = ...) -> None: ...

class Choice(_message.Message):
    __slots__ = ("value", "label", "detail", "available")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    value: str
    label: str
    detail: str
    available: bool
    def __init__(self, value: _Optional[str] = ..., label: _Optional[str] = ..., detail: _Optional[str] = ..., available: _Optional[bool] = ...) -> None: ...

class Rule(_message.Message):
    __slots__ = ("id", "question", "value", "label", "choices", "href", "first_day")
    ID_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    HREF_FIELD_NUMBER: _ClassVar[int]
    FIRST_DAY_FIELD_NUMBER: _ClassVar[int]
    id: str
    question: str
    value: str
    label: str
    choices: _containers.RepeatedCompositeFieldContainer[Choice]
    href: str
    first_day: bool
    def __init__(self, id: _Optional[str] = ..., question: _Optional[str] = ..., value: _Optional[str] = ..., label: _Optional[str] = ..., choices: _Optional[_Iterable[_Union[Choice, _Mapping]]] = ..., href: _Optional[str] = ..., first_day: _Optional[bool] = ...) -> None: ...

class Piece(_message.Message):
    __slots__ = ("text", "rule_id")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    RULE_ID_FIELD_NUMBER: _ClassVar[int]
    text: str
    rule_id: str
    def __init__(self, text: _Optional[str] = ..., rule_id: _Optional[str] = ...) -> None: ...

class GetSetupRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetSetupResponse(_message.Message):
    __slots__ = ("computer", "revision", "standing", "paragraph", "rules", "findings", "helpers", "more_rules", "site")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    STANDING_FIELD_NUMBER: _ClassVar[int]
    PARAGRAPH_FIELD_NUMBER: _ClassVar[int]
    RULES_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    HELPERS_FIELD_NUMBER: _ClassVar[int]
    MORE_RULES_FIELD_NUMBER: _ClassVar[int]
    SITE_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    revision: str
    standing: SetupStanding
    paragraph: _containers.RepeatedCompositeFieldContainer[Piece]
    rules: _containers.RepeatedCompositeFieldContainer[Rule]
    findings: _containers.RepeatedCompositeFieldContainer[Finding]
    helpers: _containers.RepeatedCompositeFieldContainer[Helper]
    more_rules: _containers.RepeatedCompositeFieldContainer[Rule]
    site: _library_pb2.SiteStatus
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., revision: _Optional[str] = ..., standing: _Optional[_Union[SetupStanding, str]] = ..., paragraph: _Optional[_Iterable[_Union[Piece, _Mapping]]] = ..., rules: _Optional[_Iterable[_Union[Rule, _Mapping]]] = ..., findings: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ..., helpers: _Optional[_Iterable[_Union[Helper, _Mapping]]] = ..., more_rules: _Optional[_Iterable[_Union[Rule, _Mapping]]] = ..., site: _Optional[_Union[_library_pb2.SiteStatus, _Mapping]] = ...) -> None: ...

class Want(_message.Message):
    __slots__ = ("id", "sentence", "app_id", "app_name", "room", "needs_to_stay_on", "available", "why_not", "eligibility", "download_bytes")
    ID_FIELD_NUMBER: _ClassVar[int]
    SENTENCE_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    APP_NAME_FIELD_NUMBER: _ClassVar[int]
    ROOM_FIELD_NUMBER: _ClassVar[int]
    NEEDS_TO_STAY_ON_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    WHY_NOT_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    DOWNLOAD_BYTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    sentence: str
    app_id: str
    app_name: str
    room: _library_pb2.Room
    needs_to_stay_on: bool
    available: bool
    why_not: str
    eligibility: _library_pb2.Eligibility
    download_bytes: int
    def __init__(self, id: _Optional[str] = ..., sentence: _Optional[str] = ..., app_id: _Optional[str] = ..., app_name: _Optional[str] = ..., room: _Optional[_Union[_library_pb2.Room, _Mapping]] = ..., needs_to_stay_on: _Optional[bool] = ..., available: _Optional[bool] = ..., why_not: _Optional[str] = ..., eligibility: _Optional[_Union[_library_pb2.Eligibility, _Mapping]] = ..., download_bytes: _Optional[int] = ...) -> None: ...

class ListWantsRequest(_message.Message):
    __slots__ = ("target", "refresh")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    REFRESH_FIELD_NUMBER: _ClassVar[int]
    target: str
    refresh: bool
    def __init__(self, target: _Optional[str] = ..., refresh: _Optional[bool] = ...) -> None: ...

class ListWantsResponse(_message.Message):
    __slots__ = ("wants", "computer", "site")
    WANTS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    SITE_FIELD_NUMBER: _ClassVar[int]
    wants: _containers.RepeatedCompositeFieldContainer[Want]
    computer: _library_pb2.Computer
    site: _library_pb2.SiteStatus
    def __init__(self, wants: _Optional[_Iterable[_Union[Want, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., site: _Optional[_Union[_library_pb2.SiteStatus, _Mapping]] = ...) -> None: ...

class AppChoice(_message.Message):
    __slots__ = ("app_id", "mode")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    mode: _library_pb2.Mode
    def __init__(self, app_id: _Optional[str] = ..., mode: _Optional[_Union[_library_pb2.Mode, str]] = ...) -> None: ...

class Setup(_message.Message):
    __slots__ = ("apps", "rules", "wants")
    class RulesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    APPS_FIELD_NUMBER: _ClassVar[int]
    RULES_FIELD_NUMBER: _ClassVar[int]
    WANTS_FIELD_NUMBER: _ClassVar[int]
    apps: _containers.RepeatedCompositeFieldContainer[AppChoice]
    rules: _containers.ScalarMap[str, str]
    wants: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, apps: _Optional[_Iterable[_Union[AppChoice, _Mapping]]] = ..., rules: _Optional[_Mapping[str, str]] = ..., wants: _Optional[_Iterable[str]] = ...) -> None: ...

class PlanSetupRequest(_message.Message):
    __slots__ = ("target", "setup")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SETUP_FIELD_NUMBER: _ClassVar[int]
    target: str
    setup: Setup
    def __init__(self, target: _Optional[str] = ..., setup: _Optional[_Union[Setup, _Mapping]] = ...) -> None: ...

class ExportSetupRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class ExportSetupResponse(_message.Message):
    __slots__ = ("computer", "setup")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    SETUP_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    setup: Setup
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., setup: _Optional[_Union[Setup, _Mapping]] = ...) -> None: ...

class GetRecoveryRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetRecoveryResponse(_message.Message):
    __slots__ = ("computer", "available", "destination", "last_copy_at", "practiced_at", "practice_running", "trouble", "manage_href")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    LAST_COPY_AT_FIELD_NUMBER: _ClassVar[int]
    PRACTICED_AT_FIELD_NUMBER: _ClassVar[int]
    PRACTICE_RUNNING_FIELD_NUMBER: _ClassVar[int]
    TROUBLE_FIELD_NUMBER: _ClassVar[int]
    MANAGE_HREF_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    available: bool
    destination: str
    last_copy_at: _timestamp_pb2.Timestamp
    practiced_at: _timestamp_pb2.Timestamp
    practice_running: bool
    trouble: str
    manage_href: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., available: _Optional[bool] = ..., destination: _Optional[str] = ..., last_copy_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., practiced_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., practice_running: _Optional[bool] = ..., trouble: _Optional[str] = ..., manage_href: _Optional[str] = ...) -> None: ...

class StartPracticeRestoreRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class StartPracticeRestoreResponse(_message.Message):
    __slots__ = ("started", "computer")
    STARTED_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    started: bool
    computer: _library_pb2.Computer
    def __init__(self, started: _Optional[bool] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class MakeRecoverySheetRequest(_message.Message):
    __slots__ = ("target", "words")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    target: str
    words: str
    def __init__(self, target: _Optional[str] = ..., words: _Optional[str] = ...) -> None: ...

class MakeRecoverySheetResponse(_message.Message):
    __slots__ = ("computer", "file", "file_name", "key_count", "made_at")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    FILE_FIELD_NUMBER: _ClassVar[int]
    FILE_NAME_FIELD_NUMBER: _ClassVar[int]
    KEY_COUNT_FIELD_NUMBER: _ClassVar[int]
    MADE_AT_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    file: bytes
    file_name: str
    key_count: int
    made_at: _timestamp_pb2.Timestamp
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., file: _Optional[bytes] = ..., file_name: _Optional[str] = ..., key_count: _Optional[int] = ..., made_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class LeavingItem(_message.Message):
    __slots__ = ("label", "detail", "bytes")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    label: str
    detail: str
    bytes: int
    def __init__(self, label: _Optional[str] = ..., detail: _Optional[str] = ..., bytes: _Optional[int] = ...) -> None: ...

class GetLeavingRequest(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: str
    def __init__(self, target: _Optional[str] = ...) -> None: ...

class GetLeavingResponse(_message.Message):
    __slots__ = ("computer", "goes", "put_back", "stays", "cannot_undo", "command", "desktop_only", "blocked", "retained", "unsupported", "recovery", "reinstall", "reclaimable_bytes", "retained_bytes", "hostname", "scope", "resume")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    GOES_FIELD_NUMBER: _ClassVar[int]
    PUT_BACK_FIELD_NUMBER: _ClassVar[int]
    STAYS_FIELD_NUMBER: _ClassVar[int]
    CANNOT_UNDO_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_ONLY_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    RESUME_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    goes: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    put_back: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    stays: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    cannot_undo: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    command: str
    desktop_only: bool
    blocked: str
    retained: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    unsupported: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    retained_bytes: int
    hostname: str
    scope: str
    resume: LeavingResume
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., goes: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., put_back: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., stays: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., cannot_undo: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., command: _Optional[str] = ..., desktop_only: _Optional[bool] = ..., blocked: _Optional[str] = ..., retained: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., unsupported: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., hostname: _Optional[str] = ..., scope: _Optional[str] = ..., resume: _Optional[_Union[LeavingResume, _Mapping]] = ...) -> None: ...

class LeavingResume(_message.Message):
    __slots__ = ("plan_id", "review_version", "plan_hash", "hostname", "scope", "keep_data", "partial", "retryable", "goes", "removed", "remaining", "not_checked", "retained", "recovery", "reinstall", "reclaimable_bytes", "retained_bytes", "note")
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    GOES_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    NOT_CHECKED_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    plan_id: str
    review_version: str
    plan_hash: str
    hostname: str
    scope: str
    keep_data: bool
    partial: bool
    retryable: bool
    goes: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    removed: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    remaining: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    not_checked: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    retained: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    retained_bytes: int
    note: str
    def __init__(self, plan_id: _Optional[str] = ..., review_version: _Optional[str] = ..., plan_hash: _Optional[str] = ..., hostname: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ..., partial: _Optional[bool] = ..., retryable: _Optional[bool] = ..., goes: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., removed: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., remaining: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., not_checked: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., retained: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., note: _Optional[str] = ...) -> None: ...

class PlanLeavingRequest(_message.Message):
    __slots__ = ("target", "scope", "keep_data")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    target: str
    scope: str
    keep_data: bool
    def __init__(self, target: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ...) -> None: ...

class PlanLeavingResponse(_message.Message):
    __slots__ = ("computer", "plan_id", "plan_hash", "review_version", "hostname", "scope", "keep_data", "goes", "put_back", "stays", "cannot_undo", "unsupported", "recovery", "reinstall", "reclaimable_bytes", "retained_bytes", "apply_command", "verify_command", "desktop_only", "blocked")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    GOES_FIELD_NUMBER: _ClassVar[int]
    PUT_BACK_FIELD_NUMBER: _ClassVar[int]
    STAYS_FIELD_NUMBER: _ClassVar[int]
    CANNOT_UNDO_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    APPLY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    VERIFY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_ONLY_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan_id: str
    plan_hash: str
    review_version: str
    hostname: str
    scope: str
    keep_data: bool
    goes: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    put_back: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    stays: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    cannot_undo: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    unsupported: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    retained_bytes: int
    apply_command: str
    verify_command: str
    desktop_only: bool
    blocked: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan_id: _Optional[str] = ..., plan_hash: _Optional[str] = ..., review_version: _Optional[str] = ..., hostname: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ..., goes: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., put_back: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., stays: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., cannot_undo: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., unsupported: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., apply_command: _Optional[str] = ..., verify_command: _Optional[str] = ..., desktop_only: _Optional[bool] = ..., blocked: _Optional[str] = ...) -> None: ...

class ConfirmLeavingRequest(_message.Message):
    __slots__ = ("target", "plan_id", "review_version", "confirm_name", "keep_data")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_NAME_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    target: str
    plan_id: str
    review_version: str
    confirm_name: str
    keep_data: bool
    def __init__(self, target: _Optional[str] = ..., plan_id: _Optional[str] = ..., review_version: _Optional[str] = ..., confirm_name: _Optional[str] = ..., keep_data: _Optional[bool] = ...) -> None: ...

class ConfirmLeavingResponse(_message.Message):
    __slots__ = ("computer", "plan_id", "plan_hash", "review_version", "recheck", "apply_command", "verify_command", "goes", "stays", "unsupported", "recovery", "reinstall", "reclaimable_bytes")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    RECHECK_FIELD_NUMBER: _ClassVar[int]
    APPLY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    VERIFY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    GOES_FIELD_NUMBER: _ClassVar[int]
    STAYS_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan_id: str
    plan_hash: str
    review_version: str
    recheck: str
    apply_command: str
    verify_command: str
    goes: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    stays: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    unsupported: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan_id: _Optional[str] = ..., plan_hash: _Optional[str] = ..., review_version: _Optional[str] = ..., recheck: _Optional[str] = ..., apply_command: _Optional[str] = ..., verify_command: _Optional[str] = ..., goes: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., stays: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., unsupported: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ...) -> None: ...

class ExecuteLeavingRequest(_message.Message):
    __slots__ = ("target", "plan_id", "review_version", "confirm_name", "keep_data", "scope", "approve_irreversible")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    CONFIRM_NAME_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    APPROVE_IRREVERSIBLE_FIELD_NUMBER: _ClassVar[int]
    target: str
    plan_id: str
    review_version: str
    confirm_name: str
    keep_data: bool
    scope: str
    approve_irreversible: bool
    def __init__(self, target: _Optional[str] = ..., plan_id: _Optional[str] = ..., review_version: _Optional[str] = ..., confirm_name: _Optional[str] = ..., keep_data: _Optional[bool] = ..., scope: _Optional[str] = ..., approve_irreversible: _Optional[bool] = ...) -> None: ...

class ExecuteLeavingResponse(_message.Message):
    __slots__ = ("computer", "plan_id", "plan_hash", "review_version", "hostname", "scope", "keep_data", "complete", "retryable", "outcome", "message", "removed", "remaining", "not_checked", "retained", "stays", "unsupported", "recovery", "reinstall", "reclaimable_bytes", "retained_bytes", "apply_command", "verify_command", "desktop_only", "blocked")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    NOT_CHECKED_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    STAYS_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    APPLY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    VERIFY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    DESKTOP_ONLY_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan_id: str
    plan_hash: str
    review_version: str
    hostname: str
    scope: str
    keep_data: bool
    complete: bool
    retryable: bool
    outcome: LeavingExecutionOutcome
    message: str
    removed: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    remaining: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    not_checked: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    retained: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    stays: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    unsupported: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    retained_bytes: int
    apply_command: str
    verify_command: str
    desktop_only: bool
    blocked: str
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan_id: _Optional[str] = ..., plan_hash: _Optional[str] = ..., review_version: _Optional[str] = ..., hostname: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ..., complete: _Optional[bool] = ..., retryable: _Optional[bool] = ..., outcome: _Optional[_Union[LeavingExecutionOutcome, str]] = ..., message: _Optional[str] = ..., removed: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., remaining: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., not_checked: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., retained: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., stays: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., unsupported: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ..., apply_command: _Optional[str] = ..., verify_command: _Optional[str] = ..., desktop_only: _Optional[bool] = ..., blocked: _Optional[str] = ...) -> None: ...

class VerifyLeavingRequest(_message.Message):
    __slots__ = ("target", "plan_id", "review_version", "scope", "keep_data")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    target: str
    plan_id: str
    review_version: str
    scope: str
    keep_data: bool
    def __init__(self, target: _Optional[str] = ..., plan_id: _Optional[str] = ..., review_version: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ...) -> None: ...

class VerifyLeavingResponse(_message.Message):
    __slots__ = ("computer", "plan_id", "plan_hash", "review_version", "hostname", "scope", "keep_data", "complete", "retryable", "message", "removed", "remaining", "not_checked", "retained", "unsupported", "recovery", "reinstall", "reclaimable_bytes", "retained_bytes")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    PLAN_ID_FIELD_NUMBER: _ClassVar[int]
    PLAN_HASH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_VERSION_FIELD_NUMBER: _ClassVar[int]
    HOSTNAME_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    KEEP_DATA_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    NOT_CHECKED_FIELD_NUMBER: _ClassVar[int]
    RETAINED_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    REINSTALL_FIELD_NUMBER: _ClassVar[int]
    RECLAIMABLE_BYTES_FIELD_NUMBER: _ClassVar[int]
    RETAINED_BYTES_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    plan_id: str
    plan_hash: str
    review_version: str
    hostname: str
    scope: str
    keep_data: bool
    complete: bool
    retryable: bool
    message: str
    removed: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    remaining: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    not_checked: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    retained: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    unsupported: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    recovery: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reinstall: _containers.RepeatedCompositeFieldContainer[LeavingItem]
    reclaimable_bytes: int
    retained_bytes: int
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ..., plan_id: _Optional[str] = ..., plan_hash: _Optional[str] = ..., review_version: _Optional[str] = ..., hostname: _Optional[str] = ..., scope: _Optional[str] = ..., keep_data: _Optional[bool] = ..., complete: _Optional[bool] = ..., retryable: _Optional[bool] = ..., message: _Optional[str] = ..., removed: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., remaining: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., not_checked: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., retained: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., unsupported: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., recovery: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reinstall: _Optional[_Iterable[_Union[LeavingItem, _Mapping]]] = ..., reclaimable_bytes: _Optional[int] = ..., retained_bytes: _Optional[int] = ...) -> None: ...
