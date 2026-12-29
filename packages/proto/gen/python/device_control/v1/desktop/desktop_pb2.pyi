import datetime

from common.v1 import surface_pb2 as _surface_pb2
from device_control.v1.shared import flow_pb2 as _flow_pb2
from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SemanticMatchMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SEMANTIC_MATCH_MODE_EXACT: _ClassVar[SemanticMatchMode]
    SEMANTIC_MATCH_MODE_NORMALIZED: _ClassVar[SemanticMatchMode]
    SEMANTIC_MATCH_MODE_FUZZY: _ClassVar[SemanticMatchMode]

class DesktopSignalKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DESKTOP_SIGNAL_KIND_UNSPECIFIED: _ClassVar[DesktopSignalKind]
    DESKTOP_SIGNAL_KIND_OFFER: _ClassVar[DesktopSignalKind]
    DESKTOP_SIGNAL_KIND_ANSWER: _ClassVar[DesktopSignalKind]
    DESKTOP_SIGNAL_KIND_ICE: _ClassVar[DesktopSignalKind]

class ReadinessState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    READINESS_STATE_UNSPECIFIED: _ClassVar[ReadinessState]
    READINESS_STATE_OFFLINE: _ClassVar[ReadinessState]
    READINESS_STATE_NO_SESSION: _ClassVar[ReadinessState]
    READINESS_STATE_PREBOOT: _ClassVar[ReadinessState]
    READINESS_STATE_PERMISSION_REQUIRED: _ClassVar[ReadinessState]
    READINESS_STATE_NO_DISPLAY: _ClassVar[ReadinessState]
    READINESS_STATE_READY: _ClassVar[ReadinessState]
    READINESS_STATE_LOCKED: _ClassVar[ReadinessState]
    READINESS_STATE_FAILED: _ClassVar[ReadinessState]

class InputOutcome(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    INPUT_OUTCOME_UNSPECIFIED: _ClassVar[InputOutcome]
    INPUT_OUTCOME_ACCEPTED: _ClassVar[InputOutcome]
    INPUT_OUTCOME_REJECTED: _ClassVar[InputOutcome]
    INPUT_OUTCOME_UNKNOWN: _ClassVar[InputOutcome]

class ClipboardDirection(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    CLIPBOARD_DIRECTION_UNSPECIFIED: _ClassVar[ClipboardDirection]
    CLIPBOARD_DIRECTION_TO_DESKTOP: _ClassVar[ClipboardDirection]
    CLIPBOARD_DIRECTION_FROM_DESKTOP: _ClassVar[ClipboardDirection]
SEMANTIC_MATCH_MODE_EXACT: SemanticMatchMode
SEMANTIC_MATCH_MODE_NORMALIZED: SemanticMatchMode
SEMANTIC_MATCH_MODE_FUZZY: SemanticMatchMode
DESKTOP_SIGNAL_KIND_UNSPECIFIED: DesktopSignalKind
DESKTOP_SIGNAL_KIND_OFFER: DesktopSignalKind
DESKTOP_SIGNAL_KIND_ANSWER: DesktopSignalKind
DESKTOP_SIGNAL_KIND_ICE: DesktopSignalKind
READINESS_STATE_UNSPECIFIED: ReadinessState
READINESS_STATE_OFFLINE: ReadinessState
READINESS_STATE_NO_SESSION: ReadinessState
READINESS_STATE_PREBOOT: ReadinessState
READINESS_STATE_PERMISSION_REQUIRED: ReadinessState
READINESS_STATE_NO_DISPLAY: ReadinessState
READINESS_STATE_READY: ReadinessState
READINESS_STATE_LOCKED: ReadinessState
READINESS_STATE_FAILED: ReadinessState
INPUT_OUTCOME_UNSPECIFIED: InputOutcome
INPUT_OUTCOME_ACCEPTED: InputOutcome
INPUT_OUTCOME_REJECTED: InputOutcome
INPUT_OUTCOME_UNKNOWN: InputOutcome
CLIPBOARD_DIRECTION_UNSPECIFIED: ClipboardDirection
CLIPBOARD_DIRECTION_TO_DESKTOP: ClipboardDirection
CLIPBOARD_DIRECTION_FROM_DESKTOP: ClipboardDirection

class OwnerDescribeRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class OwnerDescribeResponse(_message.Message):
    __slots__ = ("surface",)
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    surface: _surface_pb2.SurfaceDescriptor
    def __init__(self, surface: _Optional[_Union[_surface_pb2.SurfaceDescriptor, _Mapping]] = ...) -> None: ...

class OwnerOpenRequest(_message.Message):
    __slots__ = ("surface", "ttl_seconds", "control", "request_id")
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    TTL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    surface: _surface_pb2.SurfaceRef
    ttl_seconds: int
    control: bool
    request_id: str
    def __init__(self, surface: _Optional[_Union[_surface_pb2.SurfaceRef, _Mapping]] = ..., ttl_seconds: _Optional[int] = ..., control: _Optional[bool] = ..., request_id: _Optional[str] = ...) -> None: ...

class OwnerOpenResponse(_message.Message):
    __slots__ = ("session", "expires_at", "control")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    expires_at: _timestamp_pb2.Timestamp
    control: bool
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., control: _Optional[bool] = ...) -> None: ...

class OwnerObserveRequest(_message.Message):
    __slots__ = ("session", "process_id", "application_id", "application_revision")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    process_id: int
    application_id: str
    application_revision: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., process_id: _Optional[int] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ...) -> None: ...

class OwnerActRequest(_message.Message):
    __slots__ = ("session", "command_id", "geometry_revision", "action")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    command_id: str
    geometry_revision: str
    action: Action
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., command_id: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., action: _Optional[_Union[Action, _Mapping]] = ...) -> None: ...

class OwnerStopRequest(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ...) -> None: ...

class Lease(_message.Message):
    __slots__ = ("ref", "actor", "helper_id", "epoch", "expires_at", "control")
    REF_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    HELPER_ID_FIELD_NUMBER: _ClassVar[int]
    EPOCH_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    ref: _surface_pb2.SessionRef
    actor: str
    helper_id: str
    epoch: int
    expires_at: _timestamp_pb2.Timestamp
    control: bool
    def __init__(self, ref: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., actor: _Optional[str] = ..., helper_id: _Optional[str] = ..., epoch: _Optional[int] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., control: _Optional[bool] = ...) -> None: ...

class SelectFocusedInsertionRequest(_message.Message):
    __slots__ = ("lease",)
    LEASE_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ...) -> None: ...

