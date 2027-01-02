import datetime

from compute_manager.v1.computers import computers_pb2 as _computers_pb2
from compute_manager.v1.rental import rental_pb2 as _rental_pb2
from compute_manager.v1.shared import money_pb2 as _money_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CostRow(_message.Message):
    __slots__ = ("id", "name", "provider_id", "provider_name", "so_far", "unused", "monthly", "basis", "state", "rentals", "provider_url")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    SO_FAR_FIELD_NUMBER: _ClassVar[int]
    UNUSED_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    RENTALS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_URL_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    provider_id: str
    provider_name: str
    so_far: _money_pb2.Money
    unused: _money_pb2.Money
    monthly: _money_pb2.Money
    basis: _money_pb2.Basis
    state: str
    rentals: int
    provider_url: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., provider_id: _Optional[str] = ..., provider_name: _Optional[str] = ..., so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., unused: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., basis: _Optional[_Union[_money_pb2.Basis, str]] = ..., state: _Optional[str] = ..., rentals: _Optional[int] = ..., provider_url: _Optional[str] = ...) -> None: ...

class DayShare(_message.Message):
    __slots__ = ("row_id", "name", "cost")
    ROW_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    COST_FIELD_NUMBER: _ClassVar[int]
    row_id: str
    name: str
    cost: _money_pb2.Money
    def __init__(self, row_id: _Optional[str] = ..., name: _Optional[str] = ..., cost: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class CostDay(_message.Message):
    __slots__ = ("date", "used", "unused", "shares", "basis")
    DATE_FIELD_NUMBER: _ClassVar[int]
    USED_FIELD_NUMBER: _ClassVar[int]
    UNUSED_FIELD_NUMBER: _ClassVar[int]
    SHARES_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    date: str
    used: _money_pb2.Money
    unused: _money_pb2.Money
    shares: _containers.RepeatedCompositeFieldContainer[DayShare]
    basis: _money_pb2.Basis
    def __init__(self, date: _Optional[str] = ..., used: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., unused: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., shares: _Optional[_Iterable[_Union[DayShare, _Mapping]]] = ..., basis: _Optional[_Union[_money_pb2.Basis, str]] = ...) -> None: ...

class Evidence(_message.Message):
    __slots__ = ("kind", "peak", "has", "smaller_has", "days", "ended_at")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PEAK_FIELD_NUMBER: _ClassVar[int]
    HAS_FIELD_NUMBER: _ClassVar[int]
    SMALLER_HAS_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    kind: str
    peak: float
    has: float
    smaller_has: float
    days: int
    ended_at: _timestamp_pb2.Timestamp
    def __init__(self, kind: _Optional[str] = ..., peak: _Optional[float] = ..., has: _Optional[float] = ..., smaller_has: _Optional[float] = ..., days: _Optional[int] = ..., ended_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Saving(_message.Message):
    __slots__ = ("id", "kind", "subject_id", "subject_name", "monthly", "evidence", "change")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_NAME_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    subject_id: str
    subject_name: str
    monthly: _money_pb2.Money
    evidence: _containers.RepeatedCompositeFieldContainer[Evidence]
    change: _rental_pb2.Change
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., subject_name: _Optional[str] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., evidence: _Optional[_Iterable[_Union[Evidence, _Mapping]]] = ..., change: _Optional[_Union[_rental_pb2.Change, _Mapping]] = ...) -> None: ...

class KeepIt(_message.Message):
    __slots__ = ("computer_id", "name", "pays", "today")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PAYS_FIELD_NUMBER: _ClassVar[int]
    TODAY_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    name: str
    pays: _money_pb2.Money
    today: _money_pb2.Money
    def __init__(self, computer_id: _Optional[str] = ..., name: _Optional[str] = ..., pays: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., today: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class GetMonthRequest(_message.Message):
    __slots__ = ("month",)
    MONTH_FIELD_NUMBER: _ClassVar[int]
    month: str
    def __init__(self, month: _Optional[str] = ...) -> None: ...

class GetMonthResponse(_message.Message):
    __slots__ = ("month", "so_far", "likely", "unused", "days", "rows", "savings", "keep", "checked_through", "problems", "converted", "nothing_connected", "observed_at", "time_zone", "agents_wait", "apart")
    MONTH_FIELD_NUMBER: _ClassVar[int]
    SO_FAR_FIELD_NUMBER: _ClassVar[int]
    LIKELY_FIELD_NUMBER: _ClassVar[int]
    UNUSED_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    SAVINGS_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    CHECKED_THROUGH_FIELD_NUMBER: _ClassVar[int]
    PROBLEMS_FIELD_NUMBER: _ClassVar[int]
    CONVERTED_FIELD_NUMBER: _ClassVar[int]
    NOTHING_CONNECTED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    AGENTS_WAIT_FIELD_NUMBER: _ClassVar[int]
    APART_FIELD_NUMBER: _ClassVar[int]
    month: str
    so_far: _money_pb2.Money
    likely: _money_pb2.Money
    unused: _money_pb2.Money
    days: _containers.RepeatedCompositeFieldContainer[CostDay]
    rows: _containers.RepeatedCompositeFieldContainer[CostRow]
    savings: _containers.RepeatedCompositeFieldContainer[Saving]
    keep: _containers.RepeatedCompositeFieldContainer[KeepIt]
    checked_through: str
    problems: _containers.RepeatedCompositeFieldContainer[_computers_pb2.SourceProblem]
    converted: bool
    nothing_connected: bool
    observed_at: _timestamp_pb2.Timestamp
    time_zone: str
    agents_wait: bool
    apart: _containers.RepeatedCompositeFieldContainer[_money_pb2.Money]
    def __init__(self, month: _Optional[str] = ..., so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., likely: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., unused: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., days: _Optional[_Iterable[_Union[CostDay, _Mapping]]] = ..., rows: _Optional[_Iterable[_Union[CostRow, _Mapping]]] = ..., savings: _Optional[_Iterable[_Union[Saving, _Mapping]]] = ..., keep: _Optional[_Iterable[_Union[KeepIt, _Mapping]]] = ..., checked_through: _Optional[str] = ..., problems: _Optional[_Iterable[_Union[_computers_pb2.SourceProblem, _Mapping]]] = ..., converted: _Optional[bool] = ..., nothing_connected: _Optional[bool] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., time_zone: _Optional[str] = ..., agents_wait: _Optional[bool] = ..., apart: _Optional[_Iterable[_Union[_money_pb2.Money, _Mapping]]] = ...) -> None: ...

class SetAgentsWaitRequest(_message.Message):
    __slots__ = ("wait",)
    WAIT_FIELD_NUMBER: _ClassVar[int]
    wait: bool
    def __init__(self, wait: _Optional[bool] = ...) -> None: ...

class SetAgentsWaitResponse(_message.Message):
    __slots__ = ("wait",)
    WAIT_FIELD_NUMBER: _ClassVar[int]
    wait: bool
    def __init__(self, wait: _Optional[bool] = ...) -> None: ...
