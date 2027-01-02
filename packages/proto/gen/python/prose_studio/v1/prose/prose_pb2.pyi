from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ApplicationDocumentKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APPLICATION_DOCUMENT_KIND_UNSPECIFIED: _ClassVar[ApplicationDocumentKind]
    APPLICATION_DOCUMENT_KIND_COVER_LETTER: _ClassVar[ApplicationDocumentKind]
    APPLICATION_DOCUMENT_KIND_SHORT_ANSWER: _ClassVar[ApplicationDocumentKind]

class ApplicationSourceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APPLICATION_SOURCE_KIND_UNSPECIFIED: _ClassVar[ApplicationSourceKind]
    APPLICATION_SOURCE_KIND_CONFIRMED_FACT: _ClassVar[ApplicationSourceKind]
    APPLICATION_SOURCE_KIND_LISTING_EVIDENCE: _ClassVar[ApplicationSourceKind]
APPLICATION_DOCUMENT_KIND_UNSPECIFIED: ApplicationDocumentKind
APPLICATION_DOCUMENT_KIND_COVER_LETTER: ApplicationDocumentKind
APPLICATION_DOCUMENT_KIND_SHORT_ANSWER: ApplicationDocumentKind
APPLICATION_SOURCE_KIND_UNSPECIFIED: ApplicationSourceKind
APPLICATION_SOURCE_KIND_CONFIRMED_FACT: ApplicationSourceKind
APPLICATION_SOURCE_KIND_LISTING_EVIDENCE: ApplicationSourceKind

class RegistryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class RegistryKind(_message.Message):
    __slots__ = ("kind", "description", "parameter_schema")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    PARAMETER_SCHEMA_FIELD_NUMBER: _ClassVar[int]
    kind: str
    description: str
    parameter_schema: _struct_pb2.Struct
    def __init__(self, kind: _Optional[str] = ..., description: _Optional[str] = ..., parameter_schema: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class RegistryResponse(_message.Message):
    __slots__ = ("samplers", "policies", "metrics", "transforms")
    SAMPLERS_FIELD_NUMBER: _ClassVar[int]
    POLICIES_FIELD_NUMBER: _ClassVar[int]
    METRICS_FIELD_NUMBER: _ClassVar[int]
    TRANSFORMS_FIELD_NUMBER: _ClassVar[int]
    samplers: _containers.RepeatedCompositeFieldContainer[RegistryKind]
    policies: _containers.RepeatedCompositeFieldContainer[RegistryKind]
    metrics: _containers.RepeatedCompositeFieldContainer[RegistryKind]
    transforms: _containers.RepeatedCompositeFieldContainer[RegistryKind]
    def __init__(self, samplers: _Optional[_Iterable[_Union[RegistryKind, _Mapping]]] = ..., policies: _Optional[_Iterable[_Union[RegistryKind, _Mapping]]] = ..., metrics: _Optional[_Iterable[_Union[RegistryKind, _Mapping]]] = ..., transforms: _Optional[_Iterable[_Union[RegistryKind, _Mapping]]] = ...) -> None: ...

class Style(_message.Message):
    __slots__ = ("key", "version", "parent", "exemplars", "directives", "anti_patterns", "lexicon", "targets", "axis_defaults")
    class TargetsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: float
        def __init__(self, key: _Optional[str] = ..., value: _Optional[float] = ...) -> None: ...
    class AxisDefaultsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    KEY_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    EXEMPLARS_FIELD_NUMBER: _ClassVar[int]
    DIRECTIVES_FIELD_NUMBER: _ClassVar[int]
    ANTI_PATTERNS_FIELD_NUMBER: _ClassVar[int]
    LEXICON_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    AXIS_DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    key: str
    version: int
    parent: str
    exemplars: _containers.RepeatedScalarFieldContainer[str]
    directives: _containers.RepeatedScalarFieldContainer[str]
    anti_patterns: _containers.RepeatedScalarFieldContainer[str]
    lexicon: _containers.RepeatedScalarFieldContainer[str]
    targets: _containers.ScalarMap[str, float]
    axis_defaults: _containers.ScalarMap[str, str]
    def __init__(self, key: _Optional[str] = ..., version: _Optional[int] = ..., parent: _Optional[str] = ..., exemplars: _Optional[_Iterable[str]] = ..., directives: _Optional[_Iterable[str]] = ..., anti_patterns: _Optional[_Iterable[str]] = ..., lexicon: _Optional[_Iterable[str]] = ..., targets: _Optional[_Mapping[str, float]] = ..., axis_defaults: _Optional[_Mapping[str, str]] = ...) -> None: ...

class CreateStyleRequest(_message.Message):
    __slots__ = ("style",)
    STYLE_FIELD_NUMBER: _ClassVar[int]
    style: Style
    def __init__(self, style: _Optional[_Union[Style, _Mapping]] = ...) -> None: ...

class CreateStyleResponse(_message.Message):
    __slots__ = ("style",)
    STYLE_FIELD_NUMBER: _ClassVar[int]
    style: Style
    def __init__(self, style: _Optional[_Union[Style, _Mapping]] = ...) -> None: ...

class Sampler(_message.Message):
    __slots__ = ("kind", "k", "tau", "temperature_stance", "max_output_tokens")
    KIND_FIELD_NUMBER: _ClassVar[int]
    K_FIELD_NUMBER: _ClassVar[int]
    TAU_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_STANCE_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    kind: str
    k: int
    tau: float
    temperature_stance: str
    max_output_tokens: int
    def __init__(self, kind: _Optional[str] = ..., k: _Optional[int] = ..., tau: _Optional[float] = ..., temperature_stance: _Optional[str] = ..., max_output_tokens: _Optional[int] = ...) -> None: ...

class Constraints(_message.Message):
    __slots__ = ("min_words", "max_words", "min_grade", "max_grade", "banned_lexicon", "required_format", "require_exact_claim_phrases")
    MIN_WORDS_FIELD_NUMBER: _ClassVar[int]
    MAX_WORDS_FIELD_NUMBER: _ClassVar[int]
    MIN_GRADE_FIELD_NUMBER: _ClassVar[int]
    MAX_GRADE_FIELD_NUMBER: _ClassVar[int]
    BANNED_LEXICON_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FORMAT_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_EXACT_CLAIM_PHRASES_FIELD_NUMBER: _ClassVar[int]
    min_words: int
    max_words: int
    min_grade: float
    max_grade: float
    banned_lexicon: _containers.RepeatedScalarFieldContainer[str]
    required_format: str
    require_exact_claim_phrases: bool
    def __init__(self, min_words: _Optional[int] = ..., max_words: _Optional[int] = ..., min_grade: _Optional[float] = ..., max_grade: _Optional[float] = ..., banned_lexicon: _Optional[_Iterable[str]] = ..., required_format: _Optional[str] = ..., require_exact_claim_phrases: _Optional[bool] = ...) -> None: ...

class Budget(_message.Message):
    __slots__ = ("max_output_tokens", "max_session_cost_micros")
    MAX_OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    MAX_SESSION_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    max_output_tokens: int
    max_session_cost_micros: int
    def __init__(self, max_output_tokens: _Optional[int] = ..., max_session_cost_micros: _Optional[int] = ...) -> None: ...

class ContextPolicy(_message.Message):
    __slots__ = ("full_text_token_budget", "summarize_beyond", "always_full_previous", "declared_context_ceiling")
    FULL_TEXT_TOKEN_BUDGET_FIELD_NUMBER: _ClassVar[int]
    SUMMARIZE_BEYOND_FIELD_NUMBER: _ClassVar[int]
    ALWAYS_FULL_PREVIOUS_FIELD_NUMBER: _ClassVar[int]
    DECLARED_CONTEXT_CEILING_FIELD_NUMBER: _ClassVar[int]
    full_text_token_budget: int
    summarize_beyond: int
    always_full_previous: bool
    declared_context_ceiling: int
    def __init__(self, full_text_token_budget: _Optional[int] = ..., summarize_beyond: _Optional[int] = ..., always_full_previous: _Optional[bool] = ..., declared_context_ceiling: _Optional[int] = ...) -> None: ...

class Profile(_message.Message):
    __slots__ = ("key", "version", "parent", "style_refs", "sampler", "constraints", "selection_policy", "selection_params", "measurement_tiers", "budget", "context_policy", "gateway_role", "locality", "privacy_class")
    class SelectionParamsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: float
        def __init__(self, key: _Optional[str] = ..., value: _Optional[float] = ...) -> None: ...
    KEY_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    STYLE_REFS_FIELD_NUMBER: _ClassVar[int]
    SAMPLER_FIELD_NUMBER: _ClassVar[int]
    CONSTRAINTS_FIELD_NUMBER: _ClassVar[int]
    SELECTION_POLICY_FIELD_NUMBER: _ClassVar[int]
    SELECTION_PARAMS_FIELD_NUMBER: _ClassVar[int]
    MEASUREMENT_TIERS_FIELD_NUMBER: _ClassVar[int]
    BUDGET_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_POLICY_FIELD_NUMBER: _ClassVar[int]
    GATEWAY_ROLE_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_CLASS_FIELD_NUMBER: _ClassVar[int]
    key: str
    version: int
    parent: str
    style_refs: _containers.RepeatedScalarFieldContainer[str]
    sampler: Sampler
    constraints: Constraints
    selection_policy: str
    selection_params: _containers.ScalarMap[str, float]
    measurement_tiers: _containers.RepeatedScalarFieldContainer[str]
    budget: Budget
    context_policy: ContextPolicy
    gateway_role: str
    locality: str
    privacy_class: str
    def __init__(self, key: _Optional[str] = ..., version: _Optional[int] = ..., parent: _Optional[str] = ..., style_refs: _Optional[_Iterable[str]] = ..., sampler: _Optional[_Union[Sampler, _Mapping]] = ..., constraints: _Optional[_Union[Constraints, _Mapping]] = ..., selection_policy: _Optional[str] = ..., selection_params: _Optional[_Mapping[str, float]] = ..., measurement_tiers: _Optional[_Iterable[str]] = ..., budget: _Optional[_Union[Budget, _Mapping]] = ..., context_policy: _Optional[_Union[ContextPolicy, _Mapping]] = ..., gateway_role: _Optional[str] = ..., locality: _Optional[str] = ..., privacy_class: _Optional[str] = ...) -> None: ...

class ResolveProfileRequest(_message.Message):
    __slots__ = ("key",)
    KEY_FIELD_NUMBER: _ClassVar[int]
    key: str
    def __init__(self, key: _Optional[str] = ...) -> None: ...

class ResolveProfileResponse(_message.Message):
    __slots__ = ("profile", "styles", "instruction_text")
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    STYLES_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_TEXT_FIELD_NUMBER: _ClassVar[int]
    profile: Profile
    styles: _containers.RepeatedCompositeFieldContainer[Style]
    instruction_text: str
    def __init__(self, profile: _Optional[_Union[Profile, _Mapping]] = ..., styles: _Optional[_Iterable[_Union[Style, _Mapping]]] = ..., instruction_text: _Optional[str] = ...) -> None: ...

class NegativeContext(_message.Message):
    __slots__ = ("pinned", "rejected")
    PINNED_FIELD_NUMBER: _ClassVar[int]
    REJECTED_FIELD_NUMBER: _ClassVar[int]
    pinned: _containers.RepeatedScalarFieldContainer[str]
    rejected: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, pinned: _Optional[_Iterable[str]] = ..., rejected: _Optional[_Iterable[str]] = ...) -> None: ...

