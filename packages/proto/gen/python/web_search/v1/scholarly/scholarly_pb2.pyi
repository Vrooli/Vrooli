import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SearchPapersRequest(_message.Message):
    __slots__ = ("query", "provider", "limit", "published_from", "published_to", "arxiv_category")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_FROM_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_TO_FIELD_NUMBER: _ClassVar[int]
    ARXIV_CATEGORY_FIELD_NUMBER: _ClassVar[int]
    query: str
    provider: str
    limit: int
    published_from: str
    published_to: str
    arxiv_category: str
    def __init__(self, query: _Optional[str] = ..., provider: _Optional[str] = ..., limit: _Optional[int] = ..., published_from: _Optional[str] = ..., published_to: _Optional[str] = ..., arxiv_category: _Optional[str] = ...) -> None: ...

class LookupPaperRequest(_message.Message):
    __slots__ = ("id", "provider")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ...) -> None: ...

class SearchLemmasRequest(_message.Message):
    __slots__ = ("query", "provider", "limit", "formality")
    QUERY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    FORMALITY_FIELD_NUMBER: _ClassVar[int]
    query: str
    provider: str
    limit: int
    formality: str
    def __init__(self, query: _Optional[str] = ..., provider: _Optional[str] = ..., limit: _Optional[int] = ..., formality: _Optional[str] = ...) -> None: ...

class ProviderCoverage(_message.Message):
    __slots__ = ("provider", "status", "retrieved_at", "count", "detail", "arxiv_category")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RETRIEVED_AT_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    ARXIV_CATEGORY_FIELD_NUMBER: _ClassVar[int]
    provider: str
    status: str
    retrieved_at: _timestamp_pb2.Timestamp
    count: int
    detail: str
    arxiv_category: str
    def __init__(self, provider: _Optional[str] = ..., status: _Optional[str] = ..., retrieved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., count: _Optional[int] = ..., detail: _Optional[str] = ..., arxiv_category: _Optional[str] = ...) -> None: ...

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

class ProviderRecord(_message.Message):
    __slots__ = ("provider", "provider_id", "canonical_url", "retrieved_at")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_URL_FIELD_NUMBER: _ClassVar[int]
    RETRIEVED_AT_FIELD_NUMBER: _ClassVar[int]
    provider: str
    provider_id: str
    canonical_url: str
    retrieved_at: _timestamp_pb2.Timestamp
    def __init__(self, provider: _Optional[str] = ..., provider_id: _Optional[str] = ..., canonical_url: _Optional[str] = ..., retrieved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class PaperCandidate(_message.Message):
    __slots__ = ("id", "provider", "provider_id", "canonical_url", "retrieved_at", "kind", "source", "title", "abstract", "authors", "arxiv_id", "doi", "version", "published_at", "updated_at", "rank", "score", "alternate_records", "comment", "withdrawn", "categories")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_URL_FIELD_NUMBER: _ClassVar[int]
    RETRIEVED_AT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ABSTRACT_FIELD_NUMBER: _ClassVar[int]
    AUTHORS_FIELD_NUMBER: _ClassVar[int]
    ARXIV_ID_FIELD_NUMBER: _ClassVar[int]
    DOI_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    ALTERNATE_RECORDS_FIELD_NUMBER: _ClassVar[int]
    COMMENT_FIELD_NUMBER: _ClassVar[int]
    WITHDRAWN_FIELD_NUMBER: _ClassVar[int]
    CATEGORIES_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    provider_id: str
    canonical_url: str
    retrieved_at: _timestamp_pb2.Timestamp
    kind: str
    source: str
    title: str
    abstract: str
    authors: _containers.RepeatedScalarFieldContainer[str]
    arxiv_id: str
    doi: str
    version: int
    published_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    rank: int
    score: float
    alternate_records: _containers.RepeatedCompositeFieldContainer[ProviderRecord]
    comment: str
    withdrawn: bool
    categories: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_id: _Optional[str] = ..., canonical_url: _Optional[str] = ..., retrieved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., kind: _Optional[str] = ..., source: _Optional[str] = ..., title: _Optional[str] = ..., abstract: _Optional[str] = ..., authors: _Optional[_Iterable[str]] = ..., arxiv_id: _Optional[str] = ..., doi: _Optional[str] = ..., version: _Optional[int] = ..., published_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., rank: _Optional[int] = ..., score: _Optional[float] = ..., alternate_records: _Optional[_Iterable[_Union[ProviderRecord, _Mapping]]] = ..., comment: _Optional[str] = ..., withdrawn: _Optional[bool] = ..., categories: _Optional[_Iterable[str]] = ...) -> None: ...

