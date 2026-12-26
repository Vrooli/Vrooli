from react_component_library.v1.shared import shared_pb2 as _shared_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class FindingSeverity(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FINDING_SEVERITY_UNSPECIFIED: _ClassVar[FindingSeverity]
    FINDING_SEVERITY_BLOCKER: _ClassVar[FindingSeverity]
    FINDING_SEVERITY_HIGH: _ClassVar[FindingSeverity]
    FINDING_SEVERITY_MEDIUM: _ClassVar[FindingSeverity]
    FINDING_SEVERITY_LOW: _ClassVar[FindingSeverity]
    FINDING_SEVERITY_INFO: _ClassVar[FindingSeverity]

class FindingStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FINDING_STATUS_UNSPECIFIED: _ClassVar[FindingStatus]
    FINDING_STATUS_OPEN: _ClassVar[FindingStatus]
    FINDING_STATUS_ACKNOWLEDGED: _ClassVar[FindingStatus]
    FINDING_STATUS_ACCEPTED: _ClassVar[FindingStatus]
    FINDING_STATUS_FIXED: _ClassVar[FindingStatus]
    FINDING_STATUS_RETIRED: _ClassVar[FindingStatus]

class DispositionDecision(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DISPOSITION_DECISION_UNSPECIFIED: _ClassVar[DispositionDecision]
    DISPOSITION_DECISION_ACKNOWLEDGE: _ClassVar[DispositionDecision]
    DISPOSITION_DECISION_ACCEPT_RISK: _ClassVar[DispositionDecision]
    DISPOSITION_DECISION_FIX: _ClassVar[DispositionDecision]
    DISPOSITION_DECISION_RETIRE: _ClassVar[DispositionDecision]
FINDING_SEVERITY_UNSPECIFIED: FindingSeverity
FINDING_SEVERITY_BLOCKER: FindingSeverity
FINDING_SEVERITY_HIGH: FindingSeverity
FINDING_SEVERITY_MEDIUM: FindingSeverity
FINDING_SEVERITY_LOW: FindingSeverity
FINDING_SEVERITY_INFO: FindingSeverity
FINDING_STATUS_UNSPECIFIED: FindingStatus
FINDING_STATUS_OPEN: FindingStatus
FINDING_STATUS_ACKNOWLEDGED: FindingStatus
FINDING_STATUS_ACCEPTED: FindingStatus
FINDING_STATUS_FIXED: FindingStatus
FINDING_STATUS_RETIRED: FindingStatus
DISPOSITION_DECISION_UNSPECIFIED: DispositionDecision
DISPOSITION_DECISION_ACKNOWLEDGE: DispositionDecision
DISPOSITION_DECISION_ACCEPT_RISK: DispositionDecision
DISPOSITION_DECISION_FIX: DispositionDecision
DISPOSITION_DECISION_RETIRE: DispositionDecision

class Finding(_message.Message):
    __slots__ = ("id", "subject_kind", "subject_id", "gate", "severity", "status", "message", "remediation", "evidence_json", "docs_ref", "owner", "created_at", "dispositions")
    ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_ID_FIELD_NUMBER: _ClassVar[int]
    GATE_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REMEDIATION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_JSON_FIELD_NUMBER: _ClassVar[int]
    DOCS_REF_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    DISPOSITIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    subject_kind: str
    subject_id: str
    gate: str
    severity: FindingSeverity
    status: FindingStatus
    message: str
    remediation: str
    evidence_json: str
    docs_ref: str
    owner: str
    created_at: str
    dispositions: _containers.RepeatedCompositeFieldContainer[FindingDisposition]
    def __init__(self, id: _Optional[str] = ..., subject_kind: _Optional[str] = ..., subject_id: _Optional[str] = ..., gate: _Optional[str] = ..., severity: _Optional[_Union[FindingSeverity, str]] = ..., status: _Optional[_Union[FindingStatus, str]] = ..., message: _Optional[str] = ..., remediation: _Optional[str] = ..., evidence_json: _Optional[str] = ..., docs_ref: _Optional[str] = ..., owner: _Optional[str] = ..., created_at: _Optional[str] = ..., dispositions: _Optional[_Iterable[_Union[FindingDisposition, _Mapping]]] = ...) -> None: ...

class FindingDisposition(_message.Message):
    __slots__ = ("id", "decision", "reason", "actor", "at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DECISION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    decision: DispositionDecision
    reason: str
    actor: str
    at: str
    def __init__(self, id: _Optional[str] = ..., decision: _Optional[_Union[DispositionDecision, str]] = ..., reason: _Optional[str] = ..., actor: _Optional[str] = ..., at: _Optional[str] = ...) -> None: ...

class ListFindingsRequest(_message.Message):
    __slots__ = ("status", "severity", "subject_kind", "query", "limit", "offset")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_KIND_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    status: FindingStatus
    severity: FindingSeverity
    subject_kind: str
    query: str
    limit: int
    offset: int
    def __init__(self, status: _Optional[_Union[FindingStatus, str]] = ..., severity: _Optional[_Union[FindingSeverity, str]] = ..., subject_kind: _Optional[str] = ..., query: _Optional[str] = ..., limit: _Optional[int] = ..., offset: _Optional[int] = ...) -> None: ...

class ListFindingsResponse(_message.Message):
    __slots__ = ("findings", "total")
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    findings: _containers.RepeatedCompositeFieldContainer[Finding]
    total: int
    def __init__(self, findings: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class GetFindingRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetFindingResponse(_message.Message):
    __slots__ = ("finding",)
    FINDING_FIELD_NUMBER: _ClassVar[int]
    finding: Finding
    def __init__(self, finding: _Optional[_Union[Finding, _Mapping]] = ...) -> None: ...

class RecordDispositionRequest(_message.Message):
    __slots__ = ("id", "decision", "reason", "actor")
    ID_FIELD_NUMBER: _ClassVar[int]
    DECISION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    id: str
    decision: DispositionDecision
    reason: str
    actor: str
    def __init__(self, id: _Optional[str] = ..., decision: _Optional[_Union[DispositionDecision, str]] = ..., reason: _Optional[str] = ..., actor: _Optional[str] = ...) -> None: ...

class RecordDispositionResponse(_message.Message):
    __slots__ = ("finding",)
    FINDING_FIELD_NUMBER: _ClassVar[int]
    finding: Finding
    def __init__(self, finding: _Optional[_Union[Finding, _Mapping]] = ...) -> None: ...

class AssignFindingRequest(_message.Message):
    __slots__ = ("id", "owner")
    ID_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    id: str
    owner: str
    def __init__(self, id: _Optional[str] = ..., owner: _Optional[str] = ...) -> None: ...

class AssignFindingResponse(_message.Message):
    __slots__ = ("finding",)
    FINDING_FIELD_NUMBER: _ClassVar[int]
    finding: Finding
    def __init__(self, finding: _Optional[_Union[Finding, _Mapping]] = ...) -> None: ...

class GetReviewSummaryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ReviewSummary(_message.Message):
    __slots__ = ("open", "blockers", "high", "acknowledged", "accepted", "fixed")
    OPEN_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    HIGH_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGED_FIELD_NUMBER: _ClassVar[int]
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    FIXED_FIELD_NUMBER: _ClassVar[int]
    open: int
    blockers: int
    high: int
    acknowledged: int
    accepted: int
    fixed: int
    def __init__(self, open: _Optional[int] = ..., blockers: _Optional[int] = ..., high: _Optional[int] = ..., acknowledged: _Optional[int] = ..., accepted: _Optional[int] = ..., fixed: _Optional[int] = ...) -> None: ...

class GetReviewSummaryResponse(_message.Message):
    __slots__ = ("summary",)
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    summary: ReviewSummary
    def __init__(self, summary: _Optional[_Union[ReviewSummary, _Mapping]] = ...) -> None: ...

class GetCritiqueRubricRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class CritiqueRubric(_message.Message):
    __slots__ = ("rubric_version", "policy_version", "dimensions", "anchors", "calibrated")
    RUBRIC_VERSION_FIELD_NUMBER: _ClassVar[int]
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    ANCHORS_FIELD_NUMBER: _ClassVar[int]
    CALIBRATED_FIELD_NUMBER: _ClassVar[int]
    rubric_version: str
    policy_version: str
    dimensions: _containers.RepeatedScalarFieldContainer[str]
    anchors: _containers.RepeatedScalarFieldContainer[str]
    calibrated: bool
    def __init__(self, rubric_version: _Optional[str] = ..., policy_version: _Optional[str] = ..., dimensions: _Optional[_Iterable[str]] = ..., anchors: _Optional[_Iterable[str]] = ..., calibrated: _Optional[bool] = ...) -> None: ...

class CritiqueTarget(_message.Message):
    __slots__ = ("scenario", "design_id", "revision", "render_hash")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DESIGN_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    design_id: str
    revision: str
    render_hash: str
    def __init__(self, scenario: _Optional[str] = ..., design_id: _Optional[str] = ..., revision: _Optional[str] = ..., render_hash: _Optional[str] = ...) -> None: ...

class CriticIdentity(_message.Message):
    __slots__ = ("kind", "id", "version", "model", "profile")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    PROFILE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    id: str
    version: str
    model: str
    profile: str
    def __init__(self, kind: _Optional[str] = ..., id: _Optional[str] = ..., version: _Optional[str] = ..., model: _Optional[str] = ..., profile: _Optional[str] = ...) -> None: ...

class CritiqueEvidence(_message.Message):
    __slots__ = ("capture_id", "artifact", "region", "state", "width", "height", "render_hash")
    CAPTURE_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    capture_id: str
    artifact: str
    region: str
    state: str
    width: int
    height: int
    render_hash: str
    def __init__(self, capture_id: _Optional[str] = ..., artifact: _Optional[str] = ..., region: _Optional[str] = ..., state: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., render_hash: _Optional[str] = ...) -> None: ...

class CritiqueRating(_message.Message):
    __slots__ = ("dimension", "score", "rationale", "evidence")
    DIMENSION_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    dimension: str
    score: int
    rationale: str
    evidence: _containers.RepeatedCompositeFieldContainer[CritiqueEvidence]
    def __init__(self, dimension: _Optional[str] = ..., score: _Optional[int] = ..., rationale: _Optional[str] = ..., evidence: _Optional[_Iterable[_Union[CritiqueEvidence, _Mapping]]] = ...) -> None: ...

class CritiqueFinding(_message.Message):
    __slots__ = ("dimension", "severity", "rationale", "correction", "evidence")
    DIMENSION_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    dimension: str
    severity: str
    rationale: str
    correction: str
    evidence: CritiqueEvidence
    def __init__(self, dimension: _Optional[str] = ..., severity: _Optional[str] = ..., rationale: _Optional[str] = ..., correction: _Optional[str] = ..., evidence: _Optional[_Union[CritiqueEvidence, _Mapping]] = ...) -> None: ...

class VisualCritique(_message.Message):
    __slots__ = ("target", "rubric_version", "policy_version", "critic", "ratings", "findings")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUBRIC_VERSION_FIELD_NUMBER: _ClassVar[int]
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    CRITIC_FIELD_NUMBER: _ClassVar[int]
    RATINGS_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    target: CritiqueTarget
    rubric_version: str
    policy_version: str
    critic: CriticIdentity
    ratings: _containers.RepeatedCompositeFieldContainer[CritiqueRating]
    findings: _containers.RepeatedCompositeFieldContainer[CritiqueFinding]
    def __init__(self, target: _Optional[_Union[CritiqueTarget, _Mapping]] = ..., rubric_version: _Optional[str] = ..., policy_version: _Optional[str] = ..., critic: _Optional[_Union[CriticIdentity, _Mapping]] = ..., ratings: _Optional[_Iterable[_Union[CritiqueRating, _Mapping]]] = ..., findings: _Optional[_Iterable[_Union[CritiqueFinding, _Mapping]]] = ...) -> None: ...

class CritiqueAssessment(_message.Message):
    __slots__ = ("visual_floor_met", "minimum_score", "blocking_dimensions", "blocking_findings", "acceptance_established")
    VISUAL_FLOOR_MET_FIELD_NUMBER: _ClassVar[int]
    MINIMUM_SCORE_FIELD_NUMBER: _ClassVar[int]
    BLOCKING_DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    BLOCKING_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    ACCEPTANCE_ESTABLISHED_FIELD_NUMBER: _ClassVar[int]
    visual_floor_met: bool
    minimum_score: int
    blocking_dimensions: _containers.RepeatedScalarFieldContainer[str]
    blocking_findings: _containers.RepeatedScalarFieldContainer[int]
    acceptance_established: bool
    def __init__(self, visual_floor_met: _Optional[bool] = ..., minimum_score: _Optional[int] = ..., blocking_dimensions: _Optional[_Iterable[str]] = ..., blocking_findings: _Optional[_Iterable[int]] = ..., acceptance_established: _Optional[bool] = ...) -> None: ...

class RecordCritiqueRequest(_message.Message):
    __slots__ = ("idempotency_key", "review")
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    idempotency_key: str
    review: VisualCritique
    def __init__(self, idempotency_key: _Optional[str] = ..., review: _Optional[_Union[VisualCritique, _Mapping]] = ...) -> None: ...

class GetCritiqueRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class CritiqueRecord(_message.Message):
    __slots__ = ("id", "hash", "review", "assessment", "recorded_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    HASH_FIELD_NUMBER: _ClassVar[int]
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    ASSESSMENT_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    hash: str
    review: VisualCritique
    assessment: CritiqueAssessment
    recorded_at: str
    def __init__(self, id: _Optional[str] = ..., hash: _Optional[str] = ..., review: _Optional[_Union[VisualCritique, _Mapping]] = ..., assessment: _Optional[_Union[CritiqueAssessment, _Mapping]] = ..., recorded_at: _Optional[str] = ...) -> None: ...

class ListCritiquesRequest(_message.Message):
    __slots__ = ("target", "before_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    BEFORE_ID_FIELD_NUMBER: _ClassVar[int]
    target: CritiqueTarget
    before_id: str
    def __init__(self, target: _Optional[_Union[CritiqueTarget, _Mapping]] = ..., before_id: _Optional[str] = ...) -> None: ...

class CritiqueSummary(_message.Message):
    __slots__ = ("id", "hash", "critic", "assessment", "recorded_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    HASH_FIELD_NUMBER: _ClassVar[int]
    CRITIC_FIELD_NUMBER: _ClassVar[int]
    ASSESSMENT_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    hash: str
    critic: CriticIdentity
    assessment: CritiqueAssessment
    recorded_at: str
    def __init__(self, id: _Optional[str] = ..., hash: _Optional[str] = ..., critic: _Optional[_Union[CriticIdentity, _Mapping]] = ..., assessment: _Optional[_Union[CritiqueAssessment, _Mapping]] = ..., recorded_at: _Optional[str] = ...) -> None: ...

class ListCritiquesResponse(_message.Message):
    __slots__ = ("reviews", "next_before_id")
    REVIEWS_FIELD_NUMBER: _ClassVar[int]
    NEXT_BEFORE_ID_FIELD_NUMBER: _ClassVar[int]
    reviews: _containers.RepeatedCompositeFieldContainer[CritiqueSummary]
    next_before_id: str
    def __init__(self, reviews: _Optional[_Iterable[_Union[CritiqueSummary, _Mapping]]] = ..., next_before_id: _Optional[str] = ...) -> None: ...

class CheckCandidateAcceptanceRequest(_message.Message):
    __slots__ = ("render", "expected_render_hash", "critique_ids")
    RENDER_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    CRITIQUE_IDS_FIELD_NUMBER: _ClassVar[int]
    render: _shared_pb2.RenderCandidateRequest
    expected_render_hash: str
    critique_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, render: _Optional[_Union[_shared_pb2.RenderCandidateRequest, _Mapping]] = ..., expected_render_hash: _Optional[str] = ..., critique_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class AcceptanceRequirement(_message.Message):
    __slots__ = ("code", "status", "detail", "evidence_ids")
    CODE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_IDS_FIELD_NUMBER: _ClassVar[int]
    code: str
    status: str
    detail: str
    evidence_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, code: _Optional[str] = ..., status: _Optional[str] = ..., detail: _Optional[str] = ..., evidence_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class CandidateAcceptanceCheck(_message.Message):
    __slots__ = ("input_hashes", "candidate", "render_hash", "policy_version", "requirements", "ready", "acceptance_established")
    class InputHashesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    INPUT_HASHES_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    ACCEPTANCE_ESTABLISHED_FIELD_NUMBER: _ClassVar[int]
    input_hashes: _containers.ScalarMap[str, str]
    candidate: _shared_pb2.CandidateReference
    render_hash: str
    policy_version: str
    requirements: _containers.RepeatedCompositeFieldContainer[AcceptanceRequirement]
    ready: bool
    acceptance_established: bool
    def __init__(self, input_hashes: _Optional[_Mapping[str, str]] = ..., candidate: _Optional[_Union[_shared_pb2.CandidateReference, _Mapping]] = ..., render_hash: _Optional[str] = ..., policy_version: _Optional[str] = ..., requirements: _Optional[_Iterable[_Union[AcceptanceRequirement, _Mapping]]] = ..., ready: _Optional[bool] = ..., acceptance_established: _Optional[bool] = ...) -> None: ...

class AcceptCandidateRequest(_message.Message):
    __slots__ = ("check", "actor", "idempotency_key")
    CHECK_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    check: CheckCandidateAcceptanceRequest
    actor: str
    idempotency_key: str
    def __init__(self, check: _Optional[_Union[CheckCandidateAcceptanceRequest, _Mapping]] = ..., actor: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class GetAcceptanceRequest(_message.Message):
    __slots__ = ("scenario", "design_id", "id")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DESIGN_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    design_id: str
    id: str
    def __init__(self, scenario: _Optional[str] = ..., design_id: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class AcceptanceDecisionIntent(_message.Message):
    __slots__ = ("design_id", "candidate_hash", "expected_render_hash", "actor", "kit", "theme", "direction", "preview_state", "missing_label", "failed_label", "critique_ids")
    DESIGN_ID_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_HASH_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    KIT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_STATE_FIELD_NUMBER: _ClassVar[int]
    MISSING_LABEL_FIELD_NUMBER: _ClassVar[int]
    FAILED_LABEL_FIELD_NUMBER: _ClassVar[int]
    CRITIQUE_IDS_FIELD_NUMBER: _ClassVar[int]
    design_id: str
    candidate_hash: str
    expected_render_hash: str
    actor: str
    kit: str
    theme: str
    direction: str
    preview_state: str
    missing_label: str
    failed_label: str
    critique_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, design_id: _Optional[str] = ..., candidate_hash: _Optional[str] = ..., expected_render_hash: _Optional[str] = ..., actor: _Optional[str] = ..., kit: _Optional[str] = ..., theme: _Optional[str] = ..., direction: _Optional[str] = ..., preview_state: _Optional[str] = ..., missing_label: _Optional[str] = ..., failed_label: _Optional[str] = ..., critique_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class AcceptanceFacts(_message.Message):
    __slots__ = ("policy_version", "candidate_hash", "render_hash", "input_hashes", "requirements")
    class InputHashesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    POLICY_VERSION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_HASH_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    INPUT_HASHES_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    policy_version: str
    candidate_hash: str
    render_hash: str
    input_hashes: _containers.ScalarMap[str, str]
    requirements: _containers.RepeatedCompositeFieldContainer[AcceptanceRequirement]
    def __init__(self, policy_version: _Optional[str] = ..., candidate_hash: _Optional[str] = ..., render_hash: _Optional[str] = ..., input_hashes: _Optional[_Mapping[str, str]] = ..., requirements: _Optional[_Iterable[_Union[AcceptanceRequirement, _Mapping]]] = ...) -> None: ...

class AcceptanceDecision(_message.Message):
    __slots__ = ("schema_version", "id", "hash", "state", "intent", "base_hash", "facts", "detail", "created_at", "completed_at")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    HASH_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    BASE_HASH_FIELD_NUMBER: _ClassVar[int]
    FACTS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    schema_version: int
    id: str
    hash: str
    state: str
    intent: AcceptanceDecisionIntent
    base_hash: str
    facts: AcceptanceFacts
    detail: str
    created_at: str
    completed_at: str
    def __init__(self, schema_version: _Optional[int] = ..., id: _Optional[str] = ..., hash: _Optional[str] = ..., state: _Optional[str] = ..., intent: _Optional[_Union[AcceptanceDecisionIntent, _Mapping]] = ..., base_hash: _Optional[str] = ..., facts: _Optional[_Union[AcceptanceFacts, _Mapping]] = ..., detail: _Optional[str] = ..., created_at: _Optional[str] = ..., completed_at: _Optional[str] = ...) -> None: ...