class GenerateRequest(_message.Message):
    __slots__ = ("profile_key", "query", "include_candidates", "session_id", "negative", "persistence_mode", "supported_claim_phrases", "cpu_only")
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    NEGATIVE_FIELD_NUMBER: _ClassVar[int]
    PERSISTENCE_MODE_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_CLAIM_PHRASES_FIELD_NUMBER: _ClassVar[int]
    CPU_ONLY_FIELD_NUMBER: _ClassVar[int]
    profile_key: str
    query: str
    include_candidates: bool
    session_id: str
    negative: NegativeContext
    persistence_mode: str
    supported_claim_phrases: _containers.RepeatedScalarFieldContainer[str]
    cpu_only: bool
    def __init__(self, profile_key: _Optional[str] = ..., query: _Optional[str] = ..., include_candidates: _Optional[bool] = ..., session_id: _Optional[str] = ..., negative: _Optional[_Union[NegativeContext, _Mapping]] = ..., persistence_mode: _Optional[str] = ..., supported_claim_phrases: _Optional[_Iterable[str]] = ..., cpu_only: _Optional[bool] = ...) -> None: ...

class Eligibility(_message.Message):
    __slots__ = ("eligible", "reason")
    ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    eligible: bool
    reason: str
    def __init__(self, eligible: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class VerbalizedHint(_message.Message):
    __slots__ = ("ordinal", "calibrated")
    ORDINAL_FIELD_NUMBER: _ClassVar[int]
    CALIBRATED_FIELD_NUMBER: _ClassVar[int]
    ordinal: int
    calibrated: bool
    def __init__(self, ordinal: _Optional[int] = ..., calibrated: _Optional[bool] = ...) -> None: ...

class Provenance(_message.Message):
    __slots__ = ("profile_version", "style_versions", "strategy", "strategy_parameters", "provider", "resolved_model_ref", "gateway_role", "temperature_sent", "temperature_support", "max_output_tokens_effective", "max_output_tokens_source", "input_tokens", "output_tokens", "cost_micros", "machine_generated", "disclosure", "context_snapshot", "cpu_worker", "locality", "prompt_sha256")
    PROFILE_VERSION_FIELD_NUMBER: _ClassVar[int]
    STYLE_VERSIONS_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_MODEL_REF_FIELD_NUMBER: _ClassVar[int]
    GATEWAY_ROLE_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_SENT_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_SUPPORT_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_SOURCE_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    MACHINE_GENERATED_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    CPU_WORKER_FIELD_NUMBER: _ClassVar[int]
    LOCALITY_FIELD_NUMBER: _ClassVar[int]
    PROMPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    profile_version: str
    style_versions: _containers.RepeatedScalarFieldContainer[str]
    strategy: str
    strategy_parameters: Sampler
    provider: str
    resolved_model_ref: str
    gateway_role: str
    temperature_sent: float
    temperature_support: str
    max_output_tokens_effective: int
    max_output_tokens_source: str
    input_tokens: int
    output_tokens: int
    cost_micros: int
    machine_generated: bool
    disclosure: str
    context_snapshot: ContextSnapshot
    cpu_worker: CPUWorkerReceipt
    locality: str
    prompt_sha256: str
    def __init__(self, profile_version: _Optional[str] = ..., style_versions: _Optional[_Iterable[str]] = ..., strategy: _Optional[str] = ..., strategy_parameters: _Optional[_Union[Sampler, _Mapping]] = ..., provider: _Optional[str] = ..., resolved_model_ref: _Optional[str] = ..., gateway_role: _Optional[str] = ..., temperature_sent: _Optional[float] = ..., temperature_support: _Optional[str] = ..., max_output_tokens_effective: _Optional[int] = ..., max_output_tokens_source: _Optional[str] = ..., input_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., cost_micros: _Optional[int] = ..., machine_generated: _Optional[bool] = ..., disclosure: _Optional[str] = ..., context_snapshot: _Optional[_Union[ContextSnapshot, _Mapping]] = ..., cpu_worker: _Optional[_Union[CPUWorkerReceipt, _Mapping]] = ..., locality: _Optional[str] = ..., prompt_sha256: _Optional[str] = ...) -> None: ...

class Candidate(_message.Message):
    __slots__ = ("id", "round_id", "derived_from", "text", "measurements", "set_measurements", "provenance", "verbalized_hint", "eligibility", "committed", "set_index")
    ID_FIELD_NUMBER: _ClassVar[int]
    ROUND_ID_FIELD_NUMBER: _ClassVar[int]
    DERIVED_FROM_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    MEASUREMENTS_FIELD_NUMBER: _ClassVar[int]
    SET_MEASUREMENTS_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    VERBALIZED_HINT_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    COMMITTED_FIELD_NUMBER: _ClassVar[int]
    SET_INDEX_FIELD_NUMBER: _ClassVar[int]
    id: str
    round_id: str
    derived_from: _containers.RepeatedScalarFieldContainer[str]
    text: str
    measurements: _struct_pb2.Struct
    set_measurements: _struct_pb2.Struct
    provenance: Provenance
    verbalized_hint: VerbalizedHint
    eligibility: Eligibility
    committed: bool
    set_index: int
    def __init__(self, id: _Optional[str] = ..., round_id: _Optional[str] = ..., derived_from: _Optional[_Iterable[str]] = ..., text: _Optional[str] = ..., measurements: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., set_measurements: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., provenance: _Optional[_Union[Provenance, _Mapping]] = ..., verbalized_hint: _Optional[_Union[VerbalizedHint, _Mapping]] = ..., eligibility: _Optional[_Union[Eligibility, _Mapping]] = ..., committed: _Optional[bool] = ..., set_index: _Optional[int] = ...) -> None: ...

class Round(_message.Message):
    __slots__ = ("id", "session_id", "strategy", "candidate_ids", "candidate_count", "sampling_key", "total_cost_micros", "negative_context", "selection_seed")
    ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_IDS_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_COUNT_FIELD_NUMBER: _ClassVar[int]
    SAMPLING_KEY_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    NEGATIVE_CONTEXT_FIELD_NUMBER: _ClassVar[int]
    SELECTION_SEED_FIELD_NUMBER: _ClassVar[int]
    id: str
    session_id: str
    strategy: Sampler
    candidate_ids: _containers.RepeatedScalarFieldContainer[str]
    candidate_count: int
    sampling_key: _struct_pb2.Struct
    total_cost_micros: int
    negative_context: NegativeContext
    selection_seed: int
    def __init__(self, id: _Optional[str] = ..., session_id: _Optional[str] = ..., strategy: _Optional[_Union[Sampler, _Mapping]] = ..., candidate_ids: _Optional[_Iterable[str]] = ..., candidate_count: _Optional[int] = ..., sampling_key: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., total_cost_micros: _Optional[int] = ..., negative_context: _Optional[_Union[NegativeContext, _Mapping]] = ..., selection_seed: _Optional[int] = ...) -> None: ...

class Session(_message.Message):
    __slots__ = ("id", "profile_key", "query", "status", "pinned", "rejected", "round_ids", "budget_used_micros")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PINNED_FIELD_NUMBER: _ClassVar[int]
    REJECTED_FIELD_NUMBER: _ClassVar[int]
    ROUND_IDS_FIELD_NUMBER: _ClassVar[int]
    BUDGET_USED_MICROS_FIELD_NUMBER: _ClassVar[int]
    id: str
    profile_key: str
    query: str
    status: str
    pinned: _containers.RepeatedScalarFieldContainer[str]
    rejected: _containers.RepeatedScalarFieldContainer[str]
    round_ids: _containers.RepeatedScalarFieldContainer[str]
    budget_used_micros: int
    def __init__(self, id: _Optional[str] = ..., profile_key: _Optional[str] = ..., query: _Optional[str] = ..., status: _Optional[str] = ..., pinned: _Optional[_Iterable[str]] = ..., rejected: _Optional[_Iterable[str]] = ..., round_ids: _Optional[_Iterable[str]] = ..., budget_used_micros: _Optional[int] = ...) -> None: ...

class DegradedOutcome(_message.Message):
    __slots__ = ("kind", "reason", "requested_candidates", "received_candidates", "max_output_tokens_effective", "max_output_tokens_source")
    KIND_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    RECEIVED_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    MAX_OUTPUT_TOKENS_SOURCE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    reason: str
    requested_candidates: int
    received_candidates: int
    max_output_tokens_effective: int
    max_output_tokens_source: str
    def __init__(self, kind: _Optional[str] = ..., reason: _Optional[str] = ..., requested_candidates: _Optional[int] = ..., received_candidates: _Optional[int] = ..., max_output_tokens_effective: _Optional[int] = ..., max_output_tokens_source: _Optional[str] = ...) -> None: ...

class GenerateResponse(_message.Message):
    __slots__ = ("session", "round", "selected", "candidates", "selected_candidates", "degraded")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    ROUND_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    SELECTED_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    session: Session
    round: Round
    selected: Candidate
    candidates: _containers.RepeatedCompositeFieldContainer[Candidate]
    selected_candidates: _containers.RepeatedCompositeFieldContainer[Candidate]
    degraded: DegradedOutcome
    def __init__(self, session: _Optional[_Union[Session, _Mapping]] = ..., round: _Optional[_Union[Round, _Mapping]] = ..., selected: _Optional[_Union[Candidate, _Mapping]] = ..., candidates: _Optional[_Iterable[_Union[Candidate, _Mapping]]] = ..., selected_candidates: _Optional[_Iterable[_Union[Candidate, _Mapping]]] = ..., degraded: _Optional[_Union[DegradedOutcome, _Mapping]] = ...) -> None: ...

class ApplicationSource(_message.Message):
    __slots__ = ("id", "kind", "literal", "confirmed", "confirmation_ref")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LITERAL_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    CONFIRMATION_REF_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: ApplicationSourceKind
    literal: str
    confirmed: bool
    confirmation_ref: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[ApplicationSourceKind, str]] = ..., literal: _Optional[str] = ..., confirmed: _Optional[bool] = ..., confirmation_ref: _Optional[str] = ...) -> None: ...

