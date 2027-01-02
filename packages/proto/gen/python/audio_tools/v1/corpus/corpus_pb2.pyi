import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ClipSource(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLIP_SOURCE_UNSPECIFIED: _ClassVar[ClipSource]
    CLIP_SOURCE_FREE_FORM: _ClassVar[ClipSource]
    CLIP_SOURCE_SCRIPTED: _ClassVar[ClipSource]

class CorpusSplit(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CORPUS_SPLIT_UNSPECIFIED: _ClassVar[CorpusSplit]
    CORPUS_SPLIT_DEV: _ClassVar[CorpusSplit]
    CORPUS_SPLIT_HELD_OUT: _ClassVar[CorpusSplit]

class NoiseCondition(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NOISE_CONDITION_UNSPECIFIED: _ClassVar[NoiseCondition]
    NOISE_CONDITION_CLEAN: _ClassVar[NoiseCondition]
    NOISE_CONDITION_NOISY: _ClassVar[NoiseCondition]
CLIP_SOURCE_UNSPECIFIED: ClipSource
CLIP_SOURCE_FREE_FORM: ClipSource
CLIP_SOURCE_SCRIPTED: ClipSource
CORPUS_SPLIT_UNSPECIFIED: CorpusSplit
CORPUS_SPLIT_DEV: CorpusSplit
CORPUS_SPLIT_HELD_OUT: CorpusSplit
NOISE_CONDITION_UNSPECIFIED: NoiseCondition
NOISE_CONDITION_CLEAN: NoiseCondition
NOISE_CONDITION_NOISY: NoiseCondition

class Clip(_message.Message):
    __slots__ = ("id", "reference_text", "tags", "duration_ms", "sample_rate_hz", "format", "blob_key", "source", "created_at", "corpus_revision", "license_reference", "speaker_pseudonym", "split", "noise_condition", "snr_db", "content_sha256", "timed_reference", "reference_review", "source_id", "accent_group", "manifest_transcript_sha256", "lineage_manifest_sha256", "attribution_review")
    ID_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_TEXT_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_RATE_HZ_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    BLOB_KEY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    CORPUS_REVISION_FIELD_NUMBER: _ClassVar[int]
    LICENSE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_PSEUDONYM_FIELD_NUMBER: _ClassVar[int]
    SPLIT_FIELD_NUMBER: _ClassVar[int]
    NOISE_CONDITION_FIELD_NUMBER: _ClassVar[int]
    SNR_DB_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    TIMED_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    ACCENT_GROUP_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_TRANSCRIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    LINEAGE_MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_REVIEW_FIELD_NUMBER: _ClassVar[int]
    id: str
    reference_text: str
    tags: _containers.RepeatedScalarFieldContainer[str]
    duration_ms: int
    sample_rate_hz: int
    format: str
    blob_key: str
    source: ClipSource
    created_at: _timestamp_pb2.Timestamp
    corpus_revision: str
    license_reference: str
    speaker_pseudonym: str
    split: CorpusSplit
    noise_condition: NoiseCondition
    snr_db: float
    content_sha256: str
    timed_reference: TimedReference
    reference_review: ReferenceReview
    source_id: str
    accent_group: str
    manifest_transcript_sha256: str
    lineage_manifest_sha256: str
    attribution_review: AttributionReview
    def __init__(self, id: _Optional[str] = ..., reference_text: _Optional[str] = ..., tags: _Optional[_Iterable[str]] = ..., duration_ms: _Optional[int] = ..., sample_rate_hz: _Optional[int] = ..., format: _Optional[str] = ..., blob_key: _Optional[str] = ..., source: _Optional[_Union[ClipSource, str]] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., corpus_revision: _Optional[str] = ..., license_reference: _Optional[str] = ..., speaker_pseudonym: _Optional[str] = ..., split: _Optional[_Union[CorpusSplit, str]] = ..., noise_condition: _Optional[_Union[NoiseCondition, str]] = ..., snr_db: _Optional[float] = ..., content_sha256: _Optional[str] = ..., timed_reference: _Optional[_Union[TimedReference, _Mapping]] = ..., reference_review: _Optional[_Union[ReferenceReview, _Mapping]] = ..., source_id: _Optional[str] = ..., accent_group: _Optional[str] = ..., manifest_transcript_sha256: _Optional[str] = ..., lineage_manifest_sha256: _Optional[str] = ..., attribution_review: _Optional[_Union[AttributionReview, _Mapping]] = ...) -> None: ...

class ReferenceReview(_message.Message):
    __slots__ = ("reviewer", "protocol", "reviewed_at", "reference_sha256", "review_group_id")
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_AT_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEW_GROUP_ID_FIELD_NUMBER: _ClassVar[int]
    reviewer: str
    protocol: str
    reviewed_at: str
    reference_sha256: str
    review_group_id: str
    def __init__(self, reviewer: _Optional[str] = ..., protocol: _Optional[str] = ..., reviewed_at: _Optional[str] = ..., reference_sha256: _Optional[str] = ..., review_group_id: _Optional[str] = ...) -> None: ...

class AttributionReview(_message.Message):
    __slots__ = ("reviewer", "protocol", "reviewed_at", "timed_reference_sha256")
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_AT_FIELD_NUMBER: _ClassVar[int]
    TIMED_REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    reviewer: str
    protocol: str
    reviewed_at: str
    timed_reference_sha256: str
    def __init__(self, reviewer: _Optional[str] = ..., protocol: _Optional[str] = ..., reviewed_at: _Optional[str] = ..., timed_reference_sha256: _Optional[str] = ...) -> None: ...

class TimedReference(_message.Message):
    __slots__ = ("words", "provenance", "words_sha256")
    WORDS_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    WORDS_SHA256_FIELD_NUMBER: _ClassVar[int]
    words: _containers.RepeatedCompositeFieldContainer[TimedWord]
    provenance: TimingProvenance
    words_sha256: str
    def __init__(self, words: _Optional[_Iterable[_Union[TimedWord, _Mapping]]] = ..., provenance: _Optional[_Union[TimingProvenance, _Mapping]] = ..., words_sha256: _Optional[str] = ...) -> None: ...

class TimedWord(_message.Message):
    __slots__ = ("word", "start_seconds", "end_seconds", "speaker_id")
    WORD_FIELD_NUMBER: _ClassVar[int]
    START_SECONDS_FIELD_NUMBER: _ClassVar[int]
    END_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_ID_FIELD_NUMBER: _ClassVar[int]
    word: str
    start_seconds: float
    end_seconds: float
    speaker_id: str
    def __init__(self, word: _Optional[str] = ..., start_seconds: _Optional[float] = ..., end_seconds: _Optional[float] = ..., speaker_id: _Optional[str] = ...) -> None: ...

class TimingProvenance(_message.Message):
    __slots__ = ("status", "source_reference", "alignment_tool", "alignment_model", "reviewer", "review_method", "reviewed_at", "notes")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    ALIGNMENT_TOOL_FIELD_NUMBER: _ClassVar[int]
    ALIGNMENT_MODEL_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    REVIEW_METHOD_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_AT_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    status: str
    source_reference: str
    alignment_tool: str
    alignment_model: str
    reviewer: str
    review_method: str
    reviewed_at: str
    notes: str
    def __init__(self, status: _Optional[str] = ..., source_reference: _Optional[str] = ..., alignment_tool: _Optional[str] = ..., alignment_model: _Optional[str] = ..., reviewer: _Optional[str] = ..., review_method: _Optional[str] = ..., reviewed_at: _Optional[str] = ..., notes: _Optional[str] = ...) -> None: ...

class CreateClipRequest(_message.Message):
    __slots__ = ("audio", "reference_text", "tags", "duration_ms", "sample_rate_hz", "format", "source", "corpus_revision", "license_reference", "speaker_pseudonym", "split", "noise_condition", "snr_db", "timed_reference", "reference_review")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_TEXT_FIELD_NUMBER: _ClassVar[int]
    TAGS_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_RATE_HZ_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CORPUS_REVISION_FIELD_NUMBER: _ClassVar[int]
    LICENSE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_PSEUDONYM_FIELD_NUMBER: _ClassVar[int]
    SPLIT_FIELD_NUMBER: _ClassVar[int]
    NOISE_CONDITION_FIELD_NUMBER: _ClassVar[int]
    SNR_DB_FIELD_NUMBER: _ClassVar[int]
    TIMED_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    reference_text: str
    tags: _containers.RepeatedScalarFieldContainer[str]
    duration_ms: int
    sample_rate_hz: int
    format: str
    source: ClipSource
    corpus_revision: str
    license_reference: str
    speaker_pseudonym: str
    split: CorpusSplit
    noise_condition: NoiseCondition
    snr_db: float
    timed_reference: TimedReference
    reference_review: ReferenceReview
    def __init__(self, audio: _Optional[bytes] = ..., reference_text: _Optional[str] = ..., tags: _Optional[_Iterable[str]] = ..., duration_ms: _Optional[int] = ..., sample_rate_hz: _Optional[int] = ..., format: _Optional[str] = ..., source: _Optional[_Union[ClipSource, str]] = ..., corpus_revision: _Optional[str] = ..., license_reference: _Optional[str] = ..., speaker_pseudonym: _Optional[str] = ..., split: _Optional[_Union[CorpusSplit, str]] = ..., noise_condition: _Optional[_Union[NoiseCondition, str]] = ..., snr_db: _Optional[float] = ..., timed_reference: _Optional[_Union[TimedReference, _Mapping]] = ..., reference_review: _Optional[_Union[ReferenceReview, _Mapping]] = ...) -> None: ...

class CreateClipResponse(_message.Message):
    __slots__ = ("clip",)
    CLIP_FIELD_NUMBER: _ClassVar[int]
    clip: Clip
    def __init__(self, clip: _Optional[_Union[Clip, _Mapping]] = ...) -> None: ...

class ListClipsRequest(_message.Message):
    __slots__ = ("tag_contains", "limit", "offset")
    TAG_CONTAINS_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    tag_contains: str
    limit: int
    offset: int
    def __init__(self, tag_contains: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListClipsResponse(_message.Message):
    __slots__ = ("clips",)
    CLIPS_FIELD_NUMBER: _ClassVar[int]
    clips: _containers.RepeatedCompositeFieldContainer[Clip]
    def __init__(self, clips: _Optional[_Iterable[_Union[Clip, _Mapping]]] = ...) -> None: ...

class GetClipRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetClipResponse(_message.Message):
    __slots__ = ("clip",)
    CLIP_FIELD_NUMBER: _ClassVar[int]
    clip: Clip
    def __init__(self, clip: _Optional[_Union[Clip, _Mapping]] = ...) -> None: ...

class GetClipAudioRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetClipAudioResponse(_message.Message):
    __slots__ = ("audio", "clip")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    CLIP_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    clip: Clip
    def __init__(self, audio: _Optional[bytes] = ..., clip: _Optional[_Union[Clip, _Mapping]] = ...) -> None: ...

class DeleteClipRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class DeleteClipResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReviewReferenceRequest(_message.Message):
    __slots__ = ("id", "expected_reference_sha256", "reference_text", "reviewer", "protocol")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_TEXT_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_reference_sha256: str
    reference_text: str
    reviewer: str
    protocol: str
    def __init__(self, id: _Optional[str] = ..., expected_reference_sha256: _Optional[str] = ..., reference_text: _Optional[str] = ..., reviewer: _Optional[str] = ..., protocol: _Optional[str] = ...) -> None: ...

class ReviewReferenceResponse(_message.Message):
    __slots__ = ("clip",)
    CLIP_FIELD_NUMBER: _ClassVar[int]
    clip: Clip
    def __init__(self, clip: _Optional[_Union[Clip, _Mapping]] = ...) -> None: ...

class ReviewAttributionRequest(_message.Message):
    __slots__ = ("id", "expected_timed_reference_sha256", "protocol")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_TIMED_REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_timed_reference_sha256: str
    protocol: str
    def __init__(self, id: _Optional[str] = ..., expected_timed_reference_sha256: _Optional[str] = ..., protocol: _Optional[str] = ...) -> None: ...

class ReviewAttributionResponse(_message.Message):
    __slots__ = ("clip",)
    CLIP_FIELD_NUMBER: _ClassVar[int]
    clip: Clip
    def __init__(self, clip: _Optional[_Union[Clip, _Mapping]] = ...) -> None: ...

class ReviewReferenceGroupMember(_message.Message):
    __slots__ = ("id", "expected_reference_sha256")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REFERENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_reference_sha256: str
    def __init__(self, id: _Optional[str] = ..., expected_reference_sha256: _Optional[str] = ...) -> None: ...

class ReviewReferenceGroupRequest(_message.Message):
    __slots__ = ("members", "reference_text", "reviewer", "protocol")
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_TEXT_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    members: _containers.RepeatedCompositeFieldContainer[ReviewReferenceGroupMember]
    reference_text: str
    reviewer: str
    protocol: str
    def __init__(self, members: _Optional[_Iterable[_Union[ReviewReferenceGroupMember, _Mapping]]] = ..., reference_text: _Optional[str] = ..., reviewer: _Optional[str] = ..., protocol: _Optional[str] = ...) -> None: ...

class ReviewReferenceGroupResponse(_message.Message):
    __slots__ = ("clips", "affected_count")
    CLIPS_FIELD_NUMBER: _ClassVar[int]
    AFFECTED_COUNT_FIELD_NUMBER: _ClassVar[int]
    clips: _containers.RepeatedCompositeFieldContainer[Clip]
    affected_count: int
    def __init__(self, clips: _Optional[_Iterable[_Union[Clip, _Mapping]]] = ..., affected_count: _Optional[int] = ...) -> None: ...

class SourceLineageBackfillEntry(_message.Message):
    __slots__ = ("clip_id", "corpus_revision", "content_sha256", "manifest_transcript_sha256", "source_id", "speaker_pseudonym", "accent_group", "split", "license_reference", "manifest_sha256")
    CLIP_ID_FIELD_NUMBER: _ClassVar[int]
    CORPUS_REVISION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_TRANSCRIPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_PSEUDONYM_FIELD_NUMBER: _ClassVar[int]
    ACCENT_GROUP_FIELD_NUMBER: _ClassVar[int]
    SPLIT_FIELD_NUMBER: _ClassVar[int]
    LICENSE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    clip_id: str
    corpus_revision: str
    content_sha256: str
    manifest_transcript_sha256: str
    source_id: str
    speaker_pseudonym: str
    accent_group: str
    split: CorpusSplit
    license_reference: str
    manifest_sha256: str
    def __init__(self, clip_id: _Optional[str] = ..., corpus_revision: _Optional[str] = ..., content_sha256: _Optional[str] = ..., manifest_transcript_sha256: _Optional[str] = ..., source_id: _Optional[str] = ..., speaker_pseudonym: _Optional[str] = ..., accent_group: _Optional[str] = ..., split: _Optional[_Union[CorpusSplit, str]] = ..., license_reference: _Optional[str] = ..., manifest_sha256: _Optional[str] = ...) -> None: ...

class BackfillSourceLineageRequest(_message.Message):
    __slots__ = ("entries", "dry_run")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[SourceLineageBackfillEntry]
    dry_run: bool
    def __init__(self, entries: _Optional[_Iterable[_Union[SourceLineageBackfillEntry, _Mapping]]] = ..., dry_run: _Optional[bool] = ...) -> None: ...

class BackfillSourceLineageResponse(_message.Message):
    __slots__ = ("would_update_count", "updated_count")
    WOULD_UPDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_COUNT_FIELD_NUMBER: _ClassVar[int]
    would_update_count: int
    updated_count: int
    def __init__(self, would_update_count: _Optional[int] = ..., updated_count: _Optional[int] = ...) -> None: ...
