import datetime

from compute_manager.v1.rental import rental_pb2 as _rental_pb2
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

class TaskState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TASK_STATE_UNSPECIFIED: _ClassVar[TaskState]
    TASK_STATE_NEEDS_COMPUTER: _ClassVar[TaskState]
    TASK_STATE_WAITING_FOR_COMPUTER: _ClassVar[TaskState]
    TASK_STATE_PLANNED: _ClassVar[TaskState]
    TASK_STATE_RUNNING: _ClassVar[TaskState]
    TASK_STATE_DONE: _ClassVar[TaskState]
    TASK_STATE_FAILED: _ClassVar[TaskState]
    TASK_STATE_STOPPED: _ClassVar[TaskState]
    TASK_STATE_WAITING_FOR_ANSWER: _ClassVar[TaskState]
    TASK_STATE_ALWAYS_ON: _ClassVar[TaskState]

class NeedBasis(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NEED_BASIS_UNSPECIFIED: _ClassVar[NeedBasis]
    NEED_BASIS_GUESS: _ClassVar[NeedBasis]
    NEED_BASIS_TYPED: _ClassVar[NeedBasis]
    NEED_BASIS_LAST_RUNS: _ClassVar[NeedBasis]
    NEED_BASIS_MODEL_SIZE: _ClassVar[NeedBasis]
    NEED_BASIS_MEASURED: _ClassVar[NeedBasis]

class RepeatRule(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REPEAT_RULE_UNSPECIFIED: _ClassVar[RepeatRule]
    REPEAT_RULE_DAILY: _ClassVar[RepeatRule]
    REPEAT_RULE_WEEKDAYS: _ClassVar[RepeatRule]
    REPEAT_RULE_WEEKLY: _ClassVar[RepeatRule]
TASK_STATE_UNSPECIFIED: TaskState
TASK_STATE_NEEDS_COMPUTER: TaskState
TASK_STATE_WAITING_FOR_COMPUTER: TaskState
TASK_STATE_PLANNED: TaskState
TASK_STATE_RUNNING: TaskState
TASK_STATE_DONE: TaskState
TASK_STATE_FAILED: TaskState
TASK_STATE_STOPPED: TaskState
TASK_STATE_WAITING_FOR_ANSWER: TaskState
TASK_STATE_ALWAYS_ON: TaskState
NEED_BASIS_UNSPECIFIED: NeedBasis
NEED_BASIS_GUESS: NeedBasis
NEED_BASIS_TYPED: NeedBasis
NEED_BASIS_LAST_RUNS: NeedBasis
NEED_BASIS_MODEL_SIZE: NeedBasis
NEED_BASIS_MEASURED: NeedBasis
REPEAT_RULE_UNSPECIFIED: RepeatRule
REPEAT_RULE_DAILY: RepeatRule
REPEAT_RULE_WEEKDAYS: RepeatRule
REPEAT_RULE_WEEKLY: RepeatRule

class Who(_message.Message):
    __slots__ = ("kind", "id", "name")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    name: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class Need(_message.Message):
    __slots__ = ("cores", "memory_bytes", "gpu_memory_bytes", "expected", "basis", "runs")
    CORES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    cores: float
    memory_bytes: int
    gpu_memory_bytes: int
    expected: _duration_pb2.Duration
    basis: NeedBasis
    runs: int
    def __init__(self, cores: _Optional[float] = ..., memory_bytes: _Optional[int] = ..., gpu_memory_bytes: _Optional[int] = ..., expected: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., basis: _Optional[_Union[NeedBasis, str]] = ..., runs: _Optional[int] = ...) -> None: ...

class When(_message.Message):
    __slots__ = ("now", "quiet", "at")
    NOW_FIELD_NUMBER: _ClassVar[int]
    QUIET_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    now: bool
    quiet: bool
    at: _timestamp_pb2.Timestamp
    def __init__(self, now: _Optional[bool] = ..., quiet: _Optional[bool] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Repeat(_message.Message):
    __slots__ = ("rule", "time_zone", "skipped")
    RULE_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    rule: RepeatRule
    time_zone: str
    skipped: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    def __init__(self, rule: _Optional[_Union[RepeatRule, str]] = ..., time_zone: _Optional[str] = ..., skipped: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ...) -> None: ...

class Command(_message.Message):
    __slots__ = ("argv", "dir")
    ARGV_FIELD_NUMBER: _ClassVar[int]
    DIR_FIELD_NUMBER: _ClassVar[int]
    argv: _containers.RepeatedScalarFieldContainer[str]
    dir: str
    def __init__(self, argv: _Optional[_Iterable[str]] = ..., dir: _Optional[str] = ...) -> None: ...

class Files(_message.Message):
    __slots__ = ("send_path", "return_path", "send_bytes", "state", "place", "copy_goes_at")
    SEND_PATH_FIELD_NUMBER: _ClassVar[int]
    RETURN_PATH_FIELD_NUMBER: _ClassVar[int]
    SEND_BYTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PLACE_FIELD_NUMBER: _ClassVar[int]
    COPY_GOES_AT_FIELD_NUMBER: _ClassVar[int]
    send_path: str
    return_path: str
    send_bytes: int
    state: str
    place: str
    copy_goes_at: _timestamp_pb2.Timestamp
    def __init__(self, send_path: _Optional[str] = ..., return_path: _Optional[str] = ..., send_bytes: _Optional[int] = ..., state: _Optional[str] = ..., place: _Optional[str] = ..., copy_goes_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class TaskSpec(_message.Message):
    __slots__ = ("title", "kind_id", "inputs", "command", "need", "when", "repeat", "always_on", "files", "time_limit")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    NEED_FIELD_NUMBER: _ClassVar[int]
    WHEN_FIELD_NUMBER: _ClassVar[int]
    REPEAT_FIELD_NUMBER: _ClassVar[int]
    ALWAYS_ON_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    TIME_LIMIT_FIELD_NUMBER: _ClassVar[int]
    title: str
    kind_id: str
    inputs: _containers.ScalarMap[str, str]
    command: Command
    need: Need
    when: When
    repeat: Repeat
    always_on: bool
    files: Files
    time_limit: _duration_pb2.Duration
    def __init__(self, title: _Optional[str] = ..., kind_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, str]] = ..., command: _Optional[_Union[Command, _Mapping]] = ..., need: _Optional[_Union[Need, _Mapping]] = ..., when: _Optional[_Union[When, _Mapping]] = ..., repeat: _Optional[_Union[Repeat, _Mapping]] = ..., always_on: _Optional[bool] = ..., files: _Optional[_Union[Files, _Mapping]] = ..., time_limit: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ...) -> None: ...

class Failure(_message.Message):
    __slots__ = ("kind", "detail", "exit_code", "peak_bytes", "saved")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    EXIT_CODE_FIELD_NUMBER: _ClassVar[int]
    PEAK_BYTES_FIELD_NUMBER: _ClassVar[int]
    SAVED_FIELD_NUMBER: _ClassVar[int]
    kind: str
    detail: str
    exit_code: int
    peak_bytes: int
    saved: str
    def __init__(self, kind: _Optional[str] = ..., detail: _Optional[str] = ..., exit_code: _Optional[int] = ..., peak_bytes: _Optional[int] = ..., saved: _Optional[str] = ...) -> None: ...

class Task(_message.Message):
    __slots__ = ("id", "spec", "who", "computer_id", "computer_name", "state", "hold", "hold_detail", "observed_at", "stale", "starts_at", "started_at", "ends_at", "finished_at", "progress", "time_left", "failure", "owner_app", "owner_url", "operation_id", "next_rounds", "past_runs", "measured", "created_at", "suggested", "done_on_computer_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    SPEC_FIELD_NUMBER: _ClassVar[int]
    WHO_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_NAME_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    HOLD_FIELD_NUMBER: _ClassVar[int]
    HOLD_DETAIL_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    STARTS_AT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    TIME_LEFT_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    OWNER_APP_FIELD_NUMBER: _ClassVar[int]
    OWNER_URL_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    NEXT_ROUNDS_FIELD_NUMBER: _ClassVar[int]
    PAST_RUNS_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_FIELD_NUMBER: _ClassVar[int]
    DONE_ON_COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    spec: TaskSpec
    who: Who
    computer_id: str
    computer_name: str
    state: TaskState
    hold: str
    hold_detail: str
    observed_at: _timestamp_pb2.Timestamp
    stale: bool
    starts_at: _timestamp_pb2.Timestamp
    started_at: _timestamp_pb2.Timestamp
    ends_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    progress: float
    time_left: _duration_pb2.Duration
    failure: Failure
    owner_app: str
    owner_url: str
    operation_id: str
    next_rounds: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    past_runs: int
    measured: Need
    created_at: _timestamp_pb2.Timestamp
    suggested: Need
    done_on_computer_id: str
    def __init__(self, id: _Optional[str] = ..., spec: _Optional[_Union[TaskSpec, _Mapping]] = ..., who: _Optional[_Union[Who, _Mapping]] = ..., computer_id: _Optional[str] = ..., computer_name: _Optional[str] = ..., state: _Optional[_Union[TaskState, str]] = ..., hold: _Optional[str] = ..., hold_detail: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., stale: _Optional[bool] = ..., starts_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., progress: _Optional[float] = ..., time_left: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., failure: _Optional[_Union[Failure, _Mapping]] = ..., owner_app: _Optional[str] = ..., owner_url: _Optional[str] = ..., operation_id: _Optional[str] = ..., next_rounds: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ..., past_runs: _Optional[int] = ..., measured: _Optional[_Union[Need, _Mapping]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., suggested: _Optional[_Union[Need, _Mapping]] = ..., done_on_computer_id: _Optional[str] = ...) -> None: ...

class TaskKind(_message.Message):
    __slots__ = ("id", "name", "icon", "need", "takes", "gives", "always_on", "inputs", "install", "typed")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ICON_FIELD_NUMBER: _ClassVar[int]
    NEED_FIELD_NUMBER: _ClassVar[int]
    TAKES_FIELD_NUMBER: _ClassVar[int]
    GIVES_FIELD_NUMBER: _ClassVar[int]
    ALWAYS_ON_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    INSTALL_FIELD_NUMBER: _ClassVar[int]
    TYPED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    icon: str
    need: Need
    takes: str
    gives: str
    always_on: bool
    inputs: _containers.RepeatedCompositeFieldContainer[KindInput]
    install: str
    typed: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., icon: _Optional[str] = ..., need: _Optional[_Union[Need, _Mapping]] = ..., takes: _Optional[str] = ..., gives: _Optional[str] = ..., always_on: _Optional[bool] = ..., inputs: _Optional[_Iterable[_Union[KindInput, _Mapping]]] = ..., install: _Optional[str] = ..., typed: _Optional[bool] = ...) -> None: ...

class KindInput(_message.Message):
    __slots__ = ("id", "label", "type", "choices", "required", "default_value")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_VALUE_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    type: str
    choices: _containers.RepeatedCompositeFieldContainer[KindChoice]
    required: bool
    default_value: str
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., type: _Optional[str] = ..., choices: _Optional[_Iterable[_Union[KindChoice, _Mapping]]] = ..., required: _Optional[bool] = ..., default_value: _Optional[str] = ...) -> None: ...

class KindChoice(_message.Message):
    __slots__ = ("id", "name", "need")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    NEED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    need: Need
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., need: _Optional[_Union[Need, _Mapping]] = ...) -> None: ...

class Shortage(_message.Message):
    __slots__ = ("kind", "needs", "has", "at", "detail")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NEEDS_FIELD_NUMBER: _ClassVar[int]
    HAS_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    needs: float
    has: float
    at: _timestamp_pb2.Timestamp
    detail: str
    def __init__(self, kind: _Optional[str] = ..., needs: _Optional[float] = ..., has: _Optional[float] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., detail: _Optional[str] = ...) -> None: ...

class Placement(_message.Message):
    __slots__ = ("id", "computer_name", "offer", "fits", "short", "starts_at", "ends_at", "about", "at_most", "cheapest", "soonest", "suggested", "rental_change")
    ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_NAME_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    FITS_FIELD_NUMBER: _ClassVar[int]
    SHORT_FIELD_NUMBER: _ClassVar[int]
    STARTS_AT_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    ABOUT_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    CHEAPEST_FIELD_NUMBER: _ClassVar[int]
    SOONEST_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_FIELD_NUMBER: _ClassVar[int]
    RENTAL_CHANGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    computer_name: str
    offer: _rental_pb2.Offer
    fits: bool
    short: _containers.RepeatedCompositeFieldContainer[Shortage]
    starts_at: _timestamp_pb2.Timestamp
    ends_at: _timestamp_pb2.Timestamp
    about: _money_pb2.Money
    at_most: _money_pb2.Money
    cheapest: bool
    soonest: bool
    suggested: bool
    rental_change: _rental_pb2.Change
    def __init__(self, id: _Optional[str] = ..., computer_name: _Optional[str] = ..., offer: _Optional[_Union[_rental_pb2.Offer, _Mapping]] = ..., fits: _Optional[bool] = ..., short: _Optional[_Iterable[_Union[Shortage, _Mapping]]] = ..., starts_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., about: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., cheapest: _Optional[bool] = ..., soonest: _Optional[bool] = ..., suggested: _Optional[bool] = ..., rental_change: _Optional[_Union[_rental_pb2.Change, _Mapping]] = ...) -> None: ...

class ListTasksRequest(_message.Message):
    __slots__ = ("to", "computer_id")
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    to: _timestamp_pb2.Timestamp
    computer_id: str
    def __init__(self, to: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., computer_id: _Optional[str] = ..., **kwargs) -> None: ...

class ListTasksResponse(_message.Message):
    __slots__ = ("tasks", "unread_computer_ids", "observed_at", "unread_apps", "read_computer_ids")
    TASKS_FIELD_NUMBER: _ClassVar[int]
    UNREAD_COMPUTER_IDS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    UNREAD_APPS_FIELD_NUMBER: _ClassVar[int]
    READ_COMPUTER_IDS_FIELD_NUMBER: _ClassVar[int]
    tasks: _containers.RepeatedCompositeFieldContainer[Task]
    unread_computer_ids: _containers.RepeatedScalarFieldContainer[str]
    observed_at: _timestamp_pb2.Timestamp
    unread_apps: _containers.RepeatedScalarFieldContainer[str]
    read_computer_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, tasks: _Optional[_Iterable[_Union[Task, _Mapping]]] = ..., unread_computer_ids: _Optional[_Iterable[str]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., unread_apps: _Optional[_Iterable[str]] = ..., read_computer_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GetTaskRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: Task
    def __init__(self, task: _Optional[_Union[Task, _Mapping]] = ...) -> None: ...

class ListKindsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListKindsResponse(_message.Message):
    __slots__ = ("kinds",)
    KINDS_FIELD_NUMBER: _ClassVar[int]
    kinds: _containers.RepeatedCompositeFieldContainer[TaskKind]
    def __init__(self, kinds: _Optional[_Iterable[_Union[TaskKind, _Mapping]]] = ...) -> None: ...

class EstimateRequest(_message.Message):
    __slots__ = ("kind_id", "inputs", "command")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    KIND_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    kind_id: str
    inputs: _containers.ScalarMap[str, str]
    command: Command
    def __init__(self, kind_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, str]] = ..., command: _Optional[_Union[Command, _Mapping]] = ...) -> None: ...

