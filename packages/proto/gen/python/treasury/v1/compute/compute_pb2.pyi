import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class SpendStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SPEND_STATUS_UNSPECIFIED: _ClassVar[SpendStatus]
    SPEND_STATUS_APPROVED: _ClassVar[SpendStatus]
    SPEND_STATUS_PENDING: _ClassVar[SpendStatus]
    SPEND_STATUS_REFUSED: _ClassVar[SpendStatus]
    SPEND_STATUS_DECLINED: _ClassVar[SpendStatus]
    SPEND_STATUS_EXPIRED: _ClassVar[SpendStatus]
SPEND_STATUS_UNSPECIFIED: SpendStatus
SPEND_STATUS_APPROVED: SpendStatus
SPEND_STATUS_PENDING: SpendStatus
SPEND_STATUS_REFUSED: SpendStatus
SPEND_STATUS_DECLINED: SpendStatus
SPEND_STATUS_EXPIRED: SpendStatus

class Allowance(_message.Message):
    __slots__ = ("agent_profile", "enabled", "weekly_minor", "ask_above_minor", "currency", "used_minor", "name")
    AGENT_PROFILE_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    WEEKLY_MINOR_FIELD_NUMBER: _ClassVar[int]
    ASK_ABOVE_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    USED_MINOR_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    agent_profile: str
    enabled: bool
    weekly_minor: int
    ask_above_minor: int
    currency: str
    used_minor: int
    name: str
    def __init__(self, agent_profile: _Optional[str] = ..., enabled: _Optional[bool] = ..., weekly_minor: _Optional[int] = ..., ask_above_minor: _Optional[int] = ..., currency: _Optional[str] = ..., used_minor: _Optional[int] = ..., name: _Optional[str] = ...) -> None: ...

class Spend(_message.Message):
    __slots__ = ("id", "agent_profile", "amount_minor", "currency", "provider", "review_digest", "status", "reason", "expires_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    AGENT_PROFILE_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    REVIEW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    agent_profile: str
    amount_minor: int
    currency: str
    provider: str
    review_digest: str
    status: SpendStatus
    reason: str
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, id: _Optional[str] = ..., agent_profile: _Optional[str] = ..., amount_minor: _Optional[int] = ..., currency: _Optional[str] = ..., provider: _Optional[str] = ..., review_digest: _Optional[str] = ..., status: _Optional[_Union[SpendStatus, str]] = ..., reason: _Optional[str] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class GetOwnAllowanceRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetOwnAllowanceResponse(_message.Message):
    __slots__ = ("allowance",)
    ALLOWANCE_FIELD_NUMBER: _ClassVar[int]
    allowance: Allowance
    def __init__(self, allowance: _Optional[_Union[Allowance, _Mapping]] = ...) -> None: ...

class ProposeSpendRequest(_message.Message):
    __slots__ = ("id", "amount_minor", "currency", "provider", "review_digest", "summary")
    ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    REVIEW_DIGEST_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    id: str
    amount_minor: int
    currency: str
    provider: str
    review_digest: str
    summary: str
    def __init__(self, id: _Optional[str] = ..., amount_minor: _Optional[int] = ..., currency: _Optional[str] = ..., provider: _Optional[str] = ..., review_digest: _Optional[str] = ..., summary: _Optional[str] = ...) -> None: ...

class ProposeSpendResponse(_message.Message):
    __slots__ = ("spend",)
    SPEND_FIELD_NUMBER: _ClassVar[int]
    spend: Spend
    def __init__(self, spend: _Optional[_Union[Spend, _Mapping]] = ...) -> None: ...

class GetSpendRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetSpendResponse(_message.Message):
    __slots__ = ("spend",)
    SPEND_FIELD_NUMBER: _ClassVar[int]
    spend: Spend
    def __init__(self, spend: _Optional[_Union[Spend, _Mapping]] = ...) -> None: ...

class ListAllowancesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAllowancesResponse(_message.Message):
    __slots__ = ("allowances",)
    ALLOWANCES_FIELD_NUMBER: _ClassVar[int]
    allowances: _containers.RepeatedCompositeFieldContainer[Allowance]
    def __init__(self, allowances: _Optional[_Iterable[_Union[Allowance, _Mapping]]] = ...) -> None: ...

class SetAllowanceRequest(_message.Message):
    __slots__ = ("agent_profile", "enabled", "weekly_minor", "ask_above_minor", "currency")
    AGENT_PROFILE_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    WEEKLY_MINOR_FIELD_NUMBER: _ClassVar[int]
    ASK_ABOVE_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    agent_profile: str
    enabled: bool
    weekly_minor: int
    ask_above_minor: int
    currency: str
    def __init__(self, agent_profile: _Optional[str] = ..., enabled: _Optional[bool] = ..., weekly_minor: _Optional[int] = ..., ask_above_minor: _Optional[int] = ..., currency: _Optional[str] = ...) -> None: ...

class SetAllowanceResponse(_message.Message):
    __slots__ = ("allowance",)
    ALLOWANCE_FIELD_NUMBER: _ClassVar[int]
    allowance: Allowance
    def __init__(self, allowance: _Optional[_Union[Allowance, _Mapping]] = ...) -> None: ...

class ResolveSpendRequest(_message.Message):
    __slots__ = ("id", "approve")
    ID_FIELD_NUMBER: _ClassVar[int]
    APPROVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    approve: bool
    def __init__(self, id: _Optional[str] = ..., approve: _Optional[bool] = ...) -> None: ...

class ResolveSpendResponse(_message.Message):
    __slots__ = ("spend",)
    SPEND_FIELD_NUMBER: _ClassVar[int]
    spend: Spend
    def __init__(self, spend: _Optional[_Union[Spend, _Mapping]] = ...) -> None: ...