class ApplicationSentence(_message.Message):
    __slots__ = ("text", "source_ids")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_IDS_FIELD_NUMBER: _ClassVar[int]
    text: str
    source_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, text: _Optional[str] = ..., source_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GenerateApplicationDocumentRequest(_message.Message):
    __slots__ = ("contract_version", "kind", "profile_key", "instruction", "sources")
    CONTRACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    contract_version: int
    kind: ApplicationDocumentKind
    profile_key: str
    instruction: str
    sources: _containers.RepeatedCompositeFieldContainer[ApplicationSource]
    def __init__(self, contract_version: _Optional[int] = ..., kind: _Optional[_Union[ApplicationDocumentKind, str]] = ..., profile_key: _Optional[str] = ..., instruction: _Optional[str] = ..., sources: _Optional[_Iterable[_Union[ApplicationSource, _Mapping]]] = ...) -> None: ...

class GenerateApplicationDocumentResponse(_message.Message):
    __slots__ = ("contract_version", "kind", "sentences", "status", "refusal_reason")
    CONTRACT_VERSION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    SENTENCES_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REFUSAL_REASON_FIELD_NUMBER: _ClassVar[int]
    contract_version: int
    kind: ApplicationDocumentKind
    sentences: _containers.RepeatedCompositeFieldContainer[ApplicationSentence]
    status: str
    refusal_reason: str
    def __init__(self, contract_version: _Optional[int] = ..., kind: _Optional[_Union[ApplicationDocumentKind, str]] = ..., sentences: _Optional[_Iterable[_Union[ApplicationSentence, _Mapping]]] = ..., status: _Optional[str] = ..., refusal_reason: _Optional[str] = ...) -> None: ...

class RerollRequest(_message.Message):
    __slots__ = ("session_id", "include_candidates")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    include_candidates: bool
    def __init__(self, session_id: _Optional[str] = ..., include_candidates: _Optional[bool] = ...) -> None: ...

class RerollResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: GenerateResponse
    def __init__(self, result: _Optional[_Union[GenerateResponse, _Mapping]] = ...) -> None: ...

class SessionActionRequest(_message.Message):
    __slots__ = ("action", "session_id", "candidate_id")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    action: str
    session_id: str
    candidate_id: str
    def __init__(self, action: _Optional[str] = ..., session_id: _Optional[str] = ..., candidate_id: _Optional[str] = ...) -> None: ...

class SessionActionResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: Session
    def __init__(self, session: _Optional[_Union[Session, _Mapping]] = ...) -> None: ...

class Declaration(_message.Message):
    __slots__ = ("path", "schema_version", "kind", "key", "created_by", "content_hash", "status", "error", "record")
    PATH_FIELD_NUMBER: _ClassVar[int]
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    CREATED_BY_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    RECORD_FIELD_NUMBER: _ClassVar[int]
    path: str
    schema_version: str
    kind: str
    key: str
    created_by: str
    content_hash: str
    status: str
    error: str
    record: _struct_pb2.Struct
    def __init__(self, path: _Optional[str] = ..., schema_version: _Optional[str] = ..., kind: _Optional[str] = ..., key: _Optional[str] = ..., created_by: _Optional[str] = ..., content_hash: _Optional[str] = ..., status: _Optional[str] = ..., error: _Optional[str] = ..., record: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class ReindexDeclarationsRequest(_message.Message):
    __slots__ = ("root",)
    ROOT_FIELD_NUMBER: _ClassVar[int]
    root: str
    def __init__(self, root: _Optional[str] = ...) -> None: ...

class ReindexDeclarationsResponse(_message.Message):
    __slots__ = ("declarations",)
    DECLARATIONS_FIELD_NUMBER: _ClassVar[int]
    declarations: _containers.RepeatedCompositeFieldContainer[Declaration]
    def __init__(self, declarations: _Optional[_Iterable[_Union[Declaration, _Mapping]]] = ...) -> None: ...

class ValidateDeclarationsRequest(_message.Message):
    __slots__ = ("root",)
    ROOT_FIELD_NUMBER: _ClassVar[int]
    root: str
    def __init__(self, root: _Optional[str] = ...) -> None: ...

class ValidateDeclarationsResponse(_message.Message):
    __slots__ = ("declarations",)
    DECLARATIONS_FIELD_NUMBER: _ClassVar[int]
    declarations: _containers.RepeatedCompositeFieldContainer[Declaration]
    def __init__(self, declarations: _Optional[_Iterable[_Union[Declaration, _Mapping]]] = ...) -> None: ...

class ContextSnapshot(_message.Message):
    __slots__ = ("outline_ref", "prior_section_refs", "following_intents", "summarized_section_refs", "estimated_tokens")
    OUTLINE_REF_FIELD_NUMBER: _ClassVar[int]
    PRIOR_SECTION_REFS_FIELD_NUMBER: _ClassVar[int]
    FOLLOWING_INTENTS_FIELD_NUMBER: _ClassVar[int]
    SUMMARIZED_SECTION_REFS_FIELD_NUMBER: _ClassVar[int]
    ESTIMATED_TOKENS_FIELD_NUMBER: _ClassVar[int]
    outline_ref: str
    prior_section_refs: _containers.RepeatedScalarFieldContainer[str]
    following_intents: _containers.RepeatedScalarFieldContainer[str]
    summarized_section_refs: _containers.RepeatedScalarFieldContainer[str]
    estimated_tokens: int
    def __init__(self, outline_ref: _Optional[str] = ..., prior_section_refs: _Optional[_Iterable[str]] = ..., following_intents: _Optional[_Iterable[str]] = ..., summarized_section_refs: _Optional[_Iterable[str]] = ..., estimated_tokens: _Optional[int] = ...) -> None: ...

class Section(_message.Message):
    __slots__ = ("id", "document_id", "position", "intent", "profile_key", "session_id", "committed_candidate_id", "context", "kind")
    ID_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    COMMITTED_CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    id: str
    document_id: str
    position: int
    intent: str
    profile_key: str
    session_id: str
    committed_candidate_id: str
    context: ContextSnapshot
    kind: str
    def __init__(self, id: _Optional[str] = ..., document_id: _Optional[str] = ..., position: _Optional[int] = ..., intent: _Optional[str] = ..., profile_key: _Optional[str] = ..., session_id: _Optional[str] = ..., committed_candidate_id: _Optional[str] = ..., context: _Optional[_Union[ContextSnapshot, _Mapping]] = ..., kind: _Optional[str] = ...) -> None: ...

class OutlineSection(_message.Message):
    __slots__ = ("intent", "summary", "target_words", "kind")
    INTENT_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    TARGET_WORDS_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    intent: str
    summary: str
    target_words: int
    kind: str
    def __init__(self, intent: _Optional[str] = ..., summary: _Optional[str] = ..., target_words: _Optional[int] = ..., kind: _Optional[str] = ...) -> None: ...

class DocumentProvenance(_message.Message):
    __slots__ = ("section_count", "word_count", "total_cost_micros", "input_tokens", "output_tokens", "providers", "models")
    SECTION_COUNT_FIELD_NUMBER: _ClassVar[int]
    WORD_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    MODELS_FIELD_NUMBER: _ClassVar[int]
    section_count: int
    word_count: int
    total_cost_micros: int
    input_tokens: int
    output_tokens: int
    providers: _containers.RepeatedScalarFieldContainer[str]
    models: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, section_count: _Optional[int] = ..., word_count: _Optional[int] = ..., total_cost_micros: _Optional[int] = ..., input_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., providers: _Optional[_Iterable[str]] = ..., models: _Optional[_Iterable[str]] = ...) -> None: ...

