from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GoalMeasure(_message.Message):
    __slots__ = ("unit", "target_amount_minor", "currency_code", "basis", "recurrence", "period")
    UNIT_FIELD_NUMBER: _ClassVar[int]
    TARGET_AMOUNT_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_CODE_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    RECURRENCE_FIELD_NUMBER: _ClassVar[int]
    PERIOD_FIELD_NUMBER: _ClassVar[int]
    unit: str
    target_amount_minor: int
    currency_code: str
    basis: str
    recurrence: str
    period: str
    def __init__(self, unit: _Optional[str] = ..., target_amount_minor: _Optional[int] = ..., currency_code: _Optional[str] = ..., basis: _Optional[str] = ..., recurrence: _Optional[str] = ..., period: _Optional[str] = ...) -> None: ...

class Goal(_message.Message):
    __slots__ = ("id", "title", "purpose", "status", "progress_method", "progress_basis_points", "target_basis_points", "created_at_unix_seconds", "updated_at_unix_seconds", "revision", "measure", "target_date", "progress_state", "pace_minutes_per_week", "color_token", "done_minutes", "total_minutes", "completed_date", "finish_variance_days", "lesson")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_METHOD_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    TARGET_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MEASURE_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_STATE_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    DONE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_DATE_FIELD_NUMBER: _ClassVar[int]
    FINISH_VARIANCE_DAYS_FIELD_NUMBER: _ClassVar[int]
    LESSON_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    purpose: str
    status: str
    progress_method: str
    progress_basis_points: int
    target_basis_points: int
    created_at_unix_seconds: int
    updated_at_unix_seconds: int
    revision: int
    measure: GoalMeasure
    target_date: str
    progress_state: str
    pace_minutes_per_week: int
    color_token: str
    done_minutes: int
    total_minutes: int
    completed_date: str
    finish_variance_days: int
    lesson: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., purpose: _Optional[str] = ..., status: _Optional[str] = ..., progress_method: _Optional[str] = ..., progress_basis_points: _Optional[int] = ..., target_basis_points: _Optional[int] = ..., created_at_unix_seconds: _Optional[int] = ..., updated_at_unix_seconds: _Optional[int] = ..., revision: _Optional[int] = ..., measure: _Optional[_Union[GoalMeasure, _Mapping]] = ..., target_date: _Optional[str] = ..., progress_state: _Optional[str] = ..., pace_minutes_per_week: _Optional[int] = ..., color_token: _Optional[str] = ..., done_minutes: _Optional[int] = ..., total_minutes: _Optional[int] = ..., completed_date: _Optional[str] = ..., finish_variance_days: _Optional[int] = ..., lesson: _Optional[str] = ...) -> None: ...

class GoalOutlook(_message.Message):
    __slots__ = ("goal_id", "basis", "state", "pace_minutes_per_week", "remaining_minutes", "unestimated_work_count", "weeks_remaining", "likely_finish", "cautious_finish", "target_date", "days_early", "cautious_after_target", "cautious_pace_basis_points", "week_minutes", "week_finished_count", "week_start_local_date", "remaining_milestones", "moves", "as_of_local_date")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNESTIMATED_WORK_COUNT_FIELD_NUMBER: _ClassVar[int]
    WEEKS_REMAINING_FIELD_NUMBER: _ClassVar[int]
    LIKELY_FINISH_FIELD_NUMBER: _ClassVar[int]
    CAUTIOUS_FINISH_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    DAYS_EARLY_FIELD_NUMBER: _ClassVar[int]
    CAUTIOUS_AFTER_TARGET_FIELD_NUMBER: _ClassVar[int]
    CAUTIOUS_PACE_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    WEEK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    WEEK_FINISHED_COUNT_FIELD_NUMBER: _ClassVar[int]
    WEEK_START_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MILESTONES_FIELD_NUMBER: _ClassVar[int]
    MOVES_FIELD_NUMBER: _ClassVar[int]
    AS_OF_LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    basis: str
    state: str
    pace_minutes_per_week: int
    remaining_minutes: int
    unestimated_work_count: int
    weeks_remaining: float
    likely_finish: str
    cautious_finish: str
    target_date: str
    days_early: int
    cautious_after_target: bool
    cautious_pace_basis_points: int
    week_minutes: int
    week_finished_count: int
    week_start_local_date: str
    remaining_milestones: int
    moves: _containers.RepeatedCompositeFieldContainer[GoalOutlookMove]
    as_of_local_date: str
    def __init__(self, goal_id: _Optional[str] = ..., basis: _Optional[str] = ..., state: _Optional[str] = ..., pace_minutes_per_week: _Optional[int] = ..., remaining_minutes: _Optional[int] = ..., unestimated_work_count: _Optional[int] = ..., weeks_remaining: _Optional[float] = ..., likely_finish: _Optional[str] = ..., cautious_finish: _Optional[str] = ..., target_date: _Optional[str] = ..., days_early: _Optional[int] = ..., cautious_after_target: _Optional[bool] = ..., cautious_pace_basis_points: _Optional[int] = ..., week_minutes: _Optional[int] = ..., week_finished_count: _Optional[int] = ..., week_start_local_date: _Optional[str] = ..., remaining_milestones: _Optional[int] = ..., moves: _Optional[_Iterable[_Union[GoalOutlookMove, _Mapping]]] = ..., as_of_local_date: _Optional[str] = ...) -> None: ...

