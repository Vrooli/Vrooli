from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SavedMealReason(_message.Message):
    __slots__ = ("code", "rule", "reference", "message", "viable_method_ids", "method_id")
    CODE_FIELD_NUMBER: _ClassVar[int]
    RULE_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    VIABLE_METHOD_IDS_FIELD_NUMBER: _ClassVar[int]
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    code: str
    rule: str
    reference: str
    message: str
    viable_method_ids: _containers.RepeatedScalarFieldContainer[str]
    method_id: str
    def __init__(self, code: _Optional[str] = ..., rule: _Optional[str] = ..., reference: _Optional[str] = ..., message: _Optional[str] = ..., viable_method_ids: _Optional[_Iterable[str]] = ..., method_id: _Optional[str] = ...) -> None: ...

class SavedMealFinding(_message.Message):
    __slots__ = ("date", "slot_name", "recipe_id", "recipe_revision", "recipe_name", "locked", "status", "previous_status", "reasons")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PREVIOUS_STATUS_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    recipe_id: str
    recipe_revision: int
    recipe_name: str
    locked: bool
    status: str
    previous_status: str
    reasons: _containers.RepeatedCompositeFieldContainer[SavedMealReason]
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., recipe_name: _Optional[str] = ..., locked: _Optional[bool] = ..., status: _Optional[str] = ..., previous_status: _Optional[str] = ..., reasons: _Optional[_Iterable[_Union[SavedMealReason, _Mapping]]] = ...) -> None: ...

class SavedPlanAssessment(_message.Message):
    __slots__ = ("plan_revision", "unavailable", "findings")
    PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    plan_revision: int
    unavailable: bool
    findings: _containers.RepeatedCompositeFieldContainer[SavedMealFinding]
    def __init__(self, plan_revision: _Optional[int] = ..., unavailable: _Optional[bool] = ..., findings: _Optional[_Iterable[_Union[SavedMealFinding, _Mapping]]] = ...) -> None: ...
