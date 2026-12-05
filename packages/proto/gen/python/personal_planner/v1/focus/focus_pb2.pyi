from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Actual(_message.Message):
    __slots__ = ("id", "work_item_id", "title", "local_date", "reported_minutes", "certainty", "note", "created_at_unix_seconds", "revision", "interval_start_unix_seconds", "interval_end_unix_seconds", "overlap_resolution", "session_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    REPORTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CERTAINTY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_START_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_END_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    work_item_id: str
    title: str
    local_date: str
    reported_minutes: int
    certainty: str
    note: str
    created_at_unix_seconds: int
    revision: int
    interval_start_unix_seconds: int
    interval_end_unix_seconds: int
    overlap_resolution: str
    session_id: str
    def __init__(self, id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., reported_minutes: _Optional[int] = ..., certainty: _Optional[str] = ..., note: _Optional[str] = ..., created_at_unix_seconds: _Optional[int] = ..., revision: _Optional[int] = ..., interval_start_unix_seconds: _Optional[int] = ..., interval_end_unix_seconds: _Optional[int] = ..., overlap_resolution: _Optional[str] = ..., session_id: _Optional[str] = ...) -> None: ...

class RecordManualActualRequest(_message.Message):
    __slots__ = ("work_item_id", "title", "local_date", "reported_minutes", "certainty", "note", "interval_start_unix_seconds", "interval_end_unix_seconds", "overlap_resolution", "session_id", "expected_session_revision", "idempotency_key")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    REPORTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CERTAINTY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_START_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    INTERVAL_END_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OVERLAP_RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_SESSION_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    local_date: str
    reported_minutes: int
    certainty: str
    note: str
    interval_start_unix_seconds: int
    interval_end_unix_seconds: int
    overlap_resolution: str
    session_id: str
    expected_session_revision: int
    idempotency_key: str
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., local_date: _Optional[str] = ..., reported_minutes: _Optional[int] = ..., certainty: _Optional[str] = ..., note: _Optional[str] = ..., interval_start_unix_seconds: _Optional[int] = ..., interval_end_unix_seconds: _Optional[int] = ..., overlap_resolution: _Optional[str] = ..., session_id: _Optional[str] = ..., expected_session_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ListActualsRequest(_message.Message):
    __slots__ = ("local_date",)
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    local_date: str
    def __init__(self, local_date: _Optional[str] = ...) -> None: ...

class ListActualsResponse(_message.Message):
    __slots__ = ("actuals", "unconfirmed_sessions")
    ACTUALS_FIELD_NUMBER: _ClassVar[int]
    UNCONFIRMED_SESSIONS_FIELD_NUMBER: _ClassVar[int]
    actuals: _containers.RepeatedCompositeFieldContainer[Actual]
    unconfirmed_sessions: _containers.RepeatedCompositeFieldContainer[FocusSession]
    def __init__(self, actuals: _Optional[_Iterable[_Union[Actual, _Mapping]]] = ..., unconfirmed_sessions: _Optional[_Iterable[_Union[FocusSession, _Mapping]]] = ...) -> None: ...

class FocusOverlapCandidate(_message.Message):
    __slots__ = ("session_id", "revision")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    revision: int
    def __init__(self, session_id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class FocusActualOverlap(_message.Message):
    __slots__ = ("sessions",)
    SESSIONS_FIELD_NUMBER: _ClassVar[int]
    sessions: _containers.RepeatedCompositeFieldContainer[FocusOverlapCandidate]
    def __init__(self, sessions: _Optional[_Iterable[_Union[FocusOverlapCandidate, _Mapping]]] = ...) -> None: ...

class ActualCorrection(_message.Message):
    __slots__ = ("id", "actual_id", "previous_minutes", "new_minutes", "previous_certainty", "new_certainty", "reason", "created_at_unix_seconds")
    ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_MINUTES_FIELD_NUMBER: _ClassVar[int]
    NEW_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_CERTAINTY_FIELD_NUMBER: _ClassVar[int]
    NEW_CERTAINTY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    actual_id: str
    previous_minutes: int
    new_minutes: int
    previous_certainty: str
    new_certainty: str
    reason: str
    created_at_unix_seconds: int
    def __init__(self, id: _Optional[str] = ..., actual_id: _Optional[str] = ..., previous_minutes: _Optional[int] = ..., new_minutes: _Optional[int] = ..., previous_certainty: _Optional[str] = ..., new_certainty: _Optional[str] = ..., reason: _Optional[str] = ..., created_at_unix_seconds: _Optional[int] = ...) -> None: ...

class ListActualCorrectionsRequest(_message.Message):
    __slots__ = ("actual_id", "local_date", "limit")
    ACTUAL_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    actual_id: str
    local_date: str
    limit: int
    def __init__(self, actual_id: _Optional[str] = ..., local_date: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListActualCorrectionsResponse(_message.Message):
    __slots__ = ("corrections",)
    CORRECTIONS_FIELD_NUMBER: _ClassVar[int]
    corrections: _containers.RepeatedCompositeFieldContainer[ActualCorrection]
    def __init__(self, corrections: _Optional[_Iterable[_Union[ActualCorrection, _Mapping]]] = ...) -> None: ...

class CorrectActualRequest(_message.Message):
    __slots__ = ("id", "expected_revision", "reported_minutes", "certainty", "note", "idempotency_key")
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REPORTED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CERTAINTY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    id: str
    expected_revision: int
    reported_minutes: int
    certainty: str
    note: str
    idempotency_key: str
    def __init__(self, id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., reported_minutes: _Optional[int] = ..., certainty: _Optional[str] = ..., note: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ActualResponse(_message.Message):
    __slots__ = ("actual",)
    ACTUAL_FIELD_NUMBER: _ClassVar[int]
    actual: Actual
    def __init__(self, actual: _Optional[_Union[Actual, _Mapping]] = ...) -> None: ...

class FocusSession(_message.Message):
    __slots__ = ("id", "work_item_id", "title", "mode", "state", "started_at_unix_seconds", "ended_at_unix_seconds", "active_seconds", "wall_seconds", "revision", "active_started_at_unix_seconds", "work_seconds", "break_seconds", "cycle_count", "cycle_index", "phase", "phase_started_at_unix_seconds", "phase_elapsed_seconds", "server_now_unix_seconds", "needs_actual_review", "unconfirmed_seconds", "review_after_seconds")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    WALL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STARTED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    WORK_SECONDS_FIELD_NUMBER: _ClassVar[int]
    BREAK_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CYCLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    CYCLE_INDEX_FIELD_NUMBER: _ClassVar[int]
    PHASE_FIELD_NUMBER: _ClassVar[int]
    PHASE_STARTED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    PHASE_ELAPSED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    SERVER_NOW_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    NEEDS_ACTUAL_REVIEW_FIELD_NUMBER: _ClassVar[int]
    UNCONFIRMED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_AFTER_SECONDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    work_item_id: str
    title: str
    mode: str
    state: str
    started_at_unix_seconds: int
    ended_at_unix_seconds: int
    active_seconds: int
    wall_seconds: int
    revision: int
    active_started_at_unix_seconds: int
    work_seconds: int
    break_seconds: int
    cycle_count: int
    cycle_index: int
    phase: str
    phase_started_at_unix_seconds: int
    phase_elapsed_seconds: int
    server_now_unix_seconds: int
    needs_actual_review: bool
    unconfirmed_seconds: int
    review_after_seconds: int
    def __init__(self, id: _Optional[str] = ..., work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., mode: _Optional[str] = ..., state: _Optional[str] = ..., started_at_unix_seconds: _Optional[int] = ..., ended_at_unix_seconds: _Optional[int] = ..., active_seconds: _Optional[int] = ..., wall_seconds: _Optional[int] = ..., revision: _Optional[int] = ..., active_started_at_unix_seconds: _Optional[int] = ..., work_seconds: _Optional[int] = ..., break_seconds: _Optional[int] = ..., cycle_count: _Optional[int] = ..., cycle_index: _Optional[int] = ..., phase: _Optional[str] = ..., phase_started_at_unix_seconds: _Optional[int] = ..., phase_elapsed_seconds: _Optional[int] = ..., server_now_unix_seconds: _Optional[int] = ..., needs_actual_review: _Optional[bool] = ..., unconfirmed_seconds: _Optional[int] = ..., review_after_seconds: _Optional[int] = ...) -> None: ...

class GetCurrentSessionRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetCurrentSessionResponse(_message.Message):
    __slots__ = ("has_session", "session")
    HAS_SESSION_FIELD_NUMBER: _ClassVar[int]
    SESSION_FIELD_NUMBER: _ClassVar[int]
    has_session: bool
    session: FocusSession
    def __init__(self, has_session: _Optional[bool] = ..., session: _Optional[_Union[FocusSession, _Mapping]] = ...) -> None: ...

class StartFocusRequest(_message.Message):
    __slots__ = ("work_item_id", "title", "mode", "work_seconds", "break_seconds", "cycle_count", "idempotency_key", "review_after_seconds")
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    WORK_SECONDS_FIELD_NUMBER: _ClassVar[int]
    BREAK_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CYCLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    REVIEW_AFTER_SECONDS_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    title: str
    mode: str
    work_seconds: int
    break_seconds: int
    cycle_count: int
    idempotency_key: str
    review_after_seconds: int
    def __init__(self, work_item_id: _Optional[str] = ..., title: _Optional[str] = ..., mode: _Optional[str] = ..., work_seconds: _Optional[int] = ..., break_seconds: _Optional[int] = ..., cycle_count: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., review_after_seconds: _Optional[int] = ...) -> None: ...

class TransitionFocusRequest(_message.Message):
    __slots__ = ("session_id", "expected_revision", "idempotency_key", "pause_reason")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    PAUSE_REASON_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    expected_revision: int
    idempotency_key: str
    pause_reason: str
    def __init__(self, session_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., idempotency_key: _Optional[str] = ..., pause_reason: _Optional[str] = ...) -> None: ...

class EndFocusRequest(_message.Message):
    __slots__ = ("session_id", "expected_revision", "reported_remaining_minutes", "idempotency_key")
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REPORTED_REMAINING_MINUTES_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    session_id: str
    expected_revision: int
    reported_remaining_minutes: int
    idempotency_key: str
    def __init__(self, session_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., reported_remaining_minutes: _Optional[int] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class FocusSessionResponse(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: FocusSession
    def __init__(self, session: _Optional[_Union[FocusSession, _Mapping]] = ...) -> None: ...
