import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from vrooli_bridge.v1.shared import shared_pb2 as _shared_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class NodeReadings(_message.Message):
    __slots__ = ("node_id", "last_seen_at", "current", "readings")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LAST_SEEN_AT_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    READINGS_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    last_seen_at: _timestamp_pb2.Timestamp
    current: bool
    readings: _containers.RepeatedCompositeFieldContainer[_shared_pb2.BasicReading]
    def __init__(self, node_id: _Optional[str] = ..., last_seen_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., current: _Optional[bool] = ..., readings: _Optional[_Iterable[_Union[_shared_pb2.BasicReading, _Mapping]]] = ...) -> None: ...

class ListReadingsRequest(_message.Message):
    __slots__ = ("node_ids", "latest_only", "looking")
    NODE_IDS_FIELD_NUMBER: _ClassVar[int]
    LATEST_ONLY_FIELD_NUMBER: _ClassVar[int]
    LOOKING_FIELD_NUMBER: _ClassVar[int]
    node_ids: _containers.RepeatedScalarFieldContainer[str]
    latest_only: bool
    looking: bool
    def __init__(self, node_ids: _Optional[_Iterable[str]] = ..., latest_only: _Optional[bool] = ..., looking: _Optional[bool] = ...) -> None: ...

class ListReadingsResponse(_message.Message):
    __slots__ = ("nodes",)
    NODES_FIELD_NUMBER: _ClassVar[int]
    nodes: _containers.RepeatedCompositeFieldContainer[NodeReadings]
    def __init__(self, nodes: _Optional[_Iterable[_Union[NodeReadings, _Mapping]]] = ...) -> None: ...