class Document(_message.Message):
    __slots__ = ("id", "title", "profile_key", "style_key", "outline_id", "section_ids", "status", "assembled_text", "coherence", "sections", "outline_text", "outline", "document_provenance", "created_at", "book_brief", "assets")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    STYLE_KEY_FIELD_NUMBER: _ClassVar[int]
    OUTLINE_ID_FIELD_NUMBER: _ClassVar[int]
    SECTION_IDS_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ASSEMBLED_TEXT_FIELD_NUMBER: _ClassVar[int]
    COHERENCE_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    OUTLINE_TEXT_FIELD_NUMBER: _ClassVar[int]
    OUTLINE_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    BOOK_BRIEF_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    profile_key: str
    style_key: str
    outline_id: str
    section_ids: _containers.RepeatedScalarFieldContainer[str]
    status: str
    assembled_text: str
    coherence: _struct_pb2.Struct
    sections: _containers.RepeatedCompositeFieldContainer[Section]
    outline_text: str
    outline: _containers.RepeatedCompositeFieldContainer[OutlineSection]
    document_provenance: DocumentProvenance
    created_at: str
    book_brief: BookBrief
    assets: _containers.RepeatedCompositeFieldContainer[DocumentAsset]
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., profile_key: _Optional[str] = ..., style_key: _Optional[str] = ..., outline_id: _Optional[str] = ..., section_ids: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ..., assembled_text: _Optional[str] = ..., coherence: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., sections: _Optional[_Iterable[_Union[Section, _Mapping]]] = ..., outline_text: _Optional[str] = ..., outline: _Optional[_Iterable[_Union[OutlineSection, _Mapping]]] = ..., document_provenance: _Optional[_Union[DocumentProvenance, _Mapping]] = ..., created_at: _Optional[str] = ..., book_brief: _Optional[_Union[BookBrief, _Mapping]] = ..., assets: _Optional[_Iterable[_Union[DocumentAsset, _Mapping]]] = ...) -> None: ...

class DocumentAsset(_message.Message):
    __slots__ = ("id", "kind", "caption", "alt", "source", "chart", "content", "media_type", "sha256")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    CAPTION_FIELD_NUMBER: _ClassVar[int]
    ALT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CHART_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    caption: str
    alt: str
    source: str
    chart: DocumentChart
    content: bytes
    media_type: str
    sha256: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., caption: _Optional[str] = ..., alt: _Optional[str] = ..., source: _Optional[str] = ..., chart: _Optional[_Union[DocumentChart, _Mapping]] = ..., content: _Optional[bytes] = ..., media_type: _Optional[str] = ..., sha256: _Optional[str] = ...) -> None: ...

class DocumentChart(_message.Message):
    __slots__ = ("title", "x_label", "y_label", "series")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    X_LABEL_FIELD_NUMBER: _ClassVar[int]
    Y_LABEL_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    title: str
    x_label: str
    y_label: str
    series: _containers.RepeatedCompositeFieldContainer[DocumentChartSeries]
    def __init__(self, title: _Optional[str] = ..., x_label: _Optional[str] = ..., y_label: _Optional[str] = ..., series: _Optional[_Iterable[_Union[DocumentChartSeries, _Mapping]]] = ...) -> None: ...

class DocumentChartSeries(_message.Message):
    __slots__ = ("label", "points")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    POINTS_FIELD_NUMBER: _ClassVar[int]
    label: str
    points: _containers.RepeatedCompositeFieldContainer[DocumentChartPoint]
    def __init__(self, label: _Optional[str] = ..., points: _Optional[_Iterable[_Union[DocumentChartPoint, _Mapping]]] = ...) -> None: ...

class DocumentChartPoint(_message.Message):
    __slots__ = ("label", "value")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    label: str
    value: float
    def __init__(self, label: _Optional[str] = ..., value: _Optional[float] = ...) -> None: ...

class BookBrief(_message.Message):
    __slots__ = ("schema_version", "title", "creative_direction", "audience", "reader_promise", "structure", "chapter_intent", "front_matter_intent", "back_matter_intent", "additional_direction", "production_metadata", "evidence_boundary", "cpu_only")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    CREATIVE_DIRECTION_FIELD_NUMBER: _ClassVar[int]
    AUDIENCE_FIELD_NUMBER: _ClassVar[int]
    READER_PROMISE_FIELD_NUMBER: _ClassVar[int]
    STRUCTURE_FIELD_NUMBER: _ClassVar[int]
    CHAPTER_INTENT_FIELD_NUMBER: _ClassVar[int]
    FRONT_MATTER_INTENT_FIELD_NUMBER: _ClassVar[int]
    BACK_MATTER_INTENT_FIELD_NUMBER: _ClassVar[int]
    ADDITIONAL_DIRECTION_FIELD_NUMBER: _ClassVar[int]
    PRODUCTION_METADATA_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    CPU_ONLY_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    title: str
    creative_direction: str
    audience: str
    reader_promise: str
    structure: str
    chapter_intent: _containers.RepeatedScalarFieldContainer[str]
    front_matter_intent: _containers.RepeatedScalarFieldContainer[str]
    back_matter_intent: _containers.RepeatedScalarFieldContainer[str]
    additional_direction: str
    production_metadata: BookProductionMetadata
    evidence_boundary: BookEvidenceBoundary
    cpu_only: bool
    def __init__(self, schema_version: _Optional[str] = ..., title: _Optional[str] = ..., creative_direction: _Optional[str] = ..., audience: _Optional[str] = ..., reader_promise: _Optional[str] = ..., structure: _Optional[str] = ..., chapter_intent: _Optional[_Iterable[str]] = ..., front_matter_intent: _Optional[_Iterable[str]] = ..., back_matter_intent: _Optional[_Iterable[str]] = ..., additional_direction: _Optional[str] = ..., production_metadata: _Optional[_Union[BookProductionMetadata, _Mapping]] = ..., evidence_boundary: _Optional[_Union[BookEvidenceBoundary, _Mapping]] = ..., cpu_only: _Optional[bool] = ...) -> None: ...

