from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ConversationSearchMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CONVERSATION_SEARCH_MODE_TEXT: _ClassVar[ConversationSearchMode]
    CONVERSATION_SEARCH_MODE_REGEX: _ClassVar[ConversationSearchMode]
    CONVERSATION_SEARCH_MODE_FUZZY: _ClassVar[ConversationSearchMode]

class ConversationProjection(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CONVERSATION_PROJECTION_ALL: _ClassVar[ConversationProjection]
    CONVERSATION_PROJECTION_MESSAGES: _ClassVar[ConversationProjection]
    CONVERSATION_PROJECTION_WORK: _ClassVar[ConversationProjection]

class MessageCaptureState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MESSAGE_CAPTURE_STATE_UNSPECIFIED: _ClassVar[MessageCaptureState]
    MESSAGE_CAPTURE_STATE_CAPTURING: _ClassVar[MessageCaptureState]
    MESSAGE_CAPTURE_STATE_NOT_APPLICABLE: _ClassVar[MessageCaptureState]
    MESSAGE_CAPTURE_STATE_PENDING: _ClassVar[MessageCaptureState]
    MESSAGE_CAPTURE_STATE_UNAVAILABLE: _ClassVar[MessageCaptureState]
CONVERSATION_SEARCH_MODE_TEXT: ConversationSearchMode
CONVERSATION_SEARCH_MODE_REGEX: ConversationSearchMode
CONVERSATION_SEARCH_MODE_FUZZY: ConversationSearchMode
CONVERSATION_PROJECTION_ALL: ConversationProjection
CONVERSATION_PROJECTION_MESSAGES: ConversationProjection
CONVERSATION_PROJECTION_WORK: ConversationProjection
MESSAGE_CAPTURE_STATE_UNSPECIFIED: MessageCaptureState
MESSAGE_CAPTURE_STATE_CAPTURING: MessageCaptureState
MESSAGE_CAPTURE_STATE_NOT_APPLICABLE: MessageCaptureState
MESSAGE_CAPTURE_STATE_PENDING: MessageCaptureState
MESSAGE_CAPTURE_STATE_UNAVAILABLE: MessageCaptureState

class TextRange(_message.Message):
    __slots__ = ("start", "end")
    START_FIELD_NUMBER: _ClassVar[int]
    END_FIELD_NUMBER: _ClassVar[int]
    start: int
    end: int
    def __init__(self, start: _Optional[int] = ..., end: _Optional[int] = ...) -> None: ...

class SearchRequest(_message.Message):
    __slots__ = ("session_id", "query", "limit", "role_filter", "mode", "case_sensitive", "whole_word", "after_sequence", "kinds")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    ROLE_FILTER_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    CASE_SENSITIVE_FIELD_NUMBER: _ClassVar[int]
    WHOLE_WORD_FIELD_NUMBER: _ClassVar[int]
    AFTER_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    query: str
    limit: int
    role_filter: str
    mode: ConversationSearchMode
    case_sensitive: bool
    whole_word: bool
    after_sequence: int
    kinds: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, session_id: _Optional[str] = ..., query: _Optional[str] = ..., limit: _Optional[int] = ..., role_filter: _Optional[str] = ..., mode: _Optional[_Union[ConversationSearchMode, str]] = ..., case_sensitive: _Optional[bool] = ..., whole_word: _Optional[bool] = ..., after_sequence: _Optional[int] = ..., kinds: _Optional[_Iterable[str]] = ...) -> None: ...

class SearchMatch(_message.Message):
    __slots__ = ("event_id", "sequence", "excerpt", "ranges", "role", "created_at", "occurred_at", "kind", "thread_id")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    RANGES_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    sequence: int
    excerpt: str
    ranges: _containers.RepeatedCompositeFieldContainer[TextRange]
    role: str
    created_at: str
    occurred_at: str
    kind: str
    thread_id: str
    def __init__(self, event_id: _Optional[str] = ..., sequence: _Optional[int] = ..., excerpt: _Optional[str] = ..., ranges: _Optional[_Iterable[_Union[TextRange, _Mapping]]] = ..., role: _Optional[str] = ..., created_at: _Optional[str] = ..., occurred_at: _Optional[str] = ..., kind: _Optional[str] = ..., thread_id: _Optional[str] = ...) -> None: ...

