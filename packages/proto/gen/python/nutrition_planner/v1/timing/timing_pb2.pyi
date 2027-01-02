from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class TimingWindow(_message.Message):
    __slots__ = ("activity", "slot_name", "day_group", "start_minute", "end_minute", "strength", "samples", "basis")
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    DAY_GROUP_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    activity: str
    slot_name: str
    day_group: str
    start_minute: int
    end_minute: int
    strength: float
    samples: int
    basis: str
    def __init__(self, activity: _Optional[str] = ..., slot_name: _Optional[str] = ..., day_group: _Optional[str] = ..., start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ..., strength: _Optional[float] = ..., samples: _Optional[int] = ..., basis: _Optional[str] = ...) -> None: ...

class GetMealTimingRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class GetMealTimingResponse(_message.Message):
    __slots__ = ("windows", "timezone")
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    windows: _containers.RepeatedCompositeFieldContainer[TimingWindow]
    timezone: str
    def __init__(self, windows: _Optional[_Iterable[_Union[TimingWindow, _Mapping]]] = ..., timezone: _Optional[str] = ...) -> None: ...

class ListPlannerBlocksRequest(_message.Message):
    __slots__ = ("workspace_id", "from_date", "to_date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    from_date: str
    to_date: str
    def __init__(self, workspace_id: _Optional[str] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ...) -> None: ...

class PlannerBlock(_message.Message):
    __slots__ = ("date", "slot_name", "kind", "minutes", "state", "placed_date", "placed_start_minute", "placed_minutes", "reminder_owner", "reminder_at", "recipe_name", "preferred")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PLACED_DATE_FIELD_NUMBER: _ClassVar[int]
    PLACED_START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    PLACED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REMINDER_OWNER_FIELD_NUMBER: _ClassVar[int]
    REMINDER_AT_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    kind: str
    minutes: int
    state: str
    placed_date: str
    placed_start_minute: int
    placed_minutes: int
    reminder_owner: str
    reminder_at: str
    recipe_name: str
    preferred: TimingWindow
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ..., kind: _Optional[str] = ..., minutes: _Optional[int] = ..., state: _Optional[str] = ..., placed_date: _Optional[str] = ..., placed_start_minute: _Optional[int] = ..., placed_minutes: _Optional[int] = ..., reminder_owner: _Optional[str] = ..., reminder_at: _Optional[str] = ..., recipe_name: _Optional[str] = ..., preferred: _Optional[_Union[TimingWindow, _Mapping]] = ...) -> None: ...

class PlannerConnection(_message.Message):
    __slots__ = ("state", "last_synced_at", "last_error")
    STATE_FIELD_NUMBER: _ClassVar[int]
    LAST_SYNCED_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_ERROR_FIELD_NUMBER: _ClassVar[int]
    state: str
    last_synced_at: str
    last_error: str
    def __init__(self, state: _Optional[str] = ..., last_synced_at: _Optional[str] = ..., last_error: _Optional[str] = ...) -> None: ...

class ListPlannerBlocksResponse(_message.Message):
    __slots__ = ("blocks", "planner")
    BLOCKS_FIELD_NUMBER: _ClassVar[int]
    PLANNER_FIELD_NUMBER: _ClassVar[int]
    blocks: _containers.RepeatedCompositeFieldContainer[PlannerBlock]
    planner: PlannerConnection
    def __init__(self, blocks: _Optional[_Iterable[_Union[PlannerBlock, _Mapping]]] = ..., planner: _Optional[_Union[PlannerConnection, _Mapping]] = ...) -> None: ...

class ReminderCategory(_message.Message):
    __slots__ = ("key", "enabled", "lead_minutes")
    KEY_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    LEAD_MINUTES_FIELD_NUMBER: _ClassVar[int]
    key: str
    enabled: bool
    lead_minutes: int
    def __init__(self, key: _Optional[str] = ..., enabled: _Optional[bool] = ..., lead_minutes: _Optional[int] = ...) -> None: ...

class ReminderDelivery(_message.Message):
    __slots__ = ("state", "last_sent_at", "last_attempt_at", "last_error")
    STATE_FIELD_NUMBER: _ClassVar[int]
    LAST_SENT_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_ATTEMPT_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_ERROR_FIELD_NUMBER: _ClassVar[int]
    state: str
    last_sent_at: str
    last_attempt_at: str
    last_error: str
    def __init__(self, state: _Optional[str] = ..., last_sent_at: _Optional[str] = ..., last_attempt_at: _Optional[str] = ..., last_error: _Optional[str] = ...) -> None: ...

class GetReminderSettingsRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ReminderSettings(_message.Message):
    __slots__ = ("categories", "timezone", "delivery", "planner")
    CATEGORIES_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_FIELD_NUMBER: _ClassVar[int]
    PLANNER_FIELD_NUMBER: _ClassVar[int]
    categories: _containers.RepeatedCompositeFieldContainer[ReminderCategory]
    timezone: str
    delivery: ReminderDelivery
    planner: PlannerConnection
    def __init__(self, categories: _Optional[_Iterable[_Union[ReminderCategory, _Mapping]]] = ..., timezone: _Optional[str] = ..., delivery: _Optional[_Union[ReminderDelivery, _Mapping]] = ..., planner: _Optional[_Union[PlannerConnection, _Mapping]] = ...) -> None: ...

class UpdateReminderSettingsRequest(_message.Message):
    __slots__ = ("workspace_id", "categories", "timezone")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    CATEGORIES_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    categories: _containers.RepeatedCompositeFieldContainer[ReminderCategory]
    timezone: str
    def __init__(self, workspace_id: _Optional[str] = ..., categories: _Optional[_Iterable[_Union[ReminderCategory, _Mapping]]] = ..., timezone: _Optional[str] = ...) -> None: ...
