import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PriorWorkKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PRIOR_WORK_KIND_UNSPECIFIED: _ClassVar[PriorWorkKind]
    PRIOR_WORK_KIND_ACTIVE_WORK: _ClassVar[PriorWorkKind]
    PRIOR_WORK_KIND_PUBLISHED_RESULTS: _ClassVar[PriorWorkKind]
    PRIOR_WORK_KIND_PRIMARY_REFERENCE: _ClassVar[PriorWorkKind]

class PriorWorkOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PRIOR_WORK_OUTCOME_UNSPECIFIED: _ClassVar[PriorWorkOutcome]
    PRIOR_WORK_OUTCOME_NO_MATCH_IN_SEARCH: _ClassVar[PriorWorkOutcome]
    PRIOR_WORK_OUTCOME_RELATED: _ClassVar[PriorWorkOutcome]
    PRIOR_WORK_OUTCOME_DIRECT_MATCH: _ClassVar[PriorWorkOutcome]
    PRIOR_WORK_OUTCOME_INCOMPLETE: _ClassVar[PriorWorkOutcome]

class ResearchReplayKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RESEARCH_REPLAY_KIND_UNSPECIFIED: _ClassVar[ResearchReplayKind]
    RESEARCH_REPLAY_KIND_FORMAL_PROOF: _ClassVar[ResearchReplayKind]
    RESEARCH_REPLAY_KIND_EXACT_COMPUTATION: _ClassVar[ResearchReplayKind]
    RESEARCH_REPLAY_KIND_SIMULATION: _ClassVar[ResearchReplayKind]

class ResearchReplayOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    RESEARCH_REPLAY_OUTCOME_UNSPECIFIED: _ClassVar[ResearchReplayOutcome]
    RESEARCH_REPLAY_OUTCOME_PASSED: _ClassVar[ResearchReplayOutcome]
    RESEARCH_REPLAY_OUTCOME_FAILED: _ClassVar[ResearchReplayOutcome]
    RESEARCH_REPLAY_OUTCOME_INCONCLUSIVE: _ClassVar[ResearchReplayOutcome]

