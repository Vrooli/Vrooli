import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class WorkPlacement(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_PLACEMENT_UNSPECIFIED: _ClassVar[WorkPlacement]
    WORK_PLACEMENT_PLACED: _ClassVar[WorkPlacement]
    WORK_PLACEMENT_LATE: _ClassVar[WorkPlacement]
    WORK_PLACEMENT_UNPLACED: _ClassVar[WorkPlacement]
    WORK_PLACEMENT_PENDING: _ClassVar[WorkPlacement]

class WorkItemStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_ITEM_STATUS_UNSPECIFIED: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_OPEN: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_IN_PROGRESS: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_BLOCKED: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_COMPLETE: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_CANCELLED: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_ARCHIVED: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_SOURCE_MANAGED: _ClassVar[WorkItemStatus]
    WORK_ITEM_STATUS_SOURCE_RELEASED: _ClassVar[WorkItemStatus]

class WorkKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_KIND_UNSPECIFIED: _ClassVar[WorkKind]
    WORK_KIND_DEEP: _ClassVar[WorkKind]
    WORK_KIND_ADMIN: _ClassVar[WorkKind]
    WORK_KIND_ERRAND: _ClassVar[WorkKind]
    WORK_KIND_OTHER: _ClassVar[WorkKind]

class WorkTriageState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_TRIAGE_STATE_UNSPECIFIED: _ClassVar[WorkTriageState]
    WORK_TRIAGE_STATE_INBOX: _ClassVar[WorkTriageState]
    WORK_TRIAGE_STATE_PLANNED: _ClassVar[WorkTriageState]
    WORK_TRIAGE_STATE_SOMEDAY: _ClassVar[WorkTriageState]
    WORK_TRIAGE_STATE_DROPPED: _ClassVar[WorkTriageState]

class WorkItemListScope(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_ITEM_LIST_SCOPE_UNSPECIFIED: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_ACTIVE: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_COMPLETED: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_SOMEDAY: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_DROPPED: _ClassVar[WorkItemListScope]

class WorkHistoryKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_HISTORY_KIND_UNSPECIFIED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_CREATED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_ESTIMATE_CHANGED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_SNOOZED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_RESCHEDULED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_ACTUAL_RECORDED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_COMPLETED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_REOPENED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_DROPPED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_RESTORED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_PUT_OFF_SOMEDAY: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_GOAL_CHANGED: _ClassVar[WorkHistoryKind]
    WORK_HISTORY_KIND_EDITED: _ClassVar[WorkHistoryKind]
WORK_PLACEMENT_UNSPECIFIED: WorkPlacement
WORK_PLACEMENT_PLACED: WorkPlacement
WORK_PLACEMENT_LATE: WorkPlacement
WORK_PLACEMENT_UNPLACED: WorkPlacement
WORK_PLACEMENT_PENDING: WorkPlacement
WORK_ITEM_STATUS_UNSPECIFIED: WorkItemStatus
WORK_ITEM_STATUS_OPEN: WorkItemStatus
WORK_ITEM_STATUS_IN_PROGRESS: WorkItemStatus
WORK_ITEM_STATUS_BLOCKED: WorkItemStatus
WORK_ITEM_STATUS_COMPLETE: WorkItemStatus
WORK_ITEM_STATUS_CANCELLED: WorkItemStatus
WORK_ITEM_STATUS_ARCHIVED: WorkItemStatus
WORK_ITEM_STATUS_SOURCE_MANAGED: WorkItemStatus
WORK_ITEM_STATUS_SOURCE_RELEASED: WorkItemStatus
WORK_KIND_UNSPECIFIED: WorkKind
WORK_KIND_DEEP: WorkKind
WORK_KIND_ADMIN: WorkKind
WORK_KIND_ERRAND: WorkKind
WORK_KIND_OTHER: WorkKind
WORK_TRIAGE_STATE_UNSPECIFIED: WorkTriageState
WORK_TRIAGE_STATE_INBOX: WorkTriageState
WORK_TRIAGE_STATE_PLANNED: WorkTriageState
WORK_TRIAGE_STATE_SOMEDAY: WorkTriageState
WORK_TRIAGE_STATE_DROPPED: WorkTriageState
WORK_ITEM_LIST_SCOPE_UNSPECIFIED: WorkItemListScope
WORK_ITEM_LIST_SCOPE_ACTIVE: WorkItemListScope
WORK_ITEM_LIST_SCOPE_COMPLETED: WorkItemListScope
WORK_ITEM_LIST_SCOPE_SOMEDAY: WorkItemListScope
WORK_ITEM_LIST_SCOPE_DROPPED: WorkItemListScope
WORK_HISTORY_KIND_UNSPECIFIED: WorkHistoryKind
WORK_HISTORY_KIND_CREATED: WorkHistoryKind
WORK_HISTORY_KIND_ESTIMATE_CHANGED: WorkHistoryKind
WORK_HISTORY_KIND_SNOOZED: WorkHistoryKind
WORK_HISTORY_KIND_RESCHEDULED: WorkHistoryKind
WORK_HISTORY_KIND_ACTUAL_RECORDED: WorkHistoryKind
WORK_HISTORY_KIND_COMPLETED: WorkHistoryKind
WORK_HISTORY_KIND_REOPENED: WorkHistoryKind
WORK_HISTORY_KIND_DROPPED: WorkHistoryKind
WORK_HISTORY_KIND_RESTORED: WorkHistoryKind
WORK_HISTORY_KIND_PUT_OFF_SOMEDAY: WorkHistoryKind
WORK_HISTORY_KIND_GOAL_CHANGED: WorkHistoryKind
WORK_HISTORY_KIND_EDITED: WorkHistoryKind

class WorkItem(_message.Message):
    __slots__ = ("id", "title", "description", "remaining_minutes", "source_label", "created_at", "updated_at", "status", "readiness", "kind", "due_date", "goal_id", "original_estimate_minutes", "completed_at", "snoozed_until", "triage_state", "revision", "read_only", "origin_ref", "steps_total", "steps_done", "latest_reserved_date", "calendar_source_id", "placement")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_ESTIMATE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    SNOOZED_UNTIL_FIELD_NUMBER: _ClassVar[int]
    TRIAGE_STATE_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    READ_ONLY_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_REF_FIELD_NUMBER: _ClassVar[int]
    STEPS_TOTAL_FIELD_NUMBER: _ClassVar[int]
    STEPS_DONE_FIELD_NUMBER: _ClassVar[int]
    LATEST_RESERVED_DATE_FIELD_NUMBER: _ClassVar[int]
    CALENDAR_SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    description: str
    remaining_minutes: int
    source_label: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    status: WorkItemStatus
    readiness: WorkReadiness
    kind: WorkKind
    due_date: str
    goal_id: str
    original_estimate_minutes: int
    completed_at: _timestamp_pb2.Timestamp
    snoozed_until: str
    triage_state: WorkTriageState
    revision: int
    read_only: bool
    origin_ref: str
    steps_total: int
    steps_done: int
    latest_reserved_date: str
    calendar_source_id: str
    placement: WorkPlacement
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., remaining_minutes: _Optional[int] = ..., source_label: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., status: _Optional[_Union[WorkItemStatus, str]] = ..., readiness: _Optional[_Union[WorkReadiness, _Mapping]] = ..., kind: _Optional[_Union[WorkKind, str]] = ..., due_date: _Optional[str] = ..., goal_id: _Optional[str] = ..., original_estimate_minutes: _Optional[int] = ..., completed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., snoozed_until: _Optional[str] = ..., triage_state: _Optional[_Union[WorkTriageState, str]] = ..., revision: _Optional[int] = ..., read_only: _Optional[bool] = ..., origin_ref: _Optional[str] = ..., steps_total: _Optional[int] = ..., steps_done: _Optional[int] = ..., latest_reserved_date: _Optional[str] = ..., calendar_source_id: _Optional[str] = ..., placement: _Optional[_Union[WorkPlacement, str]] = ...) -> None: ...

class WorkReadiness(_message.Message):
    __slots__ = ("blocked", "ready_after")
    BLOCKED_FIELD_NUMBER: _ClassVar[int]
    READY_AFTER_FIELD_NUMBER: _ClassVar[int]
    blocked: bool
    ready_after: str
    def __init__(self, blocked: _Optional[bool] = ..., ready_after: _Optional[str] = ...) -> None: ...

class ListWorkItemsRequest(_message.Message):
    __slots__ = ("scope", "limit")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    scope: WorkItemListScope
    limit: int
    def __init__(self, scope: _Optional[_Union[WorkItemListScope, str]] = ..., limit: _Optional[int] = ...) -> None: ...

class ListWorkItemsResponse(_message.Message):
    __slots__ = ("work_items",)
    WORK_ITEMS_FIELD_NUMBER: _ClassVar[int]
    work_items: _containers.RepeatedCompositeFieldContainer[WorkItem]
    def __init__(self, work_items: _Optional[_Iterable[_Union[WorkItem, _Mapping]]] = ...) -> None: ...

class CreateWorkItemRequest(_message.Message):
    __slots__ = ("title", "description", "remaining_minutes", "source_label", "idempotency_key")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    title: str
    description: str
    remaining_minutes: int
    source_label: str
    idempotency_key: str
    def __init__(self, title: _Optional[str] = ..., description: _Optional[str] = ..., remaining_minutes: _Optional[int] = ..., source_label: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class CreateWorkItemResponse(_message.Message):
    __slots__ = ("work_item",)
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ...) -> None: ...

class GetWorkItemRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetWorkItemResponse(_message.Message):
    __slots__ = ("work_item", "steps")
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    steps: _containers.RepeatedCompositeFieldContainer[WorkStep]
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ..., steps: _Optional[_Iterable[_Union[WorkStep, _Mapping]]] = ...) -> None: ...