class EstimateResponse(_message.Message):
    __slots__ = ("need",)
    NEED_FIELD_NUMBER: _ClassVar[int]
    need: Need
    def __init__(self, need: _Optional[_Union[Need, _Mapping]] = ...) -> None: ...

class FindPlacesRequest(_message.Message):
    __slots__ = ("spec", "task_id", "include_offers", "leaving_computer_id")
    SPEC_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_OFFERS_FIELD_NUMBER: _ClassVar[int]
    LEAVING_COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    spec: TaskSpec
    task_id: str
    include_offers: bool
    leaving_computer_id: str
    def __init__(self, spec: _Optional[_Union[TaskSpec, _Mapping]] = ..., task_id: _Optional[str] = ..., include_offers: _Optional[bool] = ..., leaving_computer_id: _Optional[str] = ...) -> None: ...

class FindPlacesResponse(_message.Message):
    __slots__ = ("placements",)
    PLACEMENTS_FIELD_NUMBER: _ClassVar[int]
    placements: _containers.RepeatedCompositeFieldContainer[Placement]
    def __init__(self, placements: _Optional[_Iterable[_Union[Placement, _Mapping]]] = ...) -> None: ...

class PlanTaskRequest(_message.Message):
    __slots__ = ("idempotency_key", "spec", "computer_id", "rental_digest")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    SPEC_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    RENTAL_DIGEST_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    spec: TaskSpec
    computer_id: str
    rental_digest: str
    def __init__(self, idempotency_key: _Optional[str] = ..., spec: _Optional[_Union[TaskSpec, _Mapping]] = ..., computer_id: _Optional[str] = ..., rental_digest: _Optional[str] = ...) -> None: ...

class PlanTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: Task
    def __init__(self, task: _Optional[_Union[Task, _Mapping]] = ...) -> None: ...

class UpdateTaskRequest(_message.Message):
    __slots__ = ("id", "idempotency_key", "reschedule", "move", "start_now", "stop", "cancel", "skip_next", "stop_repeating", "restore_round", "keep_going", "retry", "rental_digest")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    RESCHEDULE_FIELD_NUMBER: _ClassVar[int]
    MOVE_FIELD_NUMBER: _ClassVar[int]
    START_NOW_FIELD_NUMBER: _ClassVar[int]
    STOP_FIELD_NUMBER: _ClassVar[int]
    CANCEL_FIELD_NUMBER: _ClassVar[int]
    SKIP_NEXT_FIELD_NUMBER: _ClassVar[int]
    STOP_REPEATING_FIELD_NUMBER: _ClassVar[int]
    RESTORE_ROUND_FIELD_NUMBER: _ClassVar[int]
    KEEP_GOING_FIELD_NUMBER: _ClassVar[int]
    RETRY_FIELD_NUMBER: _ClassVar[int]
    RENTAL_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    idempotency_key: str
    reschedule: When
    move: MoveTo
    start_now: bool
    stop: bool
    cancel: bool
    skip_next: bool
    stop_repeating: bool
    restore_round: _timestamp_pb2.Timestamp
    keep_going: _duration_pb2.Duration
    retry: bool
    rental_digest: str
    def __init__(self, id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., reschedule: _Optional[_Union[When, _Mapping]] = ..., move: _Optional[_Union[MoveTo, _Mapping]] = ..., start_now: _Optional[bool] = ..., stop: _Optional[bool] = ..., cancel: _Optional[bool] = ..., skip_next: _Optional[bool] = ..., stop_repeating: _Optional[bool] = ..., restore_round: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., keep_going: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., retry: _Optional[bool] = ..., rental_digest: _Optional[str] = ...) -> None: ...

