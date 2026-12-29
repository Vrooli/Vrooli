from buf.validate import validate_pb2 as _validate_pb2
from web_console.v1.audio_common import audio_common_pb2 as _audio_common_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class StreamDeliveryClass(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STREAM_DELIVERY_CLASS_UNSPECIFIED: _ClassVar[StreamDeliveryClass]
    STREAM_DELIVERY_CLASS_PROGRESS: _ClassVar[StreamDeliveryClass]
    STREAM_DELIVERY_CLASS_DURABLE: _ClassVar[StreamDeliveryClass]
STREAM_DELIVERY_CLASS_UNSPECIFIED: StreamDeliveryClass
STREAM_DELIVERY_CLASS_PROGRESS: StreamDeliveryClass
STREAM_DELIVERY_CLASS_DURABLE: StreamDeliveryClass

class TranscribeRequest(_message.Message):
    __slots__ = ("audio", "format", "language", "skip_speaker_verification", "initial_prompt")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    SKIP_SPEAKER_VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    INITIAL_PROMPT_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    format: _audio_common_pb2.AudioFormat
    language: str
    skip_speaker_verification: bool
    initial_prompt: str
    def __init__(self, audio: _Optional[bytes] = ..., format: _Optional[_Union[_audio_common_pb2.AudioFormat, str]] = ..., language: _Optional[str] = ..., skip_speaker_verification: _Optional[bool] = ..., initial_prompt: _Optional[str] = ...) -> None: ...

class TranscribeResponse(_message.Message):
    __slots__ = ("text", "detected_language", "duration_seconds", "provider_tier", "provider_id", "model_id", "latency_ms", "speaker_policy", "repetition_suppressed")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    DETECTED_LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    DURATION_SECONDS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_POLICY_FIELD_NUMBER: _ClassVar[int]
    REPETITION_SUPPRESSED_FIELD_NUMBER: _ClassVar[int]
    text: str
    detected_language: str
    duration_seconds: float
    provider_tier: _audio_common_pb2.ProviderTier
    provider_id: str
    model_id: str
    latency_ms: float
    speaker_policy: str
    repetition_suppressed: bool
    def __init__(self, text: _Optional[str] = ..., detected_language: _Optional[str] = ..., duration_seconds: _Optional[float] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., provider_id: _Optional[str] = ..., model_id: _Optional[str] = ..., latency_ms: _Optional[float] = ..., speaker_policy: _Optional[str] = ..., repetition_suppressed: _Optional[bool] = ...) -> None: ...

class TranscribeStreamRequest(_message.Message):
    __slots__ = ("start", "audio_chunk", "end")
    START_FIELD_NUMBER: _ClassVar[int]
    AUDIO_CHUNK_FIELD_NUMBER: _ClassVar[int]
    END_FIELD_NUMBER: _ClassVar[int]
    start: StreamStart
    audio_chunk: StreamAudioChunk
    end: StreamEnd
    def __init__(self, start: _Optional[_Union[StreamStart, _Mapping]] = ..., audio_chunk: _Optional[_Union[StreamAudioChunk, _Mapping]] = ..., end: _Optional[_Union[StreamEnd, _Mapping]] = ...) -> None: ...

class StreamConfig(_message.Message):
    __slots__ = ("flush_interval_ms", "min_delta_bytes", "overlap_bytes", "persistent_mode", "wake_word_enabled", "wake_word_threshold", "segment_silence_ms", "streaming_mode", "strategy_preference", "vad_silence_ms", "overlap_window_ms", "overlap_commit_runs", "hallucination_filter_enabled", "vad_filter_enabled", "no_speech_threshold", "logprob_threshold", "engine_id", "denoise_enabled", "overlap_max_stall_rejects")
    FLUSH_INTERVAL_MS_FIELD_NUMBER: _ClassVar[int]
    MIN_DELTA_BYTES_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_BYTES_FIELD_NUMBER: _ClassVar[int]
    PERSISTENT_MODE_FIELD_NUMBER: _ClassVar[int]
    WAKE_WORD_ENABLED_FIELD_NUMBER: _ClassVar[int]
    WAKE_WORD_THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    SEGMENT_SILENCE_MS_FIELD_NUMBER: _ClassVar[int]
    STREAMING_MODE_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_PREFERENCE_FIELD_NUMBER: _ClassVar[int]
    VAD_SILENCE_MS_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_WINDOW_MS_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_COMMIT_RUNS_FIELD_NUMBER: _ClassVar[int]
    HALLUCINATION_FILTER_ENABLED_FIELD_NUMBER: _ClassVar[int]
    VAD_FILTER_ENABLED_FIELD_NUMBER: _ClassVar[int]
    NO_SPEECH_THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    LOGPROB_THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    ENGINE_ID_FIELD_NUMBER: _ClassVar[int]
    DENOISE_ENABLED_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_MAX_STALL_REJECTS_FIELD_NUMBER: _ClassVar[int]
    flush_interval_ms: int
    min_delta_bytes: int
    overlap_bytes: int
    persistent_mode: bool
    wake_word_enabled: bool
    wake_word_threshold: float
    segment_silence_ms: int
    streaming_mode: _audio_common_pb2.StreamingMode
    strategy_preference: _audio_common_pb2.StrategyPreference
    vad_silence_ms: int
    overlap_window_ms: int
    overlap_commit_runs: int
    hallucination_filter_enabled: bool
    vad_filter_enabled: bool
    no_speech_threshold: float
    logprob_threshold: float
    engine_id: str
    denoise_enabled: bool
    overlap_max_stall_rejects: int
    def __init__(self, flush_interval_ms: _Optional[int] = ..., min_delta_bytes: _Optional[int] = ..., overlap_bytes: _Optional[int] = ..., persistent_mode: _Optional[bool] = ..., wake_word_enabled: _Optional[bool] = ..., wake_word_threshold: _Optional[float] = ..., segment_silence_ms: _Optional[int] = ..., streaming_mode: _Optional[_Union[_audio_common_pb2.StreamingMode, str]] = ..., strategy_preference: _Optional[_Union[_audio_common_pb2.StrategyPreference, str]] = ..., vad_silence_ms: _Optional[int] = ..., overlap_window_ms: _Optional[int] = ..., overlap_commit_runs: _Optional[int] = ..., hallucination_filter_enabled: _Optional[bool] = ..., vad_filter_enabled: _Optional[bool] = ..., no_speech_threshold: _Optional[float] = ..., logprob_threshold: _Optional[float] = ..., engine_id: _Optional[str] = ..., denoise_enabled: _Optional[bool] = ..., overlap_max_stall_rejects: _Optional[int] = ...) -> None: ...

class StreamStart(_message.Message):
    __slots__ = ("config", "language", "initial_prompt", "skip_speaker_verification", "input_format", "input_sample_rate_hz", "protocol_version", "session_id", "generation", "resume_token", "dictation")
    CONFIG_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    INITIAL_PROMPT_FIELD_NUMBER: _ClassVar[int]
    SKIP_SPEAKER_VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    INPUT_FORMAT_FIELD_NUMBER: _ClassVar[int]
    INPUT_SAMPLE_RATE_HZ_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_VERSION_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    RESUME_TOKEN_FIELD_NUMBER: _ClassVar[int]
    DICTATION_FIELD_NUMBER: _ClassVar[int]
    config: StreamConfig
    language: str
    initial_prompt: str
    skip_speaker_verification: bool
    input_format: _audio_common_pb2.AudioFormat
    input_sample_rate_hz: int
    protocol_version: int
    session_id: str
    generation: int
    resume_token: str
    dictation: bool
    def __init__(self, config: _Optional[_Union[StreamConfig, _Mapping]] = ..., language: _Optional[str] = ..., initial_prompt: _Optional[str] = ..., skip_speaker_verification: _Optional[bool] = ..., input_format: _Optional[_Union[_audio_common_pb2.AudioFormat, str]] = ..., input_sample_rate_hz: _Optional[int] = ..., protocol_version: _Optional[int] = ..., session_id: _Optional[str] = ..., generation: _Optional[int] = ..., resume_token: _Optional[str] = ..., dictation: _Optional[bool] = ...) -> None: ...

class StreamAudioChunk(_message.Message):
    __slots__ = ("audio", "sequence", "start_sample", "end_sample", "sha256")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    START_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    END_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    sequence: int
    start_sample: int
    end_sample: int
    sha256: bytes
    def __init__(self, audio: _Optional[bytes] = ..., sequence: _Optional[int] = ..., start_sample: _Optional[int] = ..., end_sample: _Optional[int] = ..., sha256: _Optional[bytes] = ...) -> None: ...

class StreamEnd(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class TranscribeStreamEvent(_message.Message):
    __slots__ = ("segment", "partial", "wake_word", "speaker_rejection", "error", "done", "vad_state", "acknowledgement", "session_status")
    SEGMENT_FIELD_NUMBER: _ClassVar[int]
    PARTIAL_FIELD_NUMBER: _ClassVar[int]
    WAKE_WORD_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_REJECTION_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DONE_FIELD_NUMBER: _ClassVar[int]
    VAD_STATE_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGEMENT_FIELD_NUMBER: _ClassVar[int]
    SESSION_STATUS_FIELD_NUMBER: _ClassVar[int]
    segment: StreamSegment
    partial: StreamPartial
    wake_word: StreamWakeWord
    speaker_rejection: StreamSpeakerRejection
    error: StreamError
    done: StreamDone
    vad_state: StreamVadState
    acknowledgement: StreamAcknowledgement
    session_status: StreamSessionStatus
    def __init__(self, segment: _Optional[_Union[StreamSegment, _Mapping]] = ..., partial: _Optional[_Union[StreamPartial, _Mapping]] = ..., wake_word: _Optional[_Union[StreamWakeWord, _Mapping]] = ..., speaker_rejection: _Optional[_Union[StreamSpeakerRejection, _Mapping]] = ..., error: _Optional[_Union[StreamError, _Mapping]] = ..., done: _Optional[_Union[StreamDone, _Mapping]] = ..., vad_state: _Optional[_Union[StreamVadState, _Mapping]] = ..., acknowledgement: _Optional[_Union[StreamAcknowledgement, _Mapping]] = ..., session_status: _Optional[_Union[StreamSessionStatus, _Mapping]] = ...) -> None: ...

class StreamAcknowledgement(_message.Message):
    __slots__ = ("received_sequence", "processed_sequence", "received_end_sample", "processed_end_sample", "delivery_class")
    RECEIVED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    PROCESSED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_END_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    PROCESSED_END_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_CLASS_FIELD_NUMBER: _ClassVar[int]
    received_sequence: int
    processed_sequence: int
    received_end_sample: int
    processed_end_sample: int
    delivery_class: StreamDeliveryClass
    def __init__(self, received_sequence: _Optional[int] = ..., processed_sequence: _Optional[int] = ..., received_end_sample: _Optional[int] = ..., processed_end_sample: _Optional[int] = ..., delivery_class: _Optional[_Union[StreamDeliveryClass, str]] = ...) -> None: ...

class StreamSessionStatus(_message.Message):
    __slots__ = ("session_id", "generation", "state", "queue_position", "capability_outcome", "recovery_guidance", "provider_id", "model_id", "provider_tier")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    QUEUE_POSITION_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_OUTCOME_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_GUIDANCE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    generation: int
    state: str
    queue_position: int
    capability_outcome: str
    recovery_guidance: str
    provider_id: str
    model_id: str
    provider_tier: _audio_common_pb2.ProviderTier
    def __init__(self, session_id: _Optional[str] = ..., generation: _Optional[int] = ..., state: _Optional[str] = ..., queue_position: _Optional[int] = ..., capability_outcome: _Optional[str] = ..., recovery_guidance: _Optional[str] = ..., provider_id: _Optional[str] = ..., model_id: _Optional[str] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ...) -> None: ...

class StreamSegment(_message.Message):
    __slots__ = ("text", "start_ms", "end_ms", "detected_language", "provider_tier", "model_id", "latency_ms", "segment_id", "generation", "start_sample", "end_sample", "alignment_quality", "speaker_policy")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    START_MS_FIELD_NUMBER: _ClassVar[int]
    END_MS_FIELD_NUMBER: _ClassVar[int]
    DETECTED_LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    SEGMENT_ID_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    START_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    END_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    ALIGNMENT_QUALITY_FIELD_NUMBER: _ClassVar[int]
    SPEAKER_POLICY_FIELD_NUMBER: _ClassVar[int]
    text: str
    start_ms: int
    end_ms: int
    detected_language: str
    provider_tier: _audio_common_pb2.ProviderTier
    model_id: str
    latency_ms: float
    segment_id: str
    generation: int
    start_sample: int
    end_sample: int
    alignment_quality: str
    speaker_policy: str
    def __init__(self, text: _Optional[str] = ..., start_ms: _Optional[int] = ..., end_ms: _Optional[int] = ..., detected_language: _Optional[str] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., model_id: _Optional[str] = ..., latency_ms: _Optional[float] = ..., segment_id: _Optional[str] = ..., generation: _Optional[int] = ..., start_sample: _Optional[int] = ..., end_sample: _Optional[int] = ..., alignment_quality: _Optional[str] = ..., speaker_policy: _Optional[str] = ...) -> None: ...

class StreamPartial(_message.Message):
    __slots__ = ("text", "segment_local")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SEGMENT_LOCAL_FIELD_NUMBER: _ClassVar[int]
    text: str
    segment_local: bool
    def __init__(self, text: _Optional[str] = ..., segment_local: _Optional[bool] = ...) -> None: ...

class StreamWakeWord(_message.Message):
    __slots__ = ("score", "sample_id")
    SCORE_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_ID_FIELD_NUMBER: _ClassVar[int]
    score: float
    sample_id: str
    def __init__(self, score: _Optional[float] = ..., sample_id: _Optional[str] = ...) -> None: ...

class StreamSpeakerRejection(_message.Message):
    __slots__ = ("reason", "fallback_used", "score", "threshold")
    REASON_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_USED_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    reason: str
    fallback_used: bool
    score: float
    threshold: float
    def __init__(self, reason: _Optional[str] = ..., fallback_used: _Optional[bool] = ..., score: _Optional[float] = ..., threshold: _Optional[float] = ...) -> None: ...

class StreamError(_message.Message):
    __slots__ = ("code", "message")
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    code: str
    message: str
    def __init__(self, code: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

class StreamVadState(_message.Message):
    __slots__ = ("voiced", "silence_elapsed_ms", "silence_timeout_ms", "tick_seq", "silence_timed_out")
    VOICED_FIELD_NUMBER: _ClassVar[int]
    SILENCE_ELAPSED_MS_FIELD_NUMBER: _ClassVar[int]
    SILENCE_TIMEOUT_MS_FIELD_NUMBER: _ClassVar[int]
    TICK_SEQ_FIELD_NUMBER: _ClassVar[int]
    SILENCE_TIMED_OUT_FIELD_NUMBER: _ClassVar[int]
    voiced: bool
    silence_elapsed_ms: int
    silence_timeout_ms: int
    tick_seq: int
    silence_timed_out: bool
    def __init__(self, voiced: _Optional[bool] = ..., silence_elapsed_ms: _Optional[int] = ..., silence_timeout_ms: _Optional[int] = ..., tick_seq: _Optional[int] = ..., silence_timed_out: _Optional[bool] = ...) -> None: ...

class StreamDone(_message.Message):
    __slots__ = ("review_text", "final_text", "provider_tier", "provider_id", "model_id", "latency_ms", "fell_back_to_unary", "processed_sequence", "processed_end_sample", "terminal_reason", "no_speech_detected")
    REVIEW_TEXT_FIELD_NUMBER: _ClassVar[int]
    FINAL_TEXT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    FELL_BACK_TO_UNARY_FIELD_NUMBER: _ClassVar[int]
    PROCESSED_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    PROCESSED_END_SAMPLE_FIELD_NUMBER: _ClassVar[int]
    TERMINAL_REASON_FIELD_NUMBER: _ClassVar[int]
    NO_SPEECH_DETECTED_FIELD_NUMBER: _ClassVar[int]
    review_text: str
    final_text: str
    provider_tier: _audio_common_pb2.ProviderTier
    provider_id: str
    model_id: str
    latency_ms: float
    fell_back_to_unary: bool
    processed_sequence: int
    processed_end_sample: int
    terminal_reason: str
    no_speech_detected: bool
    def __init__(self, review_text: _Optional[str] = ..., final_text: _Optional[str] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., provider_id: _Optional[str] = ..., model_id: _Optional[str] = ..., latency_ms: _Optional[float] = ..., fell_back_to_unary: _Optional[bool] = ..., processed_sequence: _Optional[int] = ..., processed_end_sample: _Optional[int] = ..., terminal_reason: _Optional[str] = ..., no_speech_detected: _Optional[bool] = ...) -> None: ...

class AdapterMapping(_message.Message):
    __slots__ = ("tier", "provider_id", "backend_voice_id")
    TIER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    BACKEND_VOICE_ID_FIELD_NUMBER: _ClassVar[int]
    tier: _audio_common_pb2.ProviderTier
    provider_id: str
    backend_voice_id: str
    def __init__(self, tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., provider_id: _Optional[str] = ..., backend_voice_id: _Optional[str] = ...) -> None: ...

class SynthesizeRequest(_message.Message):
    __slots__ = ("text", "voice", "voice_overrides", "speed", "response_format", "event_id", "version", "chunk_index")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    VOICE_FIELD_NUMBER: _ClassVar[int]
    VOICE_OVERRIDES_FIELD_NUMBER: _ClassVar[int]
    SPEED_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_FORMAT_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CHUNK_INDEX_FIELD_NUMBER: _ClassVar[int]
    text: str
    voice: str
    voice_overrides: _containers.RepeatedCompositeFieldContainer[AdapterMapping]
    speed: float
    response_format: _audio_common_pb2.ResponseFormat
    event_id: str
    version: str
    chunk_index: int
    def __init__(self, text: _Optional[str] = ..., voice: _Optional[str] = ..., voice_overrides: _Optional[_Iterable[_Union[AdapterMapping, _Mapping]]] = ..., speed: _Optional[float] = ..., response_format: _Optional[_Union[_audio_common_pb2.ResponseFormat, str]] = ..., event_id: _Optional[str] = ..., version: _Optional[str] = ..., chunk_index: _Optional[int] = ...) -> None: ...

class SynthesizeResponse(_message.Message):
    __slots__ = ("audio", "content_type", "content_hash", "provider_tier", "provider_id", "model_id", "voice_used", "latency_ms")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    VOICE_USED_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    content_type: str
    content_hash: str
    provider_tier: _audio_common_pb2.ProviderTier
    provider_id: str
    model_id: str
    voice_used: str
    latency_ms: float
    def __init__(self, audio: _Optional[bytes] = ..., content_type: _Optional[str] = ..., content_hash: _Optional[str] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., provider_id: _Optional[str] = ..., model_id: _Optional[str] = ..., voice_used: _Optional[str] = ..., latency_ms: _Optional[float] = ...) -> None: ...

class Voice(_message.Message):
    __slots__ = ("id", "name", "description", "adapter_mappings")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ADAPTER_MAPPINGS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    description: str
    adapter_mappings: _containers.RepeatedCompositeFieldContainer[AdapterMapping]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., adapter_mappings: _Optional[_Iterable[_Union[AdapterMapping, _Mapping]]] = ...) -> None: ...

class ListVoicesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListVoicesResponse(_message.Message):
    __slots__ = ("voices",)
    VOICES_FIELD_NUMBER: _ClassVar[int]
    voices: _containers.RepeatedCompositeFieldContainer[Voice]
    def __init__(self, voices: _Optional[_Iterable[_Union[Voice, _Mapping]]] = ...) -> None: ...

class GetTTSCacheRequest(_message.Message):
    __slots__ = ("event_id", "voice", "speed", "version", "content_hash", "response_format", "chunk_index")
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    VOICE_FIELD_NUMBER: _ClassVar[int]
    SPEED_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_FORMAT_FIELD_NUMBER: _ClassVar[int]
    CHUNK_INDEX_FIELD_NUMBER: _ClassVar[int]
    event_id: str
    voice: str
    speed: float
    version: str
    content_hash: str
    response_format: _audio_common_pb2.ResponseFormat
    chunk_index: int
    def __init__(self, event_id: _Optional[str] = ..., voice: _Optional[str] = ..., speed: _Optional[float] = ..., version: _Optional[str] = ..., content_hash: _Optional[str] = ..., response_format: _Optional[_Union[_audio_common_pb2.ResponseFormat, str]] = ..., chunk_index: _Optional[int] = ...) -> None: ...

class GetTTSCacheResponse(_message.Message):
    __slots__ = ("audio", "content_type", "content_hash", "hit")
    AUDIO_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    HIT_FIELD_NUMBER: _ClassVar[int]
    audio: bytes
    content_type: str
    content_hash: str
    hit: bool
    def __init__(self, audio: _Optional[bytes] = ..., content_type: _Optional[str] = ..., content_hash: _Optional[str] = ..., hit: _Optional[bool] = ...) -> None: ...

class PlaybackEvent(_message.Message):
    __slots__ = ("source", "stage", "backend", "session_id", "message", "event_id")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    STAGE_FIELD_NUMBER: _ClassVar[int]
    BACKEND_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    source: str
    stage: str
    backend: str
    session_id: str
    message: str
    event_id: str
    def __init__(self, source: _Optional[str] = ..., stage: _Optional[str] = ..., backend: _Optional[str] = ..., session_id: _Optional[str] = ..., message: _Optional[str] = ..., event_id: _Optional[str] = ...) -> None: ...

class RecordPlaybackEventRequest(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: PlaybackEvent
    def __init__(self, event: _Optional[_Union[PlaybackEvent, _Mapping]] = ...) -> None: ...

class RecordPlaybackEventResponse(_message.Message):
    __slots__ = ("status",)
    STATUS_FIELD_NUMBER: _ClassVar[int]
    status: str
    def __init__(self, status: _Optional[str] = ...) -> None: ...

class SummarizeRequest(_message.Message):
    __slots__ = ("text", "level", "model", "timeout_seconds")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    TIMEOUT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    text: str
    level: _audio_common_pb2.SummarizeLevel
    model: str
    timeout_seconds: int
    def __init__(self, text: _Optional[str] = ..., level: _Optional[_Union[_audio_common_pb2.SummarizeLevel, str]] = ..., model: _Optional[str] = ..., timeout_seconds: _Optional[int] = ...) -> None: ...

class SummarizeResponse(_message.Message):
    __slots__ = ("text", "prompt_tokens", "output_tokens", "provider_tier", "provider_id", "model_id", "latency_ms")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    PROMPT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_TIER_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    LATENCY_MS_FIELD_NUMBER: _ClassVar[int]
    text: str
    prompt_tokens: int
    output_tokens: int
    provider_tier: _audio_common_pb2.ProviderTier
    provider_id: str
    model_id: str
    latency_ms: float
    def __init__(self, text: _Optional[str] = ..., prompt_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., provider_tier: _Optional[_Union[_audio_common_pb2.ProviderTier, str]] = ..., provider_id: _Optional[str] = ..., model_id: _Optional[str] = ..., latency_ms: _Optional[float] = ...) -> None: ...
