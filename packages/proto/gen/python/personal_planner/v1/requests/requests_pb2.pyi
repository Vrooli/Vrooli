import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PlacementHint(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PLACEMENT_HINT_UNSPECIFIED: _ClassVar[PlacementHint]
    PLACEMENT_HINT_AUTO: _ClassVar[PlacementHint]
    PLACEMENT_HINT_ASK: _ClassVar[PlacementHint]

class TimeRequestState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TIME_REQUEST_STATE_UNSPECIFIED: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_PLACED: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_WAITING_FOR_OWNER: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_UNPLACEABLE: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_DECLINED: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_DONE: _ClassVar[TimeRequestState]
    TIME_REQUEST_STATE_WITHDRAWN: _ClassVar[TimeRequestState]

class AppPolicy(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APP_POLICY_UNSPECIFIED: _ClassVar[AppPolicy]
    APP_POLICY_AUTO: _ClassVar[AppPolicy]
    APP_POLICY_ASK: _ClassVar[AppPolicy]
    APP_POLICY_OFF: _ClassVar[AppPolicy]
PLACEMENT_HINT_UNSPECIFIED: PlacementHint
PLACEMENT_HINT_AUTO: PlacementHint
PLACEMENT_HINT_ASK: PlacementHint
TIME_REQUEST_STATE_UNSPECIFIED: TimeRequestState
TIME_REQUEST_STATE_PLACED: TimeRequestState
TIME_REQUEST_STATE_WAITING_FOR_OWNER: TimeRequestState
TIME_REQUEST_STATE_UNPLACEABLE: TimeRequestState
TIME_REQUEST_STATE_DECLINED: TimeRequestState
TIME_REQUEST_STATE_DONE: TimeRequestState
TIME_REQUEST_STATE_WITHDRAWN: TimeRequestState
APP_POLICY_UNSPECIFIED: AppPolicy
APP_POLICY_AUTO: AppPolicy
APP_POLICY_ASK: AppPolicy
APP_POLICY_OFF: AppPolicy

class PreferredWindow(_message.Message):
    __slots__ = ("weekdays", "start_minute", "end_minute", "strength")
    WEEKDAYS_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    weekdays: _containers.RepeatedScalarFieldContainer[int]
    start_minute: int
    end_minute: int
    strength: float
    def __init__(self, weekdays: _Optional[_Iterable[int]] = ..., start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ..., strength: _Optional[float] = ...) -> None: ...

class UpsertTimeRequestRequest(_message.Message):
    __slots__ = ("external_id", "source_revision", "title", "note", "open_url", "kind", "minutes", "earliest_local_date", "due_local_date", "preferred", "needs_me", "placement_hint", "not_before_minute", "not_after_minute")
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    OPEN_URL_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    EARLIEST_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    DUE_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_FIELD_NUMBER: _ClassVar[int]
    NEEDS_ME_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_HINT_FIELD_NUMBER: _ClassVar[int]
    NOT_BEFORE_MINUTE_FIELD_NUMBER: _ClassVar[int]
    NOT_AFTER_MINUTE_FIELD_NUMBER: _ClassVar[int]
    external_id: str
    source_revision: str
    title: str
    note: str
    open_url: str
    kind: str
    minutes: int
    earliest_local_date: str
    due_local_date: str
    preferred: _containers.RepeatedCompositeFieldContainer[PreferredWindow]
    needs_me: bool
    placement_hint: PlacementHint
    not_before_minute: int
    not_after_minute: int
    def __init__(self, external_id: _Optional[str] = ..., source_revision: _Optional[str] = ..., title: _Optional[str] = ..., note: _Optional[str] = ..., open_url: _Optional[str] = ..., kind: _Optional[str] = ..., minutes: _Optional[int] = ..., earliest_local_date: _Optional[str] = ..., due_local_date: _Optional[str] = ..., preferred: _Optional[_Iterable[_Union[PreferredWindow, _Mapping]]] = ..., needs_me: _Optional[bool] = ..., placement_hint: _Optional[_Union[PlacementHint, str]] = ..., not_before_minute: _Optional[int] = ..., not_after_minute: _Optional[int] = ...) -> None: ...

class UpsertTimeRequestResponse(_message.Message):
    __slots__ = ("request",)
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    request: TimeRequestView
    def __init__(self, request: _Optional[_Union[TimeRequestView, _Mapping]] = ...) -> None: ...

class WithdrawTimeRequestRequest(_message.Message):
    __slots__ = ("external_id",)
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    external_id: str
    def __init__(self, external_id: _Optional[str] = ...) -> None: ...

class WithdrawTimeRequestResponse(_message.Message):
    __slots__ = ("request",)
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    request: TimeRequestView
    def __init__(self, request: _Optional[_Union[TimeRequestView, _Mapping]] = ...) -> None: ...

class GetTimeRequestRequest(_message.Message):
    __slots__ = ("external_id", "app_id")
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    external_id: str
    app_id: str
    def __init__(self, external_id: _Optional[str] = ..., app_id: _Optional[str] = ...) -> None: ...

class GetTimeRequestResponse(_message.Message):
    __slots__ = ("request",)
    REQUEST_FIELD_NUMBER: _ClassVar[int]
    request: TimeRequestView
    def __init__(self, request: _Optional[_Union[TimeRequestView, _Mapping]] = ...) -> None: ...

class ListTimeRequestsRequest(_message.Message):
    __slots__ = ("since_revision", "app_id")
    SINCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    since_revision: int
    app_id: str
    def __init__(self, since_revision: _Optional[int] = ..., app_id: _Optional[str] = ...) -> None: ...

class ListTimeRequestsResponse(_message.Message):
    __slots__ = ("requests", "revision")
    REQUESTS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    requests: _containers.RepeatedCompositeFieldContainer[TimeRequestView]
    revision: int
    def __init__(self, requests: _Optional[_Iterable[_Union[TimeRequestView, _Mapping]]] = ..., revision: _Optional[int] = ...) -> None: ...

class TimeRequestPlacement(_message.Message):
    __slots__ = ("local_date", "start_minute", "minutes", "pinned")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minute: int
    minutes: int
    pinned: bool
    def __init__(self, local_date: _Optional[str] = ..., start_minute: _Optional[int] = ..., minutes: _Optional[int] = ..., pinned: _Optional[bool] = ...) -> None: ...

class TimeRequestView(_message.Message):
    __slots__ = ("id", "app_id", "external_id", "source_revision", "title", "kind", "minutes", "state", "placements", "planner_reminds", "revision", "due_local_date", "unfit_reason", "needs_me", "updated_at", "work_item_id", "open_url", "note")
    ID_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PLACEMENTS_FIELD_NUMBER: _ClassVar[int]
    PLANNER_REMINDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    DUE_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    UNFIT_REASON_FIELD_NUMBER: _ClassVar[int]
    NEEDS_ME_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    OPEN_URL_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    id: str
    app_id: str
    external_id: str
    source_revision: str
    title: str
    kind: str
    minutes: int
    state: TimeRequestState
    placements: _containers.RepeatedCompositeFieldContainer[TimeRequestPlacement]
    planner_reminds: bool
    revision: int
    due_local_date: str
    unfit_reason: str
    needs_me: bool
    updated_at: _timestamp_pb2.Timestamp
    work_item_id: str
    open_url: str
    note: str
    def __init__(self, id: _Optional[str] = ..., app_id: _Optional[str] = ..., external_id: _Optional[str] = ..., source_revision: _Optional[str] = ..., title: _Optional[str] = ..., kind: _Optional[str] = ..., minutes: _Optional[int] = ..., state: _Optional[_Union[TimeRequestState, str]] = ..., placements: _Optional[_Iterable[_Union[TimeRequestPlacement, _Mapping]]] = ..., planner_reminds: _Optional[bool] = ..., revision: _Optional[int] = ..., due_local_date: _Optional[str] = ..., unfit_reason: _Optional[str] = ..., needs_me: _Optional[bool] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., work_item_id: _Optional[str] = ..., open_url: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class RequestKind(_message.Message):
    __slots__ = ("id", "label", "default_minutes")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_MINUTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    default_minutes: int
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., default_minutes: _Optional[int] = ...) -> None: ...

class RequestApp(_message.Message):
    __slots__ = ("id", "display_name", "color_token", "default_policy", "policy", "effective_policy", "kinds", "needs_me_default", "requests_time", "open_requests")
    ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_POLICY_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_POLICY_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    NEEDS_ME_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    REQUESTS_TIME_FIELD_NUMBER: _ClassVar[int]
    OPEN_REQUESTS_FIELD_NUMBER: _ClassVar[int]
    id: str
    display_name: str
    color_token: str
    default_policy: AppPolicy
    policy: AppPolicy
    effective_policy: AppPolicy
    kinds: _containers.RepeatedCompositeFieldContainer[RequestKind]
    needs_me_default: bool
    requests_time: bool
    open_requests: int
    def __init__(self, id: _Optional[str] = ..., display_name: _Optional[str] = ..., color_token: _Optional[str] = ..., default_policy: _Optional[_Union[AppPolicy, str]] = ..., policy: _Optional[_Union[AppPolicy, str]] = ..., effective_policy: _Optional[_Union[AppPolicy, str]] = ..., kinds: _Optional[_Iterable[_Union[RequestKind, _Mapping]]] = ..., needs_me_default: _Optional[bool] = ..., requests_time: _Optional[bool] = ..., open_requests: _Optional[int] = ...) -> None: ...

class ListRequestAppsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListRequestAppsResponse(_message.Message):
    __slots__ = ("apps",)
    APPS_FIELD_NUMBER: _ClassVar[int]
    apps: _containers.RepeatedCompositeFieldContainer[RequestApp]
    def __init__(self, apps: _Optional[_Iterable[_Union[RequestApp, _Mapping]]] = ...) -> None: ...

class SetRequestAppPolicyRequest(_message.Message):
    __slots__ = ("app_id", "policy")
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    app_id: str
    policy: AppPolicy
    def __init__(self, app_id: _Optional[str] = ..., policy: _Optional[_Union[AppPolicy, str]] = ...) -> None: ...

class SetRequestAppPolicyResponse(_message.Message):
    __slots__ = ("app",)
    APP_FIELD_NUMBER: _ClassVar[int]
    app: RequestApp
    def __init__(self, app: _Optional[_Union[RequestApp, _Mapping]] = ...) -> None: ...
