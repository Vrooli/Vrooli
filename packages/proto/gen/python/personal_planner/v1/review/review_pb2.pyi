from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetDailySummaryRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class DailySummary(_message.Message):
    __slots__ = ("local_date", "planned_minutes", "recorded_active_minutes", "focus_session_count", "active_goal_count", "unrecorded_minutes", "coverage_note", "coverage")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RECORDED_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_COUNT_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_GOAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    UNRECORDED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_NOTE_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    planned_minutes: int
    recorded_active_minutes: int
    focus_session_count: int
    active_goal_count: int
    unrecorded_minutes: int
    coverage_note: str
    coverage: DailyCoverage
    def __init__(self, local_date: _Optional[str] = ..., planned_minutes: _Optional[int] = ..., recorded_active_minutes: _Optional[int] = ..., focus_session_count: _Optional[int] = ..., active_goal_count: _Optional[int] = ..., unrecorded_minutes: _Optional[int] = ..., coverage_note: _Optional[str] = ..., coverage: _Optional[_Union[DailyCoverage, _Mapping]] = ...) -> None: ...

class DailyCoverage(_message.Message):
    __slots__ = ("unconfirmed_seconds_on_day", "unconfirmed_seconds_from_sessions_started_on_day")
    UNCONFIRMED_SECONDS_ON_DAY_FIELD_NUMBER: _ClassVar[int]
    UNCONFIRMED_SECONDS_FROM_SESSIONS_STARTED_ON_DAY_FIELD_NUMBER: _ClassVar[int]
    unconfirmed_seconds_on_day: int
    unconfirmed_seconds_from_sessions_started_on_day: int
    def __init__(self, unconfirmed_seconds_on_day: _Optional[int] = ..., unconfirmed_seconds_from_sessions_started_on_day: _Optional[int] = ...) -> None: ...

class GetDailySummaryResponse(_message.Message):
    __slots__ = ("summary",)
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    summary: DailySummary
    def __init__(self, summary: _Optional[_Union[DailySummary, _Mapping]] = ...) -> None: ...

class GetWeeklySummaryRequest(_message.Message):
    __slots__ = ("week_start_local_date",)
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    def __init__(self, week_start_local_date: _Optional[str] = ...) -> None: ...

class WeeklySummary(_message.Message):
    __slots__ = ("week_start_local_date", "days", "planned_minutes", "recorded_active_minutes", "focus_session_count", "active_goal_count", "coverage_note")
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    PLANNED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RECORDED_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    FOCUS_SESSION_COUNT_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_GOAL_COUNT_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_NOTE_FIELD_NUMBER: _ClassVar[int]
    week_start_local_date: str
    days: _containers.RepeatedCompositeFieldContainer[DailySummary]
    planned_minutes: int
    recorded_active_minutes: int
    focus_session_count: int
    active_goal_count: int
    coverage_note: str
    def __init__(self, week_start_local_date: _Optional[str] = ..., days: _Optional[_Iterable[_Union[DailySummary, _Mapping]]] = ..., planned_minutes: _Optional[int] = ..., recorded_active_minutes: _Optional[int] = ..., focus_session_count: _Optional[int] = ..., active_goal_count: _Optional[int] = ..., coverage_note: _Optional[str] = ...) -> None: ...

class GetWeeklySummaryResponse(_message.Message):
    __slots__ = ("summary",)
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    summary: WeeklySummary
    def __init__(self, summary: _Optional[_Union[WeeklySummary, _Mapping]] = ...) -> None: ...