class LemmaCandidate(_message.Message):
    __slots__ = ("id", "provider", "provider_id", "canonical_url", "retrieved_at", "name", "statement", "library", "module", "prover", "source", "formality", "rank", "score", "arxiv_id", "doi", "source_title", "kind")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_URL_FIELD_NUMBER: _ClassVar[int]
    RETRIEVED_AT_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_FIELD_NUMBER: _ClassVar[int]
    MODULE_FIELD_NUMBER: _ClassVar[int]
    PROVER_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    FORMALITY_FIELD_NUMBER: _ClassVar[int]
    RANK_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    ARXIV_ID_FIELD_NUMBER: _ClassVar[int]
    DOI_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TITLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    id: str
    provider: str
    provider_id: str
    canonical_url: str
    retrieved_at: _timestamp_pb2.Timestamp
    name: str
    statement: str
    library: str
    module: str
    prover: str
    source: str
    formality: str
    rank: int
    score: float
    arxiv_id: str
    doi: str
    source_title: str
    kind: str
    def __init__(self, id: _Optional[str] = ..., provider: _Optional[str] = ..., provider_id: _Optional[str] = ..., canonical_url: _Optional[str] = ..., retrieved_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., name: _Optional[str] = ..., statement: _Optional[str] = ..., library: _Optional[str] = ..., module: _Optional[str] = ..., prover: _Optional[str] = ..., source: _Optional[str] = ..., formality: _Optional[str] = ..., rank: _Optional[int] = ..., score: _Optional[float] = ..., arxiv_id: _Optional[str] = ..., doi: _Optional[str] = ..., source_title: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class SearchPapersResponse(_message.Message):
    __slots__ = ("papers", "coverage", "degradations")
    PAPERS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    papers: _containers.RepeatedCompositeFieldContainer[PaperCandidate]
    coverage: _containers.RepeatedCompositeFieldContainer[ProviderCoverage]
    degradations: _containers.RepeatedCompositeFieldContainer[ProviderDegradation]
    def __init__(self, papers: _Optional[_Iterable[_Union[PaperCandidate, _Mapping]]] = ..., coverage: _Optional[_Iterable[_Union[ProviderCoverage, _Mapping]]] = ..., degradations: _Optional[_Iterable[_Union[ProviderDegradation, _Mapping]]] = ...) -> None: ...

class LookupPaperResponse(_message.Message):
    __slots__ = ("papers", "coverage", "degradations")
    PAPERS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    papers: _containers.RepeatedCompositeFieldContainer[PaperCandidate]
    coverage: _containers.RepeatedCompositeFieldContainer[ProviderCoverage]
    degradations: _containers.RepeatedCompositeFieldContainer[ProviderDegradation]
    def __init__(self, papers: _Optional[_Iterable[_Union[PaperCandidate, _Mapping]]] = ..., coverage: _Optional[_Iterable[_Union[ProviderCoverage, _Mapping]]] = ..., degradations: _Optional[_Iterable[_Union[ProviderDegradation, _Mapping]]] = ...) -> None: ...

class SearchLemmasResponse(_message.Message):
    __slots__ = ("lemmas", "coverage", "degradations")
    LEMMAS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    DEGRADATIONS_FIELD_NUMBER: _ClassVar[int]
    lemmas: _containers.RepeatedCompositeFieldContainer[LemmaCandidate]
    coverage: _containers.RepeatedCompositeFieldContainer[ProviderCoverage]
    degradations: _containers.RepeatedCompositeFieldContainer[ProviderDegradation]
    def __init__(self, lemmas: _Optional[_Iterable[_Union[LemmaCandidate, _Mapping]]] = ..., coverage: _Optional[_Iterable[_Union[ProviderCoverage, _Mapping]]] = ..., degradations: _Optional[_Iterable[_Union[ProviderDegradation, _Mapping]]] = ...) -> None: ...