class ReplayArtifactRole(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    REPLAY_ARTIFACT_ROLE_UNSPECIFIED: _ClassVar[ReplayArtifactRole]
    REPLAY_ARTIFACT_ROLE_INPUT: _ClassVar[ReplayArtifactRole]
    REPLAY_ARTIFACT_ROLE_REPORT: _ClassVar[ReplayArtifactRole]
    REPLAY_ARTIFACT_ROLE_OTHER: _ClassVar[ReplayArtifactRole]

class PeerReviewEvidenceKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PEER_REVIEW_EVIDENCE_KIND_UNSPECIFIED: _ClassVar[PeerReviewEvidenceKind]
    PEER_REVIEW_EVIDENCE_KIND_MANUSCRIPT: _ClassVar[PeerReviewEvidenceKind]
    PEER_REVIEW_EVIDENCE_KIND_FORMAL_PROOF: _ClassVar[PeerReviewEvidenceKind]
    PEER_REVIEW_EVIDENCE_KIND_EXACT_COMPUTATION: _ClassVar[PeerReviewEvidenceKind]
    PEER_REVIEW_EVIDENCE_KIND_SIMULATION: _ClassVar[PeerReviewEvidenceKind]

class PeerReviewVerdict(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PEER_REVIEW_VERDICT_UNSPECIFIED: _ClassVar[PeerReviewVerdict]
    PEER_REVIEW_VERDICT_ACCEPTED: _ClassVar[PeerReviewVerdict]
    PEER_REVIEW_VERDICT_CHANGES_REQUIRED: _ClassVar[PeerReviewVerdict]
    PEER_REVIEW_VERDICT_INCONCLUSIVE: _ClassVar[PeerReviewVerdict]

class PeerReviewFindingKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PEER_REVIEW_FINDING_KIND_UNSPECIFIED: _ClassVar[PeerReviewFindingKind]
    PEER_REVIEW_FINDING_KIND_PRIOR_WORK: _ClassVar[PeerReviewFindingKind]
    PEER_REVIEW_FINDING_KIND_COVERAGE: _ClassVar[PeerReviewFindingKind]
    PEER_REVIEW_FINDING_KIND_CORRECTNESS: _ClassVar[PeerReviewFindingKind]
    PEER_REVIEW_FINDING_KIND_REPRODUCIBILITY: _ClassVar[PeerReviewFindingKind]
    PEER_REVIEW_FINDING_KIND_EXPOSITION: _ClassVar[PeerReviewFindingKind]

class PeerReviewFindingResolution(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PEER_REVIEW_FINDING_RESOLUTION_UNSPECIFIED: _ClassVar[PeerReviewFindingResolution]
    PEER_REVIEW_FINDING_RESOLUTION_OPEN: _ClassVar[PeerReviewFindingResolution]
    PEER_REVIEW_FINDING_RESOLUTION_RESOLVED: _ClassVar[PeerReviewFindingResolution]
PRIOR_WORK_KIND_UNSPECIFIED: PriorWorkKind
PRIOR_WORK_KIND_ACTIVE_WORK: PriorWorkKind
PRIOR_WORK_KIND_PUBLISHED_RESULTS: PriorWorkKind
PRIOR_WORK_KIND_PRIMARY_REFERENCE: PriorWorkKind
PRIOR_WORK_OUTCOME_UNSPECIFIED: PriorWorkOutcome
PRIOR_WORK_OUTCOME_NO_MATCH_IN_SEARCH: PriorWorkOutcome
PRIOR_WORK_OUTCOME_RELATED: PriorWorkOutcome
PRIOR_WORK_OUTCOME_DIRECT_MATCH: PriorWorkOutcome
PRIOR_WORK_OUTCOME_INCOMPLETE: PriorWorkOutcome
RESEARCH_REPLAY_KIND_UNSPECIFIED: ResearchReplayKind
RESEARCH_REPLAY_KIND_FORMAL_PROOF: ResearchReplayKind
RESEARCH_REPLAY_KIND_EXACT_COMPUTATION: ResearchReplayKind
RESEARCH_REPLAY_KIND_SIMULATION: ResearchReplayKind
RESEARCH_REPLAY_OUTCOME_UNSPECIFIED: ResearchReplayOutcome
RESEARCH_REPLAY_OUTCOME_PASSED: ResearchReplayOutcome
RESEARCH_REPLAY_OUTCOME_FAILED: ResearchReplayOutcome
RESEARCH_REPLAY_OUTCOME_INCONCLUSIVE: ResearchReplayOutcome
REPLAY_ARTIFACT_ROLE_UNSPECIFIED: ReplayArtifactRole
REPLAY_ARTIFACT_ROLE_INPUT: ReplayArtifactRole
REPLAY_ARTIFACT_ROLE_REPORT: ReplayArtifactRole
REPLAY_ARTIFACT_ROLE_OTHER: ReplayArtifactRole
PEER_REVIEW_EVIDENCE_KIND_UNSPECIFIED: PeerReviewEvidenceKind
PEER_REVIEW_EVIDENCE_KIND_MANUSCRIPT: PeerReviewEvidenceKind
PEER_REVIEW_EVIDENCE_KIND_FORMAL_PROOF: PeerReviewEvidenceKind
PEER_REVIEW_EVIDENCE_KIND_EXACT_COMPUTATION: PeerReviewEvidenceKind
PEER_REVIEW_EVIDENCE_KIND_SIMULATION: PeerReviewEvidenceKind
PEER_REVIEW_VERDICT_UNSPECIFIED: PeerReviewVerdict
PEER_REVIEW_VERDICT_ACCEPTED: PeerReviewVerdict
PEER_REVIEW_VERDICT_CHANGES_REQUIRED: PeerReviewVerdict
PEER_REVIEW_VERDICT_INCONCLUSIVE: PeerReviewVerdict
PEER_REVIEW_FINDING_KIND_UNSPECIFIED: PeerReviewFindingKind
PEER_REVIEW_FINDING_KIND_PRIOR_WORK: PeerReviewFindingKind
PEER_REVIEW_FINDING_KIND_COVERAGE: PeerReviewFindingKind
PEER_REVIEW_FINDING_KIND_CORRECTNESS: PeerReviewFindingKind
PEER_REVIEW_FINDING_KIND_REPRODUCIBILITY: PeerReviewFindingKind
PEER_REVIEW_FINDING_KIND_EXPOSITION: PeerReviewFindingKind
PEER_REVIEW_FINDING_RESOLUTION_UNSPECIFIED: PeerReviewFindingResolution
PEER_REVIEW_FINDING_RESOLUTION_OPEN: PeerReviewFindingResolution
PEER_REVIEW_FINDING_RESOLUTION_RESOLVED: PeerReviewFindingResolution

class Problem(_message.Message):
    __slots__ = ("id", "source_url", "statement", "target", "target_sha256", "registered_at", "statement_sha256", "statement_review")
    ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    REGISTERED_AT_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_REVIEW_FIELD_NUMBER: _ClassVar[int]
    id: str
    source_url: str
    statement: str
    target: str
    target_sha256: str
    registered_at: _timestamp_pb2.Timestamp
    statement_sha256: str
    statement_review: StatementReview
    def __init__(self, id: _Optional[str] = ..., source_url: _Optional[str] = ..., statement: _Optional[str] = ..., target: _Optional[str] = ..., target_sha256: _Optional[str] = ..., registered_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., statement_sha256: _Optional[str] = ..., statement_review: _Optional[_Union[StatementReview, _Mapping]] = ...) -> None: ...

class StatementReview(_message.Message):
    __slots__ = ("problem_id", "source_snapshot_id", "source_sha256", "statement_sha256", "target_sha256", "reviewer", "notes", "reviewed_at")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_AT_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    source_snapshot_id: str
    source_sha256: str
    statement_sha256: str
    target_sha256: str
    reviewer: str
    notes: str
    reviewed_at: _timestamp_pb2.Timestamp
    def __init__(self, problem_id: _Optional[str] = ..., source_snapshot_id: _Optional[str] = ..., source_sha256: _Optional[str] = ..., statement_sha256: _Optional[str] = ..., target_sha256: _Optional[str] = ..., reviewer: _Optional[str] = ..., notes: _Optional[str] = ..., reviewed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CatalogDefinition(_message.Message):
    __slots__ = ("id", "text", "referenced")
    ID_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    REFERENCED_FIELD_NUMBER: _ClassVar[int]
    id: int
    text: str
    referenced: bool
    def __init__(self, id: _Optional[int] = ..., text: _Optional[str] = ..., referenced: _Optional[bool] = ...) -> None: ...

class CatalogVerification(_message.Message):
    __slots__ = ("tier", "adapter", "criteria", "metric", "verifier")
    TIER_FIELD_NUMBER: _ClassVar[int]
    ADAPTER_FIELD_NUMBER: _ClassVar[int]
    CRITERIA_FIELD_NUMBER: _ClassVar[int]
    METRIC_FIELD_NUMBER: _ClassVar[int]
    VERIFIER_FIELD_NUMBER: _ClassVar[int]
    tier: str
    adapter: str
    criteria: str
    metric: str
    verifier: str
    def __init__(self, tier: _Optional[str] = ..., adapter: _Optional[str] = ..., criteria: _Optional[str] = ..., metric: _Optional[str] = ..., verifier: _Optional[str] = ...) -> None: ...

class CatalogReference(_message.Message):
    __slots__ = ("label", "url")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    label: str
    url: str
    def __init__(self, label: _Optional[str] = ..., url: _Optional[str] = ...) -> None: ...

class CatalogRelatedRecord(_message.Message):
    __slots__ = ("id", "relationship", "title", "description", "status", "record_url", "report_sha256")
    ID_FIELD_NUMBER: _ClassVar[int]
    RELATIONSHIP_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RECORD_URL_FIELD_NUMBER: _ClassVar[int]
    REPORT_SHA256_FIELD_NUMBER: _ClassVar[int]
    id: str
    relationship: str
    title: str
    description: str
    status: str
    record_url: str
    report_sha256: str
    def __init__(self, id: _Optional[str] = ..., relationship: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., status: _Optional[str] = ..., record_url: _Optional[str] = ..., report_sha256: _Optional[str] = ...) -> None: ...

class CatalogSource(_message.Message):
    __slots__ = ("catalog", "external_id", "page_url", "data_url", "title", "statement", "format", "status", "substatus", "announced", "collection", "reference", "upstream_commit", "definitions_url", "definitions", "verification", "references", "related_records")
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    PAGE_URL_FIELD_NUMBER: _ClassVar[int]
    DATA_URL_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SUBSTATUS_FIELD_NUMBER: _ClassVar[int]
    ANNOUNCED_FIELD_NUMBER: _ClassVar[int]
    COLLECTION_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    UPSTREAM_COMMIT_FIELD_NUMBER: _ClassVar[int]
    DEFINITIONS_URL_FIELD_NUMBER: _ClassVar[int]
    DEFINITIONS_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    REFERENCES_FIELD_NUMBER: _ClassVar[int]
    RELATED_RECORDS_FIELD_NUMBER: _ClassVar[int]
    catalog: str
    external_id: str
    page_url: str
    data_url: str
    title: str
    statement: str
    format: str
    status: str
    substatus: str
    announced: str
    collection: str
    reference: str
    upstream_commit: str
    definitions_url: str
    definitions: _containers.RepeatedCompositeFieldContainer[CatalogDefinition]
    verification: CatalogVerification
    references: _containers.RepeatedCompositeFieldContainer[CatalogReference]
    related_records: _containers.RepeatedCompositeFieldContainer[CatalogRelatedRecord]
    def __init__(self, catalog: _Optional[str] = ..., external_id: _Optional[str] = ..., page_url: _Optional[str] = ..., data_url: _Optional[str] = ..., title: _Optional[str] = ..., statement: _Optional[str] = ..., format: _Optional[str] = ..., status: _Optional[str] = ..., substatus: _Optional[str] = ..., announced: _Optional[str] = ..., collection: _Optional[str] = ..., reference: _Optional[str] = ..., upstream_commit: _Optional[str] = ..., definitions_url: _Optional[str] = ..., definitions: _Optional[_Iterable[_Union[CatalogDefinition, _Mapping]]] = ..., verification: _Optional[_Union[CatalogVerification, _Mapping]] = ..., references: _Optional[_Iterable[_Union[CatalogReference, _Mapping]]] = ..., related_records: _Optional[_Iterable[_Union[CatalogRelatedRecord, _Mapping]]] = ...) -> None: ...

class CatalogSnapshot(_message.Message):
    __slots__ = ("snapshot_id", "sha256", "source", "captured_at", "priority_check", "github_priority_check")
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_CHECK_FIELD_NUMBER: _ClassVar[int]
    GITHUB_PRIORITY_CHECK_FIELD_NUMBER: _ClassVar[int]
    snapshot_id: str
    sha256: str
    source: CatalogSource
    captured_at: _timestamp_pb2.Timestamp
    priority_check: CatalogPriorityCheck
    github_priority_check: CatalogPriorityCheck
    def __init__(self, snapshot_id: _Optional[str] = ..., sha256: _Optional[str] = ..., source: _Optional[_Union[CatalogSource, _Mapping]] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., priority_check: _Optional[_Union[CatalogPriorityCheck, _Mapping]] = ..., github_priority_check: _Optional[_Union[CatalogPriorityCheck, _Mapping]] = ...) -> None: ...

class CatalogPriorityCheck(_message.Message):
    __slots__ = ("status", "complete", "checked_at", "search_url", "queries", "candidates")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    SEARCH_URL_FIELD_NUMBER: _ClassVar[int]
    QUERIES_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    status: str
    complete: bool
    checked_at: _timestamp_pb2.Timestamp
    search_url: str
    queries: _containers.RepeatedCompositeFieldContainer[CatalogPriorityQuery]
    candidates: _containers.RepeatedCompositeFieldContainer[CatalogPriorityCandidate]
    def __init__(self, status: _Optional[str] = ..., complete: _Optional[bool] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., search_url: _Optional[str] = ..., queries: _Optional[_Iterable[_Union[CatalogPriorityQuery, _Mapping]]] = ..., candidates: _Optional[_Iterable[_Union[CatalogPriorityCandidate, _Mapping]]] = ...) -> None: ...

class CatalogPriorityQuery(_message.Message):
    __slots__ = ("text", "revision", "complete", "issue", "kind")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    ISSUE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    text: str
    revision: int
    complete: bool
    issue: str
    kind: str
    def __init__(self, text: _Optional[str] = ..., revision: _Optional[int] = ..., complete: _Optional[bool] = ..., issue: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class CatalogPriorityCandidate(_message.Message):
    __slots__ = ("id", "record_url", "title", "abstract", "registry_status", "published_at", "theorem_names", "matched_queries", "kind", "version", "publication_status")
    ID_FIELD_NUMBER: _ClassVar[int]
    RECORD_URL_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ABSTRACT_FIELD_NUMBER: _ClassVar[int]
    REGISTRY_STATUS_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    THEOREM_NAMES_FIELD_NUMBER: _ClassVar[int]
    MATCHED_QUERIES_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    id: str
    record_url: str
    title: str
    abstract: str
    registry_status: str
    published_at: str
    theorem_names: _containers.RepeatedScalarFieldContainer[str]
    matched_queries: _containers.RepeatedScalarFieldContainer[str]
    kind: str
    version: str
    publication_status: str
    def __init__(self, id: _Optional[str] = ..., record_url: _Optional[str] = ..., title: _Optional[str] = ..., abstract: _Optional[str] = ..., registry_status: _Optional[str] = ..., published_at: _Optional[str] = ..., theorem_names: _Optional[_Iterable[str]] = ..., matched_queries: _Optional[_Iterable[str]] = ..., kind: _Optional[str] = ..., version: _Optional[str] = ..., publication_status: _Optional[str] = ...) -> None: ...

class ProofReceipt(_message.Message):
    __slots__ = ("receipt_id", "problem_id", "verdict", "target_sha256", "candidate_sha256", "lean_toolchain", "mathlib_commit", "checker_sha256", "axioms", "diagnostics", "checked_at")
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_SHA256_FIELD_NUMBER: _ClassVar[int]
    LEAN_TOOLCHAIN_FIELD_NUMBER: _ClassVar[int]
    MATHLIB_COMMIT_FIELD_NUMBER: _ClassVar[int]
    CHECKER_SHA256_FIELD_NUMBER: _ClassVar[int]
    AXIOMS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    receipt_id: str
    problem_id: str
    verdict: str
    target_sha256: str
    candidate_sha256: str
    lean_toolchain: str
    mathlib_commit: str
    checker_sha256: str
    axioms: _containers.RepeatedScalarFieldContainer[str]
    diagnostics: str
    checked_at: _timestamp_pb2.Timestamp
    def __init__(self, receipt_id: _Optional[str] = ..., problem_id: _Optional[str] = ..., verdict: _Optional[str] = ..., target_sha256: _Optional[str] = ..., candidate_sha256: _Optional[str] = ..., lean_toolchain: _Optional[str] = ..., mathlib_commit: _Optional[str] = ..., checker_sha256: _Optional[str] = ..., axioms: _Optional[_Iterable[str]] = ..., diagnostics: _Optional[str] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Attempt(_message.Message):
    __slots__ = ("problem_id", "attempt_id", "resume_from", "status", "started_at", "finished_at", "execution_id", "checkpoint", "proof_receipt_id", "verdict")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    RESUME_FROM_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINT_FIELD_NUMBER: _ClassVar[int]
    PROOF_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    attempt_id: str
    resume_from: str
    status: str
    started_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    execution_id: str
    checkpoint: str
    proof_receipt_id: str
    verdict: str
    def __init__(self, problem_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., resume_from: _Optional[str] = ..., status: _Optional[str] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., execution_id: _Optional[str] = ..., checkpoint: _Optional[str] = ..., proof_receipt_id: _Optional[str] = ..., verdict: _Optional[str] = ...) -> None: ...

class RegisterProblemRequest(_message.Message):
    __slots__ = ("id", "source_url", "statement", "target")
    ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    id: str
    source_url: str
    statement: str
    target: str
    def __init__(self, id: _Optional[str] = ..., source_url: _Optional[str] = ..., statement: _Optional[str] = ..., target: _Optional[str] = ...) -> None: ...

class RegisterProblemResponse(_message.Message):
    __slots__ = ("problem",)
    PROBLEM_FIELD_NUMBER: _ClassVar[int]
    problem: Problem
    def __init__(self, problem: _Optional[_Union[Problem, _Mapping]] = ...) -> None: ...

class GetProblemRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetProblemResponse(_message.Message):
    __slots__ = ("problem",)
    PROBLEM_FIELD_NUMBER: _ClassVar[int]
    problem: Problem
    def __init__(self, problem: _Optional[_Union[Problem, _Mapping]] = ...) -> None: ...

class PreviewCatalogEntryRequest(_message.Message):
    __slots__ = ("catalog", "external_id", "additional_definition_ids", "additional_priority_queries", "skip_priority")
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    ADDITIONAL_DEFINITION_IDS_FIELD_NUMBER: _ClassVar[int]
    ADDITIONAL_PRIORITY_QUERIES_FIELD_NUMBER: _ClassVar[int]
    SKIP_PRIORITY_FIELD_NUMBER: _ClassVar[int]
    catalog: str
    external_id: str
    additional_definition_ids: _containers.RepeatedScalarFieldContainer[int]
    additional_priority_queries: _containers.RepeatedScalarFieldContainer[str]
    skip_priority: bool
    def __init__(self, catalog: _Optional[str] = ..., external_id: _Optional[str] = ..., additional_definition_ids: _Optional[_Iterable[int]] = ..., additional_priority_queries: _Optional[_Iterable[str]] = ..., skip_priority: _Optional[bool] = ...) -> None: ...

class PreviewCatalogEntryResponse(_message.Message):
    __slots__ = ("snapshot",)
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    snapshot: CatalogSnapshot
    def __init__(self, snapshot: _Optional[_Union[CatalogSnapshot, _Mapping]] = ...) -> None: ...

class ImportCatalogEntryRequest(_message.Message):
    __slots__ = ("catalog", "external_id", "additional_definition_ids", "expected_sha256")
    CATALOG_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ID_FIELD_NUMBER: _ClassVar[int]
    ADDITIONAL_DEFINITION_IDS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SHA256_FIELD_NUMBER: _ClassVar[int]
    catalog: str
    external_id: str
    additional_definition_ids: _containers.RepeatedScalarFieldContainer[int]
    expected_sha256: str
    def __init__(self, catalog: _Optional[str] = ..., external_id: _Optional[str] = ..., additional_definition_ids: _Optional[_Iterable[int]] = ..., expected_sha256: _Optional[str] = ...) -> None: ...

class ImportCatalogEntryResponse(_message.Message):
    __slots__ = ("snapshot",)
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    snapshot: CatalogSnapshot
    def __init__(self, snapshot: _Optional[_Union[CatalogSnapshot, _Mapping]] = ...) -> None: ...

class GetCatalogSnapshotRequest(_message.Message):
    __slots__ = ("snapshot_id",)
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    snapshot_id: str
    def __init__(self, snapshot_id: _Optional[str] = ...) -> None: ...

class GetCatalogSnapshotResponse(_message.Message):
    __slots__ = ("snapshot",)
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    snapshot: CatalogSnapshot
    def __init__(self, snapshot: _Optional[_Union[CatalogSnapshot, _Mapping]] = ...) -> None: ...

class SearchCatalogPriorityRequest(_message.Message):
    __slots__ = ("snapshot_id", "public_queries")
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_QUERIES_FIELD_NUMBER: _ClassVar[int]
    snapshot_id: str
    public_queries: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, snapshot_id: _Optional[str] = ..., public_queries: _Optional[_Iterable[str]] = ...) -> None: ...

class SearchCatalogPriorityResponse(_message.Message):
    __slots__ = ("snapshot",)
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    snapshot: CatalogSnapshot
    def __init__(self, snapshot: _Optional[_Union[CatalogSnapshot, _Mapping]] = ...) -> None: ...

class ReviewedClaimInput(_message.Message):
    __slots__ = ("catalog_snapshot_id", "catalog_reference_url", "source_locator", "source_version", "source_document_sha256", "subproblem", "statement", "scope", "out_of_scope", "reviewer", "prior_work")
    CATALOG_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    CATALOG_REFERENCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LOCATOR_FIELD_NUMBER: _ClassVar[int]
    SOURCE_VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DOCUMENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    SUBPROBLEM_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    OUT_OF_SCOPE_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    PRIOR_WORK_FIELD_NUMBER: _ClassVar[int]
    catalog_snapshot_id: str
    catalog_reference_url: str
    source_locator: str
    source_version: str
    source_document_sha256: str
    subproblem: str
    statement: str
    scope: str
    out_of_scope: str
    reviewer: str
    prior_work: _containers.RepeatedCompositeFieldContainer[PriorWorkObservation]
    def __init__(self, catalog_snapshot_id: _Optional[str] = ..., catalog_reference_url: _Optional[str] = ..., source_locator: _Optional[str] = ..., source_version: _Optional[str] = ..., source_document_sha256: _Optional[str] = ..., subproblem: _Optional[str] = ..., statement: _Optional[str] = ..., scope: _Optional[str] = ..., out_of_scope: _Optional[str] = ..., reviewer: _Optional[str] = ..., prior_work: _Optional[_Iterable[_Union[PriorWorkObservation, _Mapping]]] = ...) -> None: ...

class PriorWorkObservation(_message.Message):
    __slots__ = ("kind", "outcome", "reference_url", "checked_at", "notes", "evidence_sha256", "source", "search_packet_sha256", "candidate_id", "attribution")
    KIND_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_URL_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_SHA256_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    SEARCH_PACKET_SHA256_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    kind: PriorWorkKind
    outcome: PriorWorkOutcome
    reference_url: str
    checked_at: _timestamp_pb2.Timestamp
    notes: str
    evidence_sha256: str
    source: str
    search_packet_sha256: str
    candidate_id: str
    attribution: str
    def __init__(self, kind: _Optional[_Union[PriorWorkKind, str]] = ..., outcome: _Optional[_Union[PriorWorkOutcome, str]] = ..., reference_url: _Optional[str] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., notes: _Optional[str] = ..., evidence_sha256: _Optional[str] = ..., source: _Optional[str] = ..., search_packet_sha256: _Optional[str] = ..., candidate_id: _Optional[str] = ..., attribution: _Optional[str] = ...) -> None: ...

class ReviewedClaim(_message.Message):
    __slots__ = ("claim_id", "input", "recorded_at")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    input: ReviewedClaimInput
    recorded_at: _timestamp_pb2.Timestamp
    def __init__(self, claim_id: _Optional[str] = ..., input: _Optional[_Union[ReviewedClaimInput, _Mapping]] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReplayArtifact(_message.Message):
    __slots__ = ("role", "locator", "sha256")
    ROLE_FIELD_NUMBER: _ClassVar[int]
    LOCATOR_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    role: ReplayArtifactRole
    locator: str
    sha256: str
    def __init__(self, role: _Optional[_Union[ReplayArtifactRole, str]] = ..., locator: _Optional[str] = ..., sha256: _Optional[str] = ...) -> None: ...

class ResearchReplayInput(_message.Message):
    __slots__ = ("claim_id", "kind", "outcome", "checker", "checker_version", "checker_sha256", "checked_scope", "coverage_limits", "replay_command", "artifacts", "checked_at", "reporter")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    CHECKER_FIELD_NUMBER: _ClassVar[int]
    CHECKER_VERSION_FIELD_NUMBER: _ClassVar[int]
    CHECKER_SHA256_FIELD_NUMBER: _ClassVar[int]
    CHECKED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_LIMITS_FIELD_NUMBER: _ClassVar[int]
    REPLAY_COMMAND_FIELD_NUMBER: _ClassVar[int]
    ARTIFACTS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    REPORTER_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    kind: ResearchReplayKind
    outcome: ResearchReplayOutcome
    checker: str
    checker_version: str
    checker_sha256: str
    checked_scope: str
    coverage_limits: str
    replay_command: str
    artifacts: _containers.RepeatedCompositeFieldContainer[ReplayArtifact]
    checked_at: _timestamp_pb2.Timestamp
    reporter: str
    def __init__(self, claim_id: _Optional[str] = ..., kind: _Optional[_Union[ResearchReplayKind, str]] = ..., outcome: _Optional[_Union[ResearchReplayOutcome, str]] = ..., checker: _Optional[str] = ..., checker_version: _Optional[str] = ..., checker_sha256: _Optional[str] = ..., checked_scope: _Optional[str] = ..., coverage_limits: _Optional[str] = ..., replay_command: _Optional[str] = ..., artifacts: _Optional[_Iterable[_Union[ReplayArtifact, _Mapping]]] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., reporter: _Optional[str] = ...) -> None: ...

class ResearchReplay(_message.Message):
    __slots__ = ("replay_id", "input", "recorded_at")
    REPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    replay_id: str
    input: ResearchReplayInput
    recorded_at: _timestamp_pb2.Timestamp
    def __init__(self, replay_id: _Optional[str] = ..., input: _Optional[_Union[ResearchReplayInput, _Mapping]] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RecordReviewedClaimRequest(_message.Message):
    __slots__ = ("input",)
    INPUT_FIELD_NUMBER: _ClassVar[int]
    input: ReviewedClaimInput
    def __init__(self, input: _Optional[_Union[ReviewedClaimInput, _Mapping]] = ...) -> None: ...

class RecordReviewedClaimResponse(_message.Message):
    __slots__ = ("claim",)
    CLAIM_FIELD_NUMBER: _ClassVar[int]
    claim: ReviewedClaim
    def __init__(self, claim: _Optional[_Union[ReviewedClaim, _Mapping]] = ...) -> None: ...

class GetReviewedClaimRequest(_message.Message):
    __slots__ = ("claim_id", "after_replay_id")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_REPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    after_replay_id: str
    def __init__(self, claim_id: _Optional[str] = ..., after_replay_id: _Optional[str] = ...) -> None: ...

class GetReviewedClaimResponse(_message.Message):
    __slots__ = ("claim", "replays", "next_after_replay_id")
    CLAIM_FIELD_NUMBER: _ClassVar[int]
    REPLAYS_FIELD_NUMBER: _ClassVar[int]
    NEXT_AFTER_REPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    claim: ReviewedClaim
    replays: _containers.RepeatedCompositeFieldContainer[ResearchReplay]
    next_after_replay_id: str
    def __init__(self, claim: _Optional[_Union[ReviewedClaim, _Mapping]] = ..., replays: _Optional[_Iterable[_Union[ResearchReplay, _Mapping]]] = ..., next_after_replay_id: _Optional[str] = ...) -> None: ...

class ListReviewedClaimsRequest(_message.Message):
    __slots__ = ("catalog_snapshot_id", "after_claim_id")
    CATALOG_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    catalog_snapshot_id: str
    after_claim_id: str
    def __init__(self, catalog_snapshot_id: _Optional[str] = ..., after_claim_id: _Optional[str] = ...) -> None: ...

class ListReviewedClaimsResponse(_message.Message):
    __slots__ = ("claims", "next_after_claim_id")
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    NEXT_AFTER_CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    claims: _containers.RepeatedCompositeFieldContainer[ReviewedClaim]
    next_after_claim_id: str
    def __init__(self, claims: _Optional[_Iterable[_Union[ReviewedClaim, _Mapping]]] = ..., next_after_claim_id: _Optional[str] = ...) -> None: ...

class RecordResearchReplayRequest(_message.Message):
    __slots__ = ("input",)
    INPUT_FIELD_NUMBER: _ClassVar[int]
    input: ResearchReplayInput
    def __init__(self, input: _Optional[_Union[ResearchReplayInput, _Mapping]] = ...) -> None: ...

class RecordResearchReplayResponse(_message.Message):
    __slots__ = ("replay",)
    REPLAY_FIELD_NUMBER: _ClassVar[int]
    replay: ResearchReplay
    def __init__(self, replay: _Optional[_Union[ResearchReplay, _Mapping]] = ...) -> None: ...

class PeerReviewFinding(_message.Message):
    __slots__ = ("kind", "description", "resolution", "resolution_notes")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_NOTES_FIELD_NUMBER: _ClassVar[int]
    kind: PeerReviewFindingKind
    description: str
    resolution: PeerReviewFindingResolution
    resolution_notes: str
    def __init__(self, kind: _Optional[_Union[PeerReviewFindingKind, str]] = ..., description: _Optional[str] = ..., resolution: _Optional[_Union[PeerReviewFindingResolution, str]] = ..., resolution_notes: _Optional[str] = ...) -> None: ...

class PeerReviewInput(_message.Message):
    __slots__ = ("claim_id", "target_sha256", "draft_sha256", "author", "reviewer", "evidence_kind", "reviewed_scope", "coverage_limits", "verdict", "findings", "supersedes_review_id", "replay_id")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    DRAFT_SHA256_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_KIND_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_LIMITS_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    SUPERSEDES_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    REPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    target_sha256: str
    draft_sha256: str
    author: str
    reviewer: str
    evidence_kind: PeerReviewEvidenceKind
    reviewed_scope: str
    coverage_limits: str
    verdict: PeerReviewVerdict
    findings: _containers.RepeatedCompositeFieldContainer[PeerReviewFinding]
    supersedes_review_id: str
    replay_id: str
    def __init__(self, claim_id: _Optional[str] = ..., target_sha256: _Optional[str] = ..., draft_sha256: _Optional[str] = ..., author: _Optional[str] = ..., reviewer: _Optional[str] = ..., evidence_kind: _Optional[_Union[PeerReviewEvidenceKind, str]] = ..., reviewed_scope: _Optional[str] = ..., coverage_limits: _Optional[str] = ..., verdict: _Optional[_Union[PeerReviewVerdict, str]] = ..., findings: _Optional[_Iterable[_Union[PeerReviewFinding, _Mapping]]] = ..., supersedes_review_id: _Optional[str] = ..., replay_id: _Optional[str] = ...) -> None: ...

class PeerReview(_message.Message):
    __slots__ = ("review_id", "input", "recorded_at", "current")
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    INPUT_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    review_id: str
    input: PeerReviewInput
    recorded_at: _timestamp_pb2.Timestamp
    current: bool
    def __init__(self, review_id: _Optional[str] = ..., input: _Optional[_Union[PeerReviewInput, _Mapping]] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., current: _Optional[bool] = ...) -> None: ...

class PeerReviewDisposition(_message.Message):
    __slots__ = ("evidence_kind", "verdict")
    EVIDENCE_KIND_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    evidence_kind: PeerReviewEvidenceKind
    verdict: PeerReviewVerdict
    def __init__(self, evidence_kind: _Optional[_Union[PeerReviewEvidenceKind, str]] = ..., verdict: _Optional[_Union[PeerReviewVerdict, str]] = ...) -> None: ...

class RecordPeerReviewRequest(_message.Message):
    __slots__ = ("input",)
    INPUT_FIELD_NUMBER: _ClassVar[int]
    input: PeerReviewInput
    def __init__(self, input: _Optional[_Union[PeerReviewInput, _Mapping]] = ...) -> None: ...

class RecordPeerReviewResponse(_message.Message):
    __slots__ = ("review",)
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    review: PeerReview
    def __init__(self, review: _Optional[_Union[PeerReview, _Mapping]] = ...) -> None: ...

class GetPeerReviewsRequest(_message.Message):
    __slots__ = ("claim_id", "target_sha256", "draft_sha256", "after_review_id")
    CLAIM_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    DRAFT_SHA256_FIELD_NUMBER: _ClassVar[int]
    AFTER_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    claim_id: str
    target_sha256: str
    draft_sha256: str
    after_review_id: str
    def __init__(self, claim_id: _Optional[str] = ..., target_sha256: _Optional[str] = ..., draft_sha256: _Optional[str] = ..., after_review_id: _Optional[str] = ...) -> None: ...

class GetPeerReviewsResponse(_message.Message):
    __slots__ = ("claim", "reviews", "next_after_review_id", "dispositions")
    CLAIM_FIELD_NUMBER: _ClassVar[int]
    REVIEWS_FIELD_NUMBER: _ClassVar[int]
    NEXT_AFTER_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    DISPOSITIONS_FIELD_NUMBER: _ClassVar[int]
    claim: ReviewedClaim
    reviews: _containers.RepeatedCompositeFieldContainer[PeerReview]
    next_after_review_id: str
    dispositions: _containers.RepeatedCompositeFieldContainer[PeerReviewDisposition]
    def __init__(self, claim: _Optional[_Union[ReviewedClaim, _Mapping]] = ..., reviews: _Optional[_Iterable[_Union[PeerReview, _Mapping]]] = ..., next_after_review_id: _Optional[str] = ..., dispositions: _Optional[_Iterable[_Union[PeerReviewDisposition, _Mapping]]] = ...) -> None: ...

class RecordStatementReviewRequest(_message.Message):
    __slots__ = ("problem_id", "statement_sha256", "target_sha256", "reviewer", "notes", "source_snapshot_id")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    TARGET_SHA256_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    statement_sha256: str
    target_sha256: str
    reviewer: str
    notes: str
    source_snapshot_id: str
    def __init__(self, problem_id: _Optional[str] = ..., statement_sha256: _Optional[str] = ..., target_sha256: _Optional[str] = ..., reviewer: _Optional[str] = ..., notes: _Optional[str] = ..., source_snapshot_id: _Optional[str] = ...) -> None: ...

class RecordStatementReviewResponse(_message.Message):
    __slots__ = ("review",)
    REVIEW_FIELD_NUMBER: _ClassVar[int]
    review: StatementReview
    def __init__(self, review: _Optional[_Union[StatementReview, _Mapping]] = ...) -> None: ...

class CheckProofRequest(_message.Message):
    __slots__ = ("problem_id", "proof")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    PROOF_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    proof: str
    def __init__(self, problem_id: _Optional[str] = ..., proof: _Optional[str] = ...) -> None: ...

class CheckProofResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: ProofReceipt
    def __init__(self, receipt: _Optional[_Union[ProofReceipt, _Mapping]] = ...) -> None: ...

class ReplayProofRequest(_message.Message):
    __slots__ = ("problem_id", "receipt_id")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    receipt_id: str
    def __init__(self, problem_id: _Optional[str] = ..., receipt_id: _Optional[str] = ...) -> None: ...

class ReplayProofResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: ProofReceipt
    def __init__(self, receipt: _Optional[_Union[ProofReceipt, _Mapping]] = ...) -> None: ...

class ExportProofRequest(_message.Message):
    __slots__ = ("problem_id", "receipt_id", "review_note")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_NOTE_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    receipt_id: str
    review_note: str
    def __init__(self, problem_id: _Optional[str] = ..., receipt_id: _Optional[str] = ..., review_note: _Optional[str] = ...) -> None: ...

class ExportProofResponse(_message.Message):
    __slots__ = ("bundle", "sha256")
    BUNDLE_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    bundle: bytes
    sha256: str
    def __init__(self, bundle: _Optional[bytes] = ..., sha256: _Optional[str] = ...) -> None: ...

class ReplayExportRequest(_message.Message):
    __slots__ = ("bundle",)
    BUNDLE_FIELD_NUMBER: _ClassVar[int]
    bundle: bytes
    def __init__(self, bundle: _Optional[bytes] = ...) -> None: ...

class ReplayExportResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: ProofReceipt
    def __init__(self, receipt: _Optional[_Union[ProofReceipt, _Mapping]] = ...) -> None: ...

class ProofProvenanceEvent(_message.Message):
    __slots__ = ("problem_id", "receipt_id", "destination", "state", "evidence", "recorded_at")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    receipt_id: str
    destination: str
    state: str
    evidence: str
    recorded_at: _timestamp_pb2.Timestamp
    def __init__(self, problem_id: _Optional[str] = ..., receipt_id: _Optional[str] = ..., destination: _Optional[str] = ..., state: _Optional[str] = ..., evidence: _Optional[str] = ..., recorded_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class RecordProofProvenanceRequest(_message.Message):
    __slots__ = ("problem_id", "receipt_id", "destination", "state", "evidence")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    receipt_id: str
    destination: str
    state: str
    evidence: str
    def __init__(self, problem_id: _Optional[str] = ..., receipt_id: _Optional[str] = ..., destination: _Optional[str] = ..., state: _Optional[str] = ..., evidence: _Optional[str] = ...) -> None: ...

class RecordProofProvenanceResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: ProofProvenanceEvent
    def __init__(self, event: _Optional[_Union[ProofProvenanceEvent, _Mapping]] = ...) -> None: ...

class GetProofStatusRequest(_message.Message):
    __slots__ = ("problem_id", "receipt_id")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    receipt_id: str
    def __init__(self, problem_id: _Optional[str] = ..., receipt_id: _Optional[str] = ...) -> None: ...

class GetProofStatusResponse(_message.Message):
    __slots__ = ("receipt", "statement_review", "external_provenance")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_REVIEW_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    receipt: ProofReceipt
    statement_review: StatementReview
    external_provenance: _containers.RepeatedCompositeFieldContainer[ProofProvenanceEvent]
    def __init__(self, receipt: _Optional[_Union[ProofReceipt, _Mapping]] = ..., statement_review: _Optional[_Union[StatementReview, _Mapping]] = ..., external_provenance: _Optional[_Iterable[_Union[ProofProvenanceEvent, _Mapping]]] = ...) -> None: ...

class PrepareAttemptRequest(_message.Message):
    __slots__ = ("problem_id", "attempt_id", "resume_from")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    RESUME_FROM_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    attempt_id: str
    resume_from: str
    def __init__(self, problem_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., resume_from: _Optional[str] = ...) -> None: ...

class PrepareAttemptResponse(_message.Message):
    __slots__ = ("attempt", "problem", "resume_checkpoint")
    ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    PROBLEM_FIELD_NUMBER: _ClassVar[int]
    RESUME_CHECKPOINT_FIELD_NUMBER: _ClassVar[int]
    attempt: Attempt
    problem: Problem
    resume_checkpoint: str
    def __init__(self, attempt: _Optional[_Union[Attempt, _Mapping]] = ..., problem: _Optional[_Union[Problem, _Mapping]] = ..., resume_checkpoint: _Optional[str] = ...) -> None: ...

class GetAttemptRequest(_message.Message):
    __slots__ = ("problem_id", "attempt_id")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    attempt_id: str
    def __init__(self, problem_id: _Optional[str] = ..., attempt_id: _Optional[str] = ...) -> None: ...

class GetAttemptResponse(_message.Message):
    __slots__ = ("attempt",)
    ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    attempt: Attempt
    def __init__(self, attempt: _Optional[_Union[Attempt, _Mapping]] = ...) -> None: ...

class FinishAttemptRequest(_message.Message):
    __slots__ = ("problem_id", "attempt_id", "execution_id", "checkpoint", "proof")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINT_FIELD_NUMBER: _ClassVar[int]
    PROOF_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    attempt_id: str
    execution_id: str
    checkpoint: str
    proof: str
    def __init__(self, problem_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., execution_id: _Optional[str] = ..., checkpoint: _Optional[str] = ..., proof: _Optional[str] = ...) -> None: ...

class FinishAttemptResponse(_message.Message):
    __slots__ = ("attempt",)
    ATTEMPT_FIELD_NUMBER: _ClassVar[int]
    attempt: Attempt
    def __init__(self, attempt: _Optional[_Union[Attempt, _Mapping]] = ...) -> None: ...

class RecoverProverHandoffRequest(_message.Message):
    __slots__ = ("problem_id", "attempt_id", "execution_id")
    PROBLEM_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    problem_id: str
    attempt_id: str
    execution_id: str
    def __init__(self, problem_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., execution_id: _Optional[str] = ...) -> None: ...

class ProverAccounting(_message.Message):
    __slots__ = ("gross_tokens", "non_cache_tokens", "cache_read_tokens", "turns", "wall_seconds", "tokens_known", "charge_micro_usd", "complete", "model")
    GROSS_TOKENS_FIELD_NUMBER: _ClassVar[int]
    NON_CACHE_TOKENS_FIELD_NUMBER: _ClassVar[int]
    CACHE_READ_TOKENS_FIELD_NUMBER: _ClassVar[int]
    TURNS_FIELD_NUMBER: _ClassVar[int]
    WALL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    TOKENS_KNOWN_FIELD_NUMBER: _ClassVar[int]
    CHARGE_MICRO_USD_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    MODEL_FIELD_NUMBER: _ClassVar[int]
    gross_tokens: int
    non_cache_tokens: int
    cache_read_tokens: int
    turns: int
    wall_seconds: int
    tokens_known: bool
    charge_micro_usd: int
    complete: bool
    model: str
    def __init__(self, gross_tokens: _Optional[int] = ..., non_cache_tokens: _Optional[int] = ..., cache_read_tokens: _Optional[int] = ..., turns: _Optional[int] = ..., wall_seconds: _Optional[int] = ..., tokens_known: _Optional[bool] = ..., charge_micro_usd: _Optional[int] = ..., complete: _Optional[bool] = ..., model: _Optional[str] = ...) -> None: ...

class RecoverProverHandoffResponse(_message.Message):
    __slots__ = ("execution_id", "run_id", "sandbox_id", "definition_digest", "proof", "checkpoint", "proof_source", "checkpoint_source", "accounting", "proof_sha256", "checkpoint_sha256")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SANDBOX_ID_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PROOF_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINT_FIELD_NUMBER: _ClassVar[int]
    PROOF_SOURCE_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINT_SOURCE_FIELD_NUMBER: _ClassVar[int]
    ACCOUNTING_FIELD_NUMBER: _ClassVar[int]
    PROOF_SHA256_FIELD_NUMBER: _ClassVar[int]
    CHECKPOINT_SHA256_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    run_id: str
    sandbox_id: str
    definition_digest: str
    proof: str
    checkpoint: str
    proof_source: str
    checkpoint_source: str
    accounting: ProverAccounting
    proof_sha256: str
    checkpoint_sha256: str
    def __init__(self, execution_id: _Optional[str] = ..., run_id: _Optional[str] = ..., sandbox_id: _Optional[str] = ..., definition_digest: _Optional[str] = ..., proof: _Optional[str] = ..., checkpoint: _Optional[str] = ..., proof_source: _Optional[str] = ..., checkpoint_source: _Optional[str] = ..., accounting: _Optional[_Union[ProverAccounting, _Mapping]] = ..., proof_sha256: _Optional[str] = ..., checkpoint_sha256: _Optional[str] = ...) -> None: ...