class FocusedInsertionTarget(_message.Message):
    __slots__ = ("selection_id", "application", "field", "expires_at")
    SELECTION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    selection_id: str
    application: str
    field: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, selection_id: _Optional[str] = ..., application: _Optional[str] = ..., field: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class InsertFocusedTextRequest(_message.Message):
    __slots__ = ("lease", "selection_id", "text")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    SELECTION_ID_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    selection_id: str
    text: str
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., selection_id: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class InsertFocusedTextResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class UndoFocusedInsertionRequest(_message.Message):
    __slots__ = ("lease", "selection_id", "insertion_id")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    SELECTION_ID_FIELD_NUMBER: _ClassVar[int]
    INSERTION_ID_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    selection_id: str
    insertion_id: str
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., selection_id: _Optional[str] = ..., insertion_id: _Optional[str] = ...) -> None: ...

class UndoFocusedInsertionResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class OpenRequest(_message.Message):
    __slots__ = ("lease", "expected_epoch", "takeover")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_EPOCH_FIELD_NUMBER: _ClassVar[int]
    TAKEOVER_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    expected_epoch: int
    takeover: bool
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., expected_epoch: _Optional[int] = ..., takeover: _Optional[bool] = ...) -> None: ...

class OpenResponse(_message.Message):
    __slots__ = ("lease",)
    LEASE_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ...) -> None: ...

class PointerAction(_message.Message):
    __slots__ = ("kind", "display_id", "x", "y", "button")
    class Kind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        KIND_UNSPECIFIED: _ClassVar[PointerAction.Kind]
        KIND_MOVE: _ClassVar[PointerAction.Kind]
        KIND_DOWN: _ClassVar[PointerAction.Kind]
        KIND_UP: _ClassVar[PointerAction.Kind]
        KIND_CLICK: _ClassVar[PointerAction.Kind]
        KIND_RELATIVE_MOVE: _ClassVar[PointerAction.Kind]
        KIND_RELATIVE_DOWN: _ClassVar[PointerAction.Kind]
        KIND_RELATIVE_UP: _ClassVar[PointerAction.Kind]
    KIND_UNSPECIFIED: PointerAction.Kind
    KIND_MOVE: PointerAction.Kind
    KIND_DOWN: PointerAction.Kind
    KIND_UP: PointerAction.Kind
    KIND_CLICK: PointerAction.Kind
    KIND_RELATIVE_MOVE: PointerAction.Kind
    KIND_RELATIVE_DOWN: PointerAction.Kind
    KIND_RELATIVE_UP: PointerAction.Kind
    class Button(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        BUTTON_UNSPECIFIED: _ClassVar[PointerAction.Button]
        BUTTON_PRIMARY: _ClassVar[PointerAction.Button]
        BUTTON_SECONDARY: _ClassVar[PointerAction.Button]
        BUTTON_MIDDLE: _ClassVar[PointerAction.Button]
    BUTTON_UNSPECIFIED: PointerAction.Button
    BUTTON_PRIMARY: PointerAction.Button
    BUTTON_SECONDARY: PointerAction.Button
    BUTTON_MIDDLE: PointerAction.Button
    KIND_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    BUTTON_FIELD_NUMBER: _ClassVar[int]
    kind: PointerAction.Kind
    display_id: str
    x: float
    y: float
    button: PointerAction.Button
    def __init__(self, kind: _Optional[_Union[PointerAction.Kind, str]] = ..., display_id: _Optional[str] = ..., x: _Optional[float] = ..., y: _Optional[float] = ..., button: _Optional[_Union[PointerAction.Button, str]] = ...) -> None: ...

class KeyAction(_message.Message):
    __slots__ = ("kind", "key")
    class Kind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        KIND_UNSPECIFIED: _ClassVar[KeyAction.Kind]
        KIND_DOWN: _ClassVar[KeyAction.Kind]
        KIND_UP: _ClassVar[KeyAction.Kind]
        KIND_PRESS: _ClassVar[KeyAction.Kind]
    KIND_UNSPECIFIED: KeyAction.Kind
    KIND_DOWN: KeyAction.Kind
    KIND_UP: KeyAction.Kind
    KIND_PRESS: KeyAction.Kind
    KIND_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    kind: KeyAction.Kind
    key: str
    def __init__(self, kind: _Optional[_Union[KeyAction.Kind, str]] = ..., key: _Optional[str] = ...) -> None: ...

class TextAction(_message.Message):
    __slots__ = ("text", "element_id", "observation_revision", "position")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    text: str
    element_id: str
    observation_revision: str
    position: int
    def __init__(self, text: _Optional[str] = ..., element_id: _Optional[str] = ..., observation_revision: _Optional[str] = ..., position: _Optional[int] = ...) -> None: ...

class AssertTextAction(_message.Message):
    __slots__ = ("expected_text", "element_id", "observation_revision")
    EXPECTED_TEXT_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    expected_text: str
    element_id: str
    observation_revision: str
    def __init__(self, expected_text: _Optional[str] = ..., element_id: _Optional[str] = ..., observation_revision: _Optional[str] = ...) -> None: ...

class InvokeAction(_message.Message):
    __slots__ = ("element_id", "observation_revision", "action_name")
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTION_NAME_FIELD_NUMBER: _ClassVar[int]
    element_id: str
    observation_revision: str
    action_name: str
    def __init__(self, element_id: _Optional[str] = ..., observation_revision: _Optional[str] = ..., action_name: _Optional[str] = ...) -> None: ...

class SemanticElement(_message.Message):
    __slots__ = ("element_id", "name", "editable", "parent_id", "window_id", "role", "label", "states", "x", "y", "width", "height", "supported_actions", "bounds_known", "state_known", "fingerprint", "end_offset")
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    EDITABLE_FIELD_NUMBER: _ClassVar[int]
    PARENT_ID_FIELD_NUMBER: _ClassVar[int]
    WINDOW_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    STATES_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_ACTIONS_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_KNOWN_FIELD_NUMBER: _ClassVar[int]
    STATE_KNOWN_FIELD_NUMBER: _ClassVar[int]
    FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    END_OFFSET_FIELD_NUMBER: _ClassVar[int]
    element_id: str
    name: str
    editable: bool
    parent_id: str
    window_id: str
    role: int
    label: str
    states: _containers.RepeatedScalarFieldContainer[str]
    x: int
    y: int
    width: int
    height: int
    supported_actions: _containers.RepeatedScalarFieldContainer[str]
    bounds_known: bool
    state_known: bool
    fingerprint: str
    end_offset: int
    def __init__(self, element_id: _Optional[str] = ..., name: _Optional[str] = ..., editable: _Optional[bool] = ..., parent_id: _Optional[str] = ..., window_id: _Optional[str] = ..., role: _Optional[int] = ..., label: _Optional[str] = ..., states: _Optional[_Iterable[str]] = ..., x: _Optional[int] = ..., y: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., supported_actions: _Optional[_Iterable[str]] = ..., bounds_known: _Optional[bool] = ..., state_known: _Optional[bool] = ..., fingerprint: _Optional[str] = ..., end_offset: _Optional[int] = ...) -> None: ...

class SemanticObservation(_message.Message):
    __slots__ = ("revision", "expires_at", "process_id", "elements", "refresh_epoch")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ID_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    REFRESH_EPOCH_FIELD_NUMBER: _ClassVar[int]
    revision: str
    expires_at: _timestamp_pb2.Timestamp
    process_id: int
    elements: _containers.RepeatedCompositeFieldContainer[SemanticElement]
    refresh_epoch: int
    def __init__(self, revision: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., process_id: _Optional[int] = ..., elements: _Optional[_Iterable[_Union[SemanticElement, _Mapping]]] = ..., refresh_epoch: _Optional[int] = ...) -> None: ...

class WheelAction(_message.Message):
    __slots__ = ("display_id", "x", "y", "horizontal_ticks", "vertical_ticks")
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    HORIZONTAL_TICKS_FIELD_NUMBER: _ClassVar[int]
    VERTICAL_TICKS_FIELD_NUMBER: _ClassVar[int]
    display_id: str
    x: float
    y: float
    horizontal_ticks: int
    vertical_ticks: int
    def __init__(self, display_id: _Optional[str] = ..., x: _Optional[float] = ..., y: _Optional[float] = ..., horizontal_ticks: _Optional[int] = ..., vertical_ticks: _Optional[int] = ...) -> None: ...

class Action(_message.Message):
    __slots__ = ("pointer", "key", "text", "wheel", "assert_text", "invoke")
    POINTER_FIELD_NUMBER: _ClassVar[int]
    KEY_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    WHEEL_FIELD_NUMBER: _ClassVar[int]
    ASSERT_TEXT_FIELD_NUMBER: _ClassVar[int]
    INVOKE_FIELD_NUMBER: _ClassVar[int]
    pointer: PointerAction
    key: KeyAction
    text: TextAction
    wheel: WheelAction
    assert_text: AssertTextAction
    invoke: InvokeAction
    def __init__(self, pointer: _Optional[_Union[PointerAction, _Mapping]] = ..., key: _Optional[_Union[KeyAction, _Mapping]] = ..., text: _Optional[_Union[TextAction, _Mapping]] = ..., wheel: _Optional[_Union[WheelAction, _Mapping]] = ..., assert_text: _Optional[_Union[AssertTextAction, _Mapping]] = ..., invoke: _Optional[_Union[InvokeAction, _Mapping]] = ...) -> None: ...

class ActRequest(_message.Message):
    __slots__ = ("lease", "command_id", "geometry_revision", "action")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    command_id: str
    geometry_revision: str
    action: Action
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., command_id: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., action: _Optional[_Union[Action, _Mapping]] = ...) -> None: ...