class BookEvidenceBoundary(_message.Message):
    __slots__ = ("approved_facts", "unknown_details")
    APPROVED_FACTS_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_DETAILS_FIELD_NUMBER: _ClassVar[int]
    approved_facts: _containers.RepeatedScalarFieldContainer[str]
    unknown_details: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, approved_facts: _Optional[_Iterable[str]] = ..., unknown_details: _Optional[_Iterable[str]] = ...) -> None: ...

class BookProductionMetadata(_message.Message):
    __slots__ = ("subtitle", "language", "trim_width_in", "trim_height_in", "margin_in", "content_origin", "generated_with_ai", "external_asset_refs", "generation_runs")
    SUBTITLE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    TRIM_WIDTH_IN_FIELD_NUMBER: _ClassVar[int]
    TRIM_HEIGHT_IN_FIELD_NUMBER: _ClassVar[int]
    MARGIN_IN_FIELD_NUMBER: _ClassVar[int]
    CONTENT_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    GENERATED_WITH_AI_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ASSET_REFS_FIELD_NUMBER: _ClassVar[int]
    GENERATION_RUNS_FIELD_NUMBER: _ClassVar[int]
    subtitle: str
    language: str
    trim_width_in: float
    trim_height_in: float
    margin_in: float
    content_origin: str
    generated_with_ai: bool
    external_asset_refs: _containers.RepeatedScalarFieldContainer[str]
    generation_runs: _containers.RepeatedCompositeFieldContainer[BookGenerationRun]
    def __init__(self, subtitle: _Optional[str] = ..., language: _Optional[str] = ..., trim_width_in: _Optional[float] = ..., trim_height_in: _Optional[float] = ..., margin_in: _Optional[float] = ..., content_origin: _Optional[str] = ..., generated_with_ai: _Optional[bool] = ..., external_asset_refs: _Optional[_Iterable[str]] = ..., generation_runs: _Optional[_Iterable[_Union[BookGenerationRun, _Mapping]]] = ...) -> None: ...

class CPUWorkerReceipt(_message.Message):
    __slots__ = ("model", "artifact_digest_sha256", "observed_at")
    MODEL_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_SHA256_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    model: str
    artifact_digest_sha256: str
    observed_at: str
    def __init__(self, model: _Optional[str] = ..., artifact_digest_sha256: _Optional[str] = ..., observed_at: _Optional[str] = ...) -> None: ...

class BookGenerationRun(_message.Message):
    __slots__ = ("date", "model", "prompt_sha256", "output_sha256", "provider", "section_id", "candidate_id", "part_index", "purpose", "word_count", "input_tokens", "output_tokens", "cpu_worker")
    DATE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    PROMPT_SHA256_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_SHA256_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    SECTION_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    PART_INDEX_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    WORD_COUNT_FIELD_NUMBER: _ClassVar[int]
    INPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    CPU_WORKER_FIELD_NUMBER: _ClassVar[int]
    date: str
    model: str
    prompt_sha256: str
    output_sha256: str
    provider: str
    section_id: str
    candidate_id: str
    part_index: int
    purpose: str
    word_count: int
    input_tokens: int
    output_tokens: int
    cpu_worker: CPUWorkerReceipt
    def __init__(self, date: _Optional[str] = ..., model: _Optional[str] = ..., prompt_sha256: _Optional[str] = ..., output_sha256: _Optional[str] = ..., provider: _Optional[str] = ..., section_id: _Optional[str] = ..., candidate_id: _Optional[str] = ..., part_index: _Optional[int] = ..., purpose: _Optional[str] = ..., word_count: _Optional[int] = ..., input_tokens: _Optional[int] = ..., output_tokens: _Optional[int] = ..., cpu_worker: _Optional[_Union[CPUWorkerReceipt, _Mapping]] = ...) -> None: ...

class ManuscriptPart(_message.Message):
    __slots__ = ("id", "kind", "title", "intent", "text", "position", "candidate_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    title: str
    intent: str
    text: str
    position: int
    candidate_id: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., title: _Optional[str] = ..., intent: _Optional[str] = ..., text: _Optional[str] = ..., position: _Optional[int] = ..., candidate_id: _Optional[str] = ...) -> None: ...

class ManuscriptSource(_message.Message):
    __slots__ = ("schema_version", "source_kind", "title", "brief", "chapters", "plain_text", "front_matter_intent", "back_matter_intent", "production_metadata", "front_matter", "back_matter", "reading_order")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KIND_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    BRIEF_FIELD_NUMBER: _ClassVar[int]
    CHAPTERS_FIELD_NUMBER: _ClassVar[int]
    PLAIN_TEXT_FIELD_NUMBER: _ClassVar[int]
    FRONT_MATTER_INTENT_FIELD_NUMBER: _ClassVar[int]
    BACK_MATTER_INTENT_FIELD_NUMBER: _ClassVar[int]
    PRODUCTION_METADATA_FIELD_NUMBER: _ClassVar[int]
    FRONT_MATTER_FIELD_NUMBER: _ClassVar[int]
    BACK_MATTER_FIELD_NUMBER: _ClassVar[int]
    READING_ORDER_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    source_kind: str
    title: str
    brief: BookBrief
    chapters: _containers.RepeatedCompositeFieldContainer[ManuscriptPart]
    plain_text: str
    front_matter_intent: _containers.RepeatedScalarFieldContainer[str]
    back_matter_intent: _containers.RepeatedScalarFieldContainer[str]
    production_metadata: BookProductionMetadata
    front_matter: _containers.RepeatedCompositeFieldContainer[ManuscriptPart]
    back_matter: _containers.RepeatedCompositeFieldContainer[ManuscriptPart]
    reading_order: _containers.RepeatedCompositeFieldContainer[ManuscriptPart]
    def __init__(self, schema_version: _Optional[str] = ..., source_kind: _Optional[str] = ..., title: _Optional[str] = ..., brief: _Optional[_Union[BookBrief, _Mapping]] = ..., chapters: _Optional[_Iterable[_Union[ManuscriptPart, _Mapping]]] = ..., plain_text: _Optional[str] = ..., front_matter_intent: _Optional[_Iterable[str]] = ..., back_matter_intent: _Optional[_Iterable[str]] = ..., production_metadata: _Optional[_Union[BookProductionMetadata, _Mapping]] = ..., front_matter: _Optional[_Iterable[_Union[ManuscriptPart, _Mapping]]] = ..., back_matter: _Optional[_Iterable[_Union[ManuscriptPart, _Mapping]]] = ..., reading_order: _Optional[_Iterable[_Union[ManuscriptPart, _Mapping]]] = ...) -> None: ...

