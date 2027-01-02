import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from personal_planner.v1.shared import portfolio_pb2 as _portfolio_pb2
from personal_planner.v1.shared import scheduling_pb2 as _scheduling_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CalendarSourceGroup(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_SOURCE_GROUP_UNSPECIFIED: _ClassVar[CalendarSourceGroup]
    CALENDAR_SOURCE_GROUP_PLANNER: _ClassVar[CalendarSourceGroup]
    CALENDAR_SOURCE_GROUP_CONNECTED_CALENDAR: _ClassVar[CalendarSourceGroup]
    CALENDAR_SOURCE_GROUP_APP: _ClassVar[CalendarSourceGroup]
    CALENDAR_SOURCE_GROUP_MACHINE: _ClassVar[CalendarSourceGroup]

class CalendarSourceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_SOURCE_KIND_UNSPECIFIED: _ClassVar[CalendarSourceKind]
    CALENDAR_SOURCE_KIND_ME: _ClassVar[CalendarSourceKind]
    CALENDAR_SOURCE_KIND_FYI: _ClassVar[CalendarSourceKind]

class CalendarFeedItemKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_FEED_ITEM_KIND_UNSPECIFIED: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_NATIVE_EVENT: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_IMPORTED_EVENT: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_ROUTINE: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_ALLOCATION: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_DATE_TAG: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_ACTIVITY: _ClassVar[CalendarFeedItemKind]
    CALENDAR_FEED_ITEM_KIND_TIME_REQUEST: _ClassVar[CalendarFeedItemKind]

class SlotReason(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SLOT_REASON_UNSPECIFIED: _ClassVar[SlotReason]
    SLOT_REASON_EARLIEST_FIT: _ClassVar[SlotReason]
    SLOT_REASON_AFTER_BLOCK: _ClassVar[SlotReason]
    SLOT_REASON_START_OF_HOURS: _ClassVar[SlotReason]
    SLOT_REASON_SNUG_FIT: _ClassVar[SlotReason]
    SLOT_REASON_ROOMY_DAY: _ClassVar[SlotReason]
    SLOT_REASON_BEFORE_DUE: _ClassVar[SlotReason]
CALENDAR_SOURCE_GROUP_UNSPECIFIED: CalendarSourceGroup
CALENDAR_SOURCE_GROUP_PLANNER: CalendarSourceGroup
CALENDAR_SOURCE_GROUP_CONNECTED_CALENDAR: CalendarSourceGroup
CALENDAR_SOURCE_GROUP_APP: CalendarSourceGroup
CALENDAR_SOURCE_GROUP_MACHINE: CalendarSourceGroup
CALENDAR_SOURCE_KIND_UNSPECIFIED: CalendarSourceKind
CALENDAR_SOURCE_KIND_ME: CalendarSourceKind
CALENDAR_SOURCE_KIND_FYI: CalendarSourceKind
CALENDAR_FEED_ITEM_KIND_UNSPECIFIED: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_NATIVE_EVENT: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_IMPORTED_EVENT: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_ROUTINE: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_ALLOCATION: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_DATE_TAG: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_ACTIVITY: CalendarFeedItemKind
CALENDAR_FEED_ITEM_KIND_TIME_REQUEST: CalendarFeedItemKind
SLOT_REASON_UNSPECIFIED: SlotReason
SLOT_REASON_EARLIEST_FIT: SlotReason
SLOT_REASON_AFTER_BLOCK: SlotReason
SLOT_REASON_START_OF_HOURS: SlotReason
SLOT_REASON_SNUG_FIT: SlotReason
SLOT_REASON_ROOMY_DAY: SlotReason
SLOT_REASON_BEFORE_DUE: SlotReason

class CalendarEvent(_message.Message):
    __slots__ = ("id", "title", "subject", "notes", "availability", "timezone", "all_day", "start_date", "end_date_exclusive", "start_at", "end_at", "provider", "provider_calendar_id", "provider_event_id", "occurrence_id", "revision", "created_at", "updated_at", "canceled", "location", "event_kind", "meal_origin", "nutrition_origin")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    ALL_DAY_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_EXCLUSIVE_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    END_AT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_CALENDAR_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    OCCURRENCE_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    CANCELED_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    EVENT_KIND_FIELD_NUMBER: _ClassVar[int]
    MEAL_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    NUTRITION_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    subject: str
    notes: str
    availability: str
    timezone: str
    all_day: bool
    start_date: str
    end_date_exclusive: str
    start_at: str
    end_at: str
    provider: str
    provider_calendar_id: str
    provider_event_id: str
    occurrence_id: str
    revision: int
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    canceled: bool
    location: str
    event_kind: str
    meal_origin: MealOrigin
    nutrition_origin: NutritionOrigin
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., subject: _Optional[str] = ..., notes: _Optional[str] = ..., availability: _Optional[str] = ..., timezone: _Optional[str] = ..., all_day: _Optional[bool] = ..., start_date: _Optional[str] = ..., end_date_exclusive: _Optional[str] = ..., start_at: _Optional[str] = ..., end_at: _Optional[str] = ..., provider: _Optional[str] = ..., provider_calendar_id: _Optional[str] = ..., provider_event_id: _Optional[str] = ..., occurrence_id: _Optional[str] = ..., revision: _Optional[int] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., canceled: _Optional[bool] = ..., location: _Optional[str] = ..., event_kind: _Optional[str] = ..., meal_origin: _Optional[_Union[MealOrigin, _Mapping]] = ..., nutrition_origin: _Optional[_Union[NutritionOrigin, _Mapping]] = ...) -> None: ...

class MealOrigin(_message.Message):
    __slots__ = ("workspace_id", "planned_date", "slot", "purpose", "plan_revision", "recipe_id", "recipe_revision", "method_id", "timezone")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    PLANNED_DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    planned_date: str
    slot: str
    purpose: str
    plan_revision: str
    recipe_id: str
    recipe_revision: str
    method_id: str
    timezone: str
    def __init__(self, workspace_id: _Optional[str] = ..., planned_date: _Optional[str] = ..., slot: _Optional[str] = ..., purpose: _Optional[str] = ..., plan_revision: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[str] = ..., method_id: _Optional[str] = ..., timezone: _Optional[str] = ...) -> None: ...

class NutritionOrigin(_message.Message):
    __slots__ = ("contract_version", "workspace_id", "source_event_id", "event_kind", "plan_revision", "recipe_id", "recipe_revision")
    CONTRACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_KIND_FIELD_NUMBER: _ClassVar[int]
    PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    contract_version: int
    workspace_id: str
    source_event_id: str
    event_kind: str
    plan_revision: str
    recipe_id: str
    recipe_revision: str
    def __init__(self, contract_version: _Optional[int] = ..., workspace_id: _Optional[str] = ..., source_event_id: _Optional[str] = ..., event_kind: _Optional[str] = ..., plan_revision: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[str] = ...) -> None: ...

class ListEventsRequest(_message.Message):
    __slots__ = ("start_local_date", "end_local_date")
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    start_local_date: str
    end_local_date: str
    def __init__(self, start_local_date: _Optional[str] = ..., end_local_date: _Optional[str] = ...) -> None: ...

class ListEventsResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[CalendarEvent]
    def __init__(self, events: _Optional[_Iterable[_Union[CalendarEvent, _Mapping]]] = ...) -> None: ...

class GetEventRequest(_message.Message):
    __slots__ = ("event_id",)
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    def __init__(self, event_id: _Optional[str] = ...) -> None: ...

class GetEventResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ...) -> None: ...