class Receipt(_message.Message):
    __slots__ = ("command_id", "digest", "outcome")
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    command_id: str
    digest: str
    outcome: str
    def __init__(self, command_id: _Optional[str] = ..., digest: _Optional[str] = ..., outcome: _Optional[str] = ...) -> None: ...

class ActResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: Receipt
    def __init__(self, receipt: _Optional[_Union[Receipt, _Mapping]] = ...) -> None: ...

class StopRequest(_message.Message):
    __slots__ = ("lease",)
    LEASE_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ...) -> None: ...

class StopResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ObserveRequest(_message.Message):
    __slots__ = ("lease", "process_id", "application_id", "application_revision")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    process_id: int
    application_id: str
    application_revision: str
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., process_id: _Optional[int] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ...) -> None: ...

class ObserveResponse(_message.Message):
    __slots__ = ("png", "display_id", "geometry_revision", "captured_at", "width", "height", "semantic")
    PNG_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SEMANTIC_FIELD_NUMBER: _ClassVar[int]
    png: bytes
    display_id: str
    geometry_revision: str
    captured_at: _timestamp_pb2.Timestamp
    width: int
    height: int
    semantic: SemanticObservation
    def __init__(self, png: _Optional[bytes] = ..., display_id: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., semantic: _Optional[_Union[SemanticObservation, _Mapping]] = ...) -> None: ...

class Application(_message.Message):
    __slots__ = ("application_id", "name", "process_id", "focused", "minimized", "bounds", "data_dirs")
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PROCESS_ID_FIELD_NUMBER: _ClassVar[int]
    FOCUSED_FIELD_NUMBER: _ClassVar[int]
    MINIMIZED_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    DATA_DIRS_FIELD_NUMBER: _ClassVar[int]
    application_id: str
    name: str
    process_id: int
    focused: bool
    minimized: bool
    bounds: DesktopBounds
    data_dirs: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, application_id: _Optional[str] = ..., name: _Optional[str] = ..., process_id: _Optional[int] = ..., focused: _Optional[bool] = ..., minimized: _Optional[bool] = ..., bounds: _Optional[_Union[DesktopBounds, _Mapping]] = ..., data_dirs: _Optional[_Iterable[str]] = ...) -> None: ...

class ApplicationsRequest(_message.Message):
    __slots__ = ("lease",)
    LEASE_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ...) -> None: ...

class OwnerApplicationsRequest(_message.Message):
    __slots__ = ("session",)
    SESSION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ...) -> None: ...

class ApplicationsResponse(_message.Message):
    __slots__ = ("revision", "expires_at", "applications")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    APPLICATIONS_FIELD_NUMBER: _ClassVar[int]
    revision: str
    expires_at: _timestamp_pb2.Timestamp
    applications: _containers.RepeatedCompositeFieldContainer[Application]
    def __init__(self, revision: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., applications: _Optional[_Iterable[_Union[Application, _Mapping]]] = ...) -> None: ...