class SearchResponse(_message.Message):
    __slots__ = ("matches", "truncated", "total_matches", "error", "has_more", "next_after_sequence")
    MATCHES_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MATCHES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    NEXT_AFTER_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    matches: _containers.RepeatedCompositeFieldContainer[SearchMatch]
    truncated: bool
    total_matches: int
    error: str
    has_more: bool
    next_after_sequence: int
    def __init__(self, matches: _Optional[_Iterable[_Union[SearchMatch, _Mapping]]] = ..., truncated: _Optional[bool] = ..., total_matches: _Optional[int] = ..., error: _Optional[str] = ..., has_more: _Optional[bool] = ..., next_after_sequence: _Optional[int] = ...) -> None: ...

class SearchArchivedRequest(_message.Message):
    __slots__ = ("query", "limit", "agent_type", "role", "created_after", "mode", "case_sensitive", "whole_word")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    AGENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AFTER_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    CASE_SENSITIVE_FIELD_NUMBER: _ClassVar[int]
    WHOLE_WORD_FIELD_NUMBER: _ClassVar[int]
    query: str
    limit: int
    agent_type: str
    role: str
    created_after: str
    mode: ConversationSearchMode
    case_sensitive: bool
    whole_word: bool
    def __init__(self, query: _Optional[str] = ..., limit: _Optional[int] = ..., agent_type: _Optional[str] = ..., role: _Optional[str] = ..., created_after: _Optional[str] = ..., mode: _Optional[_Union[ConversationSearchMode, str]] = ..., case_sensitive: _Optional[bool] = ..., whole_word: _Optional[bool] = ...) -> None: ...

class ArchivedSearchMatch(_message.Message):
    __slots__ = ("event_id", "session_id", "sequence", "role", "created_at", "excerpt", "ranges", "occurred_at")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    RANGES_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    session_id: str
    sequence: int
    role: str
    created_at: str
    excerpt: str
    ranges: _containers.RepeatedCompositeFieldContainer[TextRange]
    occurred_at: str
    def __init__(self, event_id: _Optional[str] = ..., session_id: _Optional[str] = ..., sequence: _Optional[int] = ..., role: _Optional[str] = ..., created_at: _Optional[str] = ..., excerpt: _Optional[str] = ..., ranges: _Optional[_Iterable[_Union[TextRange, _Mapping]]] = ..., occurred_at: _Optional[str] = ...) -> None: ...

class SearchArchivedResponse(_message.Message):
    __slots__ = ("matches", "truncated", "total_matches", "distinct_sessions", "error")
    MATCHES_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MATCHES_FIELD_NUMBER: _ClassVar[int]
    DISTINCT_SESSIONS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    matches: _containers.RepeatedCompositeFieldContainer[ArchivedSearchMatch]
    truncated: bool
    total_matches: int
    distinct_sessions: int
    error: str
    def __init__(self, matches: _Optional[_Iterable[_Union[ArchivedSearchMatch, _Mapping]]] = ..., truncated: _Optional[bool] = ..., total_matches: _Optional[int] = ..., distinct_sessions: _Optional[int] = ..., error: _Optional[str] = ...) -> None: ...

class SearchSemanticRequest(_message.Message):
    __slots__ = ("query", "harnesses", "limit", "role")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    HARNESSES_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    query: str
    harnesses: _containers.RepeatedScalarFieldContainer[str]
    limit: int
    role: str
    def __init__(self, query: _Optional[str] = ..., harnesses: _Optional[_Iterable[str]] = ..., limit: _Optional[int] = ..., role: _Optional[str] = ...) -> None: ...

