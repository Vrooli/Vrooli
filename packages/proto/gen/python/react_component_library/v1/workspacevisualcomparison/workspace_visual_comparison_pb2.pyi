from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class CompareWorkspaceCaptureReceiptsRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id", "baseline_receipt_id", "current_receipt_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    BASELINE_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    baseline_receipt_id: str
    current_receipt_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., baseline_receipt_id: _Optional[str] = ..., current_receipt_id: _Optional[str] = ...) -> None: ...

class ListWorkspaceVisualComparisonsRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class WorkspaceVisualComparison(_message.Message):
    __slots__ = ("comparison_id", "workspace_id", "state_id", "baseline_receipt_id", "current_receipt_id", "created_at", "result_json")
    COMPARISON_ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    BASELINE_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    comparison_id: str
    workspace_id: str
    state_id: str
    baseline_receipt_id: str
    current_receipt_id: str
    created_at: str
    result_json: str
    def __init__(self, comparison_id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., baseline_receipt_id: _Optional[str] = ..., current_receipt_id: _Optional[str] = ..., created_at: _Optional[str] = ..., result_json: _Optional[str] = ...) -> None: ...

class ListWorkspaceVisualComparisonsResponse(_message.Message):
    __slots__ = ("comparisons",)
    COMPARISONS_FIELD_NUMBER: _ClassVar[int]
    comparisons: _containers.RepeatedCompositeFieldContainer[WorkspaceVisualComparison]
    def __init__(self, comparisons: _Optional[_Iterable[_Union[WorkspaceVisualComparison, _Mapping]]] = ...) -> None: ...

class CompareWorkspaceSourceBaselineRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id", "current_receipt_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    current_receipt_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., current_receipt_id: _Optional[str] = ...) -> None: ...

class ListWorkspaceSourceBaselineComparisonsRequest(_message.Message):
    __slots__ = ("workspace_id", "state_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    state_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ...) -> None: ...

class WorkspaceSourceVisualComparison(_message.Message):
    __slots__ = ("comparison_id", "workspace_id", "state_id", "source_baseline_id", "source_asset_id", "current_receipt_id", "created_at", "result_json")
    COMPARISON_ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_BASELINE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    RESULT_JSON_FIELD_NUMBER: _ClassVar[int]
    comparison_id: str
    workspace_id: str
    state_id: str
    source_baseline_id: str
    source_asset_id: str
    current_receipt_id: str
    created_at: str
    result_json: str
    def __init__(self, comparison_id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., state_id: _Optional[str] = ..., source_baseline_id: _Optional[str] = ..., source_asset_id: _Optional[str] = ..., current_receipt_id: _Optional[str] = ..., created_at: _Optional[str] = ..., result_json: _Optional[str] = ...) -> None: ...

class ListWorkspaceSourceBaselineComparisonsResponse(_message.Message):
    __slots__ = ("comparisons",)
    COMPARISONS_FIELD_NUMBER: _ClassVar[int]
    comparisons: _containers.RepeatedCompositeFieldContainer[WorkspaceSourceVisualComparison]
    def __init__(self, comparisons: _Optional[_Iterable[_Union[WorkspaceSourceVisualComparison, _Mapping]]] = ...) -> None: ...