class AppDataRequest(_message.Message):
    __slots__ = ("lease", "application_id", "application_revision", "path", "limit")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    application_id: str
    application_revision: str
    path: str
    limit: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class OwnerAppDataRequest(_message.Message):
    __slots__ = ("session", "application_id", "application_revision", "path", "limit")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    application_id: str
    application_revision: str
    path: str
    limit: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class AppDataEntry(_message.Message):
    __slots__ = ("name", "path", "directory", "size_bytes", "sqlite", "modified_at")
    NAME_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    DIRECTORY_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    SQLITE_FIELD_NUMBER: _ClassVar[int]
    MODIFIED_AT_FIELD_NUMBER: _ClassVar[int]
    name: str
    path: str
    directory: bool
    size_bytes: int
    sqlite: bool
    modified_at: _timestamp_pb2.Timestamp
    def __init__(self, name: _Optional[str] = ..., path: _Optional[str] = ..., directory: _Optional[bool] = ..., size_bytes: _Optional[int] = ..., sqlite: _Optional[bool] = ..., modified_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class AppDataResponse(_message.Message):
    __slots__ = ("entries", "truncated")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[AppDataEntry]
    truncated: bool
    def __init__(self, entries: _Optional[_Iterable[_Union[AppDataEntry, _Mapping]]] = ..., truncated: _Optional[bool] = ...) -> None: ...

class AppDataReadRequest(_message.Message):
    __slots__ = ("lease", "application_id", "application_revision", "path", "max_bytes")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    application_id: str
    application_revision: str
    path: str
    max_bytes: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class OwnerAppDataReadRequest(_message.Message):
    __slots__ = ("session", "application_id", "application_revision", "path", "max_bytes")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    application_id: str
    application_revision: str
    path: str
    max_bytes: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class AppDataReadResponse(_message.Message):
    __slots__ = ("data", "path", "size_bytes", "truncated")
    DATA_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    data: bytes
    path: str
    size_bytes: int
    truncated: bool
    def __init__(self, data: _Optional[bytes] = ..., path: _Optional[str] = ..., size_bytes: _Optional[int] = ..., truncated: _Optional[bool] = ...) -> None: ...

class AppDataQueryRequest(_message.Message):
    __slots__ = ("lease", "application_id", "application_revision", "path", "query", "max_rows", "max_bytes")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    MAX_ROWS_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    application_id: str
    application_revision: str
    path: str
    query: str
    max_rows: int
    max_bytes: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., query: _Optional[str] = ..., max_rows: _Optional[int] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class OwnerAppDataQueryRequest(_message.Message):
    __slots__ = ("session", "application_id", "application_revision", "path", "query", "max_rows", "max_bytes")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    MAX_ROWS_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    application_id: str
    application_revision: str
    path: str
    query: str
    max_rows: int
    max_bytes: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., query: _Optional[str] = ..., max_rows: _Optional[int] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class AppDataQueryRow(_message.Message):
    __slots__ = ("values",)
    VALUES_FIELD_NUMBER: _ClassVar[int]
    values: _containers.RepeatedCompositeFieldContainer[_struct_pb2.Value]
    def __init__(self, values: _Optional[_Iterable[_Union[_struct_pb2.Value, _Mapping]]] = ...) -> None: ...

class AppDataQueryResponse(_message.Message):
    __slots__ = ("path", "columns", "rows", "truncated", "query_authority")
    PATH_FIELD_NUMBER: _ClassVar[int]
    COLUMNS_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    QUERY_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    path: str
    columns: _containers.RepeatedScalarFieldContainer[str]
    rows: _containers.RepeatedCompositeFieldContainer[AppDataQueryRow]
    truncated: bool
    query_authority: str
    def __init__(self, path: _Optional[str] = ..., columns: _Optional[_Iterable[str]] = ..., rows: _Optional[_Iterable[_Union[AppDataQueryRow, _Mapping]]] = ..., truncated: _Optional[bool] = ..., query_authority: _Optional[str] = ...) -> None: ...

class AppDataWriteRequest(_message.Message):
    __slots__ = ("lease", "application_id", "application_revision", "path", "statement", "statements", "expected_changes", "confirmed", "max_snapshot_bytes")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    STATEMENTS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CHANGES_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    MAX_SNAPSHOT_BYTES_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    application_id: str
    application_revision: str
    path: str
    statement: str
    statements: _containers.RepeatedScalarFieldContainer[str]
    expected_changes: int
    confirmed: bool
    max_snapshot_bytes: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., statement: _Optional[str] = ..., statements: _Optional[_Iterable[str]] = ..., expected_changes: _Optional[int] = ..., confirmed: _Optional[bool] = ..., max_snapshot_bytes: _Optional[int] = ...) -> None: ...

class OwnerAppDataWriteRequest(_message.Message):
    __slots__ = ("session", "application_id", "application_revision", "path", "statement", "statements", "expected_changes", "confirmed", "max_snapshot_bytes")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    STATEMENT_FIELD_NUMBER: _ClassVar[int]
    STATEMENTS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CHANGES_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    MAX_SNAPSHOT_BYTES_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    application_id: str
    application_revision: str
    path: str
    statement: str
    statements: _containers.RepeatedScalarFieldContainer[str]
    expected_changes: int
    confirmed: bool
    max_snapshot_bytes: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., statement: _Optional[str] = ..., statements: _Optional[_Iterable[str]] = ..., expected_changes: _Optional[int] = ..., confirmed: _Optional[bool] = ..., max_snapshot_bytes: _Optional[int] = ...) -> None: ...

class AppDataWriteResponse(_message.Message):
    __slots__ = ("path", "backup_path", "rows_affected", "bytes_written", "snapshot_bytes", "verified", "receipt", "backup_bytes", "snapshot_limit_bytes", "snapshot_sha256", "backup_sha256", "written_sha256", "snapshot_chunks", "write_authority")
    PATH_FIELD_NUMBER: _ClassVar[int]
    BACKUP_PATH_FIELD_NUMBER: _ClassVar[int]
    ROWS_AFFECTED_FIELD_NUMBER: _ClassVar[int]
    BYTES_WRITTEN_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_BYTES_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    BACKUP_BYTES_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_LIMIT_BYTES_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_SHA256_FIELD_NUMBER: _ClassVar[int]
    BACKUP_SHA256_FIELD_NUMBER: _ClassVar[int]
    WRITTEN_SHA256_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_CHUNKS_FIELD_NUMBER: _ClassVar[int]
    WRITE_AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    path: str
    backup_path: str
    rows_affected: int
    bytes_written: int
    snapshot_bytes: int
    verified: bool
    receipt: Receipt
    backup_bytes: int
    snapshot_limit_bytes: int
    snapshot_sha256: str
    backup_sha256: str
    written_sha256: str
    snapshot_chunks: int
    write_authority: str
    def __init__(self, path: _Optional[str] = ..., backup_path: _Optional[str] = ..., rows_affected: _Optional[int] = ..., bytes_written: _Optional[int] = ..., snapshot_bytes: _Optional[int] = ..., verified: _Optional[bool] = ..., receipt: _Optional[_Union[Receipt, _Mapping]] = ..., backup_bytes: _Optional[int] = ..., snapshot_limit_bytes: _Optional[int] = ..., snapshot_sha256: _Optional[str] = ..., backup_sha256: _Optional[str] = ..., written_sha256: _Optional[str] = ..., snapshot_chunks: _Optional[int] = ..., write_authority: _Optional[str] = ...) -> None: ...