class SemanticSearchHit(_message.Message):
    __slots__ = ("stable_hit_id", "run_id", "event_id", "role", "occurred_at", "snippet", "harness", "source_session_id", "weak")
    STABLE_HIT_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    SNIPPET_FIELD_NUMBER: _ClassVar[int]
    HARNESS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    WEAK_FIELD_NUMBER: _ClassVar[int]
    stable_hit_id: str
    run_id: str
    event_id: str
    role: str
    occurred_at: str
    snippet: str
    harness: str
    source_session_id: str
    weak: bool
    def __init__(self, stable_hit_id: _Optional[str] = ..., run_id: _Optional[str] = ..., event_id: _Optional[str] = ..., role: _Optional[str] = ..., occurred_at: _Optional[str] = ..., snippet: _Optional[str] = ..., harness: _Optional[str] = ..., source_session_id: _Optional[str] = ..., weak: _Optional[bool] = ...) -> None: ...

class SemanticSearchCoverage(_message.Message):
    __slots__ = ("canonical_visible_messages", "catalog_documents", "lexical_documents", "semantic_documents", "pending_documents", "deleted_documents", "lexical_ratio", "semantic_ratio", "freshness_lag_ms")
    CANONICAL_VISIBLE_MESSAGES_FIELD_NUMBER: _ClassVar[int]
    CATALOG_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    LEXICAL_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    PENDING_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    DELETED_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    LEXICAL_RATIO_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_RATIO_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_LAG_MS_FIELD_NUMBER: _ClassVar[int]
    canonical_visible_messages: int
    catalog_documents: int
    lexical_documents: int
    semantic_documents: int
    pending_documents: int
    deleted_documents: int
    lexical_ratio: float
    semantic_ratio: float
    freshness_lag_ms: int
    def __init__(self, canonical_visible_messages: _Optional[int] = ..., catalog_documents: _Optional[int] = ..., lexical_documents: _Optional[int] = ..., semantic_documents: _Optional[int] = ..., pending_documents: _Optional[int] = ..., deleted_documents: _Optional[int] = ..., lexical_ratio: _Optional[float] = ..., semantic_ratio: _Optional[float] = ..., freshness_lag_ms: _Optional[int] = ...) -> None: ...

class SemanticSearchDegradation(_message.Message):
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

class SearchSemanticResponse(_message.Message):
    __slots__ = ("local", "semantic_hits", "coverage", "degradations", "semantic_took_ms", "semantic_available", "semantic_error")
    LOCAL_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_HITS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_TOOK_MS_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_ERROR_FIELD_NUMBER: _ClassVar[int]
    local: SearchArchivedResponse
    semantic_hits: _containers.RepeatedCompositeFieldContainer[SemanticSearchHit]
    coverage: SemanticSearchCoverage
    degradations: _containers.RepeatedCompositeFieldContainer[SemanticSearchDegradation]
    semantic_took_ms: int
    semantic_available: bool
    semantic_error: str
    def __init__(self, local: _Optional[_Union[SearchArchivedResponse, _Mapping]] = ..., semantic_hits: _Optional[_Iterable[_Union[SemanticSearchHit, _Mapping]]] = ..., coverage: _Optional[_Union[SemanticSearchCoverage, _Mapping]] = ..., degradations: _Optional[_Iterable[_Union[SemanticSearchDegradation, _Mapping]]] = ..., semantic_took_ms: _Optional[int] = ..., semantic_available: _Optional[bool] = ..., semantic_error: _Optional[str] = ...) -> None: ...

