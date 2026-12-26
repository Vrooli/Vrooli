import datetime

from common.v1 import attestation_pb2 as _attestation_pb2
from common.v1 import confidence_pb2 as _confidence_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from search_hub.v1.registry import registry_pb2 as _registry_pb2
from search_hub.v1.shared import routing_trace_pb2 as _routing_trace_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class QueryRequest(_message.Message):
    __slots__ = ("query", "types", "all", "limit", "group", "explain", "overrides", "control_token", "scope", "strategy_name")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    TYPES_FIELD_NUMBER: _ClassVar[int]
    ALL_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    GROUP_FIELD_NUMBER: _ClassVar[int]
    EXPLAIN_FIELD_NUMBER: _ClassVar[int]
    OVERRIDES_FIELD_NUMBER: _ClassVar[int]
    CONTROL_TOKEN_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_NAME_FIELD_NUMBER: _ClassVar[int]
    query: str
    types: _containers.RepeatedScalarFieldContainer[str]
    all: bool
    limit: int
    group: str
    explain: bool
    overrides: SearchOverrides
    control_token: str
    scope: str
    strategy_name: str
    def __init__(self, query: _Optional[str] = ..., types: _Optional[_Iterable[str]] = ..., all: _Optional[bool] = ..., limit: _Optional[int] = ..., group: _Optional[str] = ..., explain: _Optional[bool] = ..., overrides: _Optional[_Union[SearchOverrides, _Mapping]] = ..., control_token: _Optional[str] = ..., scope: _Optional[str] = ..., strategy_name: _Optional[str] = ...) -> None: ...

class SearchOverrides(_message.Message):
    __slots__ = ("rerank_enabled", "rerank_blend", "rerank_shortlist", "floor_max_gap", "floor_hard_floor", "hybrid_fusion")
    RERANK_ENABLED_FIELD_NUMBER: _ClassVar[int]
    RERANK_BLEND_FIELD_NUMBER: _ClassVar[int]
    RERANK_SHORTLIST_FIELD_NUMBER: _ClassVar[int]
    FLOOR_MAX_GAP_FIELD_NUMBER: _ClassVar[int]
    FLOOR_HARD_FLOOR_FIELD_NUMBER: _ClassVar[int]
    HYBRID_FUSION_FIELD_NUMBER: _ClassVar[int]
    rerank_enabled: bool
    rerank_blend: bool
    rerank_shortlist: int
    floor_max_gap: float
    floor_hard_floor: float
    hybrid_fusion: str
    def __init__(self, rerank_enabled: _Optional[bool] = ..., rerank_blend: _Optional[bool] = ..., rerank_shortlist: _Optional[int] = ..., floor_max_gap: _Optional[float] = ..., floor_hard_floor: _Optional[float] = ..., hybrid_fusion: _Optional[str] = ...) -> None: ...

class SearchHit(_message.Message):
    __slots__ = ("provider_id", "provider_group", "type", "id", "title", "snippet", "path", "score", "rerank_score", "measure", "attestation", "confidence", "locations", "merged_count", "metadata", "rank_evidence")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_GROUP_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SNIPPET_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    RERANK_SCORE_FIELD_NUMBER: _ClassVar[int]
    MEASURE_FIELD_NUMBER: _ClassVar[int]
    ATTESTATION_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    LOCATIONS_FIELD_NUMBER: _ClassVar[int]
    MERGED_COUNT_FIELD_NUMBER: _ClassVar[int]
    METADATA_FIELD_NUMBER: _ClassVar[int]
    RANK_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    provider_group: str
    type: str
    id: str
    title: str
    snippet: str
    path: str
    score: float
    rerank_score: float
    measure: MeasureHit
    attestation: _attestation_pb2.AttestedAnswer
    confidence: _confidence_pb2.Confidence
    locations: _containers.RepeatedScalarFieldContainer[str]
    merged_count: int
    metadata: _struct_pb2.Struct
    rank_evidence: _containers.RepeatedCompositeFieldContainer[ProviderRankEvidence]
    def __init__(self, provider_id: _Optional[str] = ..., provider_group: _Optional[str] = ..., type: _Optional[str] = ..., id: _Optional[str] = ..., title: _Optional[str] = ..., snippet: _Optional[str] = ..., path: _Optional[str] = ..., score: _Optional[float] = ..., rerank_score: _Optional[float] = ..., measure: _Optional[_Union[MeasureHit, _Mapping]] = ..., attestation: _Optional[_Union[_attestation_pb2.AttestedAnswer, _Mapping]] = ..., confidence: _Optional[_Union[_confidence_pb2.Confidence, _Mapping]] = ..., locations: _Optional[_Iterable[str]] = ..., merged_count: _Optional[int] = ..., metadata: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., rank_evidence: _Optional[_Iterable[_Union[ProviderRankEvidence, _Mapping]]] = ...) -> None: ...