class AppDataWriteProgress(_message.Message):
    __slots__ = ("stage", "bytes_done", "bytes_total", "chunks_done", "detail")
    STAGE_FIELD_NUMBER: _ClassVar[int]
    BYTES_DONE_FIELD_NUMBER: _ClassVar[int]
    BYTES_TOTAL_FIELD_NUMBER: _ClassVar[int]
    CHUNKS_DONE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    stage: str
    bytes_done: int
    bytes_total: int
    chunks_done: int
    detail: str
    def __init__(self, stage: _Optional[str] = ..., bytes_done: _Optional[int] = ..., bytes_total: _Optional[int] = ..., chunks_done: _Optional[int] = ..., detail: _Optional[str] = ...) -> None: ...

class AppDataWriteEvent(_message.Message):
    __slots__ = ("progress", "result")
    PROGRESS_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    progress: AppDataWriteProgress
    result: AppDataWriteResponse
    def __init__(self, progress: _Optional[_Union[AppDataWriteProgress, _Mapping]] = ..., result: _Optional[_Union[AppDataWriteResponse, _Mapping]] = ...) -> None: ...

class AppDataExportRequest(_message.Message):
    __slots__ = ("lease", "application_id", "application_revision", "path", "offset", "max_bytes")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    application_id: str
    application_revision: str
    path: str
    offset: int
    max_bytes: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., offset: _Optional[int] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class OwnerAppDataExportRequest(_message.Message):
    __slots__ = ("session", "application_id", "application_revision", "path", "offset", "max_bytes")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    MAX_BYTES_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    application_id: str
    application_revision: str
    path: str
    offset: int
    max_bytes: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., path: _Optional[str] = ..., offset: _Optional[int] = ..., max_bytes: _Optional[int] = ...) -> None: ...

class AppDataExportResponse(_message.Message):
    __slots__ = ("path", "offset", "next_offset", "size_bytes", "data", "eof", "sha256")
    PATH_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    EOF_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    path: str
    offset: int
    next_offset: int
    size_bytes: int
    data: bytes
    eof: bool
    sha256: str
    def __init__(self, path: _Optional[str] = ..., offset: _Optional[int] = ..., next_offset: _Optional[int] = ..., size_bytes: _Optional[int] = ..., data: _Optional[bytes] = ..., eof: _Optional[bool] = ..., sha256: _Optional[str] = ...) -> None: ...

class SemanticSelector(_message.Message):
    __slots__ = ("observation_revision", "window_id", "name", "editable_only", "match_mode", "role", "refresh_epoch", "allow_hidden", "allow_disabled", "allow_offscreen")
    OBSERVATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    WINDOW_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    EDITABLE_ONLY_FIELD_NUMBER: _ClassVar[int]
    MATCH_MODE_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    REFRESH_EPOCH_FIELD_NUMBER: _ClassVar[int]
    ALLOW_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    ALLOW_DISABLED_FIELD_NUMBER: _ClassVar[int]
    ALLOW_OFFSCREEN_FIELD_NUMBER: _ClassVar[int]
    observation_revision: str
    window_id: str
    name: str
    editable_only: bool
    match_mode: SemanticMatchMode
    role: int
    refresh_epoch: int
    allow_hidden: bool
    allow_disabled: bool
    allow_offscreen: bool
    def __init__(self, observation_revision: _Optional[str] = ..., window_id: _Optional[str] = ..., name: _Optional[str] = ..., editable_only: _Optional[bool] = ..., match_mode: _Optional[_Union[SemanticMatchMode, str]] = ..., role: _Optional[int] = ..., refresh_epoch: _Optional[int] = ..., allow_hidden: _Optional[bool] = ..., allow_disabled: _Optional[bool] = ..., allow_offscreen: _Optional[bool] = ...) -> None: ...

class ResolveRequest(_message.Message):
    __slots__ = ("lease", "selector")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    selector: SemanticSelector
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., selector: _Optional[_Union[SemanticSelector, _Mapping]] = ...) -> None: ...

class OwnerResolveRequest(_message.Message):
    __slots__ = ("session", "selector")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    selector: SemanticSelector
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., selector: _Optional[_Union[SemanticSelector, _Mapping]] = ...) -> None: ...

class ResolveResponse(_message.Message):
    __slots__ = ("disposition", "observation_revision", "geometry_revision", "expires_at", "element_ids")
    class Disposition(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
        __slots__ = ()
        DISPOSITION_UNSPECIFIED: _ClassVar[ResolveResponse.Disposition]
        DISPOSITION_ABSENT: _ClassVar[ResolveResponse.Disposition]
        DISPOSITION_UNIQUE: _ClassVar[ResolveResponse.Disposition]
        DISPOSITION_AMBIGUOUS: _ClassVar[ResolveResponse.Disposition]
    DISPOSITION_UNSPECIFIED: ResolveResponse.Disposition
    DISPOSITION_ABSENT: ResolveResponse.Disposition
    DISPOSITION_UNIQUE: ResolveResponse.Disposition
    DISPOSITION_AMBIGUOUS: ResolveResponse.Disposition
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_IDS_FIELD_NUMBER: _ClassVar[int]
    disposition: ResolveResponse.Disposition
    observation_revision: str
    geometry_revision: str
    expires_at: _timestamp_pb2.Timestamp
    element_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, disposition: _Optional[_Union[ResolveResponse.Disposition, str]] = ..., observation_revision: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., element_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ClaimFlowRequest(_message.Message):
    __slots__ = ("lease", "run_id", "digest", "steps")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    run_id: str
    digest: str
    steps: int
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., run_id: _Optional[str] = ..., digest: _Optional[str] = ..., steps: _Optional[int] = ...) -> None: ...

class ClaimFlowResponse(_message.Message):
    __slots__ = ("record", "fresh")
    RECORD_FIELD_NUMBER: _ClassVar[int]
    FRESH_FIELD_NUMBER: _ClassVar[int]
    record: FlowRecord
    fresh: bool
    def __init__(self, record: _Optional[_Union[FlowRecord, _Mapping]] = ..., fresh: _Optional[bool] = ...) -> None: ...

