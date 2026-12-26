from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SearchKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SEARCH_KIND_UNSPECIFIED: _ClassVar[SearchKind]
    SEARCH_KIND_WORKSPACE: _ClassVar[SearchKind]
    SEARCH_KIND_PAGE: _ClassVar[SearchKind]
    SEARCH_KIND_DISPLAY: _ClassVar[SearchKind]
    SEARCH_KIND_STATE: _ClassVar[SearchKind]
    SEARCH_KIND_PAGE_TYPE: _ClassVar[SearchKind]
    SEARCH_KIND_ASSET: _ClassVar[SearchKind]
    SEARCH_KIND_COMMAND: _ClassVar[SearchKind]
    SEARCH_KIND_EVIDENCE: _ClassVar[SearchKind]

class SearchAvailability(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SEARCH_AVAILABILITY_UNSPECIFIED: _ClassVar[SearchAvailability]
    SEARCH_AVAILABILITY_AVAILABLE: _ClassVar[SearchAvailability]
    SEARCH_AVAILABILITY_DRAFT: _ClassVar[SearchAvailability]
    SEARCH_AVAILABILITY_PLANNED: _ClassVar[SearchAvailability]
    SEARCH_AVAILABILITY_UNAVAILABLE: _ClassVar[SearchAvailability]

class SemanticLegState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SEMANTIC_LEG_STATE_UNSPECIFIED: _ClassVar[SemanticLegState]
    SEMANTIC_LEG_STATE_READY: _ClassVar[SemanticLegState]
    SEMANTIC_LEG_STATE_DEGRADED: _ClassVar[SemanticLegState]
    SEMANTIC_LEG_STATE_DISABLED: _ClassVar[SemanticLegState]
SEARCH_KIND_UNSPECIFIED: SearchKind
SEARCH_KIND_WORKSPACE: SearchKind
SEARCH_KIND_PAGE: SearchKind
SEARCH_KIND_DISPLAY: SearchKind
SEARCH_KIND_STATE: SearchKind
SEARCH_KIND_PAGE_TYPE: SearchKind
SEARCH_KIND_ASSET: SearchKind
SEARCH_KIND_COMMAND: SearchKind
SEARCH_KIND_EVIDENCE: SearchKind
SEARCH_AVAILABILITY_UNSPECIFIED: SearchAvailability
SEARCH_AVAILABILITY_AVAILABLE: SearchAvailability
SEARCH_AVAILABILITY_DRAFT: SearchAvailability
SEARCH_AVAILABILITY_PLANNED: SearchAvailability
SEARCH_AVAILABILITY_UNAVAILABLE: SearchAvailability
SEMANTIC_LEG_STATE_UNSPECIFIED: SemanticLegState
SEMANTIC_LEG_STATE_READY: SemanticLegState
SEMANTIC_LEG_STATE_DEGRADED: SemanticLegState
SEMANTIC_LEG_STATE_DISABLED: SemanticLegState

class SearchResult(_message.Message):
    __slots__ = ("id", "kind", "title", "subtitle", "snippet", "href", "score", "availability", "badges", "relations")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    SNIPPET_FIELD_NUMBER: _ClassVar[int]
    HREF_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    BADGES_FIELD_NUMBER: _ClassVar[int]
    RELATIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: SearchKind
    title: str
    subtitle: str
    snippet: str
    href: str
    score: float
    availability: SearchAvailability
    badges: _containers.RepeatedScalarFieldContainer[str]
    relations: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[SearchKind, str]] = ..., title: _Optional[str] = ..., subtitle: _Optional[str] = ..., snippet: _Optional[str] = ..., href: _Optional[str] = ..., score: _Optional[float] = ..., availability: _Optional[_Union[SearchAvailability, str]] = ..., badges: _Optional[_Iterable[str]] = ..., relations: _Optional[_Iterable[str]] = ...) -> None: ...

