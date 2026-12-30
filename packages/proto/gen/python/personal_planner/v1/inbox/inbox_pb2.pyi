import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from personal_planner.v1.shared import portfolio_pb2 as _portfolio_pb2
from personal_planner.v1.shared import scheduling_pb2 as _scheduling_pb2
from personal_planner.v1.work import work_pb2 as _work_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class InboxItemKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INBOX_ITEM_KIND_UNSPECIFIED: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_WORK: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_SOURCE_REQUEST: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_PORTFOLIO_ACTION: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_OWNER_WORK: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_RESERVATION_REVIEW: _ClassVar[InboxItemKind]
    INBOX_ITEM_KIND_PORTFOLIO_CHANGE: _ClassVar[InboxItemKind]

class InboxView(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INBOX_VIEW_UNSPECIFIED: _ClassVar[InboxView]
    INBOX_VIEW_SOMEDAY: _ClassVar[InboxView]

class TriageAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TRIAGE_ACTION_UNSPECIFIED: _ClassVar[TriageAction]
    TRIAGE_ACTION_TODAY: _ClassVar[TriageAction]
    TRIAGE_ACTION_SCHEDULE: _ClassVar[TriageAction]
    TRIAGE_ACTION_GOAL: _ClassVar[TriageAction]
    TRIAGE_ACTION_SOMEDAY: _ClassVar[TriageAction]
    TRIAGE_ACTION_DROP: _ClassVar[TriageAction]
    TRIAGE_ACTION_ESTIMATE: _ClassVar[TriageAction]
    TRIAGE_ACTION_KEEP: _ClassVar[TriageAction]
    TRIAGE_ACTION_RELEASE: _ClassVar[TriageAction]
    TRIAGE_ACTION_ACCEPT: _ClassVar[TriageAction]
    TRIAGE_ACTION_MOVE: _ClassVar[TriageAction]
    TRIAGE_ACTION_PLACE: _ClassVar[TriageAction]
INBOX_ITEM_KIND_UNSPECIFIED: InboxItemKind
INBOX_ITEM_KIND_WORK: InboxItemKind
INBOX_ITEM_KIND_SOURCE_REQUEST: InboxItemKind
INBOX_ITEM_KIND_PORTFOLIO_ACTION: InboxItemKind
INBOX_ITEM_KIND_OWNER_WORK: InboxItemKind
INBOX_ITEM_KIND_RESERVATION_REVIEW: InboxItemKind
INBOX_ITEM_KIND_PORTFOLIO_CHANGE: InboxItemKind
INBOX_VIEW_UNSPECIFIED: InboxView
INBOX_VIEW_SOMEDAY: InboxView
TRIAGE_ACTION_UNSPECIFIED: TriageAction
TRIAGE_ACTION_TODAY: TriageAction
TRIAGE_ACTION_SCHEDULE: TriageAction
TRIAGE_ACTION_GOAL: TriageAction
TRIAGE_ACTION_SOMEDAY: TriageAction
TRIAGE_ACTION_DROP: TriageAction
TRIAGE_ACTION_ESTIMATE: TriageAction
TRIAGE_ACTION_KEEP: TriageAction
TRIAGE_ACTION_RELEASE: TriageAction
TRIAGE_ACTION_ACCEPT: TriageAction
TRIAGE_ACTION_MOVE: TriageAction
TRIAGE_ACTION_PLACE: TriageAction

class InboxItemRef(_message.Message):
    __slots__ = ("kind", "id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    kind: InboxItemKind
    id: str
    def __init__(self, kind: _Optional[_Union[InboxItemKind, str]] = ..., id: _Optional[str] = ...) -> None: ...

class PortfolioRef(_message.Message):
    __slots__ = ("line", "milestone")
    LINE_FIELD_NUMBER: _ClassVar[int]
    MILESTONE_FIELD_NUMBER: _ClassVar[int]
    line: str
    milestone: str
    def __init__(self, line: _Optional[str] = ..., milestone: _Optional[str] = ...) -> None: ...

class InboxItem(_message.Message):
    __slots__ = ("ref", "title", "source_id", "source_label", "line", "note", "estimate_minutes", "date", "late", "start_minutes", "owner_route", "portfolio_ref", "received_at", "work_kind", "goal_id", "due_date", "source_state", "allowed_actions", "open_url", "review", "portfolio_change", "calendar_source_id")
    REF_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ESTIMATE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    LATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    OWNER_ROUTE_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_REF_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_AT_FIELD_NUMBER: _ClassVar[int]
    WORK_KIND_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_STATE_FIELD_NUMBER: _ClassVar[int]
    ALLOWED_ACTIONS_FIELD_NUMBER: _ClassVar[int]
    OPEN_URL_FIELD_NUMBER: _ClassVar[int]
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_CHANGE_FIELD_NUMBER: _ClassVar[int]
    CALENDAR_SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    ref: InboxItemRef
    title: str
    source_id: str
    source_label: str
    line: str
    note: str
    estimate_minutes: int
    date: str
    late: bool
    start_minutes: int
    owner_route: str
    portfolio_ref: PortfolioRef
    received_at: _timestamp_pb2.Timestamp
    work_kind: _work_pb2.WorkKind
    goal_id: str
    due_date: str
    source_state: str
    allowed_actions: _containers.RepeatedScalarFieldContainer[TriageAction]
    open_url: str
    review: ReservationReview
    portfolio_change: PortfolioChange
    calendar_source_id: str
    def __init__(self, ref: _Optional[_Union[InboxItemRef, _Mapping]] = ..., title: _Optional[str] = ..., source_id: _Optional[str] = ..., source_label: _Optional[str] = ..., line: _Optional[str] = ..., note: _Optional[str] = ..., estimate_minutes: _Optional[int] = ..., date: _Optional[str] = ..., late: _Optional[bool] = ..., start_minutes: _Optional[int] = ..., owner_route: _Optional[str] = ..., portfolio_ref: _Optional[_Union[PortfolioRef, _Mapping]] = ..., received_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., work_kind: _Optional[_Union[_work_pb2.WorkKind, str]] = ..., goal_id: _Optional[str] = ..., due_date: _Optional[str] = ..., source_state: _Optional[str] = ..., allowed_actions: _Optional[_Iterable[_Union[TriageAction, str]]] = ..., open_url: _Optional[str] = ..., review: _Optional[_Union[ReservationReview, _Mapping]] = ..., portfolio_change: _Optional[_Union[PortfolioChange, _Mapping]] = ..., calendar_source_id: _Optional[str] = ...) -> None: ...

class ReservationReview(_message.Message):
    __slots__ = ("reason", "local_date", "start_minutes", "duration_minutes")
    REASON_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    reason: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, reason: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class PortfolioChange(_message.Message):
    __slots__ = ("kind", "before_target_date", "after_target_date", "reason", "baseline_accepted", "promises", "affected")
    KIND_FIELD_NUMBER: _ClassVar[int]
    BEFORE_TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    AFTER_TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BASELINE_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    PROMISES_FIELD_NUMBER: _ClassVar[int]
    AFFECTED_FIELD_NUMBER: _ClassVar[int]
    kind: str
    before_target_date: str
    after_target_date: str
    reason: str
    baseline_accepted: bool
    promises: _containers.RepeatedCompositeFieldContainer[FollowingPromise]
    affected: _containers.RepeatedCompositeFieldContainer[AffectedBlock]
    def __init__(self, kind: _Optional[str] = ..., before_target_date: _Optional[str] = ..., after_target_date: _Optional[str] = ..., reason: _Optional[str] = ..., baseline_accepted: _Optional[bool] = ..., promises: _Optional[_Iterable[_Union[FollowingPromise, _Mapping]]] = ..., affected: _Optional[_Iterable[_Union[AffectedBlock, _Mapping]]] = ...) -> None: ...

class FollowingPromise(_message.Message):
    __slots__ = ("id", "result", "promised_date")
    ID_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    PROMISED_DATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    result: str
    promised_date: str
    def __init__(self, id: _Optional[str] = ..., result: _Optional[str] = ..., promised_date: _Optional[str] = ...) -> None: ...

class AffectedBlock(_message.Message):
    __slots__ = ("allocation_id", "work_item_id", "title", "local_date", "start_minutes", "duration_minutes")
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    allocation_id: str
    work_item_id: str
    title: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, allocation_id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class ListInboxRequest(_message.Message):
    __slots__ = ("view",)
    VIEW_FIELD_NUMBER: _ClassVar[int]
    view: InboxView
    def __init__(self, view: _Optional[_Union[InboxView, str]] = ...) -> None: ...

class ListInboxResponse(_message.Message):
    __slots__ = ("items", "portfolio")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[InboxItem]
    portfolio: _portfolio_pb2.PortfolioSync
    def __init__(self, items: _Optional[_Iterable[_Union[InboxItem, _Mapping]]] = ..., portfolio: _Optional[_Union[_portfolio_pb2.PortfolioSync, _Mapping]] = ...) -> None: ...

class CountInboxRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class CountInboxResponse(_message.Message):
    __slots__ = ("count",)
    COUNT_FIELD_NUMBER: _ClassVar[int]
    count: int
    def __init__(self, count: _Optional[int] = ...) -> None: ...

class TriageInboxItemRequest(_message.Message):
    __slots__ = ("ref", "action", "local_date", "start_minutes", "goal_id", "idempotency_key", "estimate_minutes", "proposal_id", "expected_schedule_revision")
    REF_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ESTIMATE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SCHEDULE_REVISION_FIELD_NUMBER: _ClassVar[int]
    ref: InboxItemRef
    action: TriageAction
    local_date: str
    start_minutes: int
    goal_id: str
    idempotency_key: str
    estimate_minutes: int
    proposal_id: str
    expected_schedule_revision: int
    def __init__(self, ref: _Optional[_Union[InboxItemRef, _Mapping]] = ..., action: _Optional[_Union[TriageAction, str]] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., goal_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., estimate_minutes: _Optional[int] = ..., proposal_id: _Optional[str] = ..., expected_schedule_revision: _Optional[int] = ...) -> None: ...

class TriageInboxItemResponse(_message.Message):
    __slots__ = ("undo_token", "work_item_id", "reservation")
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    RESERVATION_FIELD_NUMBER: _ClassVar[int]
    undo_token: str
    work_item_id: str
    reservation: _scheduling_pb2.WorkReservation
    def __init__(self, undo_token: _Optional[str] = ..., work_item_id: _Optional[str] = ..., reservation: _Optional[_Union[_scheduling_pb2.WorkReservation, _Mapping]] = ...) -> None: ...

class UndoTriageRequest(_message.Message):
    __slots__ = ("undo_token",)
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    undo_token: str
    def __init__(self, undo_token: _Optional[str] = ...) -> None: ...

class UndoTriageResponse(_message.Message):
    __slots__ = ("ref",)
    REF_FIELD_NUMBER: _ClassVar[int]
    ref: InboxItemRef
    def __init__(self, ref: _Optional[_Union[InboxItemRef, _Mapping]] = ...) -> None: ...

class PreviewInboxMoveRequest(_message.Message):
    __slots__ = ("ref", "allocation_id", "local_date", "start_minutes")
    REF_FIELD_NUMBER: _ClassVar[int]
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ref: InboxItemRef
    allocation_id: str
    local_date: str
    start_minutes: int
    def __init__(self, ref: _Optional[_Union[InboxItemRef, _Mapping]] = ..., allocation_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ...) -> None: ...

class PreviewInboxMoveResponse(_message.Message):
    __slots__ = ("proposal_id", "expected_schedule_revision", "feasible", "reason", "before", "local_date", "start_minutes", "duration_minutes")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SCHEDULE_REVISION_FIELD_NUMBER: _ClassVar[int]
    FEASIBLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    expected_schedule_revision: int
    feasible: bool
    reason: str
    before: AffectedBlock
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, proposal_id: _Optional[str] = ..., expected_schedule_revision: _Optional[int] = ..., feasible: _Optional[bool] = ..., reason: _Optional[str] = ..., before: _Optional[_Union[AffectedBlock, _Mapping]] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...
