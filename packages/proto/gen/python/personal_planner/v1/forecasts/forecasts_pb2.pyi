from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Forecast(_message.Message):
    __slots__ = ("generated_at", "freshness", "input_fingerprint", "horizon_start", "horizon_end", "algorithm_version", "central_finish", "cautious_finish", "result_state", "risk_state", "explanation", "known_work_minutes", "available_minutes", "reserve_minutes", "unresolved_work_count", "commitment_outlooks", "snapshot_id", "previous_snapshot_id", "change_explanation", "covered_work_minutes", "unassigned_work_minutes", "blocked_work_count", "initiative_outlooks", "unplaced_work_minutes")
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    INPUT_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    HORIZON_START_FIELD_NUMBER: _ClassVar[int]
    HORIZON_END_FIELD_NUMBER: _ClassVar[int]
    ALGORITHM_VERSION_FIELD_NUMBER: _ClassVar[int]
    CENTRAL_FINISH_FIELD_NUMBER: _ClassVar[int]
    CAUTIOUS_FINISH_FIELD_NUMBER: _ClassVar[int]
    RESULT_STATE_FIELD_NUMBER: _ClassVar[int]
    RISK_STATE_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    KNOWN_WORK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    RESERVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_WORK_COUNT_FIELD_NUMBER: _ClassVar[int]
    COMMITMENT_OUTLOOKS_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    CHANGE_EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    COVERED_WORK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNASSIGNED_WORK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_WORK_COUNT_FIELD_NUMBER: _ClassVar[int]
    INITIATIVE_OUTLOOKS_FIELD_NUMBER: _ClassVar[int]
    UNPLACED_WORK_MINUTES_FIELD_NUMBER: _ClassVar[int]
    generated_at: str
    freshness: str
    input_fingerprint: str
    horizon_start: str
    horizon_end: str
    algorithm_version: str
    central_finish: str
    cautious_finish: str
    result_state: str
    risk_state: str
    explanation: str
    known_work_minutes: int
    available_minutes: int
    reserve_minutes: int
    unresolved_work_count: int
    commitment_outlooks: _containers.RepeatedCompositeFieldContainer[CommitmentOutlook]
    snapshot_id: str
    previous_snapshot_id: str
    change_explanation: str
    covered_work_minutes: int
    unassigned_work_minutes: int
    blocked_work_count: int
    initiative_outlooks: _containers.RepeatedCompositeFieldContainer[InitiativeOutlook]
    unplaced_work_minutes: int
    def __init__(self, generated_at: _Optional[str] = ..., freshness: _Optional[str] = ..., input_fingerprint: _Optional[str] = ..., horizon_start: _Optional[str] = ..., horizon_end: _Optional[str] = ..., algorithm_version: _Optional[str] = ..., central_finish: _Optional[str] = ..., cautious_finish: _Optional[str] = ..., result_state: _Optional[str] = ..., risk_state: _Optional[str] = ..., explanation: _Optional[str] = ..., known_work_minutes: _Optional[int] = ..., available_minutes: _Optional[int] = ..., reserve_minutes: _Optional[int] = ..., unresolved_work_count: _Optional[int] = ..., commitment_outlooks: _Optional[_Iterable[_Union[CommitmentOutlook, _Mapping]]] = ..., snapshot_id: _Optional[str] = ..., previous_snapshot_id: _Optional[str] = ..., change_explanation: _Optional[str] = ..., covered_work_minutes: _Optional[int] = ..., unassigned_work_minutes: _Optional[int] = ..., blocked_work_count: _Optional[int] = ..., initiative_outlooks: _Optional[_Iterable[_Union[InitiativeOutlook, _Mapping]]] = ..., unplaced_work_minutes: _Optional[int] = ...) -> None: ...

class InitiativeOutlook(_message.Message):
    __slots__ = ("id", "title", "through_date", "known_minutes", "covered_minutes", "shortfall_minutes", "unknown_work_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    THROUGH_DATE_FIELD_NUMBER: _ClassVar[int]
    KNOWN_MINUTES_FIELD_NUMBER: _ClassVar[int]
    COVERED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SHORTFALL_MINUTES_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_WORK_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    through_date: str
    known_minutes: int
    covered_minutes: int
    shortfall_minutes: int
    unknown_work_count: int
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., through_date: _Optional[str] = ..., known_minutes: _Optional[int] = ..., covered_minutes: _Optional[int] = ..., shortfall_minutes: _Optional[int] = ..., unknown_work_count: _Optional[int] = ...) -> None: ...