class ProviderRankEvidence(_message.Message):
    __slots__ = ("leg", "rank", "score", "explanation")
    LEG_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    leg: str
    rank: int
    score: float
    explanation: str
    def __init__(self, leg: _Optional[str] = ..., rank: _Optional[int] = ..., score: _Optional[float] = ..., explanation: _Optional[str] = ...) -> None: ...

class ProviderCoverage(_message.Message):
    __slots__ = ("canonical_visible_messages", "catalog_documents", "lexical_documents", "semantic_documents", "pending_documents", "deleted_documents", "lexical_ratio", "semantic_ratio", "last_reconciled_at", "source_checkpoint", "orphan_documents", "freshness_lag_ms")
    CANONICAL_VISIBLE_MESSAGES_FIELD_NUMBER: _ClassVar[int]
    CATALOG_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    LEXICAL_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    PENDING_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    DELETED_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    LEXICAL_RATIO_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_RATIO_FIELD_NUMBER: _ClassVar[int]
    LAST_RECONCILED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_CHECKPOINT_FIELD_NUMBER: _ClassVar[int]
    ORPHAN_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_LAG_MS_FIELD_NUMBER: _ClassVar[int]
    canonical_visible_messages: int
    catalog_documents: int
    lexical_documents: int
    semantic_documents: int
    pending_documents: int
    deleted_documents: int
    lexical_ratio: float
    semantic_ratio: float
    last_reconciled_at: _timestamp_pb2.Timestamp
    source_checkpoint: str
    orphan_documents: int
    freshness_lag_ms: int
    def __init__(self, canonical_visible_messages: _Optional[int] = ..., catalog_documents: _Optional[int] = ..., lexical_documents: _Optional[int] = ..., semantic_documents: _Optional[int] = ..., pending_documents: _Optional[int] = ..., deleted_documents: _Optional[int] = ..., lexical_ratio: _Optional[float] = ..., semantic_ratio: _Optional[float] = ..., last_reconciled_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source_checkpoint: _Optional[str] = ..., orphan_documents: _Optional[int] = ..., freshness_lag_ms: _Optional[int] = ...) -> None: ...

class ProviderDegradation(_message.Message):
    __slots__ = ("reason", "leg", "detail", "retryable")
    REASON_FIELD_NUMBER: _ClassVar[int]
    LEG_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    reason: str
    leg: str
    detail: str
    retryable: bool
    def __init__(self, reason: _Optional[str] = ..., leg: _Optional[str] = ..., detail: _Optional[str] = ..., retryable: _Optional[bool] = ...) -> None: ...