class CapturePlacement(_message.Message):
    __slots__ = ("local_date", "start_minutes")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minutes: int
    def __init__(self, local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ...) -> None: ...

class CaptureWorkRequest(_message.Message):
    __slots__ = ("title", "description", "remaining_minutes", "kind", "due_date", "goal_id", "placement", "idempotency_key")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    title: str
    description: str
    remaining_minutes: int
    kind: WorkKind
    due_date: str
    goal_id: str
    placement: CapturePlacement
    idempotency_key: str
    def __init__(self, title: _Optional[str] = ..., description: _Optional[str] = ..., remaining_minutes: _Optional[int] = ..., kind: _Optional[_Union[WorkKind, str]] = ..., due_date: _Optional[str] = ..., goal_id: _Optional[str] = ..., placement: _Optional[_Union[CapturePlacement, _Mapping]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class WorkReservation(_message.Message):
    __slots__ = ("allocation_id", "local_date", "start_minutes", "duration_minutes")
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    allocation_id: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, allocation_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class CaptureWorkResponse(_message.Message):
    __slots__ = ("work_item", "reservation", "undo_token")
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    RESERVATION_FIELD_NUMBER: _ClassVar[int]
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    reservation: WorkReservation
    undo_token: str
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ..., reservation: _Optional[_Union[WorkReservation, _Mapping]] = ..., undo_token: _Optional[str] = ...) -> None: ...

class UpdateWorkItemRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "title", "description", "kind", "due_date", "goal_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    title: str
    description: str
    kind: WorkKind
    due_date: str
    goal_id: str
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., kind: _Optional[_Union[WorkKind, str]] = ..., due_date: _Optional[str] = ..., goal_id: _Optional[str] = ...) -> None: ...