class GetEventCommandStatusRequest(_message.Message):
    __slots__ = ("idempotency_key",)
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    def __init__(self, idempotency_key: _Optional[str] = ...) -> None: ...

class GetEventCommandStatusResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ...) -> None: ...

class CreateEventRequest(_message.Message):
    __slots__ = ("event", "idempotency_key")
    EVENT_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    idempotency_key: str
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class CreateEventResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ...) -> None: ...

class UpdateEventRequest(_message.Message):
    __slots__ = ("event", "expected_revision")
    EVENT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    expected_revision: int
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UpdateEventResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ...) -> None: ...

class SetEventCanceledRequest(_message.Message):
    __slots__ = ("event_id", "expected_revision", "canceled")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    CANCELED_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    expected_revision: int
    canceled: bool
    def __init__(self, event_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., canceled: _Optional[bool] = ...) -> None: ...

class SetEventCanceledResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: CalendarEvent
    def __init__(self, event: _Optional[_Union[CalendarEvent, _Mapping]] = ...) -> None: ...

class Allocation(_message.Message):
    __slots__ = ("id", "work_item_id", "title", "source_label", "local_date", "start_minutes", "duration_minutes", "state", "created_at", "carried_from_id", "dated", "setup_minutes", "revision", "parent_allocation_id", "work_completed", "locked", "flexible")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    CARRIED_FROM_ID_FIELD_NUMBER: _ClassVar[int]
    DATED_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PARENT_ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_COMPLETED_FIELD_NUMBER: _ClassVar[int]
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    FLEXIBLE_FIELD_NUMBER: _ClassVar[int]
    id: str
    work_item_id: str
    title: str
    source_label: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    state: str
    created_at: _timestamp_pb2.Timestamp
    carried_from_id: str
    dated: bool
    setup_minutes: int
    revision: int
    parent_allocation_id: str
    work_completed: bool
    locked: bool
    flexible: bool
    def __init__(self, id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., source_label: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., state: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., carried_from_id: _Optional[str] = ..., dated: _Optional[bool] = ..., setup_minutes: _Optional[int] = ..., revision: _Optional[int] = ..., parent_allocation_id: _Optional[str] = ..., work_completed: _Optional[bool] = ..., locked: _Optional[bool] = ..., flexible: _Optional[bool] = ...) -> None: ...

class ListTodayAllocationsRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class ListTodayAllocationsResponse(_message.Message):
    __slots__ = ("allocations", "planned_minutes", "available_minutes", "breathing_room_minutes", "external_busy_minutes", "external_event_count", "external_freshness", "timed_occupancy_minutes", "dated_demand_minutes", "whole_day", "remaining_today", "holds", "local_date", "timezone", "work_readiness")
    class WorkReadinessEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: _scheduling_pb2.WorkReadiness
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[_scheduling_pb2.WorkReadiness, _Mapping]] = ...) -> None: ...
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    BREATHING_ROOM_MINUTES_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_BUSY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_EVENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    TIMED_OCCUPANCY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DATED_DEMAND_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WHOLE_DAY_FIELD_NUMBER: _ClassVar[int]
    REMAINING_TODAY_FIELD_NUMBER: _ClassVar[int]
    HOLDS_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    WORK_READINESS_FIELD_NUMBER: _ClassVar[int]
    allocations: _containers.RepeatedCompositeFieldContainer[Allocation]
    planned_minutes: int
    available_minutes: int
    breathing_room_minutes: int
    external_busy_minutes: int
    external_event_count: int
    external_freshness: str
    timed_occupancy_minutes: int
    dated_demand_minutes: int
    whole_day: CapacityTotals
    remaining_today: CapacityTotals
    holds: _containers.RepeatedCompositeFieldContainer[DayHold]
    local_date: str
    timezone: str
    work_readiness: _containers.MessageMap[str, _scheduling_pb2.WorkReadiness]
    def __init__(self, allocations: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ..., planned_minutes: _Optional[int] = ..., available_minutes: _Optional[int] = ..., breathing_room_minutes: _Optional[int] = ..., external_busy_minutes: _Optional[int] = ..., external_event_count: _Optional[int] = ..., external_freshness: _Optional[str] = ..., timed_occupancy_minutes: _Optional[int] = ..., dated_demand_minutes: _Optional[int] = ..., whole_day: _Optional[_Union[CapacityTotals, _Mapping]] = ..., remaining_today: _Optional[_Union[CapacityTotals, _Mapping]] = ..., holds: _Optional[_Iterable[_Union[DayHold, _Mapping]]] = ..., local_date: _Optional[str] = ..., timezone: _Optional[str] = ..., work_readiness: _Optional[_Mapping[str, _scheduling_pb2.WorkReadiness]] = ...) -> None: ...

class CapacityTotals(_message.Message):
    __slots__ = ("availability_minutes", "protected_minutes", "fixed_busy_minutes", "potential_capacity_minutes", "reserve_minutes", "allocatable_budget_minutes", "planned_occupancy_minutes", "safe_spare_minutes", "unallocated_room_minutes", "timed_occupancy_minutes", "dated_demand_minutes", "elapsed_occupancy_minutes", "daily_cap_minutes")
    AVAILABILITY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PROTECTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FIXED_BUSY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    POTENTIAL_CAPACITY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ALLOCATABLE_BUDGET_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PLANNED_OCCUPANCY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SAFE_SPARE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNALLOCATED_ROOM_MINUTES_FIELD_NUMBER: _ClassVar[int]
    TIMED_OCCUPANCY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DATED_DEMAND_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ELAPSED_OCCUPANCY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DAILY_CAP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    availability_minutes: int
    protected_minutes: int
    fixed_busy_minutes: int
    potential_capacity_minutes: int
    reserve_minutes: int
    allocatable_budget_minutes: int
    planned_occupancy_minutes: int
    safe_spare_minutes: int
    unallocated_room_minutes: int
    timed_occupancy_minutes: int
    dated_demand_minutes: int
    elapsed_occupancy_minutes: int
    daily_cap_minutes: int
    def __init__(self, availability_minutes: _Optional[int] = ..., protected_minutes: _Optional[int] = ..., fixed_busy_minutes: _Optional[int] = ..., potential_capacity_minutes: _Optional[int] = ..., reserve_minutes: _Optional[int] = ..., allocatable_budget_minutes: _Optional[int] = ..., planned_occupancy_minutes: _Optional[int] = ..., safe_spare_minutes: _Optional[int] = ..., unallocated_room_minutes: _Optional[int] = ..., timed_occupancy_minutes: _Optional[int] = ..., dated_demand_minutes: _Optional[int] = ..., elapsed_occupancy_minutes: _Optional[int] = ..., daily_cap_minutes: _Optional[int] = ...) -> None: ...

class DayHold(_message.Message):
    __slots__ = ("id", "title", "kind", "start_minutes", "end_minutes", "all_day")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    END_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ALL_DAY_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    kind: str
    start_minutes: int
    end_minutes: int
    all_day: bool
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., kind: _Optional[str] = ..., start_minutes: _Optional[int] = ..., end_minutes: _Optional[int] = ..., all_day: _Optional[bool] = ...) -> None: ...

class ListAllocationsRequest(_message.Message):
    __slots__ = ("start_local_date", "end_local_date")
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    start_local_date: str
    end_local_date: str
    def __init__(self, start_local_date: _Optional[str] = ..., end_local_date: _Optional[str] = ...) -> None: ...

class ListAllocationsResponse(_message.Message):
    __slots__ = ("allocations",)
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    allocations: _containers.RepeatedCompositeFieldContainer[Allocation]
    def __init__(self, allocations: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ...) -> None: ...

