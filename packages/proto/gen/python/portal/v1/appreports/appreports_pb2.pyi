import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class LogEntry(_message.Message):
    __slots__ = ("level", "message", "timestamp")
    LEVEL_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    level: str
    message: str
    timestamp: str
    def __init__(self, level: _Optional[str] = ..., message: _Optional[str] = ..., timestamp: _Optional[str] = ...) -> None: ...

class SelectedElement(_message.Message):
    __slots__ = ("selector", "tag", "text", "width", "height", "font_family", "font_size", "font_weight", "color", "background_color")
    SELECTOR_FIELD_NUMBER: _ClassVar[int]
    TAG_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    FONT_FAMILY_FIELD_NUMBER: _ClassVar[int]
    FONT_SIZE_FIELD_NUMBER: _ClassVar[int]
    FONT_WEIGHT_FIELD_NUMBER: _ClassVar[int]
    COLOR_FIELD_NUMBER: _ClassVar[int]
    BACKGROUND_COLOR_FIELD_NUMBER: _ClassVar[int]
    selector: str
    tag: str
    text: str
    width: int
    height: int
    font_family: str
    font_size: str
    font_weight: str
    color: str
    background_color: str
    def __init__(self, selector: _Optional[str] = ..., tag: _Optional[str] = ..., text: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., font_family: _Optional[str] = ..., font_size: _Optional[str] = ..., font_weight: _Optional[str] = ..., color: _Optional[str] = ..., background_color: _Optional[str] = ...) -> None: ...

class SubmitRequest(_message.Message):
    __slots__ = ("report_id", "scenario", "owner_url", "instance_variant", "severity", "title", "description", "screenshot_png", "logs", "selected_element")
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OWNER_URL_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_VARIANT_FIELD_NUMBER: _ClassVar[int]
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_PNG_FIELD_NUMBER: _ClassVar[int]
    LOGS_FIELD_NUMBER: _ClassVar[int]
    SELECTED_ELEMENT_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    scenario: str
    owner_url: str
    instance_variant: str
    severity: str
    title: str
    description: str
    screenshot_png: bytes
    logs: _containers.RepeatedCompositeFieldContainer[LogEntry]
    selected_element: SelectedElement
    def __init__(self, report_id: _Optional[str] = ..., scenario: _Optional[str] = ..., owner_url: _Optional[str] = ..., instance_variant: _Optional[str] = ..., severity: _Optional[str] = ..., title: _Optional[str] = ..., description: _Optional[str] = ..., screenshot_png: _Optional[bytes] = ..., logs: _Optional[_Iterable[_Union[LogEntry, _Mapping]]] = ..., selected_element: _Optional[_Union[SelectedElement, _Mapping]] = ...) -> None: ...

class GetRequest(_message.Message):
    __slots__ = ("report_id",)
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    def __init__(self, report_id: _Optional[str] = ...) -> None: ...

class ReconcileRequest(_message.Message):
    __slots__ = ("report_id",)
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    def __init__(self, report_id: _Optional[str] = ...) -> None: ...

class ReportReceipt(_message.Message):
    __slots__ = ("report_id", "notification_id", "status", "scenario", "instance_variant", "screenshot_url", "observed_at")
    REPORT_ID_FIELD_NUMBER: _ClassVar[int]
    NOTIFICATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_VARIANT_FIELD_NUMBER: _ClassVar[int]
    SCREENSHOT_URL_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    report_id: str
    notification_id: str
    status: str
    scenario: str
    instance_variant: str
    screenshot_url: str
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, report_id: _Optional[str] = ..., notification_id: _Optional[str] = ..., status: _Optional[str] = ..., scenario: _Optional[str] = ..., instance_variant: _Optional[str] = ..., screenshot_url: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...