class GoalOutlookMove(_message.Message):
    __slots__ = ("local_date", "reason", "subject", "shift_days", "previous_finish", "finish", "previous_minutes", "minutes", "previous_target_date", "target_date")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    SHIFT_DAYS_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_FINISH_FIELD_NUMBER: _ClassVar[int]
    FINISH_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_MINUTES_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    reason: str
    subject: str
    shift_days: float
    previous_finish: str
    finish: str
    previous_minutes: int
    minutes: int
    previous_target_date: str
    target_date: str
    def __init__(self, local_date: _Optional[str] = ..., reason: _Optional[str] = ..., subject: _Optional[str] = ..., shift_days: _Optional[float] = ..., previous_finish: _Optional[str] = ..., finish: _Optional[str] = ..., previous_minutes: _Optional[int] = ..., minutes: _Optional[int] = ..., previous_target_date: _Optional[str] = ..., target_date: _Optional[str] = ...) -> None: ...

class GoalTargetDateChange(_message.Message):
    __slots__ = ("goal_id", "previous_target_date", "target_date", "reason", "changed_at", "revision")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CHANGED_AT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    previous_target_date: str
    target_date: str
    reason: str
    changed_at: str
    revision: int
    def __init__(self, goal_id: _Optional[str] = ..., previous_target_date: _Optional[str] = ..., target_date: _Optional[str] = ..., reason: _Optional[str] = ..., changed_at: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class Milestone(_message.Message):
    __slots__ = ("id", "goal_id", "title", "criteria", "due_date", "status", "created_at_unix_seconds", "updated_at_unix_seconds", "revision", "linked_work_item_id", "prerequisite_milestone_ids")
    ID_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    CRITERIA_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    LINKED_WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITE_MILESTONE_IDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    goal_id: str
    title: str
    criteria: str
    due_date: str
    status: str
    created_at_unix_seconds: int
    updated_at_unix_seconds: int
    revision: int
    linked_work_item_id: str
    prerequisite_milestone_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., goal_id: _Optional[str] = ..., title: _Optional[str] = ..., criteria: _Optional[str] = ..., due_date: _Optional[str] = ..., status: _Optional[str] = ..., created_at_unix_seconds: _Optional[int] = ..., updated_at_unix_seconds: _Optional[int] = ..., revision: _Optional[int] = ..., linked_work_item_id: _Optional[str] = ..., prerequisite_milestone_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ListGoalsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListGoalsResponse(_message.Message):
    __slots__ = ("goals",)
    GOALS_FIELD_NUMBER: _ClassVar[int]
    goals: _containers.RepeatedCompositeFieldContainer[Goal]
    def __init__(self, goals: _Optional[_Iterable[_Union[Goal, _Mapping]]] = ...) -> None: ...

class CreateGoalRequest(_message.Message):
    __slots__ = ("title", "purpose", "progress_method", "target_basis_points", "measure", "target_date", "pace_minutes_per_week", "color_token")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_METHOD_FIELD_NUMBER: _ClassVar[int]
    TARGET_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    MEASURE_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    title: str
    purpose: str
    progress_method: str
    target_basis_points: int
    measure: GoalMeasure
    target_date: str
    pace_minutes_per_week: int
    color_token: str
    def __init__(self, title: _Optional[str] = ..., purpose: _Optional[str] = ..., progress_method: _Optional[str] = ..., target_basis_points: _Optional[int] = ..., measure: _Optional[_Union[GoalMeasure, _Mapping]] = ..., target_date: _Optional[str] = ..., pace_minutes_per_week: _Optional[int] = ..., color_token: _Optional[str] = ...) -> None: ...

class CreateGoalResponse(_message.Message):
    __slots__ = ("goal",)
    GOAL_FIELD_NUMBER: _ClassVar[int]
    goal: Goal
    def __init__(self, goal: _Optional[_Union[Goal, _Mapping]] = ...) -> None: ...

class UpdateGoalRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "title", "purpose", "pace_minutes_per_week", "color_token")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    COLOR_TOKEN_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    title: str
    purpose: str
    pace_minutes_per_week: int
    color_token: str
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., title: _Optional[str] = ..., purpose: _Optional[str] = ..., pace_minutes_per_week: _Optional[int] = ..., color_token: _Optional[str] = ...) -> None: ...

class UpdateGoalResponse(_message.Message):
    __slots__ = ("goal",)
    GOAL_FIELD_NUMBER: _ClassVar[int]
    goal: Goal
    def __init__(self, goal: _Optional[_Union[Goal, _Mapping]] = ...) -> None: ...

class CompleteGoalRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "lesson")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    LESSON_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    lesson: str
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., lesson: _Optional[str] = ...) -> None: ...

class CompleteGoalResponse(_message.Message):
    __slots__ = ("goal",)
    GOAL_FIELD_NUMBER: _ClassVar[int]
    goal: Goal
    def __init__(self, goal: _Optional[_Union[Goal, _Mapping]] = ...) -> None: ...

class SetGoalTargetDateRequest(_message.Message):
    __slots__ = ("id", "target_date", "reason", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_DATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    target_date: str
    reason: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., target_date: _Optional[str] = ..., reason: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SetGoalTargetDateResponse(_message.Message):
    __slots__ = ("goal",)
    GOAL_FIELD_NUMBER: _ClassVar[int]
    goal: Goal
    def __init__(self, goal: _Optional[_Union[Goal, _Mapping]] = ...) -> None: ...

class ListGoalTargetDateHistoryRequest(_message.Message):
    __slots__ = ("goal_id",)
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    def __init__(self, goal_id: _Optional[str] = ...) -> None: ...

class ListGoalTargetDateHistoryResponse(_message.Message):
    __slots__ = ("changes",)
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    changes: _containers.RepeatedCompositeFieldContainer[GoalTargetDateChange]
    def __init__(self, changes: _Optional[_Iterable[_Union[GoalTargetDateChange, _Mapping]]] = ...) -> None: ...

class ListGoalOutlooksRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListGoalOutlooksResponse(_message.Message):
    __slots__ = ("outlooks",)
    OUTLOOKS_FIELD_NUMBER: _ClassVar[int]
    outlooks: _containers.RepeatedCompositeFieldContainer[GoalOutlook]
    def __init__(self, outlooks: _Optional[_Iterable[_Union[GoalOutlook, _Mapping]]] = ...) -> None: ...

class GetGoalOutlookRequest(_message.Message):
    __slots__ = ("goal_id", "pace_minutes_per_week")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PACE_MINUTES_PER_WEEK_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    pace_minutes_per_week: int
    def __init__(self, goal_id: _Optional[str] = ..., pace_minutes_per_week: _Optional[int] = ...) -> None: ...

class GetGoalOutlookResponse(_message.Message):
    __slots__ = ("outlook",)
    OUTLOOK_FIELD_NUMBER: _ClassVar[int]
    outlook: GoalOutlook
    def __init__(self, outlook: _Optional[_Union[GoalOutlook, _Mapping]] = ...) -> None: ...

class UpdateGoalProgressRequest(_message.Message):
    __slots__ = ("id", "progress_basis_points", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_BASIS_POINTS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    progress_basis_points: int
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., progress_basis_points: _Optional[int] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UpdateGoalProgressResponse(_message.Message):
    __slots__ = ("goal",)
    GOAL_FIELD_NUMBER: _ClassVar[int]
    goal: Goal
    def __init__(self, goal: _Optional[_Union[Goal, _Mapping]] = ...) -> None: ...

class ListMilestonesRequest(_message.Message):
    __slots__ = ("goal_id",)
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    def __init__(self, goal_id: _Optional[str] = ...) -> None: ...

class ListMilestonesResponse(_message.Message):
    __slots__ = ("milestones",)
    MILESTONES_FIELD_NUMBER: _ClassVar[int]
    milestones: _containers.RepeatedCompositeFieldContainer[Milestone]
    def __init__(self, milestones: _Optional[_Iterable[_Union[Milestone, _Mapping]]] = ...) -> None: ...

class CreateMilestoneRequest(_message.Message):
    __slots__ = ("goal_id", "title", "criteria", "due_date", "linked_work_item_id", "prerequisite_milestone_ids")
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    CRITERIA_FIELD_NUMBER: _ClassVar[int]
    DUE_DATE_FIELD_NUMBER: _ClassVar[int]
    LINKED_WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    PREREQUISITE_MILESTONE_IDS_FIELD_NUMBER: _ClassVar[int]
    goal_id: str
    title: str
    criteria: str
    due_date: str
    linked_work_item_id: str
    prerequisite_milestone_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, goal_id: _Optional[str] = ..., title: _Optional[str] = ..., criteria: _Optional[str] = ..., due_date: _Optional[str] = ..., linked_work_item_id: _Optional[str] = ..., prerequisite_milestone_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class CreateMilestoneResponse(_message.Message):
    __slots__ = ("milestone",)
    MILESTONE_FIELD_NUMBER: _ClassVar[int]
    milestone: Milestone
    def __init__(self, milestone: _Optional[_Union[Milestone, _Mapping]] = ...) -> None: ...

class UpdateMilestoneStatusRequest(_message.Message):
    __slots__ = ("id", "status", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    status: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., status: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UpdateMilestoneStatusResponse(_message.Message):
    __slots__ = ("milestone",)
    MILESTONE_FIELD_NUMBER: _ClassVar[int]
    milestone: Milestone
    def __init__(self, milestone: _Optional[_Union[Milestone, _Mapping]] = ...) -> None: ...