class CreateAllocationRequest(_message.Message):
    __slots__ = ("work_item_id", "local_date", "start_minutes", "duration_minutes", "dated", "idempotency_key")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DATED_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    dated: bool
    idempotency_key: str
    def __init__(self, work_item_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., dated: _Optional[bool] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class CreateAllocationResponse(_message.Message):
    __slots__ = ("allocation",)
    ALLOCATION_FIELD_NUMBER: _ClassVar[int]
    allocation: Allocation
    def __init__(self, allocation: _Optional[_Union[Allocation, _Mapping]] = ...) -> None: ...

class PreviewAllocationRequest(_message.Message):
    __slots__ = ("work_item_id", "local_date", "start_minutes", "duration_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class PlacementProposal(_message.Message):
    __slots__ = ("id", "work_item_id", "local_date", "start_minutes", "duration_minutes", "state", "reason", "base_revision", "setup_minutes")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    work_item_id: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    state: str
    reason: str
    base_revision: int
    setup_minutes: int
    def __init__(self, id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., base_revision: _Optional[int] = ..., setup_minutes: _Optional[int] = ...) -> None: ...

class PreviewAllocationResponse(_message.Message):
    __slots__ = ("proposal",)
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    proposal: PlacementProposal
    def __init__(self, proposal: _Optional[_Union[PlacementProposal, _Mapping]] = ...) -> None: ...

class ApplyAllocationProposalRequest(_message.Message):
    __slots__ = ("proposal_id", "expected_revision", "idempotency_key")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    expected_revision: int
    idempotency_key: str
    def __init__(self, proposal_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ApplyAllocationProposalResponse(_message.Message):
    __slots__ = ("allocation",)
    ALLOCATION_FIELD_NUMBER: _ClassVar[int]
    allocation: Allocation
    def __init__(self, allocation: _Optional[_Union[Allocation, _Mapping]] = ...) -> None: ...

class ScheduleWorkPolicy(_message.Message):
    __slots__ = ("work_item_id", "minimum_chunk_minutes", "setup_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    MINIMUM_CHUNK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    minimum_chunk_minutes: int
    setup_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., minimum_chunk_minutes: _Optional[int] = ..., setup_minutes: _Optional[int] = ...) -> None: ...

class PreviewScheduleRequest(_message.Message):
    __slots__ = ("local_date", "start_minutes", "work_item_ids", "horizon_days", "work_policies")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    HORIZON_DAYS_FIELD_NUMBER: _ClassVar[int]
    WORK_POLICIES_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minutes: int
    work_item_ids: _containers.RepeatedScalarFieldContainer[str]
    horizon_days: int
    work_policies: _containers.RepeatedCompositeFieldContainer[ScheduleWorkPolicy]
    def __init__(self, local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., work_item_ids: _Optional[_Iterable[str]] = ..., horizon_days: _Optional[int] = ..., work_policies: _Optional[_Iterable[_Union[ScheduleWorkPolicy, _Mapping]]] = ...) -> None: ...

class ProposedPlacement(_message.Message):
    __slots__ = ("work_item_id", "title", "local_date", "start_minutes", "duration_minutes", "state", "reason", "setup_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    local_date: str
    start_minutes: int
    duration_minutes: int
    state: str
    reason: str
    setup_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., setup_minutes: _Optional[int] = ...) -> None: ...

class ScheduleProposal(_message.Message):
    __slots__ = ("id", "local_date", "base_revision", "state", "reason", "placements", "horizon_end")
    ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PLACEMENTS_FIELD_NUMBER: _ClassVar[int]
    HORIZON_END_FIELD_NUMBER: _ClassVar[int]
    id: str
    local_date: str
    base_revision: int
    state: str
    reason: str
    placements: _containers.RepeatedCompositeFieldContainer[ProposedPlacement]
    horizon_end: str
    def __init__(self, id: _Optional[str] = ..., local_date: _Optional[str] = ..., base_revision: _Optional[int] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., placements: _Optional[_Iterable[_Union[ProposedPlacement, _Mapping]]] = ..., horizon_end: _Optional[str] = ...) -> None: ...

class PreviewScheduleResponse(_message.Message):
    __slots__ = ("proposal",)
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    proposal: ScheduleProposal
    def __init__(self, proposal: _Optional[_Union[ScheduleProposal, _Mapping]] = ...) -> None: ...

class StartSchedulePreviewRequest(_message.Message):
    __slots__ = ("request_key", "local_date", "start_minutes", "work_item_ids", "horizon_days", "work_policies")
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    HORIZON_DAYS_FIELD_NUMBER: _ClassVar[int]
    WORK_POLICIES_FIELD_NUMBER: _ClassVar[int]
    request_key: str
    local_date: str
    start_minutes: int
    work_item_ids: _containers.RepeatedScalarFieldContainer[str]
    horizon_days: int
    work_policies: _containers.RepeatedCompositeFieldContainer[ScheduleWorkPolicy]
    def __init__(self, request_key: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., work_item_ids: _Optional[_Iterable[str]] = ..., horizon_days: _Optional[int] = ..., work_policies: _Optional[_Iterable[_Union[ScheduleWorkPolicy, _Mapping]]] = ...) -> None: ...

class GetSchedulePreviewJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class CancelSchedulePreviewJobRequest(_message.Message):
    __slots__ = ("job_id",)
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    def __init__(self, job_id: _Optional[str] = ...) -> None: ...

class SchedulePreviewJob(_message.Message):
    __slots__ = ("id", "state", "completed", "total", "proposal", "failure", "input")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    completed: int
    total: int
    proposal: ScheduleProposal
    failure: str
    input: PreviewScheduleRequest
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., completed: _Optional[int] = ..., total: _Optional[int] = ..., proposal: _Optional[_Union[ScheduleProposal, _Mapping]] = ..., failure: _Optional[str] = ..., input: _Optional[_Union[PreviewScheduleRequest, _Mapping]] = ...) -> None: ...

class SchedulePreviewJobResponse(_message.Message):
    __slots__ = ("job",)
    JOB_FIELD_NUMBER: _ClassVar[int]
    job: SchedulePreviewJob
    def __init__(self, job: _Optional[_Union[SchedulePreviewJob, _Mapping]] = ...) -> None: ...

class ApplyScheduleProposalRequest(_message.Message):
    __slots__ = ("proposal_id", "expected_revision", "idempotency_key", "selected_work_item_ids")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    SELECTED_WORK_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    expected_revision: int
    idempotency_key: str
    selected_work_item_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, proposal_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., selected_work_item_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ApplyScheduleProposalResponse(_message.Message):
    __slots__ = ("allocations",)
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    allocations: _containers.RepeatedCompositeFieldContainer[Allocation]
    def __init__(self, allocations: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ...) -> None: ...

class MoveAllocation(_message.Message):
    __slots__ = ("local_date", "start_minutes")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minutes: int
    def __init__(self, local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ...) -> None: ...

class SplitAllocation(_message.Message):
    __slots__ = ("local_date", "start_minutes", "duration_minutes", "setup_minutes")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SETUP_MINUTES_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minutes: int
    duration_minutes: int
    setup_minutes: int
    def __init__(self, local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., setup_minutes: _Optional[int] = ...) -> None: ...

class CancelAllocation(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetAllocationLock(_message.Message):
    __slots__ = ("locked",)
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    locked: bool
    def __init__(self, locked: _Optional[bool] = ...) -> None: ...

class UnpinAllocation(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ChangeAllocationRequest(_message.Message):
    __slots__ = ("allocation_id", "expected_revision", "idempotency_key", "move", "split", "cancel", "set_lock", "unpin")
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    MOVE_FIELD_NUMBER: _ClassVar[int]
    SPLIT_FIELD_NUMBER: _ClassVar[int]
    CANCEL_FIELD_NUMBER: _ClassVar[int]
    SET_LOCK_FIELD_NUMBER: _ClassVar[int]
    UNPIN_FIELD_NUMBER: _ClassVar[int]
    allocation_id: str
    expected_revision: int
    idempotency_key: str
    move: MoveAllocation
    split: SplitAllocation
    cancel: CancelAllocation
    set_lock: SetAllocationLock
    unpin: UnpinAllocation
    def __init__(self, allocation_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., move: _Optional[_Union[MoveAllocation, _Mapping]] = ..., split: _Optional[_Union[SplitAllocation, _Mapping]] = ..., cancel: _Optional[_Union[CancelAllocation, _Mapping]] = ..., set_lock: _Optional[_Union[SetAllocationLock, _Mapping]] = ..., unpin: _Optional[_Union[UnpinAllocation, _Mapping]] = ...) -> None: ...

class ChangeAllocationResponse(_message.Message):
    __slots__ = ("allocations",)
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    allocations: _containers.RepeatedCompositeFieldContainer[Allocation]
    def __init__(self, allocations: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ...) -> None: ...

class UndoProposalRequest(_message.Message):
    __slots__ = ("proposal_id", "idempotency_key")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    idempotency_key: str
    def __init__(self, proposal_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class UndoProposalResponse(_message.Message):
    __slots__ = ("allocations", "reverse_preview")
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    REVERSE_PREVIEW_FIELD_NUMBER: _ClassVar[int]
    allocations: _containers.RepeatedCompositeFieldContainer[Allocation]
    reverse_preview: _containers.RepeatedCompositeFieldContainer[Allocation]
    def __init__(self, allocations: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ..., reverse_preview: _Optional[_Iterable[_Union[Allocation, _Mapping]]] = ...) -> None: ...

class CarryForwardAllocationRequest(_message.Message):
    __slots__ = ("allocation_id", "target_local_date", "start_minutes", "reason_code")
    ALLOCATION_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    allocation_id: str
    target_local_date: str
    start_minutes: int
    reason_code: str
    def __init__(self, allocation_id: _Optional[str] = ..., target_local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., reason_code: _Optional[str] = ...) -> None: ...

class CarryForwardAllocationResponse(_message.Message):
    __slots__ = ("allocation",)
    ALLOCATION_FIELD_NUMBER: _ClassVar[int]
    allocation: Allocation
    def __init__(self, allocation: _Optional[_Union[Allocation, _Mapping]] = ...) -> None: ...

class Routine(_message.Message):
    __slots__ = ("id", "title", "kind", "timezone", "start_date", "end_date", "weekdays", "start_minute", "duration_minutes", "frequency_per_week", "revision", "active")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FREQUENCY_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    kind: str
    timezone: str
    start_date: str
    end_date: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_minute: int
    duration_minutes: int
    frequency_per_week: int
    revision: int
    active: bool
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., kind: _Optional[str] = ..., timezone: _Optional[str] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_minute: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., frequency_per_week: _Optional[int] = ..., revision: _Optional[int] = ..., active: _Optional[bool] = ...) -> None: ...

class RoutineOccurrence(_message.Message):
    __slots__ = ("routine_id", "title", "local_date", "start_minute", "duration_minutes", "kind", "generated", "start_at", "temporal_adjustment")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    GENERATED_FIELD_NUMBER: _ClassVar[int]
    START_AT_FIELD_NUMBER: _ClassVar[int]
    TEMPORAL_ADJUSTMENT_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    title: str
    local_date: str
    start_minute: int
    duration_minutes: int
    kind: str
    generated: bool
    start_at: _timestamp_pb2.Timestamp
    temporal_adjustment: str
    def __init__(self, routine_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minute: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., kind: _Optional[str] = ..., generated: _Optional[bool] = ..., start_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., temporal_adjustment: _Optional[str] = ...) -> None: ...

class ListRoutinesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListRoutinesResponse(_message.Message):
    __slots__ = ("routines",)
    ROUTINES_FIELD_NUMBER: _ClassVar[int]
    routines: _containers.RepeatedCompositeFieldContainer[Routine]
    def __init__(self, routines: _Optional[_Iterable[_Union[Routine, _Mapping]]] = ...) -> None: ...

class CreateRoutineRequest(_message.Message):
    __slots__ = ("title", "kind", "timezone", "start_date", "end_date", "weekdays", "start_minute", "duration_minutes", "frequency_per_week")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FREQUENCY_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    title: str
    kind: str
    timezone: str
    start_date: str
    end_date: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_minute: int
    duration_minutes: int
    frequency_per_week: int
    def __init__(self, title: _Optional[str] = ..., kind: _Optional[str] = ..., timezone: _Optional[str] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_minute: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., frequency_per_week: _Optional[int] = ...) -> None: ...

class CreateRoutineResponse(_message.Message):
    __slots__ = ("routine",)
    ROUTINE_FIELD_NUMBER: _ClassVar[int]
    routine: Routine
    def __init__(self, routine: _Optional[_Union[Routine, _Mapping]] = ...) -> None: ...

class ListRoutineOccurrencesRequest(_message.Message):
    __slots__ = ("start_local_date", "end_local_date")
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    start_local_date: str
    end_local_date: str
    def __init__(self, start_local_date: _Optional[str] = ..., end_local_date: _Optional[str] = ...) -> None: ...

class ListRoutineOccurrencesResponse(_message.Message):
    __slots__ = ("occurrences",)
    OCCURRENCES_FIELD_NUMBER: _ClassVar[int]
    occurrences: _containers.RepeatedCompositeFieldContainer[RoutineOccurrence]
    def __init__(self, occurrences: _Optional[_Iterable[_Union[RoutineOccurrence, _Mapping]]] = ...) -> None: ...

class SkipRoutineOccurrenceRequest(_message.Message):
    __slots__ = ("routine_id", "local_date", "expected_revision")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    local_date: str
    expected_revision: int
    def __init__(self, routine_id: _Optional[str] = ..., local_date: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SkipRoutineOccurrenceResponse(_message.Message):
    __slots__ = ("skipped",)
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    skipped: bool
    def __init__(self, skipped: _Optional[bool] = ...) -> None: ...

class RescheduleRoutineOccurrenceRequest(_message.Message):
    __slots__ = ("routine_id", "local_date", "start_minute", "expected_revision")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    local_date: str
    start_minute: int
    expected_revision: int
    def __init__(self, routine_id: _Optional[str] = ..., local_date: _Optional[str] = ..., start_minute: _Optional[int] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class RescheduleRoutineOccurrenceResponse(_message.Message):
    __slots__ = ("rescheduled",)
    RESCHEDULED_FIELD_NUMBER: _ClassVar[int]
    rescheduled: bool
    def __init__(self, rescheduled: _Optional[bool] = ...) -> None: ...

class UpdateRoutineRequest(_message.Message):
    __slots__ = ("routine_id", "expected_revision", "title", "kind", "timezone", "start_date", "end_date", "weekdays", "start_minute", "duration_minutes", "frequency_per_week")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FREQUENCY_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    expected_revision: int
    title: str
    kind: str
    timezone: str
    start_date: str
    end_date: str
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_minute: int
    duration_minutes: int
    frequency_per_week: int
    def __init__(self, routine_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., title: _Optional[str] = ..., kind: _Optional[str] = ..., timezone: _Optional[str] = ..., start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., weekdays: _Optional[_Iterable[int]] = ..., start_minute: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., frequency_per_week: _Optional[int] = ...) -> None: ...

class UpdateRoutineResponse(_message.Message):
    __slots__ = ("routine",)
    ROUTINE_FIELD_NUMBER: _ClassVar[int]
    routine: Routine
    def __init__(self, routine: _Optional[_Union[Routine, _Mapping]] = ...) -> None: ...

class EndRoutineRequest(_message.Message):
    __slots__ = ("routine_id", "expected_revision", "last_date")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    LAST_DATE_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    expected_revision: int
    last_date: str
    def __init__(self, routine_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., last_date: _Optional[str] = ...) -> None: ...

class EndRoutineResponse(_message.Message):
    __slots__ = ("routine",)
    ROUTINE_FIELD_NUMBER: _ClassVar[int]
    routine: Routine
    def __init__(self, routine: _Optional[_Union[Routine, _Mapping]] = ...) -> None: ...

class DeleteRoutineRequest(_message.Message):
    __slots__ = ("routine_id", "expected_revision")
    ROUTINE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    routine_id: str
    expected_revision: int
    def __init__(self, routine_id: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class DeleteRoutineResponse(_message.Message):
    __slots__ = ("undo_token",)
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    undo_token: str
    def __init__(self, undo_token: _Optional[str] = ...) -> None: ...

class UndoDeleteRoutineRequest(_message.Message):
    __slots__ = ("undo_token",)
    UNDO_TOKEN_FIELD_NUMBER: _ClassVar[int]
    undo_token: str
    def __init__(self, undo_token: _Optional[str] = ...) -> None: ...

class UndoDeleteRoutineResponse(_message.Message):
    __slots__ = ("routine",)
    ROUTINE_FIELD_NUMBER: _ClassVar[int]
    routine: Routine
    def __init__(self, routine: _Optional[_Union[Routine, _Mapping]] = ...) -> None: ...

class CalendarSource(_message.Message):
    __slots__ = ("id", "group", "group_label", "name", "kind", "color_token", "locked", "muted", "read_only", "shared", "primary", "connection_id", "sync_status", "last_sync_at", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    GROUP_FIELD_NUMBER: _ClassVar[int]
    GROUP_LABEL_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    MUTED_FIELD_NUMBER: _ClassVar[int]
    READ_ONLY_FIELD_NUMBER: _ClassVar[int]
    SHARED_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_ID_FIELD_NUMBER: _ClassVar[int]
    SYNC_STATUS_FIELD_NUMBER: _ClassVar[int]
    LAST_SYNC_AT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    group: CalendarSourceGroup
    group_label: str
    name: str
    kind: CalendarSourceKind
    color_token: str
    locked: bool
    muted: bool
    read_only: bool
    shared: bool
    primary: bool
    connection_id: str
    sync_status: str
    last_sync_at: _timestamp_pb2.Timestamp
    revision: int
    def __init__(self, id: _Optional[str] = ..., group: _Optional[_Union[CalendarSourceGroup, str]] = ..., group_label: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[_Union[CalendarSourceKind, str]] = ..., color_token: _Optional[str] = ..., locked: _Optional[bool] = ..., muted: _Optional[bool] = ..., read_only: _Optional[bool] = ..., shared: _Optional[bool] = ..., primary: _Optional[bool] = ..., connection_id: _Optional[str] = ..., sync_status: _Optional[str] = ..., last_sync_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., revision: _Optional[int] = ...) -> None: ...

class ListCalendarSourcesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListCalendarSourcesResponse(_message.Message):
    __slots__ = ("sources", "color_tokens")
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKENS_FIELD_NUMBER: _ClassVar[int]
    sources: _containers.RepeatedCompositeFieldContainer[CalendarSource]
    color_tokens: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, sources: _Optional[_Iterable[_Union[CalendarSource, _Mapping]]] = ..., color_tokens: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdateCalendarSourceRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "kind", "color_token", "muted")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    MUTED_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    kind: CalendarSourceKind
    color_token: str
    muted: bool
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., kind: _Optional[_Union[CalendarSourceKind, str]] = ..., color_token: _Optional[str] = ..., muted: _Optional[bool] = ...) -> None: ...

class UpdateCalendarSourceResponse(_message.Message):
    __slots__ = ("source",)
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    source: CalendarSource
    def __init__(self, source: _Optional[_Union[CalendarSource, _Mapping]] = ...) -> None: ...

class CalendarFeedItem(_message.Message):
    __slots__ = ("id", "kind", "source_id", "title", "location", "start_local_date", "start_minute", "end_local_date", "end_minute", "date_only", "counts", "read_only", "ref_id", "work_item_id", "completed", "link", "status", "revision", "any_time", "open_url", "flexible", "due_local_date", "misses_due")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    DATE_ONLY_FIELD_NUMBER: _ClassVar[int]
    COUNTS_FIELD_NUMBER: _ClassVar[int]
    READ_ONLY_FIELD_NUMBER: _ClassVar[int]
    REF_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    LINK_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ANY_TIME_FIELD_NUMBER: _ClassVar[int]
    OPEN_URL_FIELD_NUMBER: _ClassVar[int]
    FLEXIBLE_FIELD_NUMBER: _ClassVar[int]
    DUE_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    MISSES_DUE_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: CalendarFeedItemKind
    source_id: str
    title: str
    location: str
    start_local_date: str
    start_minute: int
    end_local_date: str
    end_minute: int
    date_only: bool
    counts: bool
    read_only: bool
    ref_id: str
    work_item_id: str
    completed: bool
    link: str
    status: str
    revision: int
    any_time: bool
    open_url: str
    flexible: bool
    due_local_date: str
    misses_due: bool
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[CalendarFeedItemKind, str]] = ..., source_id: _Optional[str] = ..., title: _Optional[str] = ..., location: _Optional[str] = ..., start_local_date: _Optional[str] = ..., start_minute: _Optional[int] = ..., end_local_date: _Optional[str] = ..., end_minute: _Optional[int] = ..., date_only: _Optional[bool] = ..., counts: _Optional[bool] = ..., read_only: _Optional[bool] = ..., ref_id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., completed: _Optional[bool] = ..., link: _Optional[str] = ..., status: _Optional[str] = ..., revision: _Optional[int] = ..., any_time: _Optional[bool] = ..., open_url: _Optional[str] = ..., flexible: _Optional[bool] = ..., due_local_date: _Optional[str] = ..., misses_due: _Optional[bool] = ...) -> None: ...

class ListCalendarFeedRequest(_message.Message):
    __slots__ = ("start_local_date", "end_local_date")
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    start_local_date: str
    end_local_date: str
    def __init__(self, start_local_date: _Optional[str] = ..., end_local_date: _Optional[str] = ...) -> None: ...

class ListCalendarFeedResponse(_message.Message):
    __slots__ = ("items", "timezone", "external_freshness", "portfolio")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[CalendarFeedItem]
    timezone: str
    external_freshness: str
    portfolio: _portfolio_pb2.PortfolioSync
    def __init__(self, items: _Optional[_Iterable[_Union[CalendarFeedItem, _Mapping]]] = ..., timezone: _Optional[str] = ..., external_freshness: _Optional[str] = ..., portfolio: _Optional[_Union[_portfolio_pb2.PortfolioSync, _Mapping]] = ...) -> None: ...

class MinuteInterval(_message.Message):
    __slots__ = ("start_minute", "end_minute")
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    start_minute: int
    end_minute: int
    def __init__(self, start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ...) -> None: ...

class DayCapacity(_message.Message):
    __slots__ = ("local_date", "whole_day", "remaining_today", "working_windows", "counted_busy_minutes", "uncounted_busy_minutes", "free_intervals", "over_by_minutes", "day_off")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    WHOLE_DAY_FIELD_NUMBER: _ClassVar[int]
    REMAINING_TODAY_FIELD_NUMBER: _ClassVar[int]
    WORKING_WINDOWS_FIELD_NUMBER: _ClassVar[int]
    COUNTED_BUSY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNCOUNTED_BUSY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FREE_INTERVALS_FIELD_NUMBER: _ClassVar[int]
    OVER_BY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DAY_OFF_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    whole_day: CapacityTotals
    remaining_today: CapacityTotals
    working_windows: _containers.RepeatedCompositeFieldContainer[MinuteInterval]
    counted_busy_minutes: int
    uncounted_busy_minutes: int
    free_intervals: _containers.RepeatedCompositeFieldContainer[MinuteInterval]
    over_by_minutes: int
    day_off: bool
    def __init__(self, local_date: _Optional[str] = ..., whole_day: _Optional[_Union[CapacityTotals, _Mapping]] = ..., remaining_today: _Optional[_Union[CapacityTotals, _Mapping]] = ..., working_windows: _Optional[_Iterable[_Union[MinuteInterval, _Mapping]]] = ..., counted_busy_minutes: _Optional[int] = ..., uncounted_busy_minutes: _Optional[int] = ..., free_intervals: _Optional[_Iterable[_Union[MinuteInterval, _Mapping]]] = ..., over_by_minutes: _Optional[int] = ..., day_off: _Optional[bool] = ...) -> None: ...

class ListDayCapacityRequest(_message.Message):
    __slots__ = ("start_local_date", "end_local_date")
    START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    END_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    start_local_date: str
    end_local_date: str
    def __init__(self, start_local_date: _Optional[str] = ..., end_local_date: _Optional[str] = ...) -> None: ...

class ListDayCapacityResponse(_message.Message):
    __slots__ = ("days", "timezone", "external_freshness")
    DAYS_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    days: _containers.RepeatedCompositeFieldContainer[DayCapacity]
    timezone: str
    external_freshness: str
    def __init__(self, days: _Optional[_Iterable[_Union[DayCapacity, _Mapping]]] = ..., timezone: _Optional[str] = ..., external_freshness: _Optional[str] = ...) -> None: ...

class SuggestedSlot(_message.Message):
    __slots__ = ("local_date", "start_minutes", "duration_minutes", "reasons", "anchor_title", "free_after_minutes", "reason", "best")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    ANCHOR_TITLE_FIELD_NUMBER: _ClassVar[int]
    FREE_AFTER_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BEST_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minutes: int
    duration_minutes: int
    reasons: _containers.RepeatedScalarFieldContainer[SlotReason]
    anchor_title: str
    free_after_minutes: int
    reason: str
    best: bool
    def __init__(self, local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ..., reasons: _Optional[_Iterable[_Union[SlotReason, str]]] = ..., anchor_title: _Optional[str] = ..., free_after_minutes: _Optional[int] = ..., reason: _Optional[str] = ..., best: _Optional[bool] = ...) -> None: ...

class SlotRequest(_message.Message):
    __slots__ = ("work_item_id", "duration_minutes", "not_after_date")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    NOT_AFTER_DATE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    duration_minutes: int
    not_after_date: str
    def __init__(self, work_item_id: _Optional[str] = ..., duration_minutes: _Optional[int] = ..., not_after_date: _Optional[str] = ...) -> None: ...

class SlotSuggestions(_message.Message):
    __slots__ = ("work_item_id", "duration_minutes", "slots", "blocked_reason")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SLOTS_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_REASON_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    duration_minutes: int
    slots: _containers.RepeatedCompositeFieldContainer[SuggestedSlot]
    blocked_reason: str
    def __init__(self, work_item_id: _Optional[str] = ..., duration_minutes: _Optional[int] = ..., slots: _Optional[_Iterable[_Union[SuggestedSlot, _Mapping]]] = ..., blocked_reason: _Optional[str] = ...) -> None: ...

class SuggestSlotsRequest(_message.Message):
    __slots__ = ("items", "from_local_date", "start_minutes", "horizon_days", "limit")
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    FROM_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    HORIZON_DAYS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    items: _containers.RepeatedCompositeFieldContainer[SlotRequest]
    from_local_date: str
    start_minutes: int
    horizon_days: int
    limit: int
    def __init__(self, items: _Optional[_Iterable[_Union[SlotRequest, _Mapping]]] = ..., from_local_date: _Optional[str] = ..., start_minutes: _Optional[int] = ..., horizon_days: _Optional[int] = ..., limit: _Optional[int] = ...) -> None: ...

class SuggestSlotsResponse(_message.Message):
    __slots__ = ("suggestions", "base_revision")
    SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_FIELD_NUMBER: _ClassVar[int]
    suggestions: _containers.RepeatedCompositeFieldContainer[SlotSuggestions]
    base_revision: int
    def __init__(self, suggestions: _Optional[_Iterable[_Union[SlotSuggestions, _Mapping]]] = ..., base_revision: _Optional[int] = ...) -> None: ...