class SetWorkEstimateRequest(_message.Message):
    __slots__ = ("id", "remaining_minutes", "reason", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    remaining_minutes: int
    reason: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., remaining_minutes: _Optional[int] = ..., reason: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class CompleteWorkRequest(_message.Message):
    __slots__ = ("id", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReopenWorkRequest(_message.Message):
    __slots__ = ("id", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SnoozeWorkRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "until_date", "someday", "reason")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    UNTIL_DATE_FIELD_NUMBER: _ClassVar[int]
    SOMEDAY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    until_date: str
    someday: bool
    reason: str
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., until_date: _Optional[str] = ..., someday: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class DropWorkRequest(_message.Message):
    __slots__ = ("id", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UndoWorkCommandRequest(_message.Message):
    __slots__ = ("undo_token",)
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    undo_token: str
    def __init__(self, undo_token: _Optional[str] = ...) -> None: ...

class WorkCommandResponse(_message.Message):
    __slots__ = ("work_item", "undo_token", "reservations")
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    RESERVATIONS_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    undo_token: str
    reservations: _containers.RepeatedCompositeFieldContainer[WorkReservation]
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ..., undo_token: _Optional[str] = ..., reservations: _Optional[_Iterable[_Union[WorkReservation, _Mapping]]] = ...) -> None: ...

class WorkStep(_message.Message):
    __slots__ = ("id", "title", "done")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DONE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    done: bool
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., done: _Optional[bool] = ...) -> None: ...

class ReplaceWorkStepsRequest(_message.Message):
    __slots__ = ("work_item_id", "expected_revision", "steps")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    expected_revision: int
    steps: _containers.RepeatedCompositeFieldContainer[WorkStep]
    def __init__(self, work_item_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., steps: _Optional[_Iterable[_Union[WorkStep, _Mapping]]] = ...) -> None: ...

class SetWorkStepDoneRequest(_message.Message):
    __slots__ = ("work_item_id", "step_id", "done")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    STEP_ID_FIELD_NUMBER: _ClassVar[int]
    DONE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    step_id: str
    done: bool
    def __init__(self, work_item_id: _Optional[str] = ..., step_id: _Optional[str] = ..., done: _Optional[bool] = ...) -> None: ...

class WorkStepsResponse(_message.Message):
    __slots__ = ("work_item", "steps")
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    steps: _containers.RepeatedCompositeFieldContainer[WorkStep]
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ..., steps: _Optional[_Iterable[_Union[WorkStep, _Mapping]]] = ...) -> None: ...

