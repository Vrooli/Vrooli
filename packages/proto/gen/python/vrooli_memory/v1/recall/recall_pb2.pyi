from source_ledger.v1.shared import degradation_pb2 as _degradation_pb2
from source_ledger.v1.shared import provenance_pb2 as _provenance_pb2
from search_hub.v1.routing import routing_pb2 as _routing_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RecallHit(_message.Message):
    __slots__ = ("entry_id", "facet_id", "text", "score", "depth", "node_id", "summary", "span", "scope", "category_ids", "evidence", "routing_hint", "actor_id", "run_id", "source_runtime", "source", "trust", "citation_node_ids", "supported", "contradicted", "created_at", "evidence_reliable", "context_key", "operation", "provenance")
    ENTRY_ID_FIELD_NUMBER: _ClassVar[int]
    FACET_ID_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    SPAN_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_IDS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    ROUTING_HINT_FIELD_NUMBER: _ClassVar[int]
    ACTOR_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RUNTIME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TRUST_FIELD_NUMBER: _ClassVar[int]
    CITATION_NODE_IDS_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    CONTRADICTED_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_RELIABLE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    entry_id: str
    facet_id: str
    text: str
    score: float
    depth: int
    node_id: str
    summary: bool
    span: int
    scope: str
    category_ids: _containers.RepeatedScalarFieldContainer[str]
    evidence: str
    routing_hint: str
    actor_id: str
    run_id: str
    source_runtime: str
    source: _provenance_pb2.SourceReference
    trust: _provenance_pb2.TrustState
    citation_node_ids: _containers.RepeatedScalarFieldContainer[str]
    supported: int
    contradicted: int
    created_at: str
    evidence_reliable: bool
    context_key: str
    operation: str
    provenance: str
    def __init__(self, entry_id: _Optional[str] = ..., facet_id: _Optional[str] = ..., text: _Optional[str] = ..., score: _Optional[float] = ..., depth: _Optional[int] = ..., node_id: _Optional[str] = ..., summary: _Optional[bool] = ..., span: _Optional[int] = ..., scope: _Optional[str] = ..., category_ids: _Optional[_Iterable[str]] = ..., evidence: _Optional[str] = ..., routing_hint: _Optional[str] = ..., actor_id: _Optional[str] = ..., run_id: _Optional[str] = ..., source_runtime: _Optional[str] = ..., source: _Optional[_Union[_provenance_pb2.SourceReference, _Mapping]] = ..., trust: _Optional[_Union[_provenance_pb2.TrustState, str]] = ..., citation_node_ids: _Optional[_Iterable[str]] = ..., supported: _Optional[int] = ..., contradicted: _Optional[int] = ..., created_at: _Optional[str] = ..., evidence_reliable: _Optional[bool] = ..., context_key: _Optional[str] = ..., operation: _Optional[str] = ..., provenance: _Optional[str] = ...) -> None: ...

class RecallRequest(_message.Message):
    __slots__ = ("query", "limit", "scope", "category", "include_subscriber_intelligence")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_SUBSCRIBER_INTELLIGENCE_FIELD_NUMBER: _ClassVar[int]
    query: str
    limit: int
    scope: str
    category: str
    include_subscriber_intelligence: bool
    def __init__(self, query: _Optional[str] = ..., limit: _Optional[int] = ..., scope: _Optional[str] = ..., category: _Optional[str] = ..., include_subscriber_intelligence: _Optional[bool] = ...) -> None: ...

class RecallResponse(_message.Message):
    __slots__ = ("hits", "degradations", "subscriber_intelligence")
    HITS_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIBER_INTELLIGENCE_FIELD_NUMBER: _ClassVar[int]
    hits: _containers.RepeatedCompositeFieldContainer[RecallHit]
    degradations: _containers.RepeatedCompositeFieldContainer[_degradation_pb2.Degradation]
    subscriber_intelligence: _routing_pb2.QueryResponse
    def __init__(self, hits: _Optional[_Iterable[_Union[RecallHit, _Mapping]]] = ..., degradations: _Optional[_Iterable[_Union[_degradation_pb2.Degradation, _Mapping]]] = ..., subscriber_intelligence: _Optional[_Union[_routing_pb2.QueryResponse, _Mapping]] = ...) -> None: ...

class WakeRequest(_message.Message):
    __slots__ = ("line_budget", "scope")
    LINE_BUDGET_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    line_budget: int
    scope: str
    def __init__(self, line_budget: _Optional[int] = ..., scope: _Optional[str] = ...) -> None: ...

class WakeResponse(_message.Message):
    __slots__ = ("hits", "overflow", "refused", "lines_used", "chars_used", "budget_lines", "budget_chars", "degradations")
    HITS_FIELD_NUMBER: _ClassVar[int]
    OVERFLOW_FIELD_NUMBER: _ClassVar[int]
    REFUSED_FIELD_NUMBER: _ClassVar[int]
    LINES_USED_FIELD_NUMBER: _ClassVar[int]
    CHARS_USED_FIELD_NUMBER: _ClassVar[int]
    BUDGET_LINES_FIELD_NUMBER: _ClassVar[int]
    BUDGET_CHARS_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    hits: _containers.RepeatedCompositeFieldContainer[RecallHit]
    overflow: bool
    refused: int
    lines_used: int
    chars_used: int
    budget_lines: int
    budget_chars: int
    degradations: _containers.RepeatedCompositeFieldContainer[_degradation_pb2.Degradation]
    def __init__(self, hits: _Optional[_Iterable[_Union[RecallHit, _Mapping]]] = ..., overflow: _Optional[bool] = ..., refused: _Optional[int] = ..., lines_used: _Optional[int] = ..., chars_used: _Optional[int] = ..., budget_lines: _Optional[int] = ..., budget_chars: _Optional[int] = ..., degradations: _Optional[_Iterable[_Union[_degradation_pb2.Degradation, _Mapping]]] = ...) -> None: ...

class ZoomRequest(_message.Message):
    __slots__ = ("node_id", "scope")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    scope: str
    def __init__(self, node_id: _Optional[str] = ..., scope: _Optional[str] = ...) -> None: ...

class ZoomResponse(_message.Message):
    __slots__ = ("constituents",)
    CONSTITUENTS_FIELD_NUMBER: _ClassVar[int]
    constituents: _containers.RepeatedCompositeFieldContainer[RecallHit]
    def __init__(self, constituents: _Optional[_Iterable[_Union[RecallHit, _Mapping]]] = ...) -> None: ...

class ListSiblingEventsRequest(_message.Message):
    __slots__ = ("entry_id", "scope")
    ENTRY_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    entry_id: str
    scope: str
    def __init__(self, entry_id: _Optional[str] = ..., scope: _Optional[str] = ...) -> None: ...

class ListSiblingEventsResponse(_message.Message):
    __slots__ = ("entries",)
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[RecallHit]
    def __init__(self, entries: _Optional[_Iterable[_Union[RecallHit, _Mapping]]] = ...) -> None: ...