class FinishFlowRequest(_message.Message):
    __slots__ = ("lease", "run_id", "digest", "disposition")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    run_id: str
    digest: str
    disposition: str
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., run_id: _Optional[str] = ..., digest: _Optional[str] = ..., disposition: _Optional[str] = ...) -> None: ...

class FlowRecord(_message.Message):
    __slots__ = ("run_id", "digest", "steps", "disposition", "confirmed", "claimed_at", "finished_at")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    CLAIMED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    digest: str
    steps: int
    disposition: str
    confirmed: int
    claimed_at: _timestamp_pb2.Timestamp
    finished_at: _timestamp_pb2.Timestamp
    def __init__(self, run_id: _Optional[str] = ..., digest: _Optional[str] = ..., steps: _Optional[int] = ..., disposition: _Optional[str] = ..., confirmed: _Optional[int] = ..., claimed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., finished_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class OwnerRunFlowRequest(_message.Message):
    __slots__ = ("session", "run_id", "application_id", "application_revision", "flow")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    FLOW_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    run_id: str
    application_id: str
    application_revision: str
    flow: _flow_pb2.Flow
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., run_id: _Optional[str] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ..., flow: _Optional[_Union[_flow_pb2.Flow, _Mapping]] = ...) -> None: ...

class OwnerPromoteFlowRequest(_message.Message):
    __slots__ = ("session", "source_session", "source_run_id", "context_key", "id", "expected_version")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_SESSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    source_session: _surface_pb2.SessionRef
    source_run_id: str
    context_key: str
    id: str
    expected_version: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., source_session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., source_run_id: _Optional[str] = ..., context_key: _Optional[str] = ..., id: _Optional[str] = ..., expected_version: _Optional[int] = ...) -> None: ...

class OwnerGetSavedFlowRequest(_message.Message):
    __slots__ = ("session", "id", "version", "context_key")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    id: str
    version: int
    context_key: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., id: _Optional[str] = ..., version: _Optional[int] = ..., context_key: _Optional[str] = ...) -> None: ...

class OwnerRunSavedFlowRequest(_message.Message):
    __slots__ = ("session", "id", "version", "context_key", "run_id", "application_id", "application_revision")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_ID_FIELD_NUMBER: _ClassVar[int]
    APPLICATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    id: str
    version: int
    context_key: str
    run_id: str
    application_id: str
    application_revision: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., id: _Optional[str] = ..., version: _Optional[int] = ..., context_key: _Optional[str] = ..., run_id: _Optional[str] = ..., application_id: _Optional[str] = ..., application_revision: _Optional[str] = ...) -> None: ...

class SavedDesktopFlow(_message.Message):
    __slots__ = ("id", "version", "context_key", "flow", "source_run_id", "source_digest", "created_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_KEY_FIELD_NUMBER: _ClassVar[int]
    FLOW_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    version: int
    context_key: str
    flow: _flow_pb2.Flow
    source_run_id: str
    source_digest: str
    created_at: str
    def __init__(self, id: _Optional[str] = ..., version: _Optional[int] = ..., context_key: _Optional[str] = ..., flow: _Optional[_Union[_flow_pb2.Flow, _Mapping]] = ..., source_run_id: _Optional[str] = ..., source_digest: _Optional[str] = ..., created_at: _Optional[str] = ...) -> None: ...

class CleanupResponse(_message.Message):
    __slots__ = ("lease", "released", "observed_at")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    RELEASED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    released: bool
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., released: _Optional[bool] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class OwnerCleanupResponse(_message.Message):
    __slots__ = ("session", "released", "observed_at")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    RELEASED_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    released: bool
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., released: _Optional[bool] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class OwnerListAdmissionsRequest(_message.Message):
    __slots__ = ("page_token", "page_size")
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    page_token: str
    page_size: int
    def __init__(self, page_token: _Optional[str] = ..., page_size: _Optional[int] = ...) -> None: ...

class OwnerAdmission(_message.Message):
    __slots__ = ("session", "expires_at", "control")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    expires_at: _timestamp_pb2.Timestamp
    control: bool
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., control: _Optional[bool] = ...) -> None: ...

class OwnerListAdmissionsResponse(_message.Message):
    __slots__ = ("admissions", "next_page_token")
    ADMISSIONS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    admissions: _containers.RepeatedCompositeFieldContainer[OwnerAdmission]
    next_page_token: str
    def __init__(self, admissions: _Optional[_Iterable[_Union[OwnerAdmission, _Mapping]]] = ..., next_page_token: _Optional[str] = ...) -> None: ...

class OwnerOpenDisposition(_message.Message):
    __slots__ = ("request_id", "state", "session", "expires_at", "control")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    SESSION_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    state: str
    session: _surface_pb2.SessionRef
    expires_at: _timestamp_pb2.Timestamp
    control: bool
    def __init__(self, request_id: _Optional[str] = ..., state: _Optional[str] = ..., session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., control: _Optional[bool] = ...) -> None: ...

class DesktopBounds(_message.Message):
    __slots__ = ("x", "y", "width", "height")
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    x: int
    y: int
    width: int
    height: int
    def __init__(self, x: _Optional[int] = ..., y: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ...) -> None: ...

class ActivationImage(_message.Message):
    __slots__ = ("reference", "png")
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    PNG_FIELD_NUMBER: _ClassVar[int]
    reference: ActivationReference
    png: bytes
    def __init__(self, reference: _Optional[_Union[ActivationReference, _Mapping]] = ..., png: _Optional[bytes] = ...) -> None: ...

class ActivationReference(_message.Message):
    __slots__ = ("has_image", "source_bounds", "context_id", "display_id", "geometry_revision", "pointer_x", "pointer_y", "captured_at", "expires_at")
    HAS_IMAGE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_BOUNDS_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    POINTER_X_FIELD_NUMBER: _ClassVar[int]
    POINTER_Y_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    has_image: bool
    source_bounds: DesktopBounds
    context_id: str
    display_id: str
    geometry_revision: str
    pointer_x: int
    pointer_y: int
    captured_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, has_image: _Optional[bool] = ..., source_bounds: _Optional[_Union[DesktopBounds, _Mapping]] = ..., context_id: _Optional[str] = ..., display_id: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., pointer_x: _Optional[int] = ..., pointer_y: _Optional[int] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ReadActivationRequest(_message.Message):
    __slots__ = ("lease", "context_id")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_ID_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    context_id: str
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., context_id: _Optional[str] = ...) -> None: ...