class MoveTo(_message.Message):
    __slots__ = ("computer_id", "when", "need")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    WHEN_FIELD_NUMBER: _ClassVar[int]
    NEED_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    when: When
    need: Need
    def __init__(self, computer_id: _Optional[str] = ..., when: _Optional[_Union[When, _Mapping]] = ..., need: _Optional[_Union[Need, _Mapping]] = ...) -> None: ...

class FindRentalChangeRequest(_message.Message):
    __slots__ = ("task_id", "keep_going", "reschedule", "restore_round", "start_now", "go_on")
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    KEEP_GOING_FIELD_NUMBER: _ClassVar[int]
    RESCHEDULE_FIELD_NUMBER: _ClassVar[int]
    RESTORE_ROUND_FIELD_NUMBER: _ClassVar[int]
    START_NOW_FIELD_NUMBER: _ClassVar[int]
    GO_ON_FIELD_NUMBER: _ClassVar[int]
    task_id: str
    keep_going: _duration_pb2.Duration
    reschedule: When
    restore_round: _timestamp_pb2.Timestamp
    start_now: bool
    go_on: bool
    def __init__(self, task_id: _Optional[str] = ..., keep_going: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., reschedule: _Optional[_Union[When, _Mapping]] = ..., restore_round: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., start_now: _Optional[bool] = ..., go_on: _Optional[bool] = ...) -> None: ...