class ReviewReflection(_message.Message):
    __slots__ = ("local_date", "text", "updated_at")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    text: str
    updated_at: str
    def __init__(self, local_date: _Optional[str] = ..., text: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class SaveReflectionRequest(_message.Message):
    __slots__ = ("local_date", "text")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    text: str
    def __init__(self, local_date: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class SaveReflectionResponse(_message.Message):
    __slots__ = ("reflection",)
    REFLECTION_FIELD_NUMBER: _ClassVar[int]
    reflection: ReviewReflection
    def __init__(self, reflection: _Optional[_Union[ReviewReflection, _Mapping]] = ...) -> None: ...

class GetReflectionRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class GetReflectionResponse(_message.Message):
    __slots__ = ("reflection",)
    REFLECTION_FIELD_NUMBER: _ClassVar[int]
    reflection: ReviewReflection
    def __init__(self, reflection: _Optional[_Union[ReviewReflection, _Mapping]] = ...) -> None: ...

class GetLearningReviewRequest(_message.Message):
    __slots__ = ("window_days",)
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    window_days: int
    def __init__(self, window_days: _Optional[int] = ...) -> None: ...

class RecordLearningEvidenceRequest(_message.Message):
    __slots__ = ("work_item_id", "actual_id", "expected_actual_revision", "cohort", "expected_evidence_revision", "changed_scope")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_ACTUAL_REVISION_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_EVIDENCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    actual_id: str
    expected_actual_revision: int
    cohort: str
    expected_evidence_revision: int
    changed_scope: bool
    def __init__(self, work_item_id: _Optional[str] = ..., actual_id: _Optional[str] = ..., expected_actual_revision: _Optional[int] = ..., cohort: _Optional[str] = ..., expected_evidence_revision: _Optional[int] = ..., changed_scope: _Optional[bool] = ...) -> None: ...

class LearningEvidence(_message.Message):
    __slots__ = ("work_item_id", "actual_id", "title", "cohort", "local_date", "original_minutes", "actual_minutes", "actual_revision", "revision", "changed_scope")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_REVISION_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    actual_id: str
    title: str
    cohort: str
    local_date: str
    original_minutes: int
    actual_minutes: int
    actual_revision: int
    revision: int
    changed_scope: bool
    def __init__(self, work_item_id: _Optional[str] = ..., actual_id: _Optional[str] = ..., title: _Optional[str] = ..., cohort: _Optional[str] = ..., local_date: _Optional[str] = ..., original_minutes: _Optional[int] = ..., actual_minutes: _Optional[int] = ..., actual_revision: _Optional[int] = ..., revision: _Optional[int] = ..., changed_scope: _Optional[bool] = ...) -> None: ...

class LearningGroup(_message.Message):
    __slots__ = ("name", "evidence", "distinct_days", "median_ratio", "enough_evidence")
    NAME_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    DISTINCT_DAYS_FIELD_NUMBER: _ClassVar[int]
    MEDIAN_RATIO_FIELD_NUMBER: _ClassVar[int]
    ENOUGH_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    name: str
    evidence: _containers.RepeatedCompositeFieldContainer[LearningEvidence]
    distinct_days: int
    median_ratio: float
    enough_evidence: bool
    def __init__(self, name: _Optional[str] = ..., evidence: _Optional[_Iterable[_Union[LearningEvidence, _Mapping]]] = ..., distinct_days: _Optional[int] = ..., median_ratio: _Optional[float] = ..., enough_evidence: _Optional[bool] = ...) -> None: ...

class LearningReserveOffer(_message.Message):
    __slots__ = ("id", "cohort", "previous_reserve", "offered_reserve", "profile_revision", "sample_count", "covered_dates")
    ID_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_RESERVE_FIELD_NUMBER: _ClassVar[int]
    OFFERED_RESERVE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    COVERED_DATES_FIELD_NUMBER: _ClassVar[int]
    id: str
    cohort: str
    previous_reserve: int
    offered_reserve: int
    profile_revision: int
    sample_count: int
    covered_dates: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., cohort: _Optional[str] = ..., previous_reserve: _Optional[int] = ..., offered_reserve: _Optional[int] = ..., profile_revision: _Optional[int] = ..., sample_count: _Optional[int] = ..., covered_dates: _Optional[_Iterable[str]] = ...) -> None: ...

class LearningReview(_message.Message):
    __slots__ = ("start_date", "end_date", "rule_version", "window_days", "completed", "missing_coverage", "changed_scope", "no_estimate", "unfinished", "groups", "offer", "last_decision", "candidates")
    START_DATE_FIELD_NUMBER: _ClassVar[int]
    END_DATE_FIELD_NUMBER: _ClassVar[int]
    RULE_VERSION_FIELD_NUMBER: _ClassVar[int]
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    MISSING_COVERAGE_FIELD_NUMBER: _ClassVar[int]
    CHANGED_SCOPE_FIELD_NUMBER: _ClassVar[int]
    NO_ESTIMATE_FIELD_NUMBER: _ClassVar[int]
    UNFINISHED_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    OFFER_FIELD_NUMBER: _ClassVar[int]
    LAST_DECISION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    start_date: str
    end_date: str
    rule_version: str
    window_days: int
    completed: int
    missing_coverage: int
    changed_scope: int
    no_estimate: int
    unfinished: int
    groups: _containers.RepeatedCompositeFieldContainer[LearningGroup]
    offer: LearningReserveOffer
    last_decision: LearningDecision
    candidates: _containers.RepeatedCompositeFieldContainer[LearningCandidate]
    def __init__(self, start_date: _Optional[str] = ..., end_date: _Optional[str] = ..., rule_version: _Optional[str] = ..., window_days: _Optional[int] = ..., completed: _Optional[int] = ..., missing_coverage: _Optional[int] = ..., changed_scope: _Optional[int] = ..., no_estimate: _Optional[int] = ..., unfinished: _Optional[int] = ..., groups: _Optional[_Iterable[_Union[LearningGroup, _Mapping]]] = ..., offer: _Optional[_Union[LearningReserveOffer, _Mapping]] = ..., last_decision: _Optional[_Union[LearningDecision, _Mapping]] = ..., candidates: _Optional[_Iterable[_Union[LearningCandidate, _Mapping]]] = ...) -> None: ...

class LearningCandidateActual(_message.Message):
    __slots__ = ("id", "revision", "reported_minutes", "local_date")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    REPORTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    reported_minutes: int
    local_date: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., reported_minutes: _Optional[int] = ..., local_date: _Optional[str] = ...) -> None: ...