class OwnerReadActivationRequest(_message.Message):
    __slots__ = ("session", "context_id")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_ID_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    context_id: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., context_id: _Optional[str] = ...) -> None: ...

class CompanionActivationRequest(_message.Message):
    __slots__ = ("lease", "companion_window", "companion_pid", "include_image")
    LEASE_FIELD_NUMBER: _ClassVar[int]
    COMPANION_WINDOW_FIELD_NUMBER: _ClassVar[int]
    COMPANION_PID_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_IMAGE_FIELD_NUMBER: _ClassVar[int]
    lease: Lease
    companion_window: int
    companion_pid: int
    include_image: bool
    def __init__(self, lease: _Optional[_Union[Lease, _Mapping]] = ..., companion_window: _Optional[int] = ..., companion_pid: _Optional[int] = ..., include_image: _Optional[bool] = ...) -> None: ...

class OwnerCompanionActivationRequest(_message.Message):
    __slots__ = ("session", "companion_window", "include_image")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    COMPANION_WINDOW_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_IMAGE_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    companion_window: int
    include_image: bool
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., companion_window: _Optional[int] = ..., include_image: _Optional[bool] = ...) -> None: ...

class ReadFrameRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ...) -> None: ...

class ReadFrameResponse(_message.Message):
    __slots__ = ("jpeg", "captured_at")
    JPEG_FIELD_NUMBER: _ClassVar[int]
    CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    jpeg: bytes
    captured_at: _timestamp_pb2.Timestamp
    def __init__(self, jpeg: _Optional[bytes] = ..., captured_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class DesktopSignalRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch", "kind", "generation", "payload", "ice_servers")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    ICE_SERVERS_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    kind: DesktopSignalKind
    generation: str
    payload: bytes
    ice_servers: _containers.RepeatedCompositeFieldContainer[IceServer]
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., kind: _Optional[_Union[DesktopSignalKind, str]] = ..., generation: _Optional[str] = ..., payload: _Optional[bytes] = ..., ice_servers: _Optional[_Iterable[_Union[IceServer, _Mapping]]] = ...) -> None: ...

class IceServer(_message.Message):
    __slots__ = ("url", "username", "credential")
    URL_FIELD_NUMBER: _ClassVar[int]
    USERNAME_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_FIELD_NUMBER: _ClassVar[int]
    url: str
    username: str
    credential: str
    def __init__(self, url: _Optional[str] = ..., username: _Optional[str] = ..., credential: _Optional[str] = ...) -> None: ...

class DesktopSignalResponse(_message.Message):
    __slots__ = ("accepted", "kind", "generation", "payload", "reason_code", "transport_stats")
    ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_STATS_FIELD_NUMBER: _ClassVar[int]
    accepted: bool
    kind: DesktopSignalKind
    generation: str
    payload: bytes
    reason_code: str
    transport_stats: DesktopTransportStats
    def __init__(self, accepted: _Optional[bool] = ..., kind: _Optional[_Union[DesktopSignalKind, str]] = ..., generation: _Optional[str] = ..., payload: _Optional[bytes] = ..., reason_code: _Optional[str] = ..., transport_stats: _Optional[_Union[DesktopTransportStats, _Mapping]] = ...) -> None: ...

class DesktopTransportStats(_message.Message):
    __slots__ = ("frames_sent", "bytes_sent", "frames_dropped", "control_messages_sent", "data_messages_sent", "control_messages_rejected", "data_messages_rejected")
    FRAMES_SENT_FIELD_NUMBER: _ClassVar[int]
    BYTES_SENT_FIELD_NUMBER: _ClassVar[int]
    FRAMES_DROPPED_FIELD_NUMBER: _ClassVar[int]
    CONTROL_MESSAGES_SENT_FIELD_NUMBER: _ClassVar[int]
    DATA_MESSAGES_SENT_FIELD_NUMBER: _ClassVar[int]
    CONTROL_MESSAGES_REJECTED_FIELD_NUMBER: _ClassVar[int]
    DATA_MESSAGES_REJECTED_FIELD_NUMBER: _ClassVar[int]
    frames_sent: int
    bytes_sent: int
    frames_dropped: int
    control_messages_sent: int
    data_messages_sent: int
    control_messages_rejected: int
    data_messages_rejected: int
    def __init__(self, frames_sent: _Optional[int] = ..., bytes_sent: _Optional[int] = ..., frames_dropped: _Optional[int] = ..., control_messages_sent: _Optional[int] = ..., data_messages_sent: _Optional[int] = ..., control_messages_rejected: _Optional[int] = ..., data_messages_rejected: _Optional[int] = ...) -> None: ...

class Display(_message.Message):
    __slots__ = ("id", "name", "width", "height", "scale", "selected")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    SCALE_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    width: int
    height: int
    scale: float
    selected: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., scale: _Optional[float] = ..., selected: _Optional[bool] = ...) -> None: ...

class DesktopReadiness(_message.Message):
    __slots__ = ("state", "reason_code", "recovery", "active_user", "session_type", "displays", "selected_display_id", "capture_allowed", "input_allowed", "clipboard_allowed", "companion_version", "evidence_id", "observed_at", "expires_at", "geometry_revision", "https_frames_allowed", "preview_privacy_allowed", "preview_paused", "relative_pointer_allowed")
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_USER_FIELD_NUMBER: _ClassVar[int]
    SESSION_TYPE_FIELD_NUMBER: _ClassVar[int]
    DISPLAYS_FIELD_NUMBER: _ClassVar[int]
    SELECTED_DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    CAPTURE_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    INPUT_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    CLIPBOARD_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    COMPANION_VERSION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    HTTPS_FRAMES_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_PRIVACY_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_PAUSED_FIELD_NUMBER: _ClassVar[int]
    RELATIVE_POINTER_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    state: ReadinessState
    reason_code: str
    recovery: str
    active_user: str
    session_type: str
    displays: _containers.RepeatedCompositeFieldContainer[Display]
    selected_display_id: str
    capture_allowed: bool
    input_allowed: bool
    clipboard_allowed: bool
    companion_version: str
    evidence_id: str
    observed_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    geometry_revision: str
    https_frames_allowed: bool
    preview_privacy_allowed: bool
    preview_paused: bool
    relative_pointer_allowed: bool
    def __init__(self, state: _Optional[_Union[ReadinessState, str]] = ..., reason_code: _Optional[str] = ..., recovery: _Optional[str] = ..., active_user: _Optional[str] = ..., session_type: _Optional[str] = ..., displays: _Optional[_Iterable[_Union[Display, _Mapping]]] = ..., selected_display_id: _Optional[str] = ..., capture_allowed: _Optional[bool] = ..., input_allowed: _Optional[bool] = ..., clipboard_allowed: _Optional[bool] = ..., companion_version: _Optional[str] = ..., evidence_id: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., geometry_revision: _Optional[str] = ..., https_frames_allowed: _Optional[bool] = ..., preview_privacy_allowed: _Optional[bool] = ..., preview_paused: _Optional[bool] = ..., relative_pointer_allowed: _Optional[bool] = ...) -> None: ...

