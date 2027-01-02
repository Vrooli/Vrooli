from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListCapturesRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_slug")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    scenario_slug: str
    def __init__(self, repository_id: _Optional[int] = ..., scenario_slug: _Optional[str] = ...) -> None: ...

class ListCapturesResponse(_message.Message):
    __slots__ = ("snapshots", "total", "staleness")
    SNAPSHOTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    STALENESS_FIELD_NUMBER: _ClassVar[int]
    snapshots: _containers.RepeatedCompositeFieldContainer[SnapshotMeta]
    total: int
    staleness: SnapshotStalenessInfo
    def __init__(self, snapshots: _Optional[_Iterable[_Union[SnapshotMeta, _Mapping]]] = ..., total: _Optional[int] = ..., staleness: _Optional[_Union[SnapshotStalenessInfo, _Mapping]] = ...) -> None: ...

class GetCaptureDetailRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_slug", "capture_id")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    scenario_slug: str
    capture_id: str
    def __init__(self, repository_id: _Optional[int] = ..., scenario_slug: _Optional[str] = ..., capture_id: _Optional[str] = ...) -> None: ...

class GetCaptureDetailResponse(_message.Message):
    __slots__ = ("snapshot", "screenshots", "videos")
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOTS_FIELD_NUMBER: _ClassVar[int]
    VIDEOS_FIELD_NUMBER: _ClassVar[int]
    snapshot: SnapshotMeta
    screenshots: _containers.RepeatedCompositeFieldContainer[SnapshotFile]
    videos: _containers.RepeatedCompositeFieldContainer[SnapshotFile]
    def __init__(self, snapshot: _Optional[_Union[SnapshotMeta, _Mapping]] = ..., screenshots: _Optional[_Iterable[_Union[SnapshotFile, _Mapping]]] = ..., videos: _Optional[_Iterable[_Union[SnapshotFile, _Mapping]]] = ...) -> None: ...

class GetStorageStatsRequest(_message.Message):
    __slots__ = ("repository_id",)
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    def __init__(self, repository_id: _Optional[int] = ...) -> None: ...

class StorageStats(_message.Message):
    __slots__ = ("total_size_bytes", "snapshot_count", "per_scenario")
    TOTAL_SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_COUNT_FIELD_NUMBER: _ClassVar[int]
    PER_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    total_size_bytes: int
    snapshot_count: int
    per_scenario: _containers.RepeatedCompositeFieldContainer[ScenarioStorageBreakdown]
    def __init__(self, total_size_bytes: _Optional[int] = ..., snapshot_count: _Optional[int] = ..., per_scenario: _Optional[_Iterable[_Union[ScenarioStorageBreakdown, _Mapping]]] = ...) -> None: ...

class ScenarioStorageBreakdown(_message.Message):
    __slots__ = ("scenario_slug", "snapshot_count", "size_bytes")
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_COUNT_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    scenario_slug: str
    snapshot_count: int
    size_bytes: int
    def __init__(self, scenario_slug: _Optional[str] = ..., snapshot_count: _Optional[int] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class GetScreenshotPathRequest(_message.Message):
    __slots__ = ("repository_id", "scenario_slug", "capture_id", "filename")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    repository_id: int
    scenario_slug: str
    capture_id: str
    filename: str
    def __init__(self, repository_id: _Optional[int] = ..., scenario_slug: _Optional[str] = ..., capture_id: _Optional[str] = ..., filename: _Optional[str] = ...) -> None: ...

class GetScreenshotPathResponse(_message.Message):
    __slots__ = ("path",)
    PATH_FIELD_NUMBER: _ClassVar[int]
    path: str
    def __init__(self, path: _Optional[str] = ...) -> None: ...

class SnapshotMeta(_message.Message):
    __slots__ = ("id", "scenario_slug", "role", "commit_hash", "trigger_type", "pages", "screenshot_count", "video_count", "video_status", "created_at", "size_bytes", "status", "error", "presets", "page_discovery_method")
    ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_TYPE_FIELD_NUMBER: _ClassVar[int]
    PAGES_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_COUNT_FIELD_NUMBER: _ClassVar[int]
    VIDEO_COUNT_FIELD_NUMBER: _ClassVar[int]
    VIDEO_STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    PRESETS_FIELD_NUMBER: _ClassVar[int]
    PAGE_DISCOVERY_METHOD_FIELD_NUMBER: _ClassVar[int]
    id: str
    scenario_slug: str
    role: str
    commit_hash: str
    trigger_type: str
    pages: _containers.RepeatedScalarFieldContainer[str]
    screenshot_count: int
    video_count: int
    video_status: str
    created_at: str
    size_bytes: int
    status: str
    error: str
    presets: _containers.RepeatedCompositeFieldContainer[CapturePreset]
    page_discovery_method: str
    def __init__(self, id: _Optional[str] = ..., scenario_slug: _Optional[str] = ..., role: _Optional[str] = ..., commit_hash: _Optional[str] = ..., trigger_type: _Optional[str] = ..., pages: _Optional[_Iterable[str]] = ..., screenshot_count: _Optional[int] = ..., video_count: _Optional[int] = ..., video_status: _Optional[str] = ..., created_at: _Optional[str] = ..., size_bytes: _Optional[int] = ..., status: _Optional[str] = ..., error: _Optional[str] = ..., presets: _Optional[_Iterable[_Union[CapturePreset, _Mapping]]] = ..., page_discovery_method: _Optional[str] = ...) -> None: ...

class CapturePreset(_message.Message):
    __slots__ = ("name", "width", "height", "theme")
    NAME_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    name: str
    width: int
    height: int
    theme: str
    def __init__(self, name: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., theme: _Optional[str] = ...) -> None: ...

class SnapshotStalenessInfo(_message.Message):
    __slots__ = ("is_stale", "last_file_change", "capture_created_at")
    IS_STALE_FIELD_NUMBER: _ClassVar[int]
    LAST_FILE_CHANGE_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    is_stale: bool
    last_file_change: str
    capture_created_at: str
    def __init__(self, is_stale: _Optional[bool] = ..., last_file_change: _Optional[str] = ..., capture_created_at: _Optional[str] = ...) -> None: ...

class SnapshotFile(_message.Message):
    __slots__ = ("filename", "page_path", "page_label", "width", "height", "viewport_width", "viewport_height", "theme", "size_bytes")
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    PAGE_PATH_FIELD_NUMBER: _ClassVar[int]
    PAGE_LABEL_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_WIDTH_FIELD_NUMBER: _ClassVar[int]
    VIEWPORT_HEIGHT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    filename: str
    page_path: str
    page_label: str
    width: int
    height: int
    viewport_width: int
    viewport_height: int
    theme: str
    size_bytes: int
    def __init__(self, filename: _Optional[str] = ..., page_path: _Optional[str] = ..., page_label: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., viewport_width: _Optional[int] = ..., viewport_height: _Optional[int] = ..., theme: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...
