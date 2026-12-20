import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class PortfolioSyncState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PORTFOLIO_SYNC_STATE_UNSPECIFIED: _ClassVar[PortfolioSyncState]
    PORTFOLIO_SYNC_STATE_CURRENT: _ClassVar[PortfolioSyncState]
    PORTFOLIO_SYNC_STATE_STALE: _ClassVar[PortfolioSyncState]
    PORTFOLIO_SYNC_STATE_UNAVAILABLE: _ClassVar[PortfolioSyncState]
PORTFOLIO_SYNC_STATE_UNSPECIFIED: PortfolioSyncState
PORTFOLIO_SYNC_STATE_CURRENT: PortfolioSyncState
PORTFOLIO_SYNC_STATE_STALE: PortfolioSyncState
PORTFOLIO_SYNC_STATE_UNAVAILABLE: PortfolioSyncState

class PortfolioSync(_message.Message):
    __slots__ = ("state", "observed_at")
    STATE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    state: PortfolioSyncState
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, state: _Optional[_Union[PortfolioSyncState, str]] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...