class GetReadinessRequest(_message.Message):
    __slots__ = ("surface", "display_id")
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    surface: _surface_pb2.SurfaceRef
    display_id: str
    def __init__(self, surface: _Optional[_Union[_surface_pb2.SurfaceRef, _Mapping]] = ..., display_id: _Optional[str] = ...) -> None: ...

class DesktopSession(_message.Message):
    __slots__ = ("ref", "channel_id", "lease_id", "lease_epoch", "selected_display_id", "codec", "connection_state", "viewer_count", "controller", "expires_at", "geometry_revision", "transport_stats", "preview_paused")
    REF_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    SELECTED_DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    CODEC_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_STATE_FIELD_NUMBER: _ClassVar[int]
    VIEWER_COUNT_FIELD_NUMBER: _ClassVar[int]
    CONTROLLER_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    TRANSPORT_STATS_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_PAUSED_FIELD_NUMBER: _ClassVar[int]
    ref: _surface_pb2.SessionRef
    channel_id: str
    lease_id: str
    lease_epoch: int
    selected_display_id: str
    codec: str
    connection_state: str
    viewer_count: int
    controller: bool
    expires_at: _timestamp_pb2.Timestamp
    geometry_revision: str
    transport_stats: DesktopTransportStats
    preview_paused: bool
    def __init__(self, ref: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., channel_id: _Optional[str] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., selected_display_id: _Optional[str] = ..., codec: _Optional[str] = ..., connection_state: _Optional[str] = ..., viewer_count: _Optional[int] = ..., controller: _Optional[bool] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., geometry_revision: _Optional[str] = ..., transport_stats: _Optional[_Union[DesktopTransportStats, _Mapping]] = ..., preview_paused: _Optional[bool] = ...) -> None: ...

class OpenSessionRequest(_message.Message):
    __slots__ = ("surface", "display_id", "ttl_seconds", "control", "clipboard", "request_id")
    SURFACE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    TTL_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CONTROL_FIELD_NUMBER: _ClassVar[int]
    CLIPBOARD_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    surface: _surface_pb2.SurfaceRef
    display_id: str
    ttl_seconds: int
    control: bool
    clipboard: bool
    request_id: str
    def __init__(self, surface: _Optional[_Union[_surface_pb2.SurfaceRef, _Mapping]] = ..., display_id: _Optional[str] = ..., ttl_seconds: _Optional[int] = ..., control: _Optional[bool] = ..., clipboard: _Optional[bool] = ..., request_id: _Optional[str] = ...) -> None: ...

class AttachViewerRequest(_message.Message):
    __slots__ = ("session", "request_id")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    request_id: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., request_id: _Optional[str] = ...) -> None: ...

class TakeControlRequest(_message.Message):
    __slots__ = ("session", "takeover")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    TAKEOVER_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    takeover: bool
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., takeover: _Optional[bool] = ...) -> None: ...

class ReleaseControlRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ...) -> None: ...

class InputRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch", "command_id", "display_id", "geometry_revision", "action")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_ID_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    command_id: str
    display_id: str
    geometry_revision: str
    action: Action
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., command_id: _Optional[str] = ..., display_id: _Optional[str] = ..., geometry_revision: _Optional[str] = ..., action: _Optional[_Union[Action, _Mapping]] = ...) -> None: ...

class InputReceipt(_message.Message):
    __slots__ = ("command_id", "outcome", "reason_code", "observed_at")
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    command_id: str
    outcome: InputOutcome
    reason_code: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, command_id: _Optional[str] = ..., outcome: _Optional[_Union[InputOutcome, str]] = ..., reason_code: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ClipboardRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch", "direction", "text", "command_id")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    direction: ClipboardDirection
    text: str
    command_id: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., direction: _Optional[_Union[ClipboardDirection, str]] = ..., text: _Optional[str] = ..., command_id: _Optional[str] = ...) -> None: ...

class ClipboardReceipt(_message.Message):
    __slots__ = ("command_id", "outcome", "text_length", "reason_code", "observed_at", "text")
    COMMAND_ID_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    TEXT_LENGTH_FIELD_NUMBER: _ClassVar[int]
    REASON_CODE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    command_id: str
    outcome: InputOutcome
    text_length: int
    reason_code: str
    observed_at: _timestamp_pb2.Timestamp
    text: str
    def __init__(self, command_id: _Optional[str] = ..., outcome: _Optional[_Union[InputOutcome, str]] = ..., text_length: _Optional[int] = ..., reason_code: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., text: _Optional[str] = ...) -> None: ...

class CloseSessionRequest(_message.Message):
    __slots__ = ("session", "reason")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    reason: str
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., reason: _Optional[str] = ...) -> None: ...

class RevokeSessionRequest(_message.Message):
    __slots__ = ("session", "reason", "lease_id", "lease_epoch")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    reason: str
    lease_id: str
    lease_epoch: int
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., reason: _Optional[str] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ...) -> None: ...

class CloseSessionResponse(_message.Message):
    __slots__ = ("closed",)
    CLOSED_FIELD_NUMBER: _ClassVar[int]
    closed: bool
    def __init__(self, closed: _Optional[bool] = ...) -> None: ...

class SetPreviewPrivacyRequest(_message.Message):
    __slots__ = ("session", "lease_id", "lease_epoch", "paused")
    SESSION_FIELD_NUMBER: _ClassVar[int]
    LEASE_ID_FIELD_NUMBER: _ClassVar[int]
    LEASE_EPOCH_FIELD_NUMBER: _ClassVar[int]
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    session: _surface_pb2.SessionRef
    lease_id: str
    lease_epoch: int
    paused: bool
    def __init__(self, session: _Optional[_Union[_surface_pb2.SessionRef, _Mapping]] = ..., lease_id: _Optional[str] = ..., lease_epoch: _Optional[int] = ..., paused: _Optional[bool] = ...) -> None: ...

class SetPreviewPrivacyResponse(_message.Message):
    __slots__ = ("paused",)
    PAUSED_FIELD_NUMBER: _ClassVar[int]
    paused: bool
    def __init__(self, paused: _Optional[bool] = ...) -> None: ...
