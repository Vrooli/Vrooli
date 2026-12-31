import datetime

from compute_manager.v1.rental import rental_pb2 as _rental_pb2
from compute_manager.v1.shared import money_pb2 as _money_pb2
from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Permission(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PERMISSION_UNSPECIFIED: _ClassVar[Permission]
    PERMISSION_NONE: _ClassVar[Permission]
    PERMISSION_LOOK: _ClassVar[Permission]
    PERMISSION_RENT: _ClassVar[Permission]
PERMISSION_UNSPECIFIED: Permission
PERMISSION_NONE: Permission
PERMISSION_LOOK: Permission
PERMISSION_RENT: Permission

class ConnectStep(_message.Message):
    __slots__ = ("id", "title", "instructions", "url", "state")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    instructions: str
    url: str
    state: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., instructions: _Optional[str] = ..., url: _Optional[str] = ..., state: _Optional[str] = ...) -> None: ...

class Region(_message.Message):
    __slots__ = ("id", "name")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class Account(_message.Message):
    __slots__ = ("provider_id", "provider_name", "permission", "key_state", "key_allows", "has_small_keys", "checked_at", "month_so_far", "computers", "region", "regions", "steps", "console_url", "has_graphics", "problem", "unproven", "implemented", "recommended")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_NAME_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_FIELD_NUMBER: _ClassVar[int]
    KEY_STATE_FIELD_NUMBER: _ClassVar[int]
    KEY_ALLOWS_FIELD_NUMBER: _ClassVar[int]
    HAS_SMALL_KEYS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    MONTH_SO_FAR_FIELD_NUMBER: _ClassVar[int]
    COMPUTERS_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    CONSOLE_URL_FIELD_NUMBER: _ClassVar[int]
    HAS_GRAPHICS_FIELD_NUMBER: _ClassVar[int]
    PROBLEM_FIELD_NUMBER: _ClassVar[int]
    UNPROVEN_FIELD_NUMBER: _ClassVar[int]
    IMPLEMENTED_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDED_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    provider_name: str
    permission: Permission
    key_state: str
    key_allows: Permission
    has_small_keys: bool
    checked_at: _timestamp_pb2.Timestamp
    month_so_far: _money_pb2.Money
    computers: int
    region: str
    regions: _containers.RepeatedCompositeFieldContainer[Region]
    steps: _containers.RepeatedCompositeFieldContainer[ConnectStep]
    console_url: str
    has_graphics: bool
    problem: str
    unproven: str
    implemented: bool
    recommended: bool
    def __init__(self, provider_id: _Optional[str] = ..., provider_name: _Optional[str] = ..., permission: _Optional[_Union[Permission, str]] = ..., key_state: _Optional[str] = ..., key_allows: _Optional[_Union[Permission, str]] = ..., has_small_keys: _Optional[bool] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., month_so_far: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., computers: _Optional[int] = ..., region: _Optional[str] = ..., regions: _Optional[_Iterable[_Union[Region, _Mapping]]] = ..., steps: _Optional[_Iterable[_Union[ConnectStep, _Mapping]]] = ..., console_url: _Optional[str] = ..., has_graphics: _Optional[bool] = ..., problem: _Optional[str] = ..., unproven: _Optional[str] = ..., implemented: _Optional[bool] = ..., recommended: _Optional[bool] = ...) -> None: ...

class ListAccountsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAccountsResponse(_message.Message):
    __slots__ = ("accounts",)
    ACCOUNTS_FIELD_NUMBER: _ClassVar[int]
    accounts: _containers.RepeatedCompositeFieldContainer[Account]
    def __init__(self, accounts: _Optional[_Iterable[_Union[Account, _Mapping]]] = ...) -> None: ...

class ConnectRequest(_message.Message):
    __slots__ = ("provider_id", "permission")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    permission: Permission
    def __init__(self, provider_id: _Optional[str] = ..., permission: _Optional[_Union[Permission, str]] = ...) -> None: ...

class ConnectResponse(_message.Message):
    __slots__ = ("account", "key_prompt_url")
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    KEY_PROMPT_URL_FIELD_NUMBER: _ClassVar[int]
    account: Account
    key_prompt_url: str
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ..., key_prompt_url: _Optional[str] = ...) -> None: ...

class CheckAccountRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class FoundComputer(_message.Message):
    __slots__ = ("computer_id", "name", "summary", "monthly", "already_listed")
    COMPUTER_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    ALREADY_LISTED_FIELD_NUMBER: _ClassVar[int]
    computer_id: str
    name: str
    summary: str
    monthly: _money_pb2.Money
    already_listed: bool
    def __init__(self, computer_id: _Optional[str] = ..., name: _Optional[str] = ..., summary: _Optional[str] = ..., monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., already_listed: _Optional[bool] = ...) -> None: ...

class CheckAccountResponse(_message.Message):
    __slots__ = ("account", "found")
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    FOUND_FIELD_NUMBER: _ClassVar[int]
    account: Account
    found: _containers.RepeatedCompositeFieldContainer[FoundComputer]
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ..., found: _Optional[_Iterable[_Union[FoundComputer, _Mapping]]] = ...) -> None: ...

class ReviewDisconnectRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class ReviewDisconnectResponse(_message.Message):
    __slots__ = ("consequences", "blocked_reason")
    CONSEQUENCES_FIELD_NUMBER: _ClassVar[int]
    BLOCKED_REASON_FIELD_NUMBER: _ClassVar[int]
    consequences: _containers.RepeatedCompositeFieldContainer[_rental_pb2.Consequence]
    blocked_reason: str
    def __init__(self, consequences: _Optional[_Iterable[_Union[_rental_pb2.Consequence, _Mapping]]] = ..., blocked_reason: _Optional[str] = ...) -> None: ...

class DisconnectRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class DisconnectResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: Account
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ...) -> None: ...

class SetRegionRequest(_message.Message):
    __slots__ = ("provider_id", "region")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    region: str
    def __init__(self, provider_id: _Optional[str] = ..., region: _Optional[str] = ...) -> None: ...

class SetRegionResponse(_message.Message):
    __slots__ = ("account",)
    ACCOUNT_FIELD_NUMBER: _ClassVar[int]
    account: Account
    def __init__(self, account: _Optional[_Union[Account, _Mapping]] = ...) -> None: ...

class SpendingLimit(_message.Message):
    __slots__ = ("monthly", "due", "over_by", "month_ends_at", "suggested", "without_price", "account_total", "suggested_weekly")
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    DUE_FIELD_NUMBER: _ClassVar[int]
    OVER_BY_FIELD_NUMBER: _ClassVar[int]
    MONTH_ENDS_AT_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_PRICE_FIELD_NUMBER: _ClassVar[int]
    ACCOUNT_TOTAL_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_WEEKLY_FIELD_NUMBER: _ClassVar[int]
    monthly: _money_pb2.Money
    due: _money_pb2.Money
    over_by: _money_pb2.Money
    month_ends_at: _timestamp_pb2.Timestamp
    suggested: _money_pb2.Money
    without_price: _containers.RepeatedScalarFieldContainer[str]
    account_total: _money_pb2.Money
    suggested_weekly: _money_pb2.Money
    def __init__(self, monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., due: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., over_by: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., month_ends_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., suggested: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., without_price: _Optional[_Iterable[str]] = ..., account_total: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., suggested_weekly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class GetLimitRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetLimitResponse(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: SpendingLimit
    def __init__(self, limit: _Optional[_Union[SpendingLimit, _Mapping]] = ...) -> None: ...

class SetLimitRequest(_message.Message):
    __slots__ = ("monthly",)
    MONTHLY_FIELD_NUMBER: _ClassVar[int]
    monthly: _money_pb2.Money
    def __init__(self, monthly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class SetLimitResponse(_message.Message):
    __slots__ = ("limit",)
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    limit: SpendingLimit
    def __init__(self, limit: _Optional[_Union[SpendingLimit, _Mapping]] = ...) -> None: ...

class AgentAllowance(_message.Message):
    __slots__ = ("agent_id", "name", "enabled", "weekly", "spent_this_week", "ask_above")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    WEEKLY_FIELD_NUMBER: _ClassVar[int]
    SPENT_THIS_WEEK_FIELD_NUMBER: _ClassVar[int]
    ASK_ABOVE_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    name: str
    enabled: bool
    weekly: _money_pb2.Money
    spent_this_week: _money_pb2.Money
    ask_above: _money_pb2.Money
    def __init__(self, agent_id: _Optional[str] = ..., name: _Optional[str] = ..., enabled: _Optional[bool] = ..., weekly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., spent_this_week: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., ask_above: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class ListAgentAllowancesRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListAgentAllowancesResponse(_message.Message):
    __slots__ = ("allowances", "unavailable_reason", "sign_in_needed")
    ALLOWANCES_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    SIGN_IN_NEEDED_FIELD_NUMBER: _ClassVar[int]
    allowances: _containers.RepeatedCompositeFieldContainer[AgentAllowance]
    unavailable_reason: str
    sign_in_needed: bool
    def __init__(self, allowances: _Optional[_Iterable[_Union[AgentAllowance, _Mapping]]] = ..., unavailable_reason: _Optional[str] = ..., sign_in_needed: _Optional[bool] = ...) -> None: ...

class SetAgentAllowanceRequest(_message.Message):
    __slots__ = ("agent_id", "enabled", "weekly", "ask_above")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    ENABLED_FIELD_NUMBER: _ClassVar[int]
    WEEKLY_FIELD_NUMBER: _ClassVar[int]
    ASK_ABOVE_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    enabled: bool
    weekly: _money_pb2.Money
    ask_above: _money_pb2.Money
    def __init__(self, agent_id: _Optional[str] = ..., enabled: _Optional[bool] = ..., weekly: _Optional[_Union[_money_pb2.Money, _Mapping]] = ..., ask_above: _Optional[_Union[_money_pb2.Money, _Mapping]] = ...) -> None: ...

class SetAgentAllowanceResponse(_message.Message):
    __slots__ = ("allowance",)
    ALLOWANCE_FIELD_NUMBER: _ClassVar[int]
    allowance: AgentAllowance
    def __init__(self, allowance: _Optional[_Union[AgentAllowance, _Mapping]] = ...) -> None: ...
