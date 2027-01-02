import datetime

from compute_manager.v1.shared import money_pb2 as _money_pb2
from google.protobuf import duration_pb2 as _duration_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Tenure(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TENURE_UNSPECIFIED: _ClassVar[Tenure]
    TENURE_OWNED: _ClassVar[Tenure]
    TENURE_UNTIL: _ClassVar[Tenure]
    TENURE_KEPT: _ClassVar[Tenure]
    TENURE_FOUND: _ClassVar[Tenure]

class ComputerState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    COMPUTER_STATE_UNSPECIFIED: _ClassVar[ComputerState]
    COMPUTER_STATE_ON: _ClassVar[ComputerState]
    COMPUTER_STATE_PLANNED: _ClassVar[ComputerState]
    COMPUTER_STATE_STARTING: _ClassVar[ComputerState]
    COMPUTER_STATE_NEVER_STARTED: _ClassVar[ComputerState]
    COMPUTER_STATE_NOT_ANSWERING: _ClassVar[ComputerState]
    COMPUTER_STATE_LEAVING: _ClassVar[ComputerState]
    COMPUTER_STATE_ENDING: _ClassVar[ComputerState]
    COMPUTER_STATE_STILL_CHARGING: _ClassVar[ComputerState]
    COMPUTER_STATE_PARKING: _ClassVar[ComputerState]
    COMPUTER_STATE_PARKED: _ClassVar[ComputerState]
    COMPUTER_STATE_RETURNING: _ClassVar[ComputerState]
    COMPUTER_STATE_ENDED: _ClassVar[ComputerState]
TENURE_UNSPECIFIED: Tenure
TENURE_OWNED: Tenure
TENURE_UNTIL: Tenure
TENURE_KEPT: Tenure
TENURE_FOUND: Tenure
COMPUTER_STATE_UNSPECIFIED: ComputerState
COMPUTER_STATE_ON: ComputerState
COMPUTER_STATE_PLANNED: ComputerState
COMPUTER_STATE_STARTING: ComputerState
COMPUTER_STATE_NEVER_STARTED: ComputerState
COMPUTER_STATE_NOT_ANSWERING: ComputerState
COMPUTER_STATE_LEAVING: ComputerState
COMPUTER_STATE_ENDING: ComputerState
COMPUTER_STATE_STILL_CHARGING: ComputerState
COMPUTER_STATE_PARKING: ComputerState
COMPUTER_STATE_PARKED: ComputerState
COMPUTER_STATE_RETURNING: ComputerState
COMPUTER_STATE_ENDED: ComputerState

class Hardware(_message.Message):
    __slots__ = ("os", "arch", "cores", "memory_bytes", "gpu_name", "gpu_memory_bytes", "disk_bytes", "picture")
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    CORES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_NAME_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    DISK_BYTES_FIELD_NUMBER: _ClassVar[int]
    PICTURE_FIELD_NUMBER: _ClassVar[int]
    os: str
    arch: str
    cores: float
    memory_bytes: int
    gpu_name: str
    gpu_memory_bytes: int
    disk_bytes: int
    picture: str
    def __init__(self, os: _Optional[str] = ..., arch: _Optional[str] = ..., cores: _Optional[float] = ..., memory_bytes: _Optional[int] = ..., gpu_name: _Optional[str] = ..., gpu_memory_bytes: _Optional[int] = ..., disk_bytes: _Optional[int] = ..., picture: _Optional[str] = ...) -> None: ...

class Reading(_message.Message):
    __slots__ = ("at", "cpu_percent", "memory_used_bytes", "gpu_memory_used_bytes", "disk_used_bytes")
    AT_FIELD_NUMBER: _ClassVar[int]
    CPU_PERCENT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    DISK_USED_BYTES_FIELD_NUMBER: _ClassVar[int]
    at: _timestamp_pb2.Timestamp
    cpu_percent: float
    memory_used_bytes: int
    gpu_memory_used_bytes: int
    disk_used_bytes: int
    def __init__(self, at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cpu_percent: _Optional[float] = ..., memory_used_bytes: _Optional[int] = ..., gpu_memory_used_bytes: _Optional[int] = ..., disk_used_bytes: _Optional[int] = ...) -> None: ...

class Price(_message.Message):
    __slots__ = ("hourly", "monthly", "billing_unit", "tax_basis", "observed_at")
    HOURLY_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    BILLING_UNIT_FIELD_NUMBER: _ClassVar[int]
    TAX_BASIS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    hourly: _money_pb2.Money
    monthly: _money_pb2.Money
    billing_unit: _duration_pb2.Duration
    tax_basis: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, hourly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., billing_unit: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., tax_basis: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RentalTerms(_message.Message):
    __slots__ = ("rental_id", "provider_id", "provider_name", "region", "payer", "price", "starts_at", "started_at", "ends_at", "latest_end_at", "ends_when_tasks_finish", "so_far", "at_most", "month_so_far", "next_bill_at", "provider_url", "watched", "deployment_name", "files")
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    PAYER_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    STARTS_AT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    LATEST_END_AT_FIELD_NUMBER: _ClassVar[int]
    ENDS_WHEN_TASKS_FINISH_FIELD_NUMBER: _ClassVar[int]
    SO_FAR_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    MONTH_SO_FAR_FIELD_NUMBER: _ClassVar[int]
    NEXT_BILL_AT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_URL_FIELD_NUMBER: _ClassVar[int]
    WATCHED_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_NAME_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    rental_id: str
    provider_id: str
    provider_name: str
    region: str
    payer: _money_pb2.Payer
    price: Price
    starts_at: _timestamp_pb2.Timestamp
    started_at: _timestamp_pb2.Timestamp
    ends_at: _timestamp_pb2.Timestamp
    latest_end_at: _timestamp_pb2.Timestamp
    ends_when_tasks_finish: bool
    so_far: _money_pb2.Money
    at_most: _money_pb2.Money
    month_so_far: _money_pb2.Money
    next_bill_at: _timestamp_pb2.Timestamp
    provider_url: str
    watched: bool
    deployment_name: str
    files: FilesPlan
    def __init__(self, rental_id: _Optional[str] = ..., provider_id: _Optional[str] = ..., provider_name: _Optional[str] = ..., region: _Optional[str] = ..., payer: _Optional[_Union[_money_pb2.Payer, str]] = ..., price: _Optional[_Union[Price, _Mapping]] = ..., starts_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., latest_end_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_when_tasks_finish: _Optional[bool] = ..., so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., month_so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., next_bill_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., provider_url: _Optional[str] = ..., watched: _Optional[bool] = ..., deployment_name: _Optional[str] = ..., files: _Optional[_Union[FilesPlan, _Mapping]] = ...) -> None: ...

class FilesPlan(_message.Message):
    __slots__ = ("what", "folders", "left_out", "place", "kept_for", "bytes", "measured_at", "takes", "starts_at", "risk", "risk_detail", "enough_until", "while_off")
    WHAT_FIELD_NUMBER: _ClassVar[int]
    FOLDERS_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    PLACE_FIELD_NUMBER: _ClassVar[int]
    KEPT_FOR_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    MEASURED_AT_FIELD_NUMBER: _ClassVar[int]
    TAKES_FIELD_NUMBER: _ClassVar[int]
    STARTS_AT_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    RISK_DETAIL_FIELD_NUMBER: _ClassVar[int]
    ENOUGH_UNTIL_FIELD_NUMBER: _ClassVar[int]
    WHILE_OFF_FIELD_NUMBER: _ClassVar[int]
    what: str
    folders: _containers.RepeatedScalarFieldContainer[str]
    left_out: _containers.RepeatedScalarFieldContainer[str]
    place: str
    kept_for: _duration_pb2.Duration
    bytes: int
    measured_at: _timestamp_pb2.Timestamp
    takes: _duration_pb2.Duration
    starts_at: _timestamp_pb2.Timestamp
    risk: str
    risk_detail: str
    enough_until: _timestamp_pb2.Timestamp
    while_off: FilesWhileOff
    def __init__(self, what: _Optional[str] = ..., folders: _Optional[_Iterable[str]] = ..., left_out: _Optional[_Iterable[str]] = ..., place: _Optional[str] = ..., kept_for: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., bytes: _Optional[int] = ..., measured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., takes: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., starts_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., risk: _Optional[str] = ..., risk_detail: _Optional[str] = ..., enough_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., while_off: _Optional[_Union[FilesWhileOff, _Mapping]] = ...) -> None: ...

class FilesWhileOff(_message.Message):
    __slots__ = ("where", "place", "per_day", "reason")
    WHERE_FIELD_NUMBER: _ClassVar[int]
    PLACE_FIELD_NUMBER: _ClassVar[int]
    PER_DAY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    where: str
    place: str
    per_day: _money_pb2.Money
    reason: str
    def __init__(self, where: _Optional[str] = ..., place: _Optional[str] = ..., per_day: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., reason: _Optional[str] = ...) -> None: ...

class StillCharging(_message.Message):
    __slots__ = ("since", "last_try_at", "next_try_at", "tries", "reason", "remaining", "reason_code")
    SINCE_FIELD_NUMBER: _ClassVar[int]
    LAST_TRY_AT_FIELD_NUMBER: _ClassVar[int]
    NEXT_TRY_AT_FIELD_NUMBER: _ClassVar[int]
    TRIES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REMAINING_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    since: _timestamp_pb2.Timestamp
    last_try_at: _timestamp_pb2.Timestamp
    next_try_at: _timestamp_pb2.Timestamp
    tries: int
    reason: str
    remaining: _containers.RepeatedScalarFieldContainer[str]
    reason_code: str
    def __init__(self, since: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_try_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., next_try_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., tries: _Optional[int] = ..., reason: _Optional[str] = ..., remaining: _Optional[_Iterable[str]] = ..., reason_code: _Optional[str] = ...) -> None: ...

class Leaving(_message.Message):
    __slots__ = ("how", "waits_for", "about_at")
    HOW_FIELD_NUMBER: _ClassVar[int]
    WAITS_FOR_FIELD_NUMBER: _ClassVar[int]
    ABOUT_AT_FIELD_NUMBER: _ClassVar[int]
    how: str
    waits_for: _containers.RepeatedScalarFieldContainer[str]
    about_at: _timestamp_pb2.Timestamp
    def __init__(self, how: _Optional[str] = ..., waits_for: _Optional[_Iterable[str]] = ..., about_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class TaskSlice(_message.Message):
    __slots__ = ("id", "title", "state", "starts_at", "ends_at", "always_on", "repeat", "progress", "who_kind", "who_name")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    STARTS_AT_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    ALWAYS_ON_FIELD_NUMBER: _ClassVar[int]
    REPEAT_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    WHO_KIND_FIELD_NUMBER: _ClassVar[int]
    WHO_NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    state: str
    starts_at: _timestamp_pb2.Timestamp
    ends_at: _timestamp_pb2.Timestamp
    always_on: bool
    repeat: str
    progress: float
    who_kind: str
    who_name: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., state: _Optional[str] = ..., starts_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., always_on: _Optional[bool] = ..., repeat: _Optional[str] = ..., progress: _Optional[float] = ..., who_kind: _Optional[str] = ..., who_name: _Optional[str] = ...) -> None: ...

class Preferences(_message.Message):
    __slots__ = ("never_suggest", "never_run_tasks", "agents_allowed")
    NEVER_SUGGEST_FIELD_NUMBER: _ClassVar[int]
    NEVER_RUN_TASKS_FIELD_NUMBER: _ClassVar[int]
    AGENTS_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    never_suggest: bool
    never_run_tasks: bool
    agents_allowed: bool
    def __init__(self, never_suggest: _Optional[bool] = ..., never_run_tasks: _Optional[bool] = ..., agents_allowed: _Optional[bool] = ...) -> None: ...

class Computer(_message.Message):
    __slots__ = ("id", "name", "tenure", "state", "hardware", "this_computer", "node_id", "enrollment_generation", "grant_level", "last_seen_at", "reading", "rental", "still_charging", "leaving", "tasks", "tasks_known", "idle_days", "preferences", "has_system_monitor", "is_watcher", "screen_device_id", "screen_url", "system_monitor_url", "setup", "looks_like", "own_limit", "moved_to_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TENURE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_FIELD_NUMBER: _ClassVar[int]
    THIS_COMPUTER_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ENROLLMENT_GENERATION_FIELD_NUMBER: _ClassVar[int]
    GRANT_LEVEL_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    READING_FIELD_NUMBER: _ClassVar[int]
    RENTAL_FIELD_NUMBER: _ClassVar[int]
    STILL_CHARGING_FIELD_NUMBER: _ClassVar[int]
    LEAVING_FIELD_NUMBER: _ClassVar[int]
    TASKS_FIELD_NUMBER: _ClassVar[int]
    TASKS_KNOWN_FIELD_NUMBER: _ClassVar[int]
    IDLE_DAYS_FIELD_NUMBER: _ClassVar[int]
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    HAS_SYSTEM_MONITOR_FIELD_NUMBER: _ClassVar[int]
    IS_WATCHER_FIELD_NUMBER: _ClassVar[int]
    SCREEN_DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    SCREEN_URL_FIELD_NUMBER: _ClassVar[int]
    SYSTEM_MONITOR_URL_FIELD_NUMBER: _ClassVar[int]
    SETUP_FIELD_NUMBER: _ClassVar[int]
    LOOKS_LIKE_FIELD_NUMBER: _ClassVar[int]
    OWN_LIMIT_FIELD_NUMBER: _ClassVar[int]
    MOVED_TO_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    tenure: Tenure
    state: ComputerState
    hardware: Hardware
    this_computer: bool
    node_id: str
    enrollment_generation: int
    grant_level: str
    last_seen_at: _timestamp_pb2.Timestamp
    reading: Reading
    rental: RentalTerms
    still_charging: StillCharging
    leaving: Leaving
    tasks: _containers.RepeatedCompositeFieldContainer[TaskSlice]
    tasks_known: bool
    idle_days: int
    preferences: Preferences
    has_system_monitor: bool
    is_watcher: bool
    screen_device_id: str
    screen_url: str
    system_monitor_url: str
    setup: Setup
    looks_like: LooksLike
    own_limit: str
    moved_to_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., tenure: _Optional[_Union[Tenure, str]] = ..., state: _Optional[_Union[ComputerState, str]] = ..., hardware: _Optional[_Union[Hardware, _Mapping]] = ..., this_computer: _Optional[bool] = ..., node_id: _Optional[str] = ..., enrollment_generation: _Optional[int] = ..., grant_level: _Optional[str] = ..., last_seen_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., reading: _Optional[_Union[Reading, _Mapping]] = ..., rental: _Optional[_Union[RentalTerms, _Mapping]] = ..., still_charging: _Optional[_Union[StillCharging, _Mapping]] = ..., leaving: _Optional[_Union[Leaving, _Mapping]] = ..., tasks: _Optional[_Iterable[_Union[TaskSlice, _Mapping]]] = ..., tasks_known: _Optional[bool] = ..., idle_days: _Optional[int] = ..., preferences: _Optional[_Union[Preferences, _Mapping]] = ..., has_system_monitor: _Optional[bool] = ..., is_watcher: _Optional[bool] = ..., screen_device_id: _Optional[str] = ..., screen_url: _Optional[str] = ..., system_monitor_url: _Optional[str] = ..., setup: _Optional[_Union[Setup, _Mapping]] = ..., looks_like: _Optional[_Union[LooksLike, _Mapping]] = ..., own_limit: _Optional[str] = ..., moved_to_id: _Optional[str] = ...) -> None: ...

class LooksLike(_message.Message):
    __slots__ = ("computer_id", "name", "last_seen_at")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    name: str
    last_seen_at: _timestamp_pb2.Timestamp
    def __init__(self, computer_id: _Optional[str] = ..., name: _Optional[str] = ..., last_seen_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Setup(_message.Message):
    __slots__ = ("what", "state", "reason", "started_at", "open_url")
    WHAT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    OPEN_URL_FIELD_NUMBER: _ClassVar[int]
    what: str
    state: str
    reason: str
    started_at: _timestamp_pb2.Timestamp
    open_url: str
    def __init__(self, what: _Optional[str] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., open_url: _Optional[str] = ...) -> None: ...

class SourceProblem(_message.Message):
    __slots__ = ("source", "reason", "last_good_at")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    LAST_GOOD_AT_FIELD_NUMBER: _ClassVar[int]
    source: str
    reason: str
    last_good_at: _timestamp_pb2.Timestamp
    def __init__(self, source: _Optional[str] = ..., reason: _Optional[str] = ..., last_good_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListComputersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListComputersResponse(_message.Message):
    __slots__ = ("computers", "problems", "month_so_far", "ended_count", "observed_at", "join_url")
    COMPUTERS_FIELD_NUMBER: _ClassVar[int]
    PROBLEMS_FIELD_NUMBER: _ClassVar[int]
    MONTH_SO_FAR_FIELD_NUMBER: _ClassVar[int]
    ENDED_COUNT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    JOIN_URL_FIELD_NUMBER: _ClassVar[int]
    computers: _containers.RepeatedCompositeFieldContainer[Computer]
    problems: _containers.RepeatedCompositeFieldContainer[SourceProblem]
    month_so_far: _money_pb2.Money
    ended_count: int
    observed_at: _timestamp_pb2.Timestamp
    join_url: str
    def __init__(self, computers: _Optional[_Iterable[_Union[Computer, _Mapping]]] = ..., problems: _Optional[_Iterable[_Union[SourceProblem, _Mapping]]] = ..., month_so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., ended_count: _Optional[int] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., join_url: _Optional[str] = ...) -> None: ...

class GetComputerRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetComputerResponse(_message.Message):
    __slots__ = ("computer", "history", "problems")
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    HISTORY_FIELD_NUMBER: _ClassVar[int]
    PROBLEMS_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    history: _containers.RepeatedCompositeFieldContainer[Reading]
    problems: _containers.RepeatedCompositeFieldContainer[SourceProblem]
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ..., history: _Optional[_Iterable[_Union[Reading, _Mapping]]] = ..., problems: _Optional[_Iterable[_Union[SourceProblem, _Mapping]]] = ...) -> None: ...

class UpdateComputerRequest(_message.Message):
    __slots__ = ("id", "name", "never_suggest", "never_run_tasks", "agents_allowed", "remove_after_tasks")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    NEVER_SUGGEST_FIELD_NUMBER: _ClassVar[int]
    NEVER_RUN_TASKS_FIELD_NUMBER: _ClassVar[int]
    AGENTS_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    REMOVE_AFTER_TASKS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    never_suggest: bool
    never_run_tasks: bool
    agents_allowed: bool
    remove_after_tasks: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., never_suggest: _Optional[bool] = ..., never_run_tasks: _Optional[bool] = ..., agents_allowed: _Optional[bool] = ..., remove_after_tasks: _Optional[bool] = ...) -> None: ...

class UpdateComputerResponse(_message.Message):
    __slots__ = ("computer",)
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ...) -> None: ...

class RemoveComputerRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class RemoveComputerResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetUpComputerRequest(_message.Message):
    __slots__ = ("id", "what")
    ID_FIELD_NUMBER: _ClassVar[int]
    WHAT_FIELD_NUMBER: _ClassVar[int]
    id: str
    what: str
    def __init__(self, id: _Optional[str] = ..., what: _Optional[str] = ...) -> None: ...

class SetUpComputerResponse(_message.Message):
    __slots__ = ("computer",)
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    computer: Computer
    def __init__(self, computer: _Optional[_Union[Computer, _Mapping]] = ...) -> None: ...
