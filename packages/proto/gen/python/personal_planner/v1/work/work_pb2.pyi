import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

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

class WorkItemListScope(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    WORK_ITEM_LIST_SCOPE_UNSPECIFIED: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_ACTIVE: _ClassVar[WorkItemListScope]
    WORK_ITEM_LIST_SCOPE_COMPLETED: _ClassVar[WorkItemListScope]
WORK_ITEM_STATUS_UNSPECIFIED: WorkItemStatus
WORK_ITEM_STATUS_OPEN: WorkItemStatus
WORK_ITEM_STATUS_IN_PROGRESS: WorkItemStatus
WORK_ITEM_STATUS_BLOCKED: WorkItemStatus
WORK_ITEM_STATUS_COMPLETE: WorkItemStatus
WORK_ITEM_STATUS_CANCELLED: WorkItemStatus
WORK_ITEM_STATUS_ARCHIVED: WorkItemStatus
WORK_ITEM_STATUS_SOURCE_MANAGED: WorkItemStatus
WORK_ITEM_STATUS_SOURCE_RELEASED: WorkItemStatus
WORK_ITEM_LIST_SCOPE_UNSPECIFIED: WorkItemListScope
WORK_ITEM_LIST_SCOPE_ACTIVE: WorkItemListScope
WORK_ITEM_LIST_SCOPE_COMPLETED: WorkItemListScope

class WorkItem(_message.Message):
    __slots__ = ("id", "title", "description", "remaining_minutes", "source_label", "created_at", "updated_at", "status", "readiness")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    description: str
    remaining_minutes: int
    source_label: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    status: WorkItemStatus
    readiness: WorkReadiness
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., remaining_minutes: _Optional[int] = ..., source_label: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., status: _Optional[_Union[WorkItemStatus, str]] = ..., readiness: _Optional[_Union[WorkReadiness, _Mapping]] = ...) -> None: ...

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
    __slots__ = ("work_item",)
    WORK_ITEM_FIELD_NUMBER: _ClassVar[int]
    work_item: WorkItem
    def __init__(self, work_item: _Optional[_Union[WorkItem, _Mapping]] = ...) -> None: ...

class GetTodayPlanRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class TodayPlanEntry(_message.Message):
    __slots__ = ("work_item_id", "title", "source_label", "start_minutes", "duration_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    START_MINUTES_FIELD_NUMBER: _ClassVar[int]
    DURATION_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    source_label: str
    start_minutes: int
    duration_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., source_label: _Optional[str] = ..., start_minutes: _Optional[int] = ..., duration_minutes: _Optional[int] = ...) -> None: ...

class GetTodayPlanResponse(_message.Message):
    __slots__ = ("entries", "planned_minutes", "available_minutes", "breathing_room_minutes")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    BREATHING_ROOM_MINUTES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[TodayPlanEntry]
    planned_minutes: int
    available_minutes: int
    breathing_room_minutes: int
    def __init__(self, entries: _Optional[_Iterable[_Union[TodayPlanEntry, _Mapping]]] = ..., planned_minutes: _Optional[int] = ..., available_minutes: _Optional[int] = ..., breathing_room_minutes: _Optional[int] = ...) -> None: ...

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