class CommitmentOutlook(_message.Message):
    __slots__ = ("id", "result", "promised_boundary", "forecast_finish", "risk_state", "explanation", "scenario_boundary")
    ID_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    FORECAST_FINISH_FIELD_NUMBER: _ClassVar[int]
    RISK_STATE_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    id: str
    result: str
    promised_boundary: str
    forecast_finish: str
    risk_state: str
    explanation: str
    scenario_boundary: str
    def __init__(self, id: _Optional[str] = ..., result: _Optional[str] = ..., promised_boundary: _Optional[str] = ..., forecast_finish: _Optional[str] = ..., risk_state: _Optional[str] = ..., explanation: _Optional[str] = ..., scenario_boundary: _Optional[str] = ...) -> None: ...

class GetForecastRequest(_message.Message):
    __slots__ = ("local_date", "timezone", "horizon_days")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    HORIZON_DAYS_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    timezone: str
    horizon_days: int
    def __init__(self, local_date: _Optional[str] = ..., timezone: _Optional[str] = ..., horizon_days: _Optional[int] = ...) -> None: ...

class GetForecastResponse(_message.Message):
    __slots__ = ("forecast",)
    FORECAST_FIELD_NUMBER: _ClassVar[int]
    forecast: Forecast
    def __init__(self, forecast: _Optional[_Union[Forecast, _Mapping]] = ...) -> None: ...

class ForecastSnapshotSummary(_message.Message):
    __slots__ = ("id", "generated_at", "input_fingerprint", "horizon_start", "horizon_end", "central_finish", "cautious_finish", "result_state", "risk_state", "explanation", "previous_snapshot_id", "change_explanation")
    ID_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    INPUT_FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    HORIZON_START_FIELD_NUMBER: _ClassVar[int]
    HORIZON_END_FIELD_NUMBER: _ClassVar[int]
    CENTRAL_FINISH_FIELD_NUMBER: _ClassVar[int]
    CAUTIOUS_FINISH_FIELD_NUMBER: _ClassVar[int]
    RESULT_STATE_FIELD_NUMBER: _ClassVar[int]
    RISK_STATE_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    CHANGE_EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    id: str
    generated_at: str
    input_fingerprint: str
    horizon_start: str
    horizon_end: str
    central_finish: str
    cautious_finish: str
    result_state: str
    risk_state: str
    explanation: str
    previous_snapshot_id: str
    change_explanation: str
    def __init__(self, id: _Optional[str] = ..., generated_at: _Optional[str] = ..., input_fingerprint: _Optional[str] = ..., horizon_start: _Optional[str] = ..., horizon_end: _Optional[str] = ..., central_finish: _Optional[str] = ..., cautious_finish: _Optional[str] = ..., result_state: _Optional[str] = ..., risk_state: _Optional[str] = ..., explanation: _Optional[str] = ..., previous_snapshot_id: _Optional[str] = ..., change_explanation: _Optional[str] = ...) -> None: ...