class LearningCandidate(_message.Message):
    __slots__ = ("work_item_id", "title", "local_date", "evidence_revision", "cohort", "selected_actual_id", "actuals")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUALS_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    local_date: str
    evidence_revision: int
    cohort: str
    selected_actual_id: str
    actuals: _containers.RepeatedCompositeFieldContainer[LearningCandidateActual]
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., evidence_revision: _Optional[int] = ..., cohort: _Optional[str] = ..., selected_actual_id: _Optional[str] = ..., actuals: _Optional[_Iterable[_Union[LearningCandidateActual, _Mapping]]] = ...) -> None: ...

class DecideLearningAdjustmentRequest(_message.Message):
    __slots__ = ("offer_id", "choice", "window_days", "expected_profile_revision", "idempotency_key")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    WINDOW_DAYS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    choice: str
    window_days: int
    expected_profile_revision: int
    idempotency_key: str
    def __init__(self, offer_id: _Optional[str] = ..., choice: _Optional[str] = ..., window_days: _Optional[int] = ..., expected_profile_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class LearningDecision(_message.Message):
    __slots__ = ("offer_id", "choice", "cohort", "previous_reserve", "offered_reserve", "profile_revision", "decided_at")
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    COHORT_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_RESERVE_FIELD_NUMBER: _ClassVar[int]
    OFFERED_RESERVE_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    DECIDED_AT_FIELD_NUMBER: _ClassVar[int]
    offer_id: str
    choice: str
    cohort: str
    previous_reserve: int
    offered_reserve: int
    profile_revision: int
    decided_at: int
    def __init__(self, offer_id: _Optional[str] = ..., choice: _Optional[str] = ..., cohort: _Optional[str] = ..., previous_reserve: _Optional[int] = ..., offered_reserve: _Optional[int] = ..., profile_revision: _Optional[int] = ..., decided_at: _Optional[int] = ...) -> None: ...