class SearchFacetValue(_message.Message):
    __slots__ = ("value", "label", "count")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    value: str
    label: str
    count: int
    def __init__(self, value: _Optional[str] = ..., label: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class SearchFacet(_message.Message):
    __slots__ = ("key", "label", "values")
    KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    key: str
    label: str
    values: _containers.RepeatedCompositeFieldContainer[SearchFacetValue]
    def __init__(self, key: _Optional[str] = ..., label: _Optional[str] = ..., values: _Optional[_Iterable[_Union[SearchFacetValue, _Mapping]]] = ...) -> None: ...

class SearchRequest(_message.Message):
    __slots__ = ("query", "kinds", "limit", "ask")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    ASK_FIELD_NUMBER: _ClassVar[int]
    query: str
    kinds: _containers.RepeatedScalarFieldContainer[SearchKind]
    limit: int
    ask: bool
    def __init__(self, query: _Optional[str] = ..., kinds: _Optional[_Iterable[_Union[SearchKind, str]]] = ..., limit: _Optional[int] = ..., ask: _Optional[bool] = ...) -> None: ...

class SearchResponse(_message.Message):
    __slots__ = ("query", "results", "facets", "total", "took_ms", "status", "answer")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    FACETS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    TOOK_MS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ANSWER_FIELD_NUMBER: _ClassVar[int]
    query: str
    results: _containers.RepeatedCompositeFieldContainer[SearchResult]
    facets: _containers.RepeatedCompositeFieldContainer[SearchFacet]
    total: int
    took_ms: int
    status: SearchStatus
    answer: AskAnswer
    def __init__(self, query: _Optional[str] = ..., results: _Optional[_Iterable[_Union[SearchResult, _Mapping]]] = ..., facets: _Optional[_Iterable[_Union[SearchFacet, _Mapping]]] = ..., total: _Optional[int] = ..., took_ms: _Optional[int] = ..., status: _Optional[_Union[SearchStatus, _Mapping]] = ..., answer: _Optional[_Union[AskAnswer, _Mapping]] = ...) -> None: ...

class AskCitation(_message.Message):
    __slots__ = ("result_id",)
    RESULT_ID_FIELD_NUMBER: _ClassVar[int]
    result_id: str
    def __init__(self, result_id: _Optional[str] = ...) -> None: ...

class AskAnswer(_message.Message):
    __slots__ = ("text", "citations")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    CITATIONS_FIELD_NUMBER: _ClassVar[int]
    text: str
    citations: _containers.RepeatedCompositeFieldContainer[AskCitation]
    def __init__(self, text: _Optional[str] = ..., citations: _Optional[_Iterable[_Union[AskCitation, _Mapping]]] = ...) -> None: ...

class SuggestRequest(_message.Message):
    __slots__ = ("query", "limit")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    query: str
    limit: int
    def __init__(self, query: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class SuggestResponse(_message.Message):
    __slots__ = ("suggestions",)
    SUGGESTIONS_FIELD_NUMBER: _ClassVar[int]
    suggestions: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, suggestions: _Optional[_Iterable[str]] = ...) -> None: ...

class GetSearchStatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SearchStatus(_message.Message):
    __slots__ = ("indexed", "document_count", "indexed_at", "stale", "last_error", "semantic_leg")
    INDEXED_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    INDEXED_AT_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    LAST_ERROR_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_LEG_FIELD_NUMBER: _ClassVar[int]
    indexed: bool
    document_count: int
    indexed_at: str
    stale: bool
    last_error: str
    semantic_leg: SemanticLegState
    def __init__(self, indexed: _Optional[bool] = ..., document_count: _Optional[int] = ..., indexed_at: _Optional[str] = ..., stale: _Optional[bool] = ..., last_error: _Optional[str] = ..., semantic_leg: _Optional[_Union[SemanticLegState, str]] = ...) -> None: ...

class ReindexRequest(_message.Message):
    __slots__ = ("force",)
    FORCE_FIELD_NUMBER: _ClassVar[int]
    force: bool
    def __init__(self, force: _Optional[bool] = ...) -> None: ...

class ReindexResponse(_message.Message):
    __slots__ = ("document_count", "indexed_at")
    DOCUMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    INDEXED_AT_FIELD_NUMBER: _ClassVar[int]
    document_count: int
    indexed_at: str
    def __init__(self, document_count: _Optional[int] = ..., indexed_at: _Optional[str] = ...) -> None: ...
