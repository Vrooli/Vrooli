import datetime

from compute_manager.v1.computers import computers_pb2 as _computers_pb2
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

class Stock(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STOCK_UNSPECIFIED: _ClassVar[Stock]
    STOCK_UNKNOWN: _ClassVar[Stock]
    STOCK_AVAILABLE: _ClassVar[Stock]
    STOCK_SOLD_OUT: _ClassVar[Stock]

class Gate(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    GATE_UNSPECIFIED: _ClassVar[Gate]
    GATE_NOT_CONNECTED: _ClassVar[Gate]
    GATE_LOOK_ONLY: _ClassVar[Gate]
    GATE_KEY_REFUSED: _ClassVar[Gate]
    GATE_NO_LIMIT_SET: _ClassVar[Gate]
    GATE_OVER_LIMIT: _ClassVar[Gate]
    GATE_NO_CREDIT: _ClassVar[Gate]
    GATE_AGENT_MUST_ASK: _ClassVar[Gate]
    GATE_SOLD_OUT: _ClassVar[Gate]
    GATE_CANNOT: _ClassVar[Gate]

class OperationState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    OPERATION_STATE_UNSPECIFIED: _ClassVar[OperationState]
    OPERATION_STATE_HELD: _ClassVar[OperationState]
    OPERATION_STATE_WAITING_FOR_ANSWER: _ClassVar[OperationState]
    OPERATION_STATE_WORKING: _ClassVar[OperationState]
    OPERATION_STATE_DONE: _ClassVar[OperationState]
    OPERATION_STATE_REFUSED: _ClassVar[OperationState]
    OPERATION_STATE_RETRYING: _ClassVar[OperationState]
    OPERATION_STATE_CANCELLED: _ClassVar[OperationState]

class SpendCostState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SPEND_COST_STATE_UNSPECIFIED: _ClassVar[SpendCostState]
    SPEND_COST_STATE_OPEN: _ClassVar[SpendCostState]
    SPEND_COST_STATE_FINAL: _ClassVar[SpendCostState]
    SPEND_COST_STATE_UNUSED: _ClassVar[SpendCostState]
STOCK_UNSPECIFIED: Stock
STOCK_UNKNOWN: Stock
STOCK_AVAILABLE: Stock
STOCK_SOLD_OUT: Stock
GATE_UNSPECIFIED: Gate
GATE_NOT_CONNECTED: Gate
GATE_LOOK_ONLY: Gate
GATE_KEY_REFUSED: Gate
GATE_NO_LIMIT_SET: Gate
GATE_OVER_LIMIT: Gate
GATE_NO_CREDIT: Gate
GATE_AGENT_MUST_ASK: Gate
GATE_SOLD_OUT: Gate
GATE_CANNOT: Gate
OPERATION_STATE_UNSPECIFIED: OperationState
OPERATION_STATE_HELD: OperationState
OPERATION_STATE_WAITING_FOR_ANSWER: OperationState
OPERATION_STATE_WORKING: OperationState
OPERATION_STATE_DONE: OperationState
OPERATION_STATE_REFUSED: OperationState
OPERATION_STATE_RETRYING: OperationState
OPERATION_STATE_CANCELLED: OperationState
SPEND_COST_STATE_UNSPECIFIED: SpendCostState
SPEND_COST_STATE_OPEN: SpendCostState
SPEND_COST_STATE_FINAL: SpendCostState
SPEND_COST_STATE_UNUSED: SpendCostState

class Need(_message.Message):
    __slots__ = ("cores", "memory_bytes", "gpu_memory_bytes", "disk_bytes")
    CORES_FIELD_NUMBER: _ClassVar[int]
    MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    GPU_MEMORY_BYTES_FIELD_NUMBER: _ClassVar[int]
    DISK_BYTES_FIELD_NUMBER: _ClassVar[int]
    cores: float
    memory_bytes: int
    gpu_memory_bytes: int
    disk_bytes: int
    def __init__(self, cores: _Optional[float] = ..., memory_bytes: _Optional[int] = ..., gpu_memory_bytes: _Optional[int] = ..., disk_bytes: _Optional[int] = ...) -> None: ...

class Offer(_message.Message):
    __slots__ = ("id", "provider_id", "provider_name", "region", "region_name", "size", "name", "hardware", "price", "stock", "stock_checked_at", "gate", "about", "at_most", "usually_ready_in")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    REGION_NAME_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    STOCK_FIELD_NUMBER: _ClassVar[int]
    STOCK_CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    GATE_FIELD_NUMBER: _ClassVar[int]
    ABOUT_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    USUALLY_READY_IN_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider_id: str
    provider_name: str
    region: str
    region_name: str
    size: str
    name: str
    hardware: _computers_pb2.Hardware
    price: _computers_pb2.Price
    stock: Stock
    stock_checked_at: _timestamp_pb2.Timestamp
    gate: Gate
    about: _money_pb2.Money
    at_most: _money_pb2.Money
    usually_ready_in: _duration_pb2.Duration
    def __init__(self, id: _Optional[str] = ..., provider_id: _Optional[str] = ..., provider_name: _Optional[str] = ..., region: _Optional[str] = ..., region_name: _Optional[str] = ..., size: _Optional[str] = ..., name: _Optional[str] = ..., hardware: _Optional[_Union[_computers_pb2.Hardware, _Mapping]] = ..., price: _Optional[_Union[_computers_pb2.Price, _Mapping]] = ..., stock: _Optional[_Union[Stock, str]] = ..., stock_checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., gate: _Optional[_Union[Gate, str]] = ..., about: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., usually_ready_in: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ...) -> None: ...

class ListOffersRequest(_message.Message):
    __slots__ = ("need", "duration", "keep", "include_unconnected", "for_tasks", "start_at")
    NEED_FIELD_NUMBER: _ClassVar[int]
    DURATION_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_UNCONNECTED_FIELD_NUMBER: _ClassVar[int]
    FOR_TASKS_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    need: Need
    duration: _duration_pb2.Duration
    keep: bool
    include_unconnected: bool
    for_tasks: ForTasks
    start_at: _timestamp_pb2.Timestamp
    def __init__(self, need: _Optional[_Union[Need, _Mapping]] = ..., duration: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., keep: _Optional[bool] = ..., include_unconnected: _Optional[bool] = ..., for_tasks: _Optional[_Union[ForTasks, _Mapping]] = ..., start_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListOffersResponse(_message.Message):
    __slots__ = ("offers", "prices_checked_at", "problems")
    OFFERS_FIELD_NUMBER: _ClassVar[int]
    PRICES_CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    PROBLEMS_FIELD_NUMBER: _ClassVar[int]
    offers: _containers.RepeatedCompositeFieldContainer[Offer]
    prices_checked_at: _timestamp_pb2.Timestamp
    problems: _containers.RepeatedCompositeFieldContainer[_computers_pb2.SourceProblem]
    def __init__(self, offers: _Optional[_Iterable[_Union[Offer, _Mapping]]] = ..., prices_checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., problems: _Optional[_Iterable[_Union[_computers_pb2.SourceProblem, _Mapping]]] = ...) -> None: ...

class Rent(_message.Message):
    __slots__ = ("offer_id", "name", "duration", "for_tasks", "keep", "start_at", "rounds", "copy_files")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DURATION_FIELD_NUMBER: _ClassVar[int]
    FOR_TASKS_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    ROUNDS_FIELD_NUMBER: _ClassVar[int]
    COPY_FILES_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    name: str
    duration: _duration_pb2.Duration
    for_tasks: ForTasks
    keep: bool
    start_at: _timestamp_pb2.Timestamp
    rounds: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    copy_files: bool
    def __init__(self, offer_id: _Optional[str] = ..., name: _Optional[str] = ..., duration: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., for_tasks: _Optional[_Union[ForTasks, _Mapping]] = ..., keep: _Optional[bool] = ..., start_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., rounds: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ..., copy_files: _Optional[bool] = ...) -> None: ...

class ForTasks(_message.Message):
    __slots__ = ("task_ids", "expected", "at_most", "repeats")
    TASK_IDS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    REPEATS_FIELD_NUMBER: _ClassVar[int]
    task_ids: _containers.RepeatedScalarFieldContainer[str]
    expected: _duration_pb2.Duration
    at_most: _duration_pb2.Duration
    repeats: bool
    def __init__(self, task_ids: _Optional[_Iterable[str]] = ..., expected: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., at_most: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., repeats: _Optional[bool] = ...) -> None: ...

class ChangeEnd(_message.Message):
    __slots__ = ("ends_at", "copy_files")
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    COPY_FILES_FIELD_NUMBER: _ClassVar[int]
    ends_at: _timestamp_pb2.Timestamp
    copy_files: bool
    def __init__(self, ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., copy_files: _Optional[bool] = ...) -> None: ...

class Keep(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class EndNow(_message.Message):
    __slots__ = ("copy_files",)
    COPY_FILES_FIELD_NUMBER: _ClassVar[int]
    copy_files: bool
    def __init__(self, copy_files: _Optional[bool] = ...) -> None: ...

class EndAfterTasks(_message.Message):
    __slots__ = ("park", "copy_files")
    PARK_FIELD_NUMBER: _ClassVar[int]
    COPY_FILES_FIELD_NUMBER: _ClassVar[int]
    park: bool
    copy_files: bool
    def __init__(self, park: _Optional[bool] = ..., copy_files: _Optional[bool] = ...) -> None: ...

class Stay(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class Park(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class BringBack(_message.Message):
    __slots__ = ("duration", "keep")
    DURATION_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    duration: _duration_pb2.Duration
    keep: bool
    def __init__(self, duration: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., keep: _Optional[bool] = ...) -> None: ...

class MoveToSmaller(_message.Message):
    __slots__ = ("offer_id", "start_at")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    start_at: _timestamp_pb2.Timestamp
    def __init__(self, offer_id: _Optional[str] = ..., start_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ChangeRounds(_message.Message):
    __slots__ = ("approval_id", "add", "leave_out", "leave_out_rest")
    APPROVAL_ID_FIELD_NUMBER: _ClassVar[int]
    ADD_FIELD_NUMBER: _ClassVar[int]
    LEAVE_OUT_FIELD_NUMBER: _ClassVar[int]
    LEAVE_OUT_REST_FIELD_NUMBER: _ClassVar[int]
    approval_id: str
    add: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    leave_out: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    leave_out_rest: bool
    def __init__(self, approval_id: _Optional[str] = ..., add: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ..., leave_out: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ..., leave_out_rest: _Optional[bool] = ...) -> None: ...

class DeleteLeftover(_message.Message):
    __slots__ = ("leftover_id",)
    LEFTOVER_ID_FIELD_NUMBER: _ClassVar[int]
    leftover_id: str
    def __init__(self, leftover_id: _Optional[str] = ...) -> None: ...

class Change(_message.Message):
    __slots__ = ("computer_id", "rent", "change_end", "keep", "end_now", "end_after_tasks", "stay", "park", "bring_back", "move_to_smaller", "delete_leftover", "change_rounds")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    RENT_FIELD_NUMBER: _ClassVar[int]
    CHANGE_END_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    END_NOW_FIELD_NUMBER: _ClassVar[int]
    END_AFTER_TASKS_FIELD_NUMBER: _ClassVar[int]
    STAY_FIELD_NUMBER: _ClassVar[int]
    PARK_FIELD_NUMBER: _ClassVar[int]
    BRING_BACK_FIELD_NUMBER: _ClassVar[int]
    MOVE_TO_SMALLER_FIELD_NUMBER: _ClassVar[int]
    DELETE_LEFTOVER_FIELD_NUMBER: _ClassVar[int]
    CHANGE_ROUNDS_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    rent: Rent
    change_end: ChangeEnd
    keep: Keep
    end_now: EndNow
    end_after_tasks: EndAfterTasks
    stay: Stay
    park: Park
    bring_back: BringBack
    move_to_smaller: MoveToSmaller
    delete_leftover: DeleteLeftover
    change_rounds: ChangeRounds
    def __init__(self, computer_id: _Optional[str] = ..., rent: _Optional[_Union[Rent, _Mapping]] = ..., change_end: _Optional[_Union[ChangeEnd, _Mapping]] = ..., keep: _Optional[_Union[Keep, _Mapping]] = ..., end_now: _Optional[_Union[EndNow, _Mapping]] = ..., end_after_tasks: _Optional[_Union[EndAfterTasks, _Mapping]] = ..., stay: _Optional[_Union[Stay, _Mapping]] = ..., park: _Optional[_Union[Park, _Mapping]] = ..., bring_back: _Optional[_Union[BringBack, _Mapping]] = ..., move_to_smaller: _Optional[_Union[MoveToSmaller, _Mapping]] = ..., delete_leftover: _Optional[_Union[DeleteLeftover, _Mapping]] = ..., change_rounds: _Optional[_Union[ChangeRounds, _Mapping]] = ...) -> None: ...

class Consequence(_message.Message):
    __slots__ = ("kind", "subject", "subject_id", "destination", "at", "bytes", "takes", "monthly")
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    TAKES_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    kind: str
    subject: str
    subject_id: str
    destination: str
    at: _timestamp_pb2.Timestamp
    bytes: int
    takes: _duration_pb2.Duration
    monthly: _money_pb2.Money
    def __init__(self, kind: _Optional[str] = ..., subject: _Optional[str] = ..., subject_id: _Optional[str] = ..., destination: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., bytes: _Optional[int] = ..., takes: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class LimitCheck(_message.Message):
    __slots__ = ("limit", "due", "adds", "over_by")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    DUE_FIELD_NUMBER: _ClassVar[int]
    ADDS_FIELD_NUMBER: _ClassVar[int]
    OVER_BY_FIELD_NUMBER: _ClassVar[int]
    limit: _money_pb2.Money
    due: _money_pb2.Money
    adds: _money_pb2.Money
    over_by: _money_pb2.Money
    def __init__(self, limit: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., due: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., adds: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., over_by: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class AgreedRounds(_message.Message):
    __slots__ = ("at", "at_most_each", "at_most")
    AT_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_EACH_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    at: _containers.RepeatedCompositeFieldContainer[_timestamp_pb2.Timestamp]
    at_most_each: _money_pb2.Money
    at_most: _money_pb2.Money
    def __init__(self, at: _Optional[_Iterable[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]]] = ..., at_most_each: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class Review(_message.Message):
    __slots__ = ("digest", "change", "about", "at_most", "monthly", "ready_about", "ends_at", "latest_end_at", "consequences", "limit", "gate", "gate_reason", "expires_at", "back_in", "rounds", "files", "gate_code", "gate_subject", "gate_detail")
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    ABOUT_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    READY_ABOUT_FIELD_NUMBER: _ClassVar[int]
    ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    LATEST_END_AT_FIELD_NUMBER: _ClassVar[int]
    CONSEQUENCES_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    GATE_FIELD_NUMBER: _ClassVar[int]
    GATE_REASON_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    BACK_IN_FIELD_NUMBER: _ClassVar[int]
    ROUNDS_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    GATE_CODE_FIELD_NUMBER: _ClassVar[int]
    GATE_SUBJECT_FIELD_NUMBER: _ClassVar[int]
    GATE_DETAIL_FIELD_NUMBER: _ClassVar[int]
    digest: str
    change: Change
    about: _money_pb2.Money
    at_most: _money_pb2.Money
    monthly: _money_pb2.Money
    ready_about: _timestamp_pb2.Timestamp
    ends_at: _timestamp_pb2.Timestamp
    latest_end_at: _timestamp_pb2.Timestamp
    consequences: _containers.RepeatedCompositeFieldContainer[Consequence]
    limit: LimitCheck
    gate: Gate
    gate_reason: str
    expires_at: _timestamp_pb2.Timestamp
    back_in: _duration_pb2.Duration
    rounds: AgreedRounds
    files: _computers_pb2.FilesPlan
    gate_code: str
    gate_subject: str
    gate_detail: str
    def __init__(self, digest: _Optional[str] = ..., change: _Optional[_Union[Change, _Mapping]] = ..., about: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., ready_about: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., latest_end_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., consequences: _Optional[_Iterable[_Union[Consequence, _Mapping]]] = ..., limit: _Optional[_Union[LimitCheck, _Mapping]] = ..., gate: _Optional[_Union[Gate, str]] = ..., gate_reason: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., back_in: _Optional[_Union[datetime.timedelta, _duration_pb2.Duration, _Mapping]] = ..., rounds: _Optional[_Union[AgreedRounds, _Mapping]] = ..., files: _Optional[_Union[_computers_pb2.FilesPlan, _Mapping]] = ..., gate_code: _Optional[str] = ..., gate_subject: _Optional[str] = ..., gate_detail: _Optional[str] = ...) -> None: ...

class RefusalDetail(_message.Message):
    __slots__ = ("gate", "code", "subject", "detail")
    GATE_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    gate: Gate
    code: str
    subject: str
    detail: str
    def __init__(self, gate: _Optional[_Union[Gate, str]] = ..., code: _Optional[str] = ..., subject: _Optional[str] = ..., detail: _Optional[str] = ...) -> None: ...

class ReviewChangeRequest(_message.Message):
    __slots__ = ("change",)
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    change: Change
    def __init__(self, change: _Optional[_Union[Change, _Mapping]] = ...) -> None: ...

class ReviewChangeResponse(_message.Message):
    __slots__ = ("review",)
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    review: Review
    def __init__(self, review: _Optional[_Union[Review, _Mapping]] = ...) -> None: ...

class ApplyChangeRequest(_message.Message):
    __slots__ = ("digest", "idempotency_key")
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    digest: str
    idempotency_key: str
    def __init__(self, digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ApplyChangeResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: Operation
    def __init__(self, operation: _Optional[_Union[Operation, _Mapping]] = ...) -> None: ...

class OperationStep(_message.Message):
    __slots__ = ("kind", "state", "at", "detail")
    KIND_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    state: str
    at: _timestamp_pb2.Timestamp
    detail: str
    def __init__(self, kind: _Optional[str] = ..., state: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., detail: _Optional[str] = ...) -> None: ...

class Operation(_message.Message):
    __slots__ = ("id", "computer_id", "change", "state", "steps", "reason", "created_at", "updated_at", "next_best", "asked_by", "answer_by", "reason_code", "reason_subject", "reason_detail")
    ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    NEXT_BEST_FIELD_NUMBER: _ClassVar[int]
    ASKED_BY_FIELD_NUMBER: _ClassVar[int]
    ANSWER_BY_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    REASON_SUBJECT_FIELD_NUMBER: _ClassVar[int]
    REASON_DETAIL_FIELD_NUMBER: _ClassVar[int]
    id: str
    computer_id: str
    change: Change
    state: OperationState
    steps: _containers.RepeatedCompositeFieldContainer[OperationStep]
    reason: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    next_best: Offer
    asked_by: str
    answer_by: _timestamp_pb2.Timestamp
    reason_code: str
    reason_subject: str
    reason_detail: str
    def __init__(self, id: _Optional[str] = ..., computer_id: _Optional[str] = ..., change: _Optional[_Union[Change, _Mapping]] = ..., state: _Optional[_Union[OperationState, str]] = ..., steps: _Optional[_Iterable[_Union[OperationStep, _Mapping]]] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., next_best: _Optional[_Union[Offer, _Mapping]] = ..., asked_by: _Optional[str] = ..., answer_by: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., reason_code: _Optional[str] = ..., reason_subject: _Optional[str] = ..., reason_detail: _Optional[str] = ...) -> None: ...

class GetOperationRequest(_message.Message):
    __slots__ = ("id", "idempotency_key")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    id: str
    idempotency_key: str
    def __init__(self, id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class GetOperationResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: Operation
    def __init__(self, operation: _Optional[_Union[Operation, _Mapping]] = ...) -> None: ...

class ListOperationsRequest(_message.Message):
    __slots__ = ("open", "computer_id")
    OPEN_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    open: bool
    computer_id: str
    def __init__(self, open: _Optional[bool] = ..., computer_id: _Optional[str] = ...) -> None: ...

class ListOperationsResponse(_message.Message):
    __slots__ = ("operations",)
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    operations: _containers.RepeatedCompositeFieldContainer[Operation]
    def __init__(self, operations: _Optional[_Iterable[_Union[Operation, _Mapping]]] = ...) -> None: ...

class CancelOperationRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class CancelOperationResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: Operation
    def __init__(self, operation: _Optional[_Union[Operation, _Mapping]] = ...) -> None: ...

class AnswerRequestRequest(_message.Message):
    __slots__ = ("operation_id", "approve", "offer_id")
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPROVE_FIELD_NUMBER: _ClassVar[int]
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    operation_id: str
    approve: bool
    offer_id: str
    def __init__(self, operation_id: _Optional[str] = ..., approve: _Optional[bool] = ..., offer_id: _Optional[str] = ...) -> None: ...

class AnswerRequestResponse(_message.Message):
    __slots__ = ("operation",)
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    operation: Operation
    def __init__(self, operation: _Optional[_Union[Operation, _Mapping]] = ...) -> None: ...

class GoneFact(_message.Message):
    __slots__ = ("kind", "provider_resource_id", "confirmed_gone_at", "confirmed_by")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_RESOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_GONE_AT_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_BY_FIELD_NUMBER: _ClassVar[int]
    kind: str
    provider_resource_id: str
    confirmed_gone_at: _timestamp_pb2.Timestamp
    confirmed_by: str
    def __init__(self, kind: _Optional[str] = ..., provider_resource_id: _Optional[str] = ..., confirmed_gone_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., confirmed_by: _Optional[str] = ...) -> None: ...

class DiskLeft(_message.Message):
    __slots__ = ("kind", "id", "name", "bytes", "monthly")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    name: str
    bytes: int
    monthly: _money_pb2.Money
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., name: _Optional[str] = ..., bytes: _Optional[int] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class FilesFact(_message.Message):
    __slots__ = ("state", "place", "bytes", "kept_until", "folders", "left_out", "reason", "disks", "reason_code", "cause_code", "made_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    PLACE_FIELD_NUMBER: _ClassVar[int]
    BYTES_FIELD_NUMBER: _ClassVar[int]
    KEPT_UNTIL_FIELD_NUMBER: _ClassVar[int]
    FOLDERS_FIELD_NUMBER: _ClassVar[int]
    LEFT_OUT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DISKS_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    CAUSE_CODE_FIELD_NUMBER: _ClassVar[int]
    MADE_AT_FIELD_NUMBER: _ClassVar[int]
    state: str
    place: str
    bytes: int
    kept_until: _timestamp_pb2.Timestamp
    folders: _containers.RepeatedScalarFieldContainer[str]
    left_out: _containers.RepeatedScalarFieldContainer[str]
    reason: str
    disks: _containers.RepeatedCompositeFieldContainer[DiskLeft]
    reason_code: str
    cause_code: str
    made_at: _timestamp_pb2.Timestamp
    def __init__(self, state: _Optional[str] = ..., place: _Optional[str] = ..., bytes: _Optional[int] = ..., kept_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., folders: _Optional[_Iterable[str]] = ..., left_out: _Optional[_Iterable[str]] = ..., reason: _Optional[str] = ..., disks: _Optional[_Iterable[_Union[DiskLeft, _Mapping]]] = ..., reason_code: _Optional[str] = ..., cause_code: _Optional[str] = ..., made_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Receipt(_message.Message):
    __slots__ = ("rental_id", "computer_name", "provider_name", "hardware", "started_at", "ended_at", "cost", "at_most", "basis", "gone", "really_gone", "files", "task_titles", "ended_by", "can_bring_back")
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    COST_FIELD_NUMBER: _ClassVar[int]
    AT_MOST_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    GONE_FIELD_NUMBER: _ClassVar[int]
    REALLY_GONE_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    TASK_TITLES_FIELD_NUMBER: _ClassVar[int]
    ENDED_BY_FIELD_NUMBER: _ClassVar[int]
    CAN_BRING_BACK_FIELD_NUMBER: _ClassVar[int]
    rental_id: str
    computer_name: str
    provider_name: str
    hardware: _computers_pb2.Hardware
    started_at: _timestamp_pb2.Timestamp
    ended_at: _timestamp_pb2.Timestamp
    cost: _money_pb2.Money
    at_most: _money_pb2.Money
    basis: _money_pb2.Basis
    gone: _containers.RepeatedCompositeFieldContainer[GoneFact]
    really_gone: bool
    files: FilesFact
    task_titles: _containers.RepeatedScalarFieldContainer[str]
    ended_by: str
    can_bring_back: bool
    def __init__(self, rental_id: _Optional[str] = ..., computer_name: _Optional[str] = ..., provider_name: _Optional[str] = ..., hardware: _Optional[_Union[_computers_pb2.Hardware, _Mapping]] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., ended_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., cost: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., at_most: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., basis: _Optional[_Union[_money_pb2.Basis, str]] = ..., gone: _Optional[_Iterable[_Union[GoneFact, _Mapping]]] = ..., really_gone: _Optional[bool] = ..., files: _Optional[_Union[FilesFact, _Mapping]] = ..., task_titles: _Optional[_Iterable[str]] = ..., ended_by: _Optional[str] = ..., can_bring_back: _Optional[bool] = ...) -> None: ...

class ListEndedRequest(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: int
    def __init__(self, limit: _Optional[int] = ...) -> None: ...

class ListEndedResponse(_message.Message):
    __slots__ = ("receipts",)
    RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    receipts: _containers.RepeatedCompositeFieldContainer[Receipt]
    def __init__(self, receipts: _Optional[_Iterable[_Union[Receipt, _Mapping]]] = ...) -> None: ...

class GetReceiptRequest(_message.Message):
    __slots__ = ("rental_id",)
    RENTAL_ID_FIELD_NUMBER: _ClassVar[int]
    rental_id: str
    def __init__(self, rental_id: _Optional[str] = ...) -> None: ...

class GetReceiptResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: Receipt
    def __init__(self, receipt: _Optional[_Union[Receipt, _Mapping]] = ...) -> None: ...

class SpendCost(_message.Message):
    __slots__ = ("review_digest", "state", "cost_minor")
    REVIEW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    COST_MINOR_FIELD_NUMBER: _ClassVar[int]
    review_digest: str
    state: SpendCostState
    cost_minor: int
    def __init__(self, review_digest: _Optional[str] = ..., state: _Optional[_Union[SpendCostState, str]] = ..., cost_minor: _Optional[int] = ...) -> None: ...

class GetSpendCostsRequest(_message.Message):
    __slots__ = ("review_digests", "currency")
    REVIEW_DIGESTS_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    review_digests: _containers.RepeatedScalarFieldContainer[str]
    currency: str
    def __init__(self, review_digests: _Optional[_Iterable[str]] = ..., currency: _Optional[str] = ...) -> None: ...

class GetSpendCostsResponse(_message.Message):
    __slots__ = ("costs",)
    COSTS_FIELD_NUMBER: _ClassVar[int]
    costs: _containers.RepeatedCompositeFieldContainer[SpendCost]
    def __init__(self, costs: _Optional[_Iterable[_Union[SpendCost, _Mapping]]] = ...) -> None: ...