class MeasureHit(_message.Message):
    __slots__ = ("measure_id", "scenario", "params", "answer", "needs", "effect", "executed_query", "confidence")
    class ParamsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    MEASURE_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PARAMS_FIELD_NUMBER: _ClassVar[int]
    ANSWER_FIELD_NUMBER: _ClassVar[int]
    NEEDS_FIELD_NUMBER: _ClassVar[int]
    EFFECT_FIELD_NUMBER: _ClassVar[int]
    EXECUTED_QUERY_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    measure_id: str
    scenario: str
    params: _containers.ScalarMap[str, str]
    answer: str
    needs: _containers.RepeatedScalarFieldContainer[str]
    effect: str
    executed_query: str
    confidence: float
    def __init__(self, measure_id: _Optional[str] = ..., scenario: _Optional[str] = ..., params: _Optional[_Mapping[str, str]] = ..., answer: _Optional[str] = ..., needs: _Optional[_Iterable[str]] = ..., effect: _Optional[str] = ..., executed_query: _Optional[str] = ..., confidence: _Optional[float] = ...) -> None: ...

class ProviderResultGroup(_message.Message):
    __slots__ = ("provider_id", "hits", "count", "degraded", "note", "latency_ms", "coverage", "degradations", "next_cursor")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    HITS_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    hits: _containers.RepeatedCompositeFieldContainer[SearchHit]
    count: int
    degraded: bool
    note: str
    latency_ms: int
    coverage: ProviderCoverage
    degradations: _containers.RepeatedCompositeFieldContainer[ProviderDegradation]
    next_cursor: str
    def __init__(self, provider_id: _Optional[str] = ..., hits: _Optional[_Iterable[_Union[SearchHit, _Mapping]]] = ..., count: _Optional[int] = ..., degraded: _Optional[bool] = ..., note: _Optional[str] = ..., latency_ms: _Optional[int] = ..., coverage: _Optional[_Union[ProviderCoverage, _Mapping]] = ..., degradations: _Optional[_Iterable[_Union[ProviderDegradation, _Mapping]]] = ..., next_cursor: _Optional[str] = ...) -> None: ...

class QueryResponse(_message.Message):
    __slots__ = ("ranked", "groups", "corpora_searched", "routing_explanation", "reranked", "degraded", "latency_ms", "partial", "pending_providers", "reranker_leg", "routing_degrade_reason", "ordered_by", "selector_leg", "routing_trace", "degradations", "query_parts", "correction_candidates")
    RANKED_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    CORPORA_SEARCHED_FIELD_NUMBER: _ClassVar[int]
    ROUTING_EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    RERANKED_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_FIELD_NUMBER: _ClassVar[int]
    PENDING_PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    RERANKER_LEG_FIELD_NUMBER: _ClassVar[int]
    ROUTING_DEGRADE_REASON_FIELD_NUMBER: _ClassVar[int]
    ORDERED_BY_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_LEG_FIELD_NUMBER: _ClassVar[int]
    ROUTING_TRACE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    QUERY_PARTS_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    ranked: _containers.RepeatedCompositeFieldContainer[SearchHit]
    groups: _containers.RepeatedCompositeFieldContainer[ProviderResultGroup]
    corpora_searched: _containers.RepeatedScalarFieldContainer[str]
    routing_explanation: _containers.RepeatedScalarFieldContainer[str]
    reranked: bool
    degraded: bool
    latency_ms: int
    partial: bool
    pending_providers: int
    reranker_leg: str
    routing_degrade_reason: str
    ordered_by: str
    selector_leg: str
    routing_trace: _routing_trace_pb2.RoutingTrace
    degradations: _containers.RepeatedCompositeFieldContainer[SearchDegradation]
    query_parts: _containers.RepeatedCompositeFieldContainer[QueryPartEvidence]
    correction_candidates: _containers.RepeatedCompositeFieldContainer[CorrectionCandidate]
    def __init__(self, ranked: _Optional[_Iterable[_Union[SearchHit, _Mapping]]] = ..., groups: _Optional[_Iterable[_Union[ProviderResultGroup, _Mapping]]] = ..., corpora_searched: _Optional[_Iterable[str]] = ..., routing_explanation: _Optional[_Iterable[str]] = ..., reranked: _Optional[bool] = ..., degraded: _Optional[bool] = ..., latency_ms: _Optional[int] = ..., partial: _Optional[bool] = ..., pending_providers: _Optional[int] = ..., reranker_leg: _Optional[str] = ..., routing_degrade_reason: _Optional[str] = ..., ordered_by: _Optional[str] = ..., selector_leg: _Optional[str] = ..., routing_trace: _Optional[_Union[_routing_trace_pb2.RoutingTrace, _Mapping]] = ..., degradations: _Optional[_Iterable[_Union[SearchDegradation, _Mapping]]] = ..., query_parts: _Optional[_Iterable[_Union[QueryPartEvidence, _Mapping]]] = ..., correction_candidates: _Optional[_Iterable[_Union[CorrectionCandidate, _Mapping]]] = ...) -> None: ...