class WorkHistoryEntry(_message.Message):
    __slots__ = ("kind", "at", "reason", "previous_minutes", "new_minutes", "from_date", "to_date", "goal_id")
    KIND_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_MINUTES_FIELD_NUMBER: _ClassVar[int]
    NEW_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    kind: WorkHistoryKind
    at: _timestamp_pb2.Timestamp
    reason: str
    previous_minutes: int
    new_minutes: int
    from_date: str
    to_date: str
    goal_id: str
    def __init__(self, kind: _Optional[_Union[WorkHistoryKind, str]] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., reason: _Optional[str] = ..., previous_minutes: _Optional[int] = ..., new_minutes: _Optional[int] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ..., goal_id: _Optional[str] = ...) -> None: ...

class ListWorkHistoryRequest(_message.Message):
    __slots__ = ("work_item_id",)
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    def __init__(self, work_item_id: _Optional[str] = ...) -> None: ...

class ListWorkHistoryResponse(_message.Message):
    __slots__ = ("entries",)
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[WorkHistoryEntry]
    def __init__(self, entries: _Optional[_Iterable[_Union[WorkHistoryEntry, _Mapping]]] = ...) -> None: ...

class PassivePrerequisite(_message.Message):
    __slots__ = ("label", "release_earliest", "release_latest")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    RELEASE_EARLIEST_FIELD_NUMBER: _ClassVar[int]
    RELEASE_LATEST_FIELD_NUMBER: _ClassVar[int]
    label: str
    release_earliest: str
    release_latest: str
    def __init__(self, label: _Optional[str] = ..., release_earliest: _Optional[str] = ..., release_latest: _Optional[str] = ...) -> None: ...