class ListForecastSnapshotsRequest(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: int
    def __init__(self, limit: _Optional[int] = ...) -> None: ...

class ListForecastSnapshotsResponse(_message.Message):
    __slots__ = ("snapshots",)
    SNAPSHOTS_FIELD_NUMBER: _ClassVar[int]
    snapshots: _containers.RepeatedCompositeFieldContainer[ForecastSnapshotSummary]
    def __init__(self, snapshots: _Optional[_Iterable[_Union[ForecastSnapshotSummary, _Mapping]]] = ...) -> None: ...

class WhatIfAddWork(_message.Message):
    __slots__ = ("effort_minutes",)
    EFFORT_MINUTES_FIELD_NUMBER: _ClassVar[int]
    effort_minutes: int
    def __init__(self, effort_minutes: _Optional[int] = ...) -> None: ...

class WhatIfRemainingEffort(_message.Message):
    __slots__ = ("work_item_id", "remaining_minutes")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    remaining_minutes: int
    def __init__(self, work_item_id: _Optional[str] = ..., remaining_minutes: _Optional[int] = ...) -> None: ...

class WhatIfMoveTarget(_message.Message):
    __slots__ = ("commitment_id", "boundary")
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    boundary: str
    def __init__(self, commitment_id: _Optional[str] = ..., boundary: _Optional[str] = ...) -> None: ...

class WhatIfProtectDay(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class WhatIfAvailableHours(_message.Message):
    __slots__ = ("local_date", "start_minute", "end_minute")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    START_MINUTE_FIELD_NUMBER: _ClassVar[int]
    END_MINUTE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    start_minute: int
    end_minute: int
    def __init__(self, local_date: _Optional[str] = ..., start_minute: _Optional[int] = ..., end_minute: _Optional[int] = ...) -> None: ...

class WhatIfPrioritizeInitiative(_message.Message):
    __slots__ = ("initiative_id",)
    INITIATIVE_ID_FIELD_NUMBER: _ClassVar[int]
    initiative_id: str
    def __init__(self, initiative_id: _Optional[str] = ...) -> None: ...

class PreviewWhatIfRequest(_message.Message):
    __slots__ = ("local_date", "timezone", "horizon_days", "add_work", "remaining_effort", "move_target", "protect_day", "available_hours", "prioritize_initiative")
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    HORIZON_DAYS_FIELD_NUMBER: _ClassVar[int]
    ADD_WORK_FIELD_NUMBER: _ClassVar[int]
    REMAINING_EFFORT_FIELD_NUMBER: _ClassVar[int]
    MOVE_TARGET_FIELD_NUMBER: _ClassVar[int]
    PROTECT_DAY_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_HOURS_FIELD_NUMBER: _ClassVar[int]
    PRIORITIZE_INITIATIVE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    timezone: str
    horizon_days: int
    add_work: WhatIfAddWork
    remaining_effort: WhatIfRemainingEffort
    move_target: WhatIfMoveTarget
    protect_day: WhatIfProtectDay
    available_hours: WhatIfAvailableHours
    prioritize_initiative: WhatIfPrioritizeInitiative
    def __init__(self, local_date: _Optional[str] = ..., timezone: _Optional[str] = ..., horizon_days: _Optional[int] = ..., add_work: _Optional[_Union[WhatIfAddWork, _Mapping]] = ..., remaining_effort: _Optional[_Union[WhatIfRemainingEffort, _Mapping]] = ..., move_target: _Optional[_Union[WhatIfMoveTarget, _Mapping]] = ..., protect_day: _Optional[_Union[WhatIfProtectDay, _Mapping]] = ..., available_hours: _Optional[_Union[WhatIfAvailableHours, _Mapping]] = ..., prioritize_initiative: _Optional[_Union[WhatIfPrioritizeInitiative, _Mapping]] = ...) -> None: ...

class PreviewWhatIfResponse(_message.Message):
    __slots__ = ("baseline", "scenario", "work_impacts")
    BASELINE_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    WORK_IMPACTS_FIELD_NUMBER: _ClassVar[int]
    baseline: Forecast
    scenario: Forecast
    work_impacts: _containers.RepeatedCompositeFieldContainer[ForecastWorkImpact]
    def __init__(self, baseline: _Optional[_Union[Forecast, _Mapping]] = ..., scenario: _Optional[_Union[Forecast, _Mapping]] = ..., work_impacts: _Optional[_Iterable[_Union[ForecastWorkImpact, _Mapping]]] = ...) -> None: ...

class ForecastWorkImpact(_message.Message):
    __slots__ = ("work_item_id", "title", "baseline_finish", "scenario_finish", "baseline_remaining_minutes", "scenario_remaining_minutes", "baseline_unplaced_minutes", "scenario_unplaced_minutes", "baseline_effort_known", "scenario_effort_known")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    BASELINE_FINISH_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FINISH_FIELD_NUMBER: _ClassVar[int]
    BASELINE_REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    BASELINE_UNPLACED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_UNPLACED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    BASELINE_EFFORT_KNOWN_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_EFFORT_KNOWN_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    baseline_finish: str
    scenario_finish: str
    baseline_remaining_minutes: int
    scenario_remaining_minutes: int
    baseline_unplaced_minutes: int
    scenario_unplaced_minutes: int
    baseline_effort_known: bool
    scenario_effort_known: bool
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., baseline_finish: _Optional[str] = ..., scenario_finish: _Optional[str] = ..., baseline_remaining_minutes: _Optional[int] = ..., scenario_remaining_minutes: _Optional[int] = ..., baseline_unplaced_minutes: _Optional[int] = ..., scenario_unplaced_minutes: _Optional[int] = ..., baseline_effort_known: _Optional[bool] = ..., scenario_effort_known: _Optional[bool] = ...) -> None: ...