class FindRentalChangeResponse(_message.Message):
    __slots__ = ("rental_change",)
    RENTAL_CHANGE_FIELD_NUMBER: _ClassVar[int]
    rental_change: _rental_pb2.Change
    def __init__(self, rental_change: _Optional[_Union[_rental_pb2.Change, _Mapping]] = ...) -> None: ...

class UpdateTaskResponse(_message.Message):
    __slots__ = ("task",)
    TASK_FIELD_NUMBER: _ClassVar[int]
    task: Task
    def __init__(self, task: _Optional[_Union[Task, _Mapping]] = ...) -> None: ...

class StartTrialRequest(_message.Message):
    __slots__ = ("idempotency_key", "spec", "computer_id")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    SPEC_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    spec: TaskSpec
    computer_id: str
    def __init__(self, idempotency_key: _Optional[str] = ..., spec: _Optional[_Union[TaskSpec, _Mapping]] = ..., computer_id: _Optional[str] = ...) -> None: ...

class StartTrialResponse(_message.Message):
    __slots__ = ("trial",)
    TRIAL_FIELD_NUMBER: _ClassVar[int]
    trial: Trial
    def __init__(self, trial: _Optional[_Union[Trial, _Mapping]] = ...) -> None: ...

class GetTrialRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetTrialResponse(_message.Message):
    __slots__ = ("trial",)
    TRIAL_FIELD_NUMBER: _ClassVar[int]
    trial: Trial
    def __init__(self, trial: _Optional[_Union[Trial, _Mapping]] = ...) -> None: ...

