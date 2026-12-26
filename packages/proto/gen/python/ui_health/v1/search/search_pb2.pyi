from ui_health.v1.contracts.provenance import provenance_pb2 as _provenance_pb2
from ui_health.v1.contracts.widget import widget_pb2 as _widget_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Mode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MODE_UNSPECIFIED: _ClassVar[Mode]
    MODE_AI: _ClassVar[Mode]
    MODE_TEXT: _ClassVar[Mode]

class SurfaceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SURFACE_KIND_UNSPECIFIED: _ClassVar[SurfaceKind]
    SURFACE_KIND_COMPONENT: _ClassVar[SurfaceKind]
    SURFACE_KIND_PAGE: _ClassVar[SurfaceKind]
    SURFACE_KIND_FEATURE: _ClassVar[SurfaceKind]
    SURFACE_KIND_HOOK: _ClassVar[SurfaceKind]
    SURFACE_KIND_LAYOUT: _ClassVar[SurfaceKind]
    SURFACE_KIND_OTHER: _ClassVar[SurfaceKind]
MODE_UNSPECIFIED: Mode
MODE_AI: Mode
MODE_TEXT: Mode
SURFACE_KIND_UNSPECIFIED: SurfaceKind
SURFACE_KIND_COMPONENT: SurfaceKind
SURFACE_KIND_PAGE: SurfaceKind
SURFACE_KIND_FEATURE: SurfaceKind
SURFACE_KIND_HOOK: SurfaceKind
SURFACE_KIND_LAYOUT: SurfaceKind
SURFACE_KIND_OTHER: SurfaceKind

class SearchRequest(_message.Message):
    __slots__ = ("query", "limit", "mode")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    query: str
    limit: int
    mode: Mode
    def __init__(self, query: _Optional[str] = ..., limit: _Optional[int] = ..., mode: _Optional[_Union[Mode, str]] = ...) -> None: ...

class SearchResult(_message.Message):
    __slots__ = ("scenario", "slot", "kind", "display_name", "description", "file_path", "score", "provenance", "widget", "observed_route", "observed_link_text", "observed_page_title", "observed_at", "reachable", "http_status")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SLOT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    WIDGET_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_ROUTE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_LINK_TEXT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_PAGE_TITLE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    REACHABLE_FIELD_NUMBER: _ClassVar[int]
    HTTP_STATUS_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    slot: str
    kind: SurfaceKind
    display_name: str
    description: str
    file_path: str
    score: float
    provenance: _provenance_pb2.ComponentProvenance
    widget: _widget_pb2.WidgetDeclaration
    observed_route: str
    observed_link_text: str
    observed_page_title: str
    observed_at: str
    reachable: bool
    http_status: int
    def __init__(self, scenario: _Optional[str] = ..., slot: _Optional[str] = ..., kind: _Optional[_Union[SurfaceKind, str]] = ..., display_name: _Optional[str] = ..., description: _Optional[str] = ..., file_path: _Optional[str] = ..., score: _Optional[float] = ..., provenance: _Optional[_Union[_provenance_pb2.ComponentProvenance, _Mapping]] = ..., widget: _Optional[_Union[_widget_pb2.WidgetDeclaration, _Mapping]] = ..., observed_route: _Optional[str] = ..., observed_link_text: _Optional[str] = ..., observed_page_title: _Optional[str] = ..., observed_at: _Optional[str] = ..., reachable: _Optional[bool] = ..., http_status: _Optional[int] = ...) -> None: ...

class SearchResponse(_message.Message):
    __slots__ = ("results", "mode_used", "indexed_count")
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    MODE_USED_FIELD_NUMBER: _ClassVar[int]
    INDEXED_COUNT_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[SearchResult]
    mode_used: Mode
    indexed_count: int
    def __init__(self, results: _Optional[_Iterable[_Union[SearchResult, _Mapping]]] = ..., mode_used: _Optional[_Union[Mode, str]] = ..., indexed_count: _Optional[int] = ...) -> None: ...

class StatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class StatusResponse(_message.Message):
    __slots__ = ("available", "ollama", "qdrant", "indexed_count", "last_reconcile_at", "last_reconcile_outcome", "backends_reachable")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    OLLAMA_FIELD_NUMBER: _ClassVar[int]
    QDRANT_FIELD_NUMBER: _ClassVar[int]
    INDEXED_COUNT_FIELD_NUMBER: _ClassVar[int]
    LAST_RECONCILE_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_RECONCILE_OUTCOME_FIELD_NUMBER: _ClassVar[int]
    BACKENDS_REACHABLE_FIELD_NUMBER: _ClassVar[int]
    available: bool
    ollama: bool
    qdrant: bool
    indexed_count: int
    last_reconcile_at: str
    last_reconcile_outcome: str
    backends_reachable: bool
    def __init__(self, available: _Optional[bool] = ..., ollama: _Optional[bool] = ..., qdrant: _Optional[bool] = ..., indexed_count: _Optional[int] = ..., last_reconcile_at: _Optional[str] = ..., last_reconcile_outcome: _Optional[str] = ..., backends_reachable: _Optional[bool] = ...) -> None: ...

class SearchUISubstrateRequest(_message.Message):
    __slots__ = ("query", "scenario", "limit")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    query: str
    scenario: str
    limit: int
    def __init__(self, query: _Optional[str] = ..., scenario: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class UISubstrateEvidence(_message.Message):
    __slots__ = ("path", "line", "sha256", "role")
    PATH_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    path: str
    line: int
    sha256: str
    role: str
    def __init__(self, path: _Optional[str] = ..., line: _Optional[int] = ..., sha256: _Optional[str] = ..., role: _Optional[str] = ...) -> None: ...

class UISubstrateResult(_message.Message):
    __slots__ = ("id", "title", "text", "path", "category", "score", "attestation", "evidence")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    ATTESTATION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    text: str
    path: str
    category: str
    score: float
    attestation: str
    evidence: _containers.RepeatedCompositeFieldContainer[UISubstrateEvidence]
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., text: _Optional[str] = ..., path: _Optional[str] = ..., category: _Optional[str] = ..., score: _Optional[float] = ..., attestation: _Optional[str] = ..., evidence: _Optional[_Iterable[_Union[UISubstrateEvidence, _Mapping]]] = ...) -> None: ...

class UISubstrateDegradation(_message.Message):
    __slots__ = ("code", "message")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    code: str
    message: str
    def __init__(self, code: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

class SearchUISubstrateResponse(_message.Message):
    __slots__ = ("results", "degradations", "scope")
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[UISubstrateResult]
    degradations: _containers.RepeatedCompositeFieldContainer[UISubstrateDegradation]
    scope: str
    def __init__(self, results: _Optional[_Iterable[_Union[UISubstrateResult, _Mapping]]] = ..., degradations: _Optional[_Iterable[_Union[UISubstrateDegradation, _Mapping]]] = ..., scope: _Optional[str] = ...) -> None: ...