class DocumentSummary(_message.Message):
    __slots__ = ("id", "title", "profile_key", "status", "word_count", "section_count", "total_cost_micros", "created_at", "coherent", "asset_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    WORD_COUNT_FIELD_NUMBER: _ClassVar[int]
    SECTION_COUNT_FIELD_NUMBER: _ClassVar[int]
    TOTAL_COST_MICROS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    COHERENT_FIELD_NUMBER: _ClassVar[int]
    ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    profile_key: str
    status: str
    word_count: int
    section_count: int
    total_cost_micros: int
    created_at: str
    coherent: bool
    asset_count: int
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., profile_key: _Optional[str] = ..., status: _Optional[str] = ..., word_count: _Optional[int] = ..., section_count: _Optional[int] = ..., total_cost_micros: _Optional[int] = ..., created_at: _Optional[str] = ..., coherent: _Optional[bool] = ..., asset_count: _Optional[int] = ...) -> None: ...

class ListDocumentsRequest(_message.Message):
    __slots__ = ("limit", "status")
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    limit: int
    status: str
    def __init__(self, limit: _Optional[int] = ..., status: _Optional[str] = ...) -> None: ...

class ListDocumentsResponse(_message.Message):
    __slots__ = ("documents",)
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    documents: _containers.RepeatedCompositeFieldContainer[DocumentSummary]
    def __init__(self, documents: _Optional[_Iterable[_Union[DocumentSummary, _Mapping]]] = ...) -> None: ...

class GetDocumentRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetDocumentResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class CreateDocumentRequest(_message.Message):
    __slots__ = ("document", "sections")
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    document: Document
    sections: _containers.RepeatedCompositeFieldContainer[Section]
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ..., sections: _Optional[_Iterable[_Union[Section, _Mapping]]] = ...) -> None: ...

class CreateDocumentResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class AssembleDocumentRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class AssembleDocumentResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class ResumeDocumentRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class ResumeDocumentResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class ExportBookSourceRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class ExportBookSourceResponse(_message.Message):
    __slots__ = ("source",)
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    source: ManuscriptSource
    def __init__(self, source: _Optional[_Union[ManuscriptSource, _Mapping]] = ...) -> None: ...

class AddDocumentAssetRequest(_message.Message):
    __slots__ = ("document_id", "asset")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    asset: DocumentAsset
    def __init__(self, document_id: _Optional[str] = ..., asset: _Optional[_Union[DocumentAsset, _Mapping]] = ...) -> None: ...

class AddDocumentAssetResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class RemoveDocumentAssetRequest(_message.Message):
    __slots__ = ("document_id", "asset_id")
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    document_id: str
    asset_id: str
    def __init__(self, document_id: _Optional[str] = ..., asset_id: _Optional[str] = ...) -> None: ...

class RemoveDocumentAssetResponse(_message.Message):
    __slots__ = ("document",)
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    document: Document
    def __init__(self, document: _Optional[_Union[Document, _Mapping]] = ...) -> None: ...

class RenderDeliverableRequest(_message.Message):
    __slots__ = ("id", "pdf", "title_override", "byline")
    ID_FIELD_NUMBER: _ClassVar[int]
    PDF_FIELD_NUMBER: _ClassVar[int]
    TITLE_OVERRIDE_FIELD_NUMBER: _ClassVar[int]
    BYLINE_FIELD_NUMBER: _ClassVar[int]
    id: str
    pdf: bool
    title_override: str
    byline: str
    def __init__(self, id: _Optional[str] = ..., pdf: _Optional[bool] = ..., title_override: _Optional[str] = ..., byline: _Optional[str] = ...) -> None: ...

class RenderDeliverableResponse(_message.Message):
    __slots__ = ("deliverable",)
    DELIVERABLE_FIELD_NUMBER: _ClassVar[int]
    deliverable: Deliverable
    def __init__(self, deliverable: _Optional[_Union[Deliverable, _Mapping]] = ...) -> None: ...

class Deliverable(_message.Message):
    __slots__ = ("deliverable_id", "title", "words", "html", "markdown", "pdf", "assets", "created_at")
    DELIVERABLE_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    WORDS_FIELD_NUMBER: _ClassVar[int]
    HTML_FIELD_NUMBER: _ClassVar[int]
    MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    PDF_FIELD_NUMBER: _ClassVar[int]
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    deliverable_id: str
    title: str
    words: int
    html: str
    markdown: str
    pdf: str
    assets: _containers.RepeatedScalarFieldContainer[str]
    created_at: str
    def __init__(self, deliverable_id: _Optional[str] = ..., title: _Optional[str] = ..., words: _Optional[int] = ..., html: _Optional[str] = ..., markdown: _Optional[str] = ..., pdf: _Optional[str] = ..., assets: _Optional[_Iterable[str]] = ..., created_at: _Optional[str] = ...) -> None: ...

class ConformanceRequest(_message.Message):
    __slots__ = ("style_key", "text")
    STYLE_KEY_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    style_key: str
    text: str
    def __init__(self, style_key: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class ConformanceResponse(_message.Message):
    __slots__ = ("report",)
    REPORT_FIELD_NUMBER: _ClassVar[int]
    report: _struct_pb2.Struct
    def __init__(self, report: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...