class Trial(_message.Message):
    __slots__ = ("id", "state", "ends_at", "measured", "failure")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    MEASURED_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    ends_at: _timestamp_pb2.Timestamp
    measured: Need
    failure: Failure
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., measured: _Optional[_Union[Need, _Mapping]] = ..., failure: _Optional[_Union[Failure, _Mapping]] = ...) -> None: ...

class RestTasksRequest(_message.Message):
    __slots__ = ("computer_id",)
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    def __init__(self, computer_id: _Optional[str] = ...) -> None: ...

class RestTasksResponse(_message.Message):
    __slots__ = ("resting", "ending", "starts_over", "staying")
    RESTING_FIELD_NUMBER: _ClassVar[int]
    ENDING_FIELD_NUMBER: _ClassVar[int]
    STARTS_OVER_FIELD_NUMBER: _ClassVar[int]
    STAYING_FIELD_NUMBER: _ClassVar[int]
    resting: bool
    ending: _containers.RepeatedCompositeFieldContainer[RestingTask]
    starts_over: _containers.RepeatedCompositeFieldContainer[RestingTask]
    staying: _containers.RepeatedCompositeFieldContainer[RestingTask]
    def __init__(self, resting: _Optional[bool] = ..., ending: _Optional[_Iterable[_Union[RestingTask, _Mapping]]] = ..., starts_over: _Optional[_Iterable[_Union[RestingTask, _Mapping]]] = ..., staying: _Optional[_Iterable[_Union[RestingTask, _Mapping]]] = ...) -> None: ...

class RestingTask(_message.Message):
    __slots__ = ("id", "title")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ...) -> None: ...
