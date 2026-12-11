from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SectionState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SECTION_STATE_UNSPECIFIED: _ClassVar[SectionState]
    SECTION_STATE_AVAILABLE: _ClassVar[SectionState]
    SECTION_STATE_EMPTY: _ClassVar[SectionState]
    SECTION_STATE_PARTIAL: _ClassVar[SectionState]
    SECTION_STATE_UNAVAILABLE: _ClassVar[SectionState]
SECTION_STATE_UNSPECIFIED: SectionState
SECTION_STATE_AVAILABLE: SectionState
SECTION_STATE_EMPTY: SectionState
SECTION_STATE_PARTIAL: SectionState
SECTION_STATE_UNAVAILABLE: SectionState

class GetLibraryHealthRequest(_message.Message):
    __slots__ = ("activity_days",)
    ACTIVITY_DAYS_FIELD_NUMBER: _ClassVar[int]
    activity_days: int
    def __init__(self, activity_days: _Optional[int] = ...) -> None: ...

class HealthMetric(_message.Message):
    __slots__ = ("key", "label", "value", "total", "detail")
    KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    key: str
    label: str
    value: int
    total: int
    detail: str
    def __init__(self, key: _Optional[str] = ..., label: _Optional[str] = ..., value: _Optional[int] = ..., total: _Optional[int] = ..., detail: _Optional[str] = ...) -> None: ...

class HealthSection(_message.Message):
    __slots__ = ("state", "reason", "metrics", "generated_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    state: SectionState
    reason: str
    metrics: _containers.RepeatedCompositeFieldContainer[HealthMetric]
    generated_at: str
    def __init__(self, state: _Optional[_Union[SectionState, str]] = ..., reason: _Optional[str] = ..., metrics: _Optional[_Iterable[_Union[HealthMetric, _Mapping]]] = ..., generated_at: _Optional[str] = ...) -> None: ...

class HealthOverview(_message.Message):
    __slots__ = ("assets", "published", "workspaces", "findings_open", "coverage_rows")
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_FIELD_NUMBER: _ClassVar[int]
    WORKSPACES_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_OPEN_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_ROWS_FIELD_NUMBER: _ClassVar[int]
    assets: int
    published: int
    workspaces: int
    findings_open: int
    coverage_rows: int
    def __init__(self, assets: _Optional[int] = ..., published: _Optional[int] = ..., workspaces: _Optional[int] = ..., findings_open: _Optional[int] = ..., coverage_rows: _Optional[int] = ...) -> None: ...

class LibraryHealth(_message.Message):
    __slots__ = ("overview", "quality", "activity", "services", "counts", "generated_at")
    OVERVIEW_FIELD_NUMBER: _ClassVar[int]
    QUALITY_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    SERVICES_FIELD_NUMBER: _ClassVar[int]
    COUNTS_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    overview: HealthSection
    quality: HealthSection
    activity: HealthSection
    services: HealthSection
    counts: HealthOverview
    generated_at: str
    def __init__(self, overview: _Optional[_Union[HealthSection, _Mapping]] = ..., quality: _Optional[_Union[HealthSection, _Mapping]] = ..., activity: _Optional[_Union[HealthSection, _Mapping]] = ..., services: _Optional[_Union[HealthSection, _Mapping]] = ..., counts: _Optional[_Union[HealthOverview, _Mapping]] = ..., generated_at: _Optional[str] = ...) -> None: ...

class GetLibraryHealthResponse(_message.Message):
    __slots__ = ("health",)
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    health: LibraryHealth
    def __init__(self, health: _Optional[_Union[LibraryHealth, _Mapping]] = ...) -> None: ...
