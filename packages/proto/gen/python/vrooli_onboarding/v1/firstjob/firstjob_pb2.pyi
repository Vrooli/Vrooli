import datetime

from buf.validate import validate_pb2 as _validate_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_onboarding.v1.setup import setup_pb2 as _setup_pb2
from vrooli_onboarding.v1.library import library_pb2 as _library_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class JobState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    JOB_STATE_UNSPECIFIED: _ClassVar[JobState]
    JOB_STATE_WORKING: _ClassVar[JobState]
    JOB_STATE_READY: _ClassVar[JobState]
    JOB_STATE_KEPT: _ClassVar[JobState]
    JOB_STATE_DISCARDED: _ClassVar[JobState]
    JOB_STATE_UNDONE: _ClassVar[JobState]
    JOB_STATE_FAILED: _ClassVar[JobState]
    JOB_STATE_STOPPED: _ClassVar[JobState]

class Decision(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DECISION_UNSPECIFIED: _ClassVar[Decision]
    DECISION_KEEP: _ClassVar[Decision]
    DECISION_DISCARD: _ClassVar[Decision]
    DECISION_UNDO: _ClassVar[Decision]
JOB_STATE_UNSPECIFIED: JobState
JOB_STATE_WORKING: JobState
JOB_STATE_READY: JobState
JOB_STATE_KEPT: JobState
JOB_STATE_DISCARDED: JobState
JOB_STATE_UNDONE: JobState
JOB_STATE_FAILED: JobState
JOB_STATE_STOPPED: JobState
DECISION_UNSPECIFIED: Decision
DECISION_KEEP: Decision
DECISION_DISCARD: Decision
DECISION_UNDO: Decision

class GetJobFormRequest(_message.Message):
    __slots__ = ("target", "app_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ...) -> None: ...

class GetJobFormResponse(_message.Message):
    __slots__ = ("job_id", "paragraph", "rules", "blockers", "helpers", "computer")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    PARAGRAPH_FIELD_NUMBER: _ClassVar[int]
    RULES_FIELD_NUMBER: _ClassVar[int]
    BLOCKERS_FIELD_NUMBER: _ClassVar[int]
    HELPERS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    paragraph: _containers.RepeatedCompositeFieldContainer[_setup_pb2.Piece]
    rules: _containers.RepeatedCompositeFieldContainer[_setup_pb2.Rule]
    blockers: _containers.RepeatedScalarFieldContainer[str]
    helpers: _containers.RepeatedCompositeFieldContainer[_setup_pb2.Helper]
    computer: _library_pb2.Computer
    def __init__(self, job_id: _Optional[str] = ..., paragraph: _Optional[_Iterable[_Union[_setup_pb2.Piece, _Mapping]]] = ..., rules: _Optional[_Iterable[_Union[_setup_pb2.Rule, _Mapping]]] = ..., blockers: _Optional[_Iterable[str]] = ..., helpers: _Optional[_Iterable[_Union[_setup_pb2.Helper, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class StartJobRequest(_message.Message):
    __slots__ = ("target", "job_id", "choices", "idempotency_key")
    class ChoicesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TARGET_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    target: str
    job_id: str
    choices: _containers.ScalarMap[str, str]
    idempotency_key: str
    def __init__(self, target: _Optional[str] = ..., job_id: _Optional[str] = ..., choices: _Optional[_Mapping[str, str]] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class StartJobResponse(_message.Message):
    __slots__ = ("run_id", "computer")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    computer: _library_pb2.Computer
    def __init__(self, run_id: _Optional[str] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class WorkLine(_message.Message):
    __slots__ = ("text", "at")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    text: str
    at: _timestamp_pb2.Timestamp
    def __init__(self, text: _Optional[str] = ..., at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class FileChange(_message.Message):
    __slots__ = ("path", "lines_added", "lines_removed", "diff")
    PATH_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    DIFF_FIELD_NUMBER: _ClassVar[int]
    path: str
    lines_added: int
    lines_removed: int
    diff: str
    def __init__(self, path: _Optional[str] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ..., diff: _Optional[str] = ...) -> None: ...

class Checks(_message.Message):
    __slots__ = ("passed", "failed")
    PASSED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    passed: int
    failed: int
    def __init__(self, passed: _Optional[int] = ..., failed: _Optional[int] = ...) -> None: ...

class GetJobRunRequest(_message.Message):
    __slots__ = ("target", "run_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    run_id: str
    def __init__(self, target: _Optional[str] = ..., run_id: _Optional[str] = ...) -> None: ...

class GetJobRunResponse(_message.Message):
    __slots__ = ("run_id", "state", "work", "summary", "files", "before", "after", "can_keep", "can_undo", "error", "next_action", "started_at", "finished_at", "computer")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    WORK_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    CAN_KEEP_FIELD_NUMBER: _ClassVar[int]
    CAN_UNDO_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    state: JobState
    work: _containers.RepeatedCompositeFieldContainer[WorkLine]
    summary: str
    files: _containers.RepeatedCompositeFieldContainer[FileChange]
    before: Checks
    after: Checks
    can_keep: bool
    can_undo: bool
    error: str
    next_action: str
    started_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    computer: _library_pb2.Computer
    def __init__(self, run_id: _Optional[str] = ..., state: _Optional[_Union[JobState, str]] = ..., work: _Optional[_Iterable[_Union[WorkLine, _Mapping]]] = ..., summary: _Optional[str] = ..., files: _Optional[_Iterable[_Union[FileChange, _Mapping]]] = ..., before: _Optional[_Union[Checks, _Mapping]] = ..., after: _Optional[_Union[Checks, _Mapping]] = ..., can_keep: _Optional[bool] = ..., can_undo: _Optional[bool] = ..., error: _Optional[str] = ..., next_action: _Optional[str] = ..., started_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class DecideJobRequest(_message.Message):
    __slots__ = ("target", "run_id", "decision")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DECISION_FIELD_NUMBER: _ClassVar[int]
    target: str
    run_id: str
    decision: Decision
    def __init__(self, target: _Optional[str] = ..., run_id: _Optional[str] = ..., decision: _Optional[_Union[Decision, str]] = ...) -> None: ...

class DecideJobResponse(_message.Message):
    __slots__ = ("run", "computer")
    RUN_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    run: GetJobRunResponse
    computer: _library_pb2.Computer
    def __init__(self, run: _Optional[_Union[GetJobRunResponse, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class StopJobRequest(_message.Message):
    __slots__ = ("target", "run_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    run_id: str
    def __init__(self, target: _Optional[str] = ..., run_id: _Optional[str] = ...) -> None: ...

class StopJobResponse(_message.Message):
    __slots__ = ("run", "computer")
    RUN_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    run: GetJobRunResponse
    computer: _library_pb2.Computer
    def __init__(self, run: _Optional[_Union[GetJobRunResponse, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class Repeat(_message.Message):
    __slots__ = ("id", "app_id", "title", "at", "days", "on", "next_at", "last_at", "last_result", "last_worked")
    ID_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    ON_FIELD_NUMBER: _ClassVar[int]
    NEXT_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_RESULT_FIELD_NUMBER: _ClassVar[int]
    LAST_WORKED_FIELD_NUMBER: _ClassVar[int]
    id: str
    app_id: str
    title: str
    at: str
    days: _containers.RepeatedScalarFieldContainer[str]
    on: bool
    next_at: _timestamp_pb2.Timestamp
    last_at: _timestamp_pb2.Timestamp
    last_result: str
    last_worked: bool
    def __init__(self, id: _Optional[str] = ..., app_id: _Optional[str] = ..., title: _Optional[str] = ..., at: _Optional[str] = ..., days: _Optional[_Iterable[str]] = ..., on: _Optional[bool] = ..., next_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_result: _Optional[str] = ..., last_worked: _Optional[bool] = ...) -> None: ...

class ListRepeatsRequest(_message.Message):
    __slots__ = ("target", "app_id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    APP_ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    app_id: str
    def __init__(self, target: _Optional[str] = ..., app_id: _Optional[str] = ...) -> None: ...

class ListRepeatsResponse(_message.Message):
    __slots__ = ("repeats", "computer")
    REPEATS_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    repeats: _containers.RepeatedCompositeFieldContainer[Repeat]
    computer: _library_pb2.Computer
    def __init__(self, repeats: _Optional[_Iterable[_Union[Repeat, _Mapping]]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class SaveRepeatRequest(_message.Message):
    __slots__ = ("target", "id", "job_id", "choices", "at", "days", "on")
    class ChoicesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    AT_FIELD_NUMBER: _ClassVar[int]
    DAYS_FIELD_NUMBER: _ClassVar[int]
    ON_FIELD_NUMBER: _ClassVar[int]
    target: str
    id: str
    job_id: str
    choices: _containers.ScalarMap[str, str]
    at: str
    days: _containers.RepeatedScalarFieldContainer[str]
    on: bool
    def __init__(self, target: _Optional[str] = ..., id: _Optional[str] = ..., job_id: _Optional[str] = ..., choices: _Optional[_Mapping[str, str]] = ..., at: _Optional[str] = ..., days: _Optional[_Iterable[str]] = ..., on: _Optional[bool] = ...) -> None: ...

class SaveRepeatResponse(_message.Message):
    __slots__ = ("repeat", "computer")
    REPEAT_FIELD_NUMBER: _ClassVar[int]
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    repeat: Repeat
    computer: _library_pb2.Computer
    def __init__(self, repeat: _Optional[_Union[Repeat, _Mapping]] = ..., computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...

class RemoveRepeatRequest(_message.Message):
    __slots__ = ("target", "id")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    target: str
    id: str
    def __init__(self, target: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class RemoveRepeatResponse(_message.Message):
    __slots__ = ("computer",)
    COMPUTER_FIELD_NUMBER: _ClassVar[int]
    computer: _library_pb2.Computer
    def __init__(self, computer: _Optional[_Union[_library_pb2.Computer, _Mapping]] = ...) -> None: ...