class SearchNodeArchiveRequest(_message.Message):
    __slots__ = ("node_id", "query", "harness", "role", "limit")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    HARNESS_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    query: str
    harness: str
    role: str
    limit: int
    def __init__(self, node_id: _Optional[str] = ..., query: _Optional[str] = ..., harness: _Optional[str] = ..., role: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class SearchNodeArchiveResponse(_message.Message):
    __slots__ = ("node_id", "available", "search", "degradation")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    DEGRADATION_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    available: bool
    search: SearchArchivedResponse
    degradation: str
    def __init__(self, node_id: _Optional[str] = ..., available: _Optional[bool] = ..., search: _Optional[_Union[SearchArchivedResponse, _Mapping]] = ..., degradation: _Optional[str] = ...) -> None: ...

class GetRangeRequest(_message.Message):
    __slots__ = ("session_id", "from_sequence", "to_sequence", "projection", "thread_id")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    TO_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    from_sequence: int
    to_sequence: int
    projection: ConversationProjection
    thread_id: str
    def __init__(self, session_id: _Optional[str] = ..., from_sequence: _Optional[int] = ..., to_sequence: _Optional[int] = ..., projection: _Optional[_Union[ConversationProjection, str]] = ..., thread_id: _Optional[str] = ...) -> None: ...

class ConversationWorkSpan(_message.Message):
    __slots__ = ("from_sequence", "to_sequence", "tool_calls", "tool_results", "reasoning", "context", "started_at", "ended_at")
    FROM_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    TO_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    TOOL_CALLS_FIELD_NUMBER: _ClassVar[int]
    TOOL_RESULTS_FIELD_NUMBER: _ClassVar[int]
    REASONING_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    from_sequence: int
    to_sequence: int
    tool_calls: int
    tool_results: int
    reasoning: int
    context: int
    started_at: str
    ended_at: str
    def __init__(self, from_sequence: _Optional[int] = ..., to_sequence: _Optional[int] = ..., tool_calls: _Optional[int] = ..., tool_results: _Optional[int] = ..., reasoning: _Optional[int] = ..., context: _Optional[int] = ..., started_at: _Optional[str] = ..., ended_at: _Optional[str] = ...) -> None: ...

class ConversationThread(_message.Message):
    __slots__ = ("thread_id", "kind", "label", "description", "parent_thread_id", "first_sequence", "last_sequence", "message_count", "work_count", "started_at", "ended_at")
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    PARENT_THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    FIRST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LAST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    WORK_COUNT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    thread_id: str
    kind: str
    label: str
    description: str
    parent_thread_id: str
    first_sequence: int
    last_sequence: int
    message_count: int
    work_count: int
    started_at: str
    ended_at: str
    def __init__(self, thread_id: _Optional[str] = ..., kind: _Optional[str] = ..., label: _Optional[str] = ..., description: _Optional[str] = ..., parent_thread_id: _Optional[str] = ..., first_sequence: _Optional[int] = ..., last_sequence: _Optional[int] = ..., message_count: _Optional[int] = ..., work_count: _Optional[int] = ..., started_at: _Optional[str] = ..., ended_at: _Optional[str] = ...) -> None: ...

class ResolveEventsRequest(_message.Message):
    __slots__ = ("session_id", "event_ids")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_IDS_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    event_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, session_id: _Optional[str] = ..., event_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ResolveEventsResponse(_message.Message):
    __slots__ = ("events", "missing_event_ids")
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    MISSING_EVENT_IDS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[ConversationEvent]
    missing_event_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, events: _Optional[_Iterable[_Union[ConversationEvent, _Mapping]]] = ..., missing_event_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ConversationEvent(_message.Message):
    __slots__ = ("id", "session_id", "source", "role", "text", "speech_paragraphs", "original_speech_paragraphs", "summarized", "created_at", "sequence", "delivery_state", "tts_state", "consumption_state", "native_provenance", "occurred_at", "kind", "author", "author_name", "label", "thread_id", "work", "text_truncated")
    ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SPEECH_PARAGRAPHS_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_SPEECH_PARAGRAPHS_FIELD_NUMBER: _ClassVar[int]
    SUMMARIZED_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_STATE_FIELD_NUMBER: _ClassVar[int]
    TTS_STATE_FIELD_NUMBER: _ClassVar[int]
    CONSUMPTION_STATE_FIELD_NUMBER: _ClassVar[int]
    NATIVE_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OCCURRED_AT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_NAME_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_FIELD_NUMBER: _ClassVar[int]
    TEXT_TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    id: str
    session_id: str
    source: str
    role: str
    text: str
    speech_paragraphs: _containers.RepeatedScalarFieldContainer[str]
    original_speech_paragraphs: _containers.RepeatedScalarFieldContainer[str]
    summarized: bool
    created_at: str
    sequence: int
    delivery_state: str
    tts_state: str
    consumption_state: str
    native_provenance: NativeProvenance
    occurred_at: str
    kind: str
    author: str
    author_name: str
    label: str
    thread_id: str
    work: ConversationWorkSpan
    text_truncated: bool
    def __init__(self, id: _Optional[str] = ..., session_id: _Optional[str] = ..., source: _Optional[str] = ..., role: _Optional[str] = ..., text: _Optional[str] = ..., speech_paragraphs: _Optional[_Iterable[str]] = ..., original_speech_paragraphs: _Optional[_Iterable[str]] = ..., summarized: _Optional[bool] = ..., created_at: _Optional[str] = ..., sequence: _Optional[int] = ..., delivery_state: _Optional[str] = ..., tts_state: _Optional[str] = ..., consumption_state: _Optional[str] = ..., native_provenance: _Optional[_Union[NativeProvenance, _Mapping]] = ..., occurred_at: _Optional[str] = ..., kind: _Optional[str] = ..., author: _Optional[str] = ..., author_name: _Optional[str] = ..., label: _Optional[str] = ..., thread_id: _Optional[str] = ..., work: _Optional[_Union[ConversationWorkSpan, _Mapping]] = ..., text_truncated: _Optional[bool] = ...) -> None: ...

class NativeProvenance(_message.Message):
    __slots__ = ("provider", "session_id", "turn_id", "message_id", "boundary_id", "compaction_lineage")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    TURN_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_ID_FIELD_NUMBER: _ClassVar[int]
    BOUNDARY_ID_FIELD_NUMBER: _ClassVar[int]
    COMPACTION_LINEAGE_FIELD_NUMBER: _ClassVar[int]
    provider: str
    session_id: str
    turn_id: str
    message_id: str
    boundary_id: str
    compaction_lineage: str
    def __init__(self, provider: _Optional[str] = ..., session_id: _Optional[str] = ..., turn_id: _Optional[str] = ..., message_id: _Optional[str] = ..., boundary_id: _Optional[str] = ..., compaction_lineage: _Optional[str] = ...) -> None: ...

class ConversationCursor(_message.Message):
    __slots__ = ("last_seen_sequence", "last_listened_sequence")
    LAST_SEEN_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LAST_LISTENED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    last_seen_sequence: int
    last_listened_sequence: int
    def __init__(self, last_seen_sequence: _Optional[int] = ..., last_listened_sequence: _Optional[int] = ...) -> None: ...

class GetRequest(_message.Message):
    __slots__ = ("session_id", "since_sequence", "limit", "before_sequence", "projection", "thread_id")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    SINCE_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    BEFORE_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    THREAD_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    since_sequence: int
    limit: int
    before_sequence: int
    projection: ConversationProjection
    thread_id: str
    def __init__(self, session_id: _Optional[str] = ..., since_sequence: _Optional[int] = ..., limit: _Optional[int] = ..., before_sequence: _Optional[int] = ..., projection: _Optional[_Union[ConversationProjection, str]] = ..., thread_id: _Optional[str] = ...) -> None: ...

class GetResponse(_message.Message):
    __slots__ = ("session_id", "events", "cursor", "has_more", "oldest_sequence", "newest_sequence", "total_count", "capture", "threads", "unread_replies")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    HAS_MORE_FIELD_NUMBER: _ClassVar[int]
    OLDEST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    NEWEST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_FIELD_NUMBER: _ClassVar[int]
    THREADS_FIELD_NUMBER: _ClassVar[int]
    UNREAD_REPLIES_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    events: _containers.RepeatedCompositeFieldContainer[ConversationEvent]
    cursor: ConversationCursor
    has_more: bool
    oldest_sequence: int
    newest_sequence: int
    total_count: int
    capture: MessageCaptureStatus
    threads: _containers.RepeatedCompositeFieldContainer[ConversationThread]
    unread_replies: ConversationUnreadReplies
    def __init__(self, session_id: _Optional[str] = ..., events: _Optional[_Iterable[_Union[ConversationEvent, _Mapping]]] = ..., cursor: _Optional[_Union[ConversationCursor, _Mapping]] = ..., has_more: _Optional[bool] = ..., oldest_sequence: _Optional[int] = ..., newest_sequence: _Optional[int] = ..., total_count: _Optional[int] = ..., capture: _Optional[_Union[MessageCaptureStatus, _Mapping]] = ..., threads: _Optional[_Iterable[_Union[ConversationThread, _Mapping]]] = ..., unread_replies: _Optional[_Union[ConversationUnreadReplies, _Mapping]] = ...) -> None: ...

class ConversationUnreadReplies(_message.Message):
    __slots__ = ("count", "first_sequence", "first_event_id", "through_sequence")
    COUNT_FIELD_NUMBER: _ClassVar[int]
    FIRST_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    FIRST_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    THROUGH_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    count: int
    first_sequence: int
    first_event_id: str
    through_sequence: int
    def __init__(self, count: _Optional[int] = ..., first_sequence: _Optional[int] = ..., first_event_id: _Optional[str] = ..., through_sequence: _Optional[int] = ...) -> None: ...

class MessageCaptureStatus(_message.Message):
    __slots__ = ("state", "reason_code", "summary", "detail", "remediation", "transcript_path", "last_captured_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    TRANSCRIPT_PATH_FIELD_NUMBER: _ClassVar[int]
    LAST_CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    state: MessageCaptureState
    reason_code: str
    summary: str
    detail: str
    remediation: str
    transcript_path: str
    last_captured_at: str
    def __init__(self, state: _Optional[_Union[MessageCaptureState, str]] = ..., reason_code: _Optional[str] = ..., summary: _Optional[str] = ..., detail: _Optional[str] = ..., remediation: _Optional[str] = ..., transcript_path: _Optional[str] = ..., last_captured_at: _Optional[str] = ...) -> None: ...

class UpdateCursorRequest(_message.Message):
    __slots__ = ("session_id", "last_seen_sequence", "has_last_seen_sequence", "last_listened_sequence", "has_last_listened_sequence")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    HAS_LAST_SEEN_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LAST_LISTENED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    HAS_LAST_LISTENED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    last_seen_sequence: int
    has_last_seen_sequence: bool
    last_listened_sequence: int
    has_last_listened_sequence: bool
    def __init__(self, session_id: _Optional[str] = ..., last_seen_sequence: _Optional[int] = ..., has_last_seen_sequence: _Optional[bool] = ..., last_listened_sequence: _Optional[int] = ..., has_last_listened_sequence: _Optional[bool] = ...) -> None: ...

class UpdateCursorResponse(_message.Message):
    __slots__ = ("cursor",)
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    cursor: ConversationCursor
    def __init__(self, cursor: _Optional[_Union[ConversationCursor, _Mapping]] = ...) -> None: ...

class SummarizeEventRequest(_message.Message):
    __slots__ = ("session_id", "event_id")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    event_id: str
    def __init__(self, session_id: _Optional[str] = ..., event_id: _Optional[str] = ...) -> None: ...

class SummarizeEventResponse(_message.Message):
    __slots__ = ("summarized", "speech_paragraphs", "error")
    SUMMARIZED_FIELD_NUMBER: _ClassVar[int]
    SPEECH_PARAGRAPHS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    summarized: bool
    speech_paragraphs: _containers.RepeatedScalarFieldContainer[str]
    error: str
    def __init__(self, summarized: _Optional[bool] = ..., speech_paragraphs: _Optional[_Iterable[str]] = ..., error: _Optional[str] = ...) -> None: ...