class WorkPrerequisite(_message.Message):
    __slots__ = ("work_item_id", "passive_wait", "lag_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PASSIVE_WAIT_FIELD_NUMBER: _ClassVar[int]
    LAG_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    passive_wait: PassivePrerequisite
    lag_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., passive_wait: _Optional[_Union[PassivePrerequisite, _Mapping]] = ..., lag_minutes: _Optional[int] = ...) -> None: ...

class ResolvedWorkPrerequisite(_message.Message):
    __slots__ = ("dependency", "state", "released_at")
    DEPENDENCY_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    RELEASED_AT_FIELD_NUMBER: _ClassVar[int]
    dependency: WorkPrerequisite
    state: str
    released_at: str
    def __init__(self, dependency: _Optional[_Union[WorkPrerequisite, _Mapping]] = ..., state: _Optional[str] = ..., released_at: _Optional[str] = ...) -> None: ...

class GetWorkPrerequisitesRequest(_message.Message):
    __slots__ = ("work_item_id",)
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    def __init__(self, work_item_id: _Optional[str] = ...) -> None: ...

class SetWorkPrerequisitesRequest(_message.Message):
    __slots__ = ("work_item_id", "expected_revision", "idempotency_key", "prerequisites")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    expected_revision: int
    idempotency_key: str
    prerequisites: _containers.RepeatedCompositeFieldContainer[WorkPrerequisite]
    def __init__(self, work_item_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., prerequisites: _Optional[_Iterable[_Union[WorkPrerequisite, _Mapping]]] = ...) -> None: ...

class WorkPrerequisitesView(_message.Message):
    __slots__ = ("work_item_id", "revision", "prerequisites")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    revision: int
    prerequisites: _containers.RepeatedCompositeFieldContainer[ResolvedWorkPrerequisite]
    def __init__(self, work_item_id: _Optional[str] = ..., revision: _Optional[int] = ..., prerequisites: _Optional[_Iterable[_Union[ResolvedWorkPrerequisite, _Mapping]]] = ...) -> None: ...

class SessionPolicy(_message.Message):
    __slots__ = ("allow_split", "minimum_minutes", "preferred_minutes", "maximum_minutes", "setup_minutes", "allow_short_final")
    ALLOW_SPLIT_FIELD_NUMBER: _ClassVar[int]
    MINIMUM_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    MAXIMUM_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ALLOW_SHORT_FINAL_FIELD_NUMBER: _ClassVar[int]
    allow_split: bool
    minimum_minutes: int
    preferred_minutes: int
    maximum_minutes: int
    setup_minutes: int
    allow_short_final: bool
    def __init__(self, allow_split: _Optional[bool] = ..., minimum_minutes: _Optional[int] = ..., preferred_minutes: _Optional[int] = ..., maximum_minutes: _Optional[int] = ..., setup_minutes: _Optional[int] = ..., allow_short_final: _Optional[bool] = ...) -> None: ...

class GetWorkSessionPolicyRequest(_message.Message):
    __slots__ = ("work_item_id",)
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    def __init__(self, work_item_id: _Optional[str] = ...) -> None: ...

class SetWorkSessionPolicyRequest(_message.Message):
    __slots__ = ("work_item_id", "expected_revision", "policy", "clear")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    CLEAR_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    expected_revision: int
    policy: SessionPolicy
    clear: bool
    def __init__(self, work_item_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., policy: _Optional[_Union[SessionPolicy, _Mapping]] = ..., clear: _Optional[bool] = ...) -> None: ...

class WorkSessionPolicyView(_message.Message):
    __slots__ = ("work_item_id", "revision", "policy")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    revision: int
    policy: SessionPolicy
    def __init__(self, work_item_id: _Optional[str] = ..., revision: _Optional[int] = ..., policy: _Optional[_Union[SessionPolicy, _Mapping]] = ...) -> None: ...
