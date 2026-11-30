from react_component_library.v1.sketch import sketch_pb2 as _sketch_pb2
from react_component_library.v1.workspace import workspace_pb2 as _workspace_pb2
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AdoptExperiencePageRequest(_message.Message):
    __slots__ = ("scenario", "page")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    page: str
    def __init__(self, scenario: _Optional[str] = ..., page: _Optional[str] = ...) -> None: ...

class AdoptExperiencePageResponse(_message.Message):
    __slots__ = ("workspace", "receipt_id", "source_hash", "target_hash", "already_adopted", "receipt_json")
    WORKSPACE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_HASH_FIELD_NUMBER: _ClassVar[int]
    TARGET_HASH_FIELD_NUMBER: _ClassVar[int]
    ALREADY_ADOPTED_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_JSON_FIELD_NUMBER: _ClassVar[int]
    workspace: _workspace_pb2.Workspace
    receipt_id: str
    source_hash: str
    target_hash: str
    already_adopted: bool
    receipt_json: str
    def __init__(self, workspace: _Optional[_Union[_workspace_pb2.Workspace, _Mapping]] = ..., receipt_id: _Optional[str] = ..., source_hash: _Optional[str] = ..., target_hash: _Optional[str] = ..., already_adopted: _Optional[bool] = ..., receipt_json: _Optional[str] = ...) -> None: ...