class SearchHitReference(_message.Message):
    __slots__ = ("provider_id", "ranked_index", "group_index", "hit_index", "hit_id", "type", "path", "retrieval_sources")
    class RetrievalSource(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        RETRIEVAL_SOURCE_UNSPECIFIED: _ClassVar[SearchHitReference.RetrievalSource]
        RETRIEVAL_SOURCE_USER_QUERY: _ClassVar[SearchHitReference.RetrievalSource]
        RETRIEVAL_SOURCE_DERIVED_SEGMENT: _ClassVar[SearchHitReference.RetrievalSource]
    RETRIEVAL_SOURCE_UNSPECIFIED: SearchHitReference.RetrievalSource
    RETRIEVAL_SOURCE_USER_QUERY: SearchHitReference.RetrievalSource
    RETRIEVAL_SOURCE_DERIVED_SEGMENT: SearchHitReference.RetrievalSource
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    RANKED_INDEX_FIELD_NUMBER: _ClassVar[int]
    GROUP_INDEX_FIELD_NUMBER: _ClassVar[int]
    HIT_INDEX_FIELD_NUMBER: _ClassVar[int]
    HIT_ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    RETRIEVAL_SOURCES_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    ranked_index: int
    group_index: int
    hit_index: int
    hit_id: str
    type: str
    path: str
    retrieval_sources: _containers.RepeatedScalarFieldContainer[SearchHitReference.RetrievalSource]
    def __init__(self, provider_id: _Optional[str] = ..., ranked_index: _Optional[int] = ..., group_index: _Optional[int] = ..., hit_index: _Optional[int] = ..., hit_id: _Optional[str] = ..., type: _Optional[str] = ..., path: _Optional[str] = ..., retrieval_sources: _Optional[_Iterable[_Union[SearchHitReference.RetrievalSource, str]]] = ...) -> None: ...

class QueryPartEvidence(_message.Message):
    __slots__ = ("part_id", "label", "source", "searched_provider_ids", "evidence", "status", "reason", "degraded", "partial")
    class Source(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        SOURCE_UNSPECIFIED: _ClassVar[QueryPartEvidence.Source]
        SOURCE_USER_QUERY: _ClassVar[QueryPartEvidence.Source]
        SOURCE_DERIVED_SEGMENT: _ClassVar[QueryPartEvidence.Source]
    SOURCE_UNSPECIFIED: QueryPartEvidence.Source
    SOURCE_USER_QUERY: QueryPartEvidence.Source
    SOURCE_DERIVED_SEGMENT: QueryPartEvidence.Source
    class Status(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        STATUS_UNSPECIFIED: _ClassVar[QueryPartEvidence.Status]
        STATUS_CANDIDATES_RETURNED: _ClassVar[QueryPartEvidence.Status]
        STATUS_SEARCHED_EMPTY: _ClassVar[QueryPartEvidence.Status]
        STATUS_PROVIDER_DEGRADED: _ClassVar[QueryPartEvidence.Status]
        STATUS_NOT_ROUTED: _ClassVar[QueryPartEvidence.Status]
    STATUS_UNSPECIFIED: QueryPartEvidence.Status
    STATUS_CANDIDATES_RETURNED: QueryPartEvidence.Status
    STATUS_SEARCHED_EMPTY: QueryPartEvidence.Status
    STATUS_PROVIDER_DEGRADED: QueryPartEvidence.Status
    STATUS_NOT_ROUTED: QueryPartEvidence.Status
    PART_ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SEARCHED_PROVIDER_IDS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_FIELD_NUMBER: _ClassVar[int]
    part_id: str
    label: str
    source: QueryPartEvidence.Source
    searched_provider_ids: _containers.RepeatedScalarFieldContainer[str]
    evidence: _containers.RepeatedCompositeFieldContainer[SearchHitReference]
    status: QueryPartEvidence.Status
    reason: str
    degraded: bool
    partial: bool
    def __init__(self, part_id: _Optional[str] = ..., label: _Optional[str] = ..., source: _Optional[_Union[QueryPartEvidence.Source, str]] = ..., searched_provider_ids: _Optional[_Iterable[str]] = ..., evidence: _Optional[_Iterable[_Union[SearchHitReference, _Mapping]]] = ..., status: _Optional[_Union[QueryPartEvidence.Status, str]] = ..., reason: _Optional[str] = ..., degraded: _Optional[bool] = ..., partial: _Optional[bool] = ...) -> None: ...

class CorrectionCandidate(_message.Message):
    __slots__ = ("submitted_value", "candidate_value", "provider_id", "strength", "evidence")
    class StrengthBand(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        STRENGTH_BAND_UNSPECIFIED: _ClassVar[CorrectionCandidate.StrengthBand]
        STRENGTH_BAND_POSSIBLE: _ClassVar[CorrectionCandidate.StrengthBand]
        STRENGTH_BAND_STRONG: _ClassVar[CorrectionCandidate.StrengthBand]
    STRENGTH_BAND_UNSPECIFIED: CorrectionCandidate.StrengthBand
    STRENGTH_BAND_POSSIBLE: CorrectionCandidate.StrengthBand
    STRENGTH_BAND_STRONG: CorrectionCandidate.StrengthBand
    SUBMITTED_VALUE_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_VALUE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    submitted_value: str
    candidate_value: str
    provider_id: str
    strength: CorrectionCandidate.StrengthBand
    evidence: SearchHitReference
    def __init__(self, submitted_value: _Optional[str] = ..., candidate_value: _Optional[str] = ..., provider_id: _Optional[str] = ..., strength: _Optional[_Union[CorrectionCandidate.StrengthBand, str]] = ..., evidence: _Optional[_Union[SearchHitReference, _Mapping]] = ...) -> None: ...

class SearchDegradation(_message.Message):
    __slots__ = ("component", "reason", "provider_id", "leg", "detail", "retryable", "fallback_active")
    COMPONENT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    LEG_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_ACTIVE_FIELD_NUMBER: _ClassVar[int]
    component: str
    reason: str
    provider_id: str
    leg: str
    detail: str
    retryable: bool
    fallback_active: bool
    def __init__(self, component: _Optional[str] = ..., reason: _Optional[str] = ..., provider_id: _Optional[str] = ..., leg: _Optional[str] = ..., detail: _Optional[str] = ..., retryable: _Optional[bool] = ..., fallback_active: _Optional[bool] = ...) -> None: ...

class StatusRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ProviderStatusRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class RepromoteRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class RepromoteResponse(_message.Message):
    __slots__ = ("provider_id", "reset", "message")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    RESET_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    reset: bool
    message: str
    def __init__(self, provider_id: _Optional[str] = ..., reset: _Optional[bool] = ..., message: _Optional[str] = ...) -> None: ...

class ProviderHealth(_message.Message):
    __slots__ = ("provider_id", "reachable", "point_count", "degraded", "demoted", "demotion_reason", "times_routed", "total_hits", "reachability", "index_age", "automatic_eligible", "automatic_exclusion_reason", "circuit_state", "quality_withheld", "quality_withheld_reason", "quality_evidence_run_id", "quality_gate_opted_out", "quality_gate_opt_out_reason", "last_indexed_at", "stuck", "recovery_state", "lifecycle", "declared_at", "embedding_model", "freshness_budget", "active_generation", "source_files", "semantic_cards", "graph_facts", "index_state", "degraded_stages", "drifted")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    REACHABLE_FIELD_NUMBER: _ClassVar[int]
    POINT_COUNT_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    DEMOTED_FIELD_NUMBER: _ClassVar[int]
    DEMOTION_REASON_FIELD_NUMBER: _ClassVar[int]
    TIMES_ROUTED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_HITS_FIELD_NUMBER: _ClassVar[int]
    REACHABILITY_FIELD_NUMBER: _ClassVar[int]
    INDEX_AGE_FIELD_NUMBER: _ClassVar[int]
    AUTOMATIC_ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    AUTOMATIC_EXCLUSION_REASON_FIELD_NUMBER: _ClassVar[int]
    CIRCUIT_STATE_FIELD_NUMBER: _ClassVar[int]
    QUALITY_WITHHELD_FIELD_NUMBER: _ClassVar[int]
    QUALITY_WITHHELD_REASON_FIELD_NUMBER: _ClassVar[int]
    QUALITY_EVIDENCE_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    QUALITY_GATE_OPTED_OUT_FIELD_NUMBER: _ClassVar[int]
    QUALITY_GATE_OPT_OUT_REASON_FIELD_NUMBER: _ClassVar[int]
    LAST_INDEXED_AT_FIELD_NUMBER: _ClassVar[int]
    STUCK_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_STATE_FIELD_NUMBER: _ClassVar[int]
    LIFECYCLE_FIELD_NUMBER: _ClassVar[int]
    DECLARED_AT_FIELD_NUMBER: _ClassVar[int]
    EMBEDDING_MODEL_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_BUDGET_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_GENERATION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FILES_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_CARDS_FIELD_NUMBER: _ClassVar[int]
    GRAPH_FACTS_FIELD_NUMBER: _ClassVar[int]
    INDEX_STATE_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_STAGES_FIELD_NUMBER: _ClassVar[int]
    DRIFTED_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    reachable: bool
    point_count: int
    degraded: bool
    demoted: bool
    demotion_reason: str
    times_routed: int
    total_hits: int
    reachability: str
    index_age: str
    automatic_eligible: bool
    automatic_exclusion_reason: str
    circuit_state: str
    quality_withheld: bool
    quality_withheld_reason: str
    quality_evidence_run_id: str
    quality_gate_opted_out: bool
    quality_gate_opt_out_reason: str
    last_indexed_at: _timestamp_pb2.Timestamp
    stuck: bool
    recovery_state: str
    lifecycle: str
    declared_at: str
    embedding_model: str
    freshness_budget: str
    active_generation: str
    source_files: int
    semantic_cards: int
    graph_facts: int
    index_state: str
    degraded_stages: _containers.RepeatedScalarFieldContainer[str]
    drifted: bool
    def __init__(self, provider_id: _Optional[str] = ..., reachable: _Optional[bool] = ..., point_count: _Optional[int] = ..., degraded: _Optional[bool] = ..., demoted: _Optional[bool] = ..., demotion_reason: _Optional[str] = ..., times_routed: _Optional[int] = ..., total_hits: _Optional[int] = ..., reachability: _Optional[str] = ..., index_age: _Optional[str] = ..., automatic_eligible: _Optional[bool] = ..., automatic_exclusion_reason: _Optional[str] = ..., circuit_state: _Optional[str] = ..., quality_withheld: _Optional[bool] = ..., quality_withheld_reason: _Optional[str] = ..., quality_evidence_run_id: _Optional[str] = ..., quality_gate_opted_out: _Optional[bool] = ..., quality_gate_opt_out_reason: _Optional[str] = ..., last_indexed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., stuck: _Optional[bool] = ..., recovery_state: _Optional[str] = ..., lifecycle: _Optional[str] = ..., declared_at: _Optional[str] = ..., embedding_model: _Optional[str] = ..., freshness_budget: _Optional[str] = ..., active_generation: _Optional[str] = ..., source_files: _Optional[int] = ..., semantic_cards: _Optional[int] = ..., graph_facts: _Optional[int] = ..., index_state: _Optional[str] = ..., degraded_stages: _Optional[_Iterable[str]] = ..., drifted: _Optional[bool] = ...) -> None: ...

class StatusResponse(_message.Message):
    __slots__ = ("providers", "audit_providers", "classifier_available", "reranker_available", "circuit_open_share", "circuit_open_quorum", "federation_degraded", "incubating", "reranker_leg", "active_strategy", "strategies")
    PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    AUDIT_PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    CLASSIFIER_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    RERANKER_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    CIRCUIT_OPEN_SHARE_FIELD_NUMBER: _ClassVar[int]
    CIRCUIT_OPEN_QUORUM_FIELD_NUMBER: _ClassVar[int]
    FEDERATION_DEGRADED_FIELD_NUMBER: _ClassVar[int]
    INCUBATING_FIELD_NUMBER: _ClassVar[int]
    RERANKER_LEG_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STRATEGY_FIELD_NUMBER: _ClassVar[int]
    STRATEGIES_FIELD_NUMBER: _ClassVar[int]
    providers: _containers.RepeatedCompositeFieldContainer[ProviderHealth]
    audit_providers: _containers.RepeatedCompositeFieldContainer[ProviderHealth]
    classifier_available: bool
    reranker_available: bool
    circuit_open_share: float
    circuit_open_quorum: float
    federation_degraded: bool
    incubating: _containers.RepeatedCompositeFieldContainer[_registry_pb2.IncubatingProvider]
    reranker_leg: str
    active_strategy: str
    strategies: _containers.RepeatedCompositeFieldContainer[RetrievalStrategyInfo]
    def __init__(self, providers: _Optional[_Iterable[_Union[ProviderHealth, _Mapping]]] = ..., audit_providers: _Optional[_Iterable[_Union[ProviderHealth, _Mapping]]] = ..., classifier_available: _Optional[bool] = ..., reranker_available: _Optional[bool] = ..., circuit_open_share: _Optional[float] = ..., circuit_open_quorum: _Optional[float] = ..., federation_degraded: _Optional[bool] = ..., incubating: _Optional[_Iterable[_Union[_registry_pb2.IncubatingProvider, _Mapping]]] = ..., reranker_leg: _Optional[str] = ..., active_strategy: _Optional[str] = ..., strategies: _Optional[_Iterable[_Union[RetrievalStrategyInfo, _Mapping]]] = ...) -> None: ...

class ProviderStatusResponse(_message.Message):
    __slots__ = ("provider_id", "health", "observed_at")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    HEALTH_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    health: ProviderHealth
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, provider_id: _Optional[str] = ..., health: _Optional[_Union[ProviderHealth, _Mapping]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RetrievalStrategyInfo(_message.Message):
    __slots__ = ("name", "description", "stages")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    STAGES_FIELD_NUMBER: _ClassVar[int]
    name: str
    description: str
    stages: _containers.RepeatedCompositeFieldContainer[RetrievalStageInfo]
    def __init__(self, name: _Optional[str] = ..., description: _Optional[str] = ..., stages: _Optional[_Iterable[_Union[RetrievalStageInfo, _Mapping]]] = ...) -> None: ...

class RetrievalStageInfo(_message.Message):
    __slots__ = ("kind", "params_json")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PARAMS_JSON_FIELD_NUMBER: _ClassVar[int]
    kind: str
    params_json: str
    def __init__(self, kind: _Optional[str] = ..., params_json: _Optional[str] = ...) -> None: ...
