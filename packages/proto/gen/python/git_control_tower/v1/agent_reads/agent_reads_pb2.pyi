from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListProfilesRequest(_message.Message):
    __slots__ = ("repository_id",)
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    def __init__(self, repository_id: _Optional[str] = ...) -> None: ...

class ListProfilesResponse(_message.Message):
    __slots__ = ("profiles", "total")
    PROFILES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    profiles: _containers.RepeatedCompositeFieldContainer[AgentProfile]
    total: int
    def __init__(self, profiles: _Optional[_Iterable[_Union[AgentProfile, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class AgentProfile(_message.Message):
    __slots__ = ("id", "key", "name", "description", "role_ref")
    ID_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ROLE_REF_FIELD_NUMBER: _ClassVar[int]
    id: str
    key: str
    name: str
    description: str
    role_ref: str
    def __init__(self, id: _Optional[str] = ..., key: _Optional[str] = ..., name: _Optional[str] = ..., description: _Optional[str] = ..., role_ref: _Optional[str] = ...) -> None: ...

class ListRunsRequest(_message.Message):
    __slots__ = ("scenario_slug", "limit", "repository_id")
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    scenario_slug: str
    limit: int
    repository_id: str
    def __init__(self, scenario_slug: _Optional[str] = ..., limit: _Optional[int] = ..., repository_id: _Optional[str] = ...) -> None: ...

class ListRunsResponse(_message.Message):
    __slots__ = ("runs", "total")
    RUNS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    runs: _containers.RepeatedCompositeFieldContainer[AgentRun]
    total: int
    def __init__(self, runs: _Optional[_Iterable[_Union[AgentRun, _Mapping]]] = ..., total: _Optional[int] = ...) -> None: ...

class GetRunRequest(_message.Message):
    __slots__ = ("run_id", "repository_id", "scenario_slug")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    repository_id: str
    scenario_slug: str
    def __init__(self, run_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., scenario_slug: _Optional[str] = ...) -> None: ...

class AgentRun(_message.Message):
    __slots__ = ("id", "task_id", "session_id", "status", "phase", "progress_percent", "error_msg", "approval_state", "prompt_preview", "sandbox_id", "commit_hash", "summary", "actions", "created_at", "started_at", "ended_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PHASE_FIELD_NUMBER: _ClassVar[int]
    PROGRESS_PERCENT_FIELD_NUMBER: _ClassVar[int]
    ERROR_MSG_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_STATE_FIELD_NUMBER: _ClassVar[int]
    PROMPT_PREVIEW_FIELD_NUMBER: _ClassVar[int]
    SANDBOX_ID_FIELD_NUMBER: _ClassVar[int]
    COMMIT_HASH_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    ENDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    task_id: str
    session_id: str
    status: str
    phase: str
    progress_percent: int
    error_msg: str
    approval_state: str
    prompt_preview: str
    sandbox_id: str
    commit_hash: str
    summary: AgentRunSummary
    actions: AgentRunActions
    created_at: str
    started_at: str
    ended_at: str
    def __init__(self, id: _Optional[str] = ..., task_id: _Optional[str] = ..., session_id: _Optional[str] = ..., status: _Optional[str] = ..., phase: _Optional[str] = ..., progress_percent: _Optional[int] = ..., error_msg: _Optional[str] = ..., approval_state: _Optional[str] = ..., prompt_preview: _Optional[str] = ..., sandbox_id: _Optional[str] = ..., commit_hash: _Optional[str] = ..., summary: _Optional[_Union[AgentRunSummary, _Mapping]] = ..., actions: _Optional[_Union[AgentRunActions, _Mapping]] = ..., created_at: _Optional[str] = ..., started_at: _Optional[str] = ..., ended_at: _Optional[str] = ...) -> None: ...

class AgentRunSummary(_message.Message):
    __slots__ = ("files_modified", "files_created", "files_deleted", "tokens_used", "turns_used", "cost_estimate")
    FILES_MODIFIED_FIELD_NUMBER: _ClassVar[int]
    FILES_CREATED_FIELD_NUMBER: _ClassVar[int]
    FILES_DELETED_FIELD_NUMBER: _ClassVar[int]
    TOKENS_USED_FIELD_NUMBER: _ClassVar[int]
    TURNS_USED_FIELD_NUMBER: _ClassVar[int]
    COST_ESTIMATE_FIELD_NUMBER: _ClassVar[int]
    files_modified: _containers.RepeatedScalarFieldContainer[str]
    files_created: _containers.RepeatedScalarFieldContainer[str]
    files_deleted: _containers.RepeatedScalarFieldContainer[str]
    tokens_used: int
    turns_used: int
    cost_estimate: float
    def __init__(self, files_modified: _Optional[_Iterable[str]] = ..., files_created: _Optional[_Iterable[str]] = ..., files_deleted: _Optional[_Iterable[str]] = ..., tokens_used: _Optional[int] = ..., turns_used: _Optional[int] = ..., cost_estimate: _Optional[float] = ...) -> None: ...

class AgentRunActions(_message.Message):
    __slots__ = ("can_investigate", "can_apply_investigation", "can_delete", "can_stop", "can_retry", "can_continue", "can_approve", "can_reject", "can_review", "can_extract_recommendations", "can_regenerate_recommendations")
    CAN_INVESTIGATE_FIELD_NUMBER: _ClassVar[int]
    CAN_APPLY_INVESTIGATION_FIELD_NUMBER: _ClassVar[int]
    CAN_DELETE_FIELD_NUMBER: _ClassVar[int]
    CAN_STOP_FIELD_NUMBER: _ClassVar[int]
    CAN_RETRY_FIELD_NUMBER: _ClassVar[int]
    CAN_CONTINUE_FIELD_NUMBER: _ClassVar[int]
    CAN_APPROVE_FIELD_NUMBER: _ClassVar[int]
    CAN_REJECT_FIELD_NUMBER: _ClassVar[int]
    CAN_REVIEW_FIELD_NUMBER: _ClassVar[int]
    CAN_EXTRACT_RECOMMENDATIONS_FIELD_NUMBER: _ClassVar[int]
    CAN_REGENERATE_RECOMMENDATIONS_FIELD_NUMBER: _ClassVar[int]
    can_investigate: bool
    can_apply_investigation: bool
    can_delete: bool
    can_stop: bool
    can_retry: bool
    can_continue: bool
    can_approve: bool
    can_reject: bool
    can_review: bool
    can_extract_recommendations: bool
    can_regenerate_recommendations: bool
    def __init__(self, can_investigate: _Optional[bool] = ..., can_apply_investigation: _Optional[bool] = ..., can_delete: _Optional[bool] = ..., can_stop: _Optional[bool] = ..., can_retry: _Optional[bool] = ..., can_continue: _Optional[bool] = ..., can_approve: _Optional[bool] = ..., can_reject: _Optional[bool] = ..., can_review: _Optional[bool] = ..., can_extract_recommendations: _Optional[bool] = ..., can_regenerate_recommendations: _Optional[bool] = ...) -> None: ...

class GetRunEventsRequest(_message.Message):
    __slots__ = ("run_id", "after_sequence", "limit", "repository_id", "scenario_slug")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    AFTER_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    after_sequence: int
    limit: int
    repository_id: str
    scenario_slug: str
    def __init__(self, run_id: _Optional[str] = ..., after_sequence: _Optional[int] = ..., limit: _Optional[int] = ..., repository_id: _Optional[str] = ..., scenario_slug: _Optional[str] = ...) -> None: ...

class GetRunEventsResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[AgentRunEvent]
    def __init__(self, events: _Optional[_Iterable[_Union[AgentRunEvent, _Mapping]]] = ...) -> None: ...

class AgentRunEvent(_message.Message):
    __slots__ = ("id", "run_id", "sequence", "event_type", "timestamp", "data")
    ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    EVENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    id: str
    run_id: str
    sequence: int
    event_type: str
    timestamp: str
    data: _struct_pb2.Struct
    def __init__(self, id: _Optional[str] = ..., run_id: _Optional[str] = ..., sequence: _Optional[int] = ..., event_type: _Optional[str] = ..., timestamp: _Optional[str] = ..., data: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...

class GetRunDiffRequest(_message.Message):
    __slots__ = ("run_id", "repository_id", "scenario_slug")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_SLUG_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    repository_id: str
    scenario_slug: str
    def __init__(self, run_id: _Optional[str] = ..., repository_id: _Optional[str] = ..., scenario_slug: _Optional[str] = ...) -> None: ...

class AgentRunDiff(_message.Message):
    __slots__ = ("run_id", "content", "files")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    content: str
    files: _containers.RepeatedCompositeFieldContainer[AgentRunDiffFile]
    def __init__(self, run_id: _Optional[str] = ..., content: _Optional[str] = ..., files: _Optional[_Iterable[_Union[AgentRunDiffFile, _Mapping]]] = ...) -> None: ...

class AgentRunDiffFile(_message.Message):
    __slots__ = ("path", "change_type", "additions", "deletions", "is_binary", "patch")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CHANGE_TYPE_FIELD_NUMBER: _ClassVar[int]
    ADDITIONS_FIELD_NUMBER: _ClassVar[int]
    DELETIONS_FIELD_NUMBER: _ClassVar[int]
    IS_BINARY_FIELD_NUMBER: _ClassVar[int]
    PATCH_FIELD_NUMBER: _ClassVar[int]
    path: str
    change_type: str
    additions: int
    deletions: int
    is_binary: bool
    patch: str
    def __init__(self, path: _Optional[str] = ..., change_type: _Optional[str] = ..., additions: _Optional[int] = ..., deletions: _Optional[int] = ..., is_binary: _Optional[bool] = ..., patch: _Optional[str] = ...) -> None: ...
