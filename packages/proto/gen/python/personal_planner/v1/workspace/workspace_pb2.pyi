import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SkyMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SKY_MODE_UNSPECIFIED: _ClassVar[SkyMode]
    SKY_MODE_AUTO: _ClassVar[SkyMode]
    SKY_MODE_DAY: _ClassVar[SkyMode]
    SKY_MODE_NIGHT: _ClassVar[SkyMode]

class Scenery(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SCENERY_UNSPECIFIED: _ClassVar[Scenery]
    SCENERY_FULL: _ClassVar[Scenery]
    SCENERY_REDUCED: _ClassVar[Scenery]
    SCENERY_OFF: _ClassVar[Scenery]

class InboxTab(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INBOX_TAB_UNSPECIFIED: _ClassVar[InboxTab]
    INBOX_TAB_ALL: _ClassVar[InboxTab]
    INBOX_TAB_MINE: _ClassVar[InboxTab]
    INBOX_TAB_APPS: _ClassVar[InboxTab]

class ReviewMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REVIEW_MODE_UNSPECIFIED: _ClassVar[ReviewMode]
    REVIEW_MODE_CLOSE_DAY: _ClassVar[ReviewMode]
    REVIEW_MODE_WEEK: _ClassVar[ReviewMode]
    REVIEW_MODE_ESTIMATES: _ClassVar[ReviewMode]

class SettingsPane(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SETTINGS_PANE_UNSPECIFIED: _ClassVar[SettingsPane]
    SETTINGS_PANE_APPEARANCE: _ClassVar[SettingsPane]
    SETTINGS_PANE_HOURS: _ClassVar[SettingsPane]
    SETTINGS_PANE_PLANNING: _ClassVar[SettingsPane]
    SETTINGS_PANE_REMINDERS: _ClassVar[SettingsPane]
    SETTINGS_PANE_CALENDARS: _ClassVar[SettingsPane]
    SETTINGS_PANE_SHARING: _ClassVar[SettingsPane]
    SETTINGS_PANE_DATA: _ClassVar[SettingsPane]
    SETTINGS_PANE_ABOUT: _ClassVar[SettingsPane]

class CalendarViewMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_VIEW_MODE_UNSPECIFIED: _ClassVar[CalendarViewMode]
    CALENDAR_VIEW_MODE_DAY: _ClassVar[CalendarViewMode]
    CALENDAR_VIEW_MODE_WEEK: _ClassVar[CalendarViewMode]
    CALENDAR_VIEW_MODE_MONTH: _ClassVar[CalendarViewMode]

class CalendarLens(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_LENS_UNSPECIFIED: _ClassVar[CalendarLens]
    CALENDAR_LENS_EVERYTHING: _ClassVar[CalendarLens]
    CALENDAR_LENS_NEEDS_ME: _ClassVar[CalendarLens]
    CALENDAR_LENS_JUST_SO_I_KNOW: _ClassVar[CalendarLens]

class CalendarDensity(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_DENSITY_UNSPECIFIED: _ClassVar[CalendarDensity]
    CALENDAR_DENSITY_COMPACT: _ClassVar[CalendarDensity]
    CALENDAR_DENSITY_COMFORTABLE: _ClassVar[CalendarDensity]

class CalendarHours(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CALENDAR_HOURS_UNSPECIFIED: _ClassVar[CalendarHours]
    CALENDAR_HOURS_YOURS: _ClassVar[CalendarHours]
    CALENDAR_HOURS_FULL_DAY: _ClassVar[CalendarHours]

class FyiDisplay(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FYI_DISPLAY_UNSPECIFIED: _ClassVar[FyiDisplay]
    FYI_DISPLAY_LANE: _ClassVar[FyiDisplay]
    FYI_DISPLAY_BLOCKS: _ClassVar[FyiDisplay]
    FYI_DISPLAY_HIDDEN: _ClassVar[FyiDisplay]
SKY_MODE_UNSPECIFIED: SkyMode
SKY_MODE_AUTO: SkyMode
SKY_MODE_DAY: SkyMode
SKY_MODE_NIGHT: SkyMode
SCENERY_UNSPECIFIED: Scenery
SCENERY_FULL: Scenery
SCENERY_REDUCED: Scenery
SCENERY_OFF: Scenery
INBOX_TAB_UNSPECIFIED: InboxTab
INBOX_TAB_ALL: InboxTab
INBOX_TAB_MINE: InboxTab
INBOX_TAB_APPS: InboxTab
REVIEW_MODE_UNSPECIFIED: ReviewMode
REVIEW_MODE_CLOSE_DAY: ReviewMode
REVIEW_MODE_WEEK: ReviewMode
REVIEW_MODE_ESTIMATES: ReviewMode
SETTINGS_PANE_UNSPECIFIED: SettingsPane
SETTINGS_PANE_APPEARANCE: SettingsPane
SETTINGS_PANE_HOURS: SettingsPane
SETTINGS_PANE_PLANNING: SettingsPane
SETTINGS_PANE_REMINDERS: SettingsPane
SETTINGS_PANE_CALENDARS: SettingsPane
SETTINGS_PANE_SHARING: SettingsPane
SETTINGS_PANE_DATA: SettingsPane
SETTINGS_PANE_ABOUT: SettingsPane
CALENDAR_VIEW_MODE_UNSPECIFIED: CalendarViewMode
CALENDAR_VIEW_MODE_DAY: CalendarViewMode
CALENDAR_VIEW_MODE_WEEK: CalendarViewMode
CALENDAR_VIEW_MODE_MONTH: CalendarViewMode
CALENDAR_LENS_UNSPECIFIED: CalendarLens
CALENDAR_LENS_EVERYTHING: CalendarLens
CALENDAR_LENS_NEEDS_ME: CalendarLens
CALENDAR_LENS_JUST_SO_I_KNOW: CalendarLens
CALENDAR_DENSITY_UNSPECIFIED: CalendarDensity
CALENDAR_DENSITY_COMPACT: CalendarDensity
CALENDAR_DENSITY_COMFORTABLE: CalendarDensity
CALENDAR_HOURS_UNSPECIFIED: CalendarHours
CALENDAR_HOURS_YOURS: CalendarHours
CALENDAR_HOURS_FULL_DAY: CalendarHours
FYI_DISPLAY_UNSPECIFIED: FyiDisplay
FYI_DISPLAY_LANE: FyiDisplay
FYI_DISPLAY_BLOCKS: FyiDisplay
FYI_DISPLAY_HIDDEN: FyiDisplay

class PlanningProfile(_message.Message):
    __slots__ = ("id", "timezone", "week_start", "daily_capacity_minutes", "reserve_minutes", "focus_session_minutes", "revision", "updated_at", "default_flexible_minutes")
    ID_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    WEEK_START_FIELD_NUMBER: _ClassVar[int]
    DAILY_CAPACITY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_FLEXIBLE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    timezone: str
    week_start: str
    daily_capacity_minutes: int
    reserve_minutes: int
    focus_session_minutes: int
    revision: int
    updated_at: _timestamp_pb2.Timestamp
    default_flexible_minutes: int
    def __init__(self, id: _Optional[str] = ..., timezone: _Optional[str] = ..., week_start: _Optional[str] = ..., daily_capacity_minutes: _Optional[int] = ..., reserve_minutes: _Optional[int] = ..., focus_session_minutes: _Optional[int] = ..., revision: _Optional[int] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., default_flexible_minutes: _Optional[int] = ...) -> None: ...

class GetProfileRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetProfileResponse(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: PlanningProfile
    def __init__(self, profile: _Optional[_Union[PlanningProfile, _Mapping]] = ...) -> None: ...

class UpdateProfileRequest(_message.Message):
    __slots__ = ("timezone", "week_start", "daily_capacity_minutes", "reserve_minutes", "focus_session_minutes", "expected_revision", "default_flexible_minutes")
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    WEEK_START_FIELD_NUMBER: _ClassVar[int]
    DAILY_CAPACITY_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_FLEXIBLE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    timezone: str
    week_start: str
    daily_capacity_minutes: int
    reserve_minutes: int
    focus_session_minutes: int
    expected_revision: int
    default_flexible_minutes: int
    def __init__(self, timezone: _Optional[str] = ..., week_start: _Optional[str] = ..., daily_capacity_minutes: _Optional[int] = ..., reserve_minutes: _Optional[int] = ..., focus_session_minutes: _Optional[int] = ..., expected_revision: _Optional[int] = ..., default_flexible_minutes: _Optional[int] = ...) -> None: ...

class UpdateProfileResponse(_message.Message):
    __slots__ = ("profile",)
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    profile: PlanningProfile
    def __init__(self, profile: _Optional[_Union[PlanningProfile, _Mapping]] = ...) -> None: ...

class AvailabilityWindow(_message.Message):
    __slots__ = ("id", "weekday", "start_minute", "end_minute", "timezone", "effective_start_date", "effective_end_date", "priority", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    WEEKDAY_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_START_DATE_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_END_DATE_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    weekday: int
    start_minute: int
    end_minute: int
    timezone: str
    effective_start_date: str
    effective_end_date: str
    priority: int
    revision: int
    def __init__(self, id: _Optional[str] = ..., weekday: _Optional[int] = ..., start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ..., timezone: _Optional[str] = ..., effective_start_date: _Optional[str] = ..., effective_end_date: _Optional[str] = ..., priority: _Optional[int] = ..., revision: _Optional[int] = ...) -> None: ...

class AvailabilityException(_message.Message):
    __slots__ = ("id", "date", "start_minute", "end_minute", "kind", "reason", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    date: str
    start_minute: int
    end_minute: int
    kind: str
    reason: str
    revision: int
    def __init__(self, id: _Optional[str] = ..., date: _Optional[str] = ..., start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ..., kind: _Optional[str] = ..., reason: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class ListAvailabilityRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAvailabilityResponse(_message.Message):
    __slots__ = ("windows", "exceptions", "revision", "default_hours")
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    EXCEPTIONS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_HOURS_FIELD_NUMBER: _ClassVar[int]
    windows: _containers.RepeatedCompositeFieldContainer[AvailabilityWindow]
    exceptions: _containers.RepeatedCompositeFieldContainer[AvailabilityException]
    revision: int
    default_hours: bool
    def __init__(self, windows: _Optional[_Iterable[_Union[AvailabilityWindow, _Mapping]]] = ..., exceptions: _Optional[_Iterable[_Union[AvailabilityException, _Mapping]]] = ..., revision: _Optional[int] = ..., default_hours: _Optional[bool] = ...) -> None: ...

class ReplaceAvailabilityRequest(_message.Message):
    __slots__ = ("windows", "exceptions", "expected_revision")
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    EXCEPTIONS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    windows: _containers.RepeatedCompositeFieldContainer[AvailabilityWindow]
    exceptions: _containers.RepeatedCompositeFieldContainer[AvailabilityException]
    expected_revision: int
    def __init__(self, windows: _Optional[_Iterable[_Union[AvailabilityWindow, _Mapping]]] = ..., exceptions: _Optional[_Iterable[_Union[AvailabilityException, _Mapping]]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReplaceAvailabilityResponse(_message.Message):
    __slots__ = ("windows", "exceptions", "revision", "default_hours")
    WINDOWS_FIELD_NUMBER: _ClassVar[int]
    EXCEPTIONS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_HOURS_FIELD_NUMBER: _ClassVar[int]
    windows: _containers.RepeatedCompositeFieldContainer[AvailabilityWindow]
    exceptions: _containers.RepeatedCompositeFieldContainer[AvailabilityException]
    revision: int
    default_hours: bool
    def __init__(self, windows: _Optional[_Iterable[_Union[AvailabilityWindow, _Mapping]]] = ..., exceptions: _Optional[_Iterable[_Union[AvailabilityException, _Mapping]]] = ..., revision: _Optional[int] = ..., default_hours: _Optional[bool] = ...) -> None: ...

class SkyPlace(_message.Message):
    __slots__ = ("name", "latitude", "longitude", "from_device")
    NAME_FIELD_NUMBER: _ClassVar[int]
    LATITUDE_FIELD_NUMBER: _ClassVar[int]
    LONGITUDE_FIELD_NUMBER: _ClassVar[int]
    FROM_DEVICE_FIELD_NUMBER: _ClassVar[int]
    name: str
    latitude: float
    longitude: float
    from_device: bool
    def __init__(self, name: _Optional[str] = ..., latitude: _Optional[float] = ..., longitude: _Optional[float] = ..., from_device: _Optional[bool] = ...) -> None: ...

class AppearancePreferences(_message.Message):
    __slots__ = ("sky_mode", "sky_place", "scenery", "ambient_life", "calm")
    SKY_MODE_FIELD_NUMBER: _ClassVar[int]
    SKY_PLACE_FIELD_NUMBER: _ClassVar[int]
    SCENERY_FIELD_NUMBER: _ClassVar[int]
    AMBIENT_LIFE_FIELD_NUMBER: _ClassVar[int]
    CALM_FIELD_NUMBER: _ClassVar[int]
    sky_mode: SkyMode
    sky_place: SkyPlace
    scenery: Scenery
    ambient_life: bool
    calm: bool
    def __init__(self, sky_mode: _Optional[_Union[SkyMode, str]] = ..., sky_place: _Optional[_Union[SkyPlace, _Mapping]] = ..., scenery: _Optional[_Union[Scenery, str]] = ..., ambient_life: _Optional[bool] = ..., calm: _Optional[bool] = ...) -> None: ...

class NavigationPreferences(_message.Message):
    __slots__ = ("rail_collapsed", "inbox_tab", "inbox_one_at_a_time", "review_mode", "settings_pane")
    RAIL_COLLAPSED_FIELD_NUMBER: _ClassVar[int]
    INBOX_TAB_FIELD_NUMBER: _ClassVar[int]
    INBOX_ONE_AT_A_TIME_FIELD_NUMBER: _ClassVar[int]
    REVIEW_MODE_FIELD_NUMBER: _ClassVar[int]
    SETTINGS_PANE_FIELD_NUMBER: _ClassVar[int]
    rail_collapsed: bool
    inbox_tab: InboxTab
    inbox_one_at_a_time: bool
    review_mode: ReviewMode
    settings_pane: SettingsPane
    def __init__(self, rail_collapsed: _Optional[bool] = ..., inbox_tab: _Optional[_Union[InboxTab, str]] = ..., inbox_one_at_a_time: _Optional[bool] = ..., review_mode: _Optional[_Union[ReviewMode, str]] = ..., settings_pane: _Optional[_Union[SettingsPane, str]] = ...) -> None: ...

class SavedCalendarView(_message.Message):
    __slots__ = ("id", "name", "lens", "hidden_source_ids", "fyi_display", "built_in")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LENS_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_SOURCE_IDS_FIELD_NUMBER: _ClassVar[int]
    FYI_DISPLAY_FIELD_NUMBER: _ClassVar[int]
    BUILT_IN_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    lens: CalendarLens
    hidden_source_ids: _containers.RepeatedScalarFieldContainer[str]
    fyi_display: FyiDisplay
    built_in: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., lens: _Optional[_Union[CalendarLens, str]] = ..., hidden_source_ids: _Optional[_Iterable[str]] = ..., fyi_display: _Optional[_Union[FyiDisplay, str]] = ..., built_in: _Optional[bool] = ...) -> None: ...

class CalendarPreferences(_message.Message):
    __slots__ = ("view", "lens", "density", "hours", "show_weekends", "show_fullness", "fyi_display", "hidden_source_ids", "saved_views", "active_view_id")
    VIEW_FIELD_NUMBER: _ClassVar[int]
    LENS_FIELD_NUMBER: _ClassVar[int]
    DENSITY_FIELD_NUMBER: _ClassVar[int]
    HOURS_FIELD_NUMBER: _ClassVar[int]
    SHOW_WEEKENDS_FIELD_NUMBER: _ClassVar[int]
    SHOW_FULLNESS_FIELD_NUMBER: _ClassVar[int]
    FYI_DISPLAY_FIELD_NUMBER: _ClassVar[int]
    HIDDEN_SOURCE_IDS_FIELD_NUMBER: _ClassVar[int]
    SAVED_VIEWS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_VIEW_ID_FIELD_NUMBER: _ClassVar[int]
    view: CalendarViewMode
    lens: CalendarLens
    density: CalendarDensity
    hours: CalendarHours
    show_weekends: bool
    show_fullness: bool
    fyi_display: FyiDisplay
    hidden_source_ids: _containers.RepeatedScalarFieldContainer[str]
    saved_views: _containers.RepeatedCompositeFieldContainer[SavedCalendarView]
    active_view_id: str
    def __init__(self, view: _Optional[_Union[CalendarViewMode, str]] = ..., lens: _Optional[_Union[CalendarLens, str]] = ..., density: _Optional[_Union[CalendarDensity, str]] = ..., hours: _Optional[_Union[CalendarHours, str]] = ..., show_weekends: _Optional[bool] = ..., show_fullness: _Optional[bool] = ..., fyi_display: _Optional[_Union[FyiDisplay, str]] = ..., hidden_source_ids: _Optional[_Iterable[str]] = ..., saved_views: _Optional[_Iterable[_Union[SavedCalendarView, _Mapping]]] = ..., active_view_id: _Optional[str] = ...) -> None: ...

class PlanningPreferences(_message.Message):
    __slots__ = ("focus_counts_down", "ask_actual_on_finish")
    FOCUS_COUNTS_DOWN_FIELD_NUMBER: _ClassVar[int]
    ASK_ACTUAL_ON_FINISH_FIELD_NUMBER: _ClassVar[int]
    focus_counts_down: bool
    ask_actual_on_finish: bool
    def __init__(self, focus_counts_down: _Optional[bool] = ..., ask_actual_on_finish: _Optional[bool] = ...) -> None: ...

class WorkspacePreferences(_message.Message):
    __slots__ = ("appearance", "navigation", "calendar", "planning", "revision", "updated_at")
    APPEARANCE_FIELD_NUMBER: _ClassVar[int]
    NAVIGATION_FIELD_NUMBER: _ClassVar[int]
    CALENDAR_FIELD_NUMBER: _ClassVar[int]
    PLANNING_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    appearance: AppearancePreferences
    navigation: NavigationPreferences
    calendar: CalendarPreferences
    planning: PlanningPreferences
    revision: int
    updated_at: _timestamp_pb2.Timestamp
    def __init__(self, appearance: _Optional[_Union[AppearancePreferences, _Mapping]] = ..., navigation: _Optional[_Union[NavigationPreferences, _Mapping]] = ..., calendar: _Optional[_Union[CalendarPreferences, _Mapping]] = ..., planning: _Optional[_Union[PlanningPreferences, _Mapping]] = ..., revision: _Optional[int] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetPreferencesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetPreferencesResponse(_message.Message):
    __slots__ = ("preferences",)
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    preferences: WorkspacePreferences
    def __init__(self, preferences: _Optional[_Union[WorkspacePreferences, _Mapping]] = ...) -> None: ...

class UpdatePreferencesRequest(_message.Message):
    __slots__ = ("preferences", "expected_revision", "sections")
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    preferences: WorkspacePreferences
    expected_revision: int
    sections: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, preferences: _Optional[_Union[WorkspacePreferences, _Mapping]] = ..., expected_revision: _Optional[int] = ..., sections: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdatePreferencesResponse(_message.Message):
    __slots__ = ("preferences",)
    PREFERENCES_FIELD_NUMBER: _ClassVar[int]
    preferences: WorkspacePreferences
    def __init__(self, preferences: _Optional[_Union[WorkspacePreferences, _Mapping]] = ...) -> None: ...
