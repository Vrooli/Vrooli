from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class StartAgentRequest(_message.Message):
    __slots__ = ("goal", "device_id", "actor", "skill_available", "dry_run", "expect_selected", "expect_foreground_package", "expect_screen_state", "ai_source", "max_iterations", "max_duration_ms", "planning_mode", "observation_preference", "expect_text")
    GOAL_FIELD_NUMBER: _ClassVar[int]
    DEVICE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    SKILL_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    EXPECT_SELECTED_FIELD_NUMBER: _ClassVar[int]
    EXPECT_FOREGROUND_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    EXPECT_SCREEN_STATE_FIELD_NUMBER: _ClassVar[int]
    AI_SOURCE_FIELD_NUMBER: _ClassVar[int]
    MAX_ITERATIONS_FIELD_NUMBER: _ClassVar[int]
    MAX_DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    PLANNING_MODE_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_PREFERENCE_FIELD_NUMBER: _ClassVar[int]
    EXPECT_TEXT_FIELD_NUMBER: _ClassVar[int]
    goal: str
    device_id: str
    actor: str
    skill_available: bool
    dry_run: bool
    expect_selected: str
    expect_foreground_package: str
    expect_screen_state: str
    ai_source: str
    max_iterations: int
    max_duration_ms: int
    planning_mode: str
    observation_preference: str
    expect_text: str
    def __init__(self, goal: _Optional[str] = ..., device_id: _Optional[str] = ..., actor: _Optional[str] = ..., skill_available: _Optional[bool] = ..., dry_run: _Optional[bool] = ..., expect_selected: _Optional[str] = ..., expect_foreground_package: _Optional[str] = ..., expect_screen_state: _Optional[str] = ..., ai_source: _Optional[str] = ..., max_iterations: _Optional[int] = ..., max_duration_ms: _Optional[int] = ..., planning_mode: _Optional[str] = ..., observation_preference: _Optional[str] = ..., expect_text: _Optional[str] = ...) -> None: ...

class StartAgentResponse(_message.Message):
    __slots__ = ("agent",)
    AGENT_FIELD_NUMBER: _ClassVar[int]
    agent: _struct_pb2.Struct
    def __init__(self, agent: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ...) -> None: ...
