from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReminderGroup(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REMINDER_GROUP_UNSPECIFIED: _ClassVar[ReminderGroup]
    REMINDER_GROUP_CALENDAR: _ClassVar[ReminderGroup]
    REMINDER_GROUP_WORK: _ClassVar[ReminderGroup]
    REMINDER_GROUP_APPS: _ClassVar[ReminderGroup]
    REMINDER_GROUP_GOALS: _ClassVar[ReminderGroup]
    REMINDER_GROUP_REVIEWS: _ClassVar[ReminderGroup]
    REMINDER_GROUP_FOCUS: _ClassVar[ReminderGroup]
    REMINDER_GROUP_MACHINE: _ClassVar[ReminderGroup]

class ReminderTiming(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REMINDER_TIMING_UNSPECIFIED: _ClassVar[ReminderTiming]
    REMINDER_TIMING_EVENT: _ClassVar[ReminderTiming]
    REMINDER_TIMING_LEAD: _ClassVar[ReminderTiming]
    REMINDER_TIMING_DAY: _ClassVar[ReminderTiming]
    REMINDER_TIMING_DAILY: _ClassVar[ReminderTiming]
    REMINDER_TIMING_WEEKLY: _ClassVar[ReminderTiming]

class ReminderDeliveryState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REMINDER_DELIVERY_STATE_UNSPECIFIED: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_READY: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_FAILING: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_SENDER_NOT_AUTHORIZED: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_NOT_CONFIGURED: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_NOT_LINKED: _ClassVar[ReminderDeliveryState]
    REMINDER_DELIVERY_STATE_AUTHORITY_UNAVAILABLE: _ClassVar[ReminderDeliveryState]
REMINDER_GROUP_UNSPECIFIED: ReminderGroup
REMINDER_GROUP_CALENDAR: ReminderGroup
REMINDER_GROUP_WORK: ReminderGroup
REMINDER_GROUP_APPS: ReminderGroup
REMINDER_GROUP_GOALS: ReminderGroup
REMINDER_GROUP_REVIEWS: ReminderGroup
REMINDER_GROUP_FOCUS: ReminderGroup
REMINDER_GROUP_MACHINE: ReminderGroup
REMINDER_TIMING_UNSPECIFIED: ReminderTiming
REMINDER_TIMING_EVENT: ReminderTiming
REMINDER_TIMING_LEAD: ReminderTiming
REMINDER_TIMING_DAY: ReminderTiming
REMINDER_TIMING_DAILY: ReminderTiming
REMINDER_TIMING_WEEKLY: ReminderTiming
REMINDER_DELIVERY_STATE_UNSPECIFIED: ReminderDeliveryState
REMINDER_DELIVERY_STATE_READY: ReminderDeliveryState
REMINDER_DELIVERY_STATE_FAILING: ReminderDeliveryState
REMINDER_DELIVERY_STATE_SENDER_NOT_AUTHORIZED: ReminderDeliveryState
REMINDER_DELIVERY_STATE_NOT_CONFIGURED: ReminderDeliveryState
REMINDER_DELIVERY_STATE_NOT_LINKED: ReminderDeliveryState
REMINDER_DELIVERY_STATE_AUTHORITY_UNAVAILABLE: ReminderDeliveryState

class GetDailySummaryRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class DailySummary(_message.Message):
    __slots__ = ("local_date", "planned_minutes", "recorded_active_minutes", "focus_session_count", "active_goal_count", "unrecorded_minutes", "coverage_note", "coverage", "focus_minutes", "logged_minutes", "over_plan_minutes", "closed_at", "day_state")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RECORDED_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_COUNT_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_GOAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    UNRECORDED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_NOTE_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    FOCUS_MINUTES_FIELD_NUMBER: _ClassVar[int]
    LOGGED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    OVER_PLAN_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CLOSED_AT_FIELD_NUMBER: _ClassVar[int]
    DAY_STATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    planned_minutes: int
    recorded_active_minutes: int
    focus_session_count: int
    active_goal_count: int
    unrecorded_minutes: int
    coverage_note: str
    coverage: DailyCoverage
    focus_minutes: int
    logged_minutes: int
    over_plan_minutes: int
    closed_at: str
    day_state: str
    def __init__(self, local_date: _Optional[str] = ..., planned_minutes: _Optional[int] = ..., recorded_active_minutes: _Optional[int] = ..., focus_session_count: _Optional[int] = ..., active_goal_count: _Optional[int] = ..., unrecorded_minutes: _Optional[int] = ..., coverage_note: _Optional[str] = ..., coverage: _Optional[_Union[DailyCoverage, _Mapping]] = ..., focus_minutes: _Optional[int] = ..., logged_minutes: _Optional[int] = ..., over_plan_minutes: _Optional[int] = ..., closed_at: _Optional[str] = ..., day_state: _Optional[str] = ...) -> None: ...

class DailyCoverage(_message.Message):
    __slots__ = ("unconfirmed_seconds_on_day", "unconfirmed_seconds_from_sessions_started_on_day")
    UNCONFIRMED_SECONDS_ON_DAY_FIELD_NUMBER: _ClassVar[int]
    UNCONFIRMED_SECONDS_FROM_SESSIONS_STARTED_ON_DAY_FIELD_NUMBER: _ClassVar[int]
    unconfirmed_seconds_on_day: int
    unconfirmed_seconds_from_sessions_started_on_day: int
    def __init__(self, unconfirmed_seconds_on_day: _Optional[int] = ..., unconfirmed_seconds_from_sessions_started_on_day: _Optional[int] = ...) -> None: ...

class GetDailySummaryResponse(_message.Message):
    __slots__ = ("summary",)
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    summary: DailySummary
    def __init__(self, summary: _Optional[_Union[DailySummary, _Mapping]] = ...) -> None: ...

class GetWeeklySummaryRequest(_message.Message):
    __slots__ = ("week_start_local_date",)
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    def __init__(self, week_start_local_date: _Optional[str] = ...) -> None: ...

class WeeklySummary(_message.Message):
    __slots__ = ("week_start_local_date", "days", "planned_minutes", "recorded_active_minutes", "focus_session_count", "active_goal_count", "coverage_note", "focus_minutes", "logged_minutes", "plan_done_basis_points", "average_recorded_minutes_per_day", "over_plan_day_count", "goal_time", "unlinked_time", "unattributed_minutes")
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RECORDED_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_COUNT_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_GOAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_NOTE_FIELD_NUMBER: _ClassVar[int]
    FOCUS_MINUTES_FIELD_NUMBER: _ClassVar[int]
    LOGGED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PLAN_DONE_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    AVERAGE_RECORDED_MINUTES_PER_DAY_FIELD_NUMBER: _ClassVar[int]
    OVER_PLAN_DAY_COUNT_FIELD_NUMBER: _ClassVar[int]
    GOAL_TIME_FIELD_NUMBER: _ClassVar[int]
    UNLINKED_TIME_FIELD_NUMBER: _ClassVar[int]
    UNATTRIBUTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    days: _containers.RepeatedCompositeFieldContainer[DailySummary]
    planned_minutes: int
    recorded_active_minutes: int
    focus_session_count: int
    active_goal_count: int
    coverage_note: str
    focus_minutes: int
    logged_minutes: int
    plan_done_basis_points: int
    average_recorded_minutes_per_day: int
    over_plan_day_count: int
    goal_time: _containers.RepeatedCompositeFieldContainer[GoalTime]
    unlinked_time: _containers.RepeatedCompositeFieldContainer[KindTime]
    unattributed_minutes: int
    def __init__(self, week_start_local_date: _Optional[str] = ..., days: _Optional[_Iterable[_Union[DailySummary, _Mapping]]] = ..., planned_minutes: _Optional[int] = ..., recorded_active_minutes: _Optional[int] = ..., focus_session_count: _Optional[int] = ..., active_goal_count: _Optional[int] = ..., coverage_note: _Optional[str] = ..., focus_minutes: _Optional[int] = ..., logged_minutes: _Optional[int] = ..., plan_done_basis_points: _Optional[int] = ..., average_recorded_minutes_per_day: _Optional[int] = ..., over_plan_day_count: _Optional[int] = ..., goal_time: _Optional[_Iterable[_Union[GoalTime, _Mapping]]] = ..., unlinked_time: _Optional[_Iterable[_Union[KindTime, _Mapping]]] = ..., unattributed_minutes: _Optional[int] = ...) -> None: ...

class GoalTime(_message.Message):
    __slots__ = ("goal_id", "title", "color_token", "minutes", "finished_count", "pace_minutes_per_week", "outlook_state", "days_early")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    FINISHED_COUNT_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    OUTLOOK_STATE_FIELD_NUMBER: _ClassVar[int]
    DAYS_EARLY_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    title: str
    color_token: str
    minutes: int
    finished_count: int
    pace_minutes_per_week: int
    outlook_state: str
    days_early: int
    def __init__(self, goal_id: _Optional[str] = ..., title: _Optional[str] = ..., color_token: _Optional[str] = ..., minutes: _Optional[int] = ..., finished_count: _Optional[int] = ..., pace_minutes_per_week: _Optional[int] = ..., outlook_state: _Optional[str] = ..., days_early: _Optional[int] = ...) -> None: ...

class KindTime(_message.Message):
    __slots__ = ("kind", "minutes")
    KIND_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    kind: str
    minutes: int
    def __init__(self, kind: _Optional[str] = ..., minutes: _Optional[int] = ...) -> None: ...

class GetWeeklySummaryResponse(_message.Message):
    __slots__ = ("summary",)
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    summary: WeeklySummary
    def __init__(self, summary: _Optional[_Union[WeeklySummary, _Mapping]] = ...) -> None: ...

class ReminderCategory(_message.Message):
    __slots__ = ("key", "group", "timing", "display_name", "description", "working_hours", "lead_choices")
    KEY_FIELD_NUMBER: _ClassVar[int]
    GROUP_FIELD_NUMBER: _ClassVar[int]
    TIMING_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    WORKING_HOURS_FIELD_NUMBER: _ClassVar[int]
    LEAD_CHOICES_FIELD_NUMBER: _ClassVar[int]
    key: str
    group: ReminderGroup
    timing: ReminderTiming
    display_name: str
    description: str
    working_hours: bool
    lead_choices: _containers.RepeatedScalarFieldContainer[int]
    def __init__(self, key: _Optional[str] = ..., group: _Optional[_Union[ReminderGroup, str]] = ..., timing: _Optional[_Union[ReminderTiming, str]] = ..., display_name: _Optional[str] = ..., description: _Optional[str] = ..., working_hours: _Optional[bool] = ..., lead_choices: _Optional[_Iterable[int]] = ...) -> None: ...

class ReminderChoice(_message.Message):
    __slots__ = ("category", "on", "phone", "lead_minutes", "minute", "weekday")
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    ON_FIELD_NUMBER: _ClassVar[int]
    PHONE_FIELD_NUMBER: _ClassVar[int]
    LEAD_MINUTES_FIELD_NUMBER: _ClassVar[int]
    MINUTE_FIELD_NUMBER: _ClassVar[int]
    WEEKDAY_FIELD_NUMBER: _ClassVar[int]
    category: str
    on: bool
    phone: bool
    lead_minutes: int
    minute: int
    weekday: int
    def __init__(self, category: _Optional[str] = ..., on: _Optional[bool] = ..., phone: _Optional[bool] = ..., lead_minutes: _Optional[int] = ..., minute: _Optional[int] = ..., weekday: _Optional[int] = ...) -> None: ...

class ReminderSettings(_message.Message):
    __slots__ = ("enabled", "quiet_start_minute", "quiet_end_minute", "choices", "muted_app_ids")
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    QUIET_START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    QUIET_END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    MUTED_APP_IDS_FIELD_NUMBER: _ClassVar[int]
    enabled: bool
    quiet_start_minute: int
    quiet_end_minute: int
    choices: _containers.RepeatedCompositeFieldContainer[ReminderChoice]
    muted_app_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, enabled: _Optional[bool] = ..., quiet_start_minute: _Optional[int] = ..., quiet_end_minute: _Optional[int] = ..., choices: _Optional[_Iterable[_Union[ReminderChoice, _Mapping]]] = ..., muted_app_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReminderApp(_message.Message):
    __slots__ = ("app_id", "display_name", "on")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    ON_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    display_name: str
    on: bool
    def __init__(self, app_id: _Optional[str] = ..., display_name: _Optional[str] = ..., on: _Optional[bool] = ...) -> None: ...

class ReminderDelivery(_message.Message):
    __slots__ = ("state", "last_accepted_at", "phone_allowed")
    STATE_FIELD_NUMBER: _ClassVar[int]
    LAST_ACCEPTED_AT_FIELD_NUMBER: _ClassVar[int]
    PHONE_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    state: ReminderDeliveryState
    last_accepted_at: str
    phone_allowed: bool
    def __init__(self, state: _Optional[_Union[ReminderDeliveryState, str]] = ..., last_accepted_at: _Optional[str] = ..., phone_allowed: _Optional[bool] = ...) -> None: ...

class ReminderSettingsView(_message.Message):
    __slots__ = ("settings", "categories", "apps", "delivery", "revision")
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    CATEGORIES_FIELD_NUMBER: _ClassVar[int]
    APPS_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    settings: ReminderSettings
    categories: _containers.RepeatedCompositeFieldContainer[ReminderCategory]
    apps: _containers.RepeatedCompositeFieldContainer[ReminderApp]
    delivery: ReminderDelivery
    revision: int
    def __init__(self, settings: _Optional[_Union[ReminderSettings, _Mapping]] = ..., categories: _Optional[_Iterable[_Union[ReminderCategory, _Mapping]]] = ..., apps: _Optional[_Iterable[_Union[ReminderApp, _Mapping]]] = ..., delivery: _Optional[_Union[ReminderDelivery, _Mapping]] = ..., revision: _Optional[int] = ...) -> None: ...

class GetReminderSettingsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetReminderSettingsResponse(_message.Message):
    __slots__ = ("view",)
    VIEW_FIELD_NUMBER: _ClassVar[int]
    view: ReminderSettingsView
    def __init__(self, view: _Optional[_Union[ReminderSettingsView, _Mapping]] = ...) -> None: ...

class SetReminderSettingsRequest(_message.Message):
    __slots__ = ("settings", "expected_revision")
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    settings: ReminderSettings
    expected_revision: int
    def __init__(self, settings: _Optional[_Union[ReminderSettings, _Mapping]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SetReminderSettingsResponse(_message.Message):
    __slots__ = ("view",)
    VIEW_FIELD_NUMBER: _ClassVar[int]
    view: ReminderSettingsView
    def __init__(self, view: _Optional[_Union[ReminderSettingsView, _Mapping]] = ...) -> None: ...

class DueReminder(_message.Message):
    __slots__ = ("id", "category", "title", "body", "open_path", "expires_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    OPEN_PATH_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    category: str
    title: str
    body: str
    open_path: str
    expires_at: str
    def __init__(self, id: _Optional[str] = ..., category: _Optional[str] = ..., title: _Optional[str] = ..., body: _Optional[str] = ..., open_path: _Optional[str] = ..., expires_at: _Optional[str] = ...) -> None: ...

class ListDueRemindersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListDueRemindersResponse(_message.Message):
    __slots__ = ("reminders",)
    REMINDERS_FIELD_NUMBER: _ClassVar[int]
    reminders: _containers.RepeatedCompositeFieldContainer[DueReminder]
    def __init__(self, reminders: _Optional[_Iterable[_Union[DueReminder, _Mapping]]] = ...) -> None: ...

class CloseDayRequest(_message.Message):
    __slots__ = ("local_date", "reflection_text")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    REFLECTION_TEXT_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    reflection_text: str
    def __init__(self, local_date: _Optional[str] = ..., reflection_text: _Optional[str] = ...) -> None: ...

class CloseDayResponse(_message.Message):
    __slots__ = ("summary", "reflection")
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    REFLECTION_FIELD_NUMBER: _ClassVar[int]
    summary: DailySummary
    reflection: ReviewReflection
    def __init__(self, summary: _Optional[_Union[DailySummary, _Mapping]] = ..., reflection: _Optional[_Union[ReviewReflection, _Mapping]] = ...) -> None: ...

class ListEstimateRatiosRequest(_message.Message):
    __slots__ = ("weeks",)
    WEEKS_FIELD_NUMBER: _ClassVar[int]
    weeks: int
    def __init__(self, weeks: _Optional[int] = ...) -> None: ...

class EstimateRatio(_message.Message):
    __slots__ = ("work_item_id", "title", "kind", "local_date", "estimate_minutes", "actual_minutes", "ratio")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    ESTIMATE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RATIO_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    kind: str
    local_date: str
    estimate_minutes: int
    actual_minutes: int
    ratio: float
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., kind: _Optional[str] = ..., local_date: _Optional[str] = ..., estimate_minutes: _Optional[int] = ..., actual_minutes: _Optional[int] = ..., ratio: _Optional[float] = ...) -> None: ...

class EstimateKindSummary(_message.Message):
    __slots__ = ("kind", "count", "median_ratio", "lower_quartile_ratio", "upper_quartile_ratio", "within_basis_points", "enough_evidence")
    KIND_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    MEDIAN_RATIO_FIELD_NUMBER: _ClassVar[int]
    LOWER_QUARTILE_RATIO_FIELD_NUMBER: _ClassVar[int]
    UPPER_QUARTILE_RATIO_FIELD_NUMBER: _ClassVar[int]
    WITHIN_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    ENOUGH_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    count: int
    median_ratio: float
    lower_quartile_ratio: float
    upper_quartile_ratio: float
    within_basis_points: int
    enough_evidence: bool
    def __init__(self, kind: _Optional[str] = ..., count: _Optional[int] = ..., median_ratio: _Optional[float] = ..., lower_quartile_ratio: _Optional[float] = ..., upper_quartile_ratio: _Optional[float] = ..., within_basis_points: _Optional[int] = ..., enough_evidence: _Optional[bool] = ...) -> None: ...

class EstimateWeek(_message.Message):
    __slots__ = ("week_start_local_date", "sample_count", "within_basis_points")
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    WITHIN_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    sample_count: int
    within_basis_points: int
    def __init__(self, week_start_local_date: _Optional[str] = ..., sample_count: _Optional[int] = ..., within_basis_points: _Optional[int] = ...) -> None: ...

class ListEstimateRatiosResponse(_message.Message):
    __slots__ = ("start_date", "end_date", "tolerance_basis_points", "ratios", "kinds", "weeks", "sample_count", "within_basis_points", "offer")
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    TOLERANCE_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    RATIOS_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    WEEKS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    WITHIN_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    start_date: str
    end_date: str
    tolerance_basis_points: int
    ratios: _containers.RepeatedCompositeFieldContainer[EstimateRatio]
    kinds: _containers.RepeatedCompositeFieldContainer[EstimateKindSummary]
    weeks: _containers.RepeatedCompositeFieldContainer[EstimateWeek]
    sample_count: int
    within_basis_points: int
    offer: EstimatePaddingKind
    def __init__(self, start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., tolerance_basis_points: _Optional[int] = ..., ratios: _Optional[_Iterable[_Union[EstimateRatio, _Mapping]]] = ..., kinds: _Optional[_Iterable[_Union[EstimateKindSummary, _Mapping]]] = ..., weeks: _Optional[_Iterable[_Union[EstimateWeek, _Mapping]]] = ..., sample_count: _Optional[int] = ..., within_basis_points: _Optional[int] = ..., offer: _Optional[_Union[EstimatePaddingKind, _Mapping]] = ...) -> None: ...

class EstimatePaddingKind(_message.Message):
    __slots__ = ("kind", "enabled", "multiplier_basis_points", "sample_count", "enough_evidence", "offer_dismissed")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    MULTIPLIER_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    ENOUGH_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    OFFER_DISMISSED_FIELD_NUMBER: _ClassVar[int]
    kind: str
    enabled: bool
    multiplier_basis_points: int
    sample_count: int
    enough_evidence: bool
    offer_dismissed: bool
    def __init__(self, kind: _Optional[str] = ..., enabled: _Optional[bool] = ..., multiplier_basis_points: _Optional[int] = ..., sample_count: _Optional[int] = ..., enough_evidence: _Optional[bool] = ..., offer_dismissed: _Optional[bool] = ...) -> None: ...

class EstimatePadding(_message.Message):
    __slots__ = ("kinds", "revision")
    KINDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    kinds: _containers.RepeatedCompositeFieldContainer[EstimatePaddingKind]
    revision: int
    def __init__(self, kinds: _Optional[_Iterable[_Union[EstimatePaddingKind, _Mapping]]] = ..., revision: _Optional[int] = ...) -> None: ...

class GetEstimatePaddingRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetEstimatePaddingResponse(_message.Message):
    __slots__ = ("padding",)
    PADDING_FIELD_NUMBER: _ClassVar[int]
    padding: EstimatePadding
    def __init__(self, padding: _Optional[_Union[EstimatePadding, _Mapping]] = ...) -> None: ...

class EstimatePaddingChoice(_message.Message):
    __slots__ = ("kind", "enabled", "dismiss_offer")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    DISMISS_OFFER_FIELD_NUMBER: _ClassVar[int]
    kind: str
    enabled: bool
    dismiss_offer: bool
    def __init__(self, kind: _Optional[str] = ..., enabled: _Optional[bool] = ..., dismiss_offer: _Optional[bool] = ...) -> None: ...

class SetEstimatePaddingRequest(_message.Message):
    __slots__ = ("choices", "expected_revision")
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    choices: _containers.RepeatedCompositeFieldContainer[EstimatePaddingChoice]
    expected_revision: int
    def __init__(self, choices: _Optional[_Iterable[_Union[EstimatePaddingChoice, _Mapping]]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SetEstimatePaddingResponse(_message.Message):
    __slots__ = ("padding",)
    PADDING_FIELD_NUMBER: _ClassVar[int]
    padding: EstimatePadding
    def __init__(self, padding: _Optional[_Union[EstimatePadding, _Mapping]] = ...) -> None: ...

class WeeklyPriority(_message.Message):
    __slots__ = ("kind", "id", "title")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    title: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., title: _Optional[str] = ...) -> None: ...

class WeeklyPriorities(_message.Message):
    __slots__ = ("week_start_local_date", "items", "revision")
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    items: _containers.RepeatedCompositeFieldContainer[WeeklyPriority]
    revision: int
    def __init__(self, week_start_local_date: _Optional[str] = ..., items: _Optional[_Iterable[_Union[WeeklyPriority, _Mapping]]] = ..., revision: _Optional[int] = ...) -> None: ...

class GetWeeklyPrioritiesRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class GetWeeklyPrioritiesResponse(_message.Message):
    __slots__ = ("priorities",)
    PRIORITIES_FIELD_NUMBER: _ClassVar[int]
    priorities: WeeklyPriorities
    def __init__(self, priorities: _Optional[_Union[WeeklyPriorities, _Mapping]] = ...) -> None: ...

class SetWeeklyPrioritiesRequest(_message.Message):
    __slots__ = ("local_date", "items", "expected_revision")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    ITEMS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    items: _containers.RepeatedCompositeFieldContainer[WeeklyPriority]
    expected_revision: int
    def __init__(self, local_date: _Optional[str] = ..., items: _Optional[_Iterable[_Union[WeeklyPriority, _Mapping]]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SetWeeklyPrioritiesResponse(_message.Message):
    __slots__ = ("priorities",)
    PRIORITIES_FIELD_NUMBER: _ClassVar[int]
    priorities: WeeklyPriorities
    def __init__(self, priorities: _Optional[_Union[WeeklyPriorities, _Mapping]] = ...) -> None: ...

class ReviewReflection(_message.Message):
    __slots__ = ("local_date", "text", "updated_at")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    text: str
    updated_at: str
    def __init__(self, local_date: _Optional[str] = ..., text: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class SaveReflectionRequest(_message.Message):
    __slots__ = ("local_date", "text")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    text: str
    def __init__(self, local_date: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class SaveReflectionResponse(_message.Message):
    __slots__ = ("reflection",)
    REFLECTION_FIELD_NUMBER: _ClassVar[int]
    reflection: ReviewReflection
    def __init__(self, reflection: _Optional[_Union[ReviewReflection, _Mapping]] = ...) -> None: ...

class GetReflectionRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class GetReflectionResponse(_message.Message):
    __slots__ = ("reflection",)
    REFLECTION_FIELD_NUMBER: _ClassVar[int]
    reflection: ReviewReflection
    def __init__(self, reflection: _Optional[_Union[ReviewReflection, _Mapping]] = ...) -> None: ...

class GetLearningReviewRequest(_message.Message):
    __slots__ = ("window_days",)
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    window_days: int
    def __init__(self, window_days: _Optional[int] = ...) -> None: ...

class RecordLearningEvidenceRequest(_message.Message):
    __slots__ = ("work_item_id", "actual_id", "expected_actual_revision", "cohort", "expected_evidence_revision", "changed_scope")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_ACTUAL_REVISION_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_EVIDENCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    actual_id: str
    expected_actual_revision: int
    cohort: str
    expected_evidence_revision: int
    changed_scope: bool
    def __init__(self, work_item_id: _Optional[str] = ..., actual_id: _Optional[str] = ..., expected_actual_revision: _Optional[int] = ..., cohort: _Optional[str] = ..., expected_evidence_revision: _Optional[int] = ..., changed_scope: _Optional[bool] = ...) -> None: ...

class LearningEvidence(_message.Message):
    __slots__ = ("work_item_id", "actual_id", "title", "cohort", "local_date", "original_minutes", "actual_minutes", "actual_revision", "revision", "changed_scope")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_REVISION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    actual_id: str
    title: str
    cohort: str
    local_date: str
    original_minutes: int
    actual_minutes: int
    actual_revision: int
    revision: int
    changed_scope: bool
    def __init__(self, work_item_id: _Optional[str] = ..., actual_id: _Optional[str] = ..., title: _Optional[str] = ..., cohort: _Optional[str] = ..., local_date: _Optional[str] = ..., original_minutes: _Optional[int] = ..., actual_minutes: _Optional[int] = ..., actual_revision: _Optional[int] = ..., revision: _Optional[int] = ..., changed_scope: _Optional[bool] = ...) -> None: ...

class LearningGroup(_message.Message):
    __slots__ = ("name", "evidence", "distinct_days", "median_ratio", "enough_evidence")
    NAME_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    DISTINCT_DAYS_FIELD_NUMBER: _ClassVar[int]
    MEDIAN_RATIO_FIELD_NUMBER: _ClassVar[int]
    ENOUGH_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    name: str
    evidence: _containers.RepeatedCompositeFieldContainer[LearningEvidence]
    distinct_days: int
    median_ratio: float
    enough_evidence: bool
    def __init__(self, name: _Optional[str] = ..., evidence: _Optional[_Iterable[_Union[LearningEvidence, _Mapping]]] = ..., distinct_days: _Optional[int] = ..., median_ratio: _Optional[float] = ..., enough_evidence: _Optional[bool] = ...) -> None: ...

class LearningReserveOffer(_message.Message):
    __slots__ = ("id", "cohort", "previous_reserve", "offered_reserve", "profile_revision", "sample_count", "covered_dates")
    ID_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_RESERVE_FIELD_NUMBER: _ClassVar[int]
    OFFERED_RESERVE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    COVERED_DATES_FIELD_NUMBER: _ClassVar[int]
    id: str
    cohort: str
    previous_reserve: int
    offered_reserve: int
    profile_revision: int
    sample_count: int
    covered_dates: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., cohort: _Optional[str] = ..., previous_reserve: _Optional[int] = ..., offered_reserve: _Optional[int] = ..., profile_revision: _Optional[int] = ..., sample_count: _Optional[int] = ..., covered_dates: _Optional[_Iterable[str]] = ...) -> None: ...

class LearningReview(_message.Message):
    __slots__ = ("start_date", "end_date", "rule_version", "window_days", "completed", "missing_coverage", "changed_scope", "no_estimate", "unfinished", "groups", "offer", "last_decision", "candidates")
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    RULE_VERSION_FIELD_NUMBER: _ClassVar[int]
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    MISSING_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    NO_ESTIMATE_FIELD_NUMBER: _ClassVar[int]
    UNFINISHED_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    LAST_DECISION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    start_date: str
    end_date: str
    rule_version: str
    window_days: int
    completed: int
    missing_coverage: int
    changed_scope: int
    no_estimate: int
    unfinished: int
    groups: _containers.RepeatedCompositeFieldContainer[LearningGroup]
    offer: LearningReserveOffer
    last_decision: LearningDecision
    candidates: _containers.RepeatedCompositeFieldContainer[LearningCandidate]
    def __init__(self, start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., rule_version: _Optional[str] = ..., window_days: _Optional[int] = ..., completed: _Optional[int] = ..., missing_coverage: _Optional[int] = ..., changed_scope: _Optional[int] = ..., no_estimate: _Optional[int] = ..., unfinished: _Optional[int] = ..., groups: _Optional[_Iterable[_Union[LearningGroup, _Mapping]]] = ..., offer: _Optional[_Union[LearningReserveOffer, _Mapping]] = ..., last_decision: _Optional[_Union[LearningDecision, _Mapping]] = ..., candidates: _Optional[_Iterable[_Union[LearningCandidate, _Mapping]]] = ...) -> None: ...

class LearningCandidateActual(_message.Message):
    __slots__ = ("id", "revision", "reported_minutes", "local_date")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    REPORTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    reported_minutes: int
    local_date: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., reported_minutes: _Optional[int] = ..., local_date: _Optional[str] = ...) -> None: ...

class LearningCandidate(_message.Message):
    __slots__ = ("work_item_id", "title", "local_date", "evidence_revision", "cohort", "selected_actual_id", "actuals")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUALS_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    local_date: str
    evidence_revision: int
    cohort: str
    selected_actual_id: str
    actuals: _containers.RepeatedCompositeFieldContainer[LearningCandidateActual]
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., evidence_revision: _Optional[int] = ..., cohort: _Optional[str] = ..., selected_actual_id: _Optional[str] = ..., actuals: _Optional[_Iterable[_Union[LearningCandidateActual, _Mapping]]] = ...) -> None: ...

class DecideLearningAdjustmentRequest(_message.Message):
    __slots__ = ("offer_id", "choice", "window_days", "expected_profile_revision", "idempotency_key")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    choice: str
    window_days: int
    expected_profile_revision: int
    idempotency_key: str
    def __init__(self, offer_id: _Optional[str] = ..., choice: _Optional[str] = ..., window_days: _Optional[int] = ..., expected_profile_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class LearningDecision(_message.Message):
    __slots__ = ("offer_id", "choice", "cohort", "previous_reserve", "offered_reserve", "profile_revision", "decided_at")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_RESERVE_FIELD_NUMBER: _ClassVar[int]
    OFFERED_RESERVE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    DECIDED_AT_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    choice: str
    cohort: str
    previous_reserve: int
    offered_reserve: int
    profile_revision: int
    decided_at: int
    def __init__(self, offer_id: _Optional[str] = ..., choice: _Optional[str] = ..., cohort: _Optional[str] = ..., previous_reserve: _Optional[int] = ..., offered_reserve: _Optional[int] = ..., profile_revision: _Optional[int] = ..., decided_at: _Optional[int] = ...) -> None: ...
