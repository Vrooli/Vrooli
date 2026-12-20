from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class RouteKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ROUTE_KIND_UNSPECIFIED: _ClassVar[RouteKind]
    ROUTE_KIND_LOCAL: _ClassVar[RouteKind]
    ROUTE_KIND_OWN_KEY: _ClassVar[RouteKind]
    ROUTE_KIND_VROOLI_CREDITS: _ClassVar[RouteKind]
    ROUTE_KIND_HOSTED: _ClassVar[RouteKind]

class LimitKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LIMIT_KIND_UNSPECIFIED: _ClassVar[LimitKind]
    LIMIT_KIND_NO_MONETARY_SPEND: _ClassVar[LimitKind]
    LIMIT_KIND_SELECTABLE_CREDITS_CAP: _ClassVar[LimitKind]
    LIMIT_KIND_NOT_REPORTED: _ClassVar[LimitKind]
    LIMIT_KIND_OWNER_ENFORCED_VALUE: _ClassVar[LimitKind]
ROUTE_KIND_UNSPECIFIED: RouteKind
ROUTE_KIND_LOCAL: RouteKind
ROUTE_KIND_OWN_KEY: RouteKind
ROUTE_KIND_VROOLI_CREDITS: RouteKind
ROUTE_KIND_HOSTED: RouteKind
LIMIT_KIND_UNSPECIFIED: LimitKind
LIMIT_KIND_NO_MONETARY_SPEND: LimitKind
LIMIT_KIND_SELECTABLE_CREDITS_CAP: LimitKind
LIMIT_KIND_NOT_REPORTED: LimitKind
LIMIT_KIND_OWNER_ENFORCED_VALUE: LimitKind

class GetRoleModelChoicesRequest(_message.Message):
    __slots__ = ("agent_id", "target_id", "launch_command", "business_account_id")
    AGENT_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    LAUNCH_COMMAND_FIELD_NUMBER: _ClassVar[int]
    BUSINESS_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    agent_id: str
    target_id: str
    launch_command: str
    business_account_id: str
    def __init__(self, agent_id: _Optional[str] = ..., target_id: _Optional[str] = ..., launch_command: _Optional[str] = ..., business_account_id: _Optional[str] = ...) -> None: ...

class ApplicableLimit(_message.Message):
    __slots__ = ("kind", "max_value", "unit", "provenance", "options", "default_value", "display_multiplier")
    KIND_FIELD_NUMBER: _ClassVar[int]
    MAX_VALUE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OPTIONS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_VALUE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_MULTIPLIER_FIELD_NUMBER: _ClassVar[int]
    kind: LimitKind
    max_value: int
    unit: str
    provenance: str
    options: _containers.RepeatedScalarFieldContainer[int]
    default_value: int
    display_multiplier: float
    def __init__(self, kind: _Optional[_Union[LimitKind, str]] = ..., max_value: _Optional[int] = ..., unit: _Optional[str] = ..., provenance: _Optional[str] = ..., options: _Optional[_Iterable[int]] = ..., default_value: _Optional[int] = ..., display_multiplier: _Optional[float] = ...) -> None: ...

class ModelEconomics(_message.Message):
    __slots__ = ("input_price_per_million_usd", "output_price_per_million_usd", "cache_read_price_per_million_usd", "cache_write_price_per_million_usd", "price_source", "price_observed_at", "subscription_allowance_factor", "subscription_allowance_unit", "subscription_allowance_basis", "subscription_allowance_source", "subscription_allowance_observed_at", "quality_status", "quality_summary", "quality_source", "quality_observed_at", "quality_sample_count", "price_source_url", "subscription_allowance_source_url")
    INPUT_PRICE_PER_MILLION_USD_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_PRICE_PER_MILLION_USD_FIELD_NUMBER: _ClassVar[int]
    CACHE_READ_PRICE_PER_MILLION_USD_FIELD_NUMBER: _ClassVar[int]
    CACHE_WRITE_PRICE_PER_MILLION_USD_FIELD_NUMBER: _ClassVar[int]
    PRICE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    PRICE_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_FACTOR_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_UNIT_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_BASIS_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    QUALITY_STATUS_FIELD_NUMBER: _ClassVar[int]
    QUALITY_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    QUALITY_SOURCE_FIELD_NUMBER: _ClassVar[int]
    QUALITY_OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    QUALITY_SAMPLE_COUNT_FIELD_NUMBER: _ClassVar[int]
    PRICE_SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SUBSCRIPTION_ALLOWANCE_SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    input_price_per_million_usd: float
    output_price_per_million_usd: float
    cache_read_price_per_million_usd: float
    cache_write_price_per_million_usd: float
    price_source: str
    price_observed_at: str
    subscription_allowance_factor: float
    subscription_allowance_unit: str
    subscription_allowance_basis: str
    subscription_allowance_source: str
    subscription_allowance_observed_at: str
    quality_status: str
    quality_summary: str
    quality_source: str
    quality_observed_at: str
    quality_sample_count: int
    price_source_url: str
    subscription_allowance_source_url: str
    def __init__(self, input_price_per_million_usd: _Optional[float] = ..., output_price_per_million_usd: _Optional[float] = ..., cache_read_price_per_million_usd: _Optional[float] = ..., cache_write_price_per_million_usd: _Optional[float] = ..., price_source: _Optional[str] = ..., price_observed_at: _Optional[str] = ..., subscription_allowance_factor: _Optional[float] = ..., subscription_allowance_unit: _Optional[str] = ..., subscription_allowance_basis: _Optional[str] = ..., subscription_allowance_source: _Optional[str] = ..., subscription_allowance_observed_at: _Optional[str] = ..., quality_status: _Optional[str] = ..., quality_summary: _Optional[str] = ..., quality_source: _Optional[str] = ..., quality_observed_at: _Optional[str] = ..., quality_sample_count: _Optional[int] = ..., price_source_url: _Optional[str] = ..., subscription_allowance_source_url: _Optional[str] = ...) -> None: ...

class RoleModelChoice(_message.Message):
    __slots__ = ("model", "source", "provider", "launch_model", "effort", "source_label", "is_default", "context_window_tokens", "context_limit_tokens", "metered", "display_name", "policy_current", "context_window_source", "route_kind", "applicable_limit", "economics", "reasoning_efforts")
    MODEL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    LAUNCH_MODEL_FIELD_NUMBER: _ClassVar[int]
    EFFORT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_LABEL_FIELD_NUMBER: _ClassVar[int]
    IS_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_WINDOW_TOKENS_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_LIMIT_TOKENS_FIELD_NUMBER: _ClassVar[int]
    METERED_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_NAME_FIELD_NUMBER: _ClassVar[int]
    POLICY_CURRENT_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_WINDOW_SOURCE_FIELD_NUMBER: _ClassVar[int]
    ROUTE_KIND_FIELD_NUMBER: _ClassVar[int]
    APPLICABLE_LIMIT_FIELD_NUMBER: _ClassVar[int]
    ECONOMICS_FIELD_NUMBER: _ClassVar[int]
    REASONING_EFFORTS_FIELD_NUMBER: _ClassVar[int]
    model: str
    source: str
    provider: str
    launch_model: str
    effort: str
    source_label: str
    is_default: bool
    context_window_tokens: int
    context_limit_tokens: _containers.RepeatedScalarFieldContainer[int]
    metered: bool
    display_name: str
    policy_current: bool
    context_window_source: str
    route_kind: RouteKind
    applicable_limit: ApplicableLimit
    economics: ModelEconomics
    reasoning_efforts: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, model: _Optional[str] = ..., source: _Optional[str] = ..., provider: _Optional[str] = ..., launch_model: _Optional[str] = ..., effort: _Optional[str] = ..., source_label: _Optional[str] = ..., is_default: _Optional[bool] = ..., context_window_tokens: _Optional[int] = ..., context_limit_tokens: _Optional[_Iterable[int]] = ..., metered: _Optional[bool] = ..., display_name: _Optional[str] = ..., policy_current: _Optional[bool] = ..., context_window_source: _Optional[str] = ..., route_kind: _Optional[_Union[RouteKind, str]] = ..., applicable_limit: _Optional[_Union[ApplicableLimit, _Mapping]] = ..., economics: _Optional[_Union[ModelEconomics, _Mapping]] = ..., reasoning_efforts: _Optional[_Iterable[str]] = ...) -> None: ...

class GetRoleModelChoicesResponse(_message.Message):
    __slots__ = ("policy_status", "availability", "runner", "role", "provenance", "observed_at", "policy_digest", "choices", "detail", "model_flag", "catalog_stale", "operator_command", "command_literal", "source_configuration_supported")
    POLICY_STATUS_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    RUNNER_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    MODEL_FLAG_FIELD_NUMBER: _ClassVar[int]
    CATALOG_STALE_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_COMMAND_FIELD_NUMBER: _ClassVar[int]
    COMMAND_LITERAL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_CONFIGURATION_SUPPORTED_FIELD_NUMBER: _ClassVar[int]
    policy_status: str
    availability: str
    runner: str
    role: str
    provenance: str
    observed_at: str
    policy_digest: str
    choices: _containers.RepeatedCompositeFieldContainer[RoleModelChoice]
    detail: str
    model_flag: str
    catalog_stale: bool
    operator_command: str
    command_literal: bool
    source_configuration_supported: bool
    def __init__(self, policy_status: _Optional[str] = ..., availability: _Optional[str] = ..., runner: _Optional[str] = ..., role: _Optional[str] = ..., provenance: _Optional[str] = ..., observed_at: _Optional[str] = ..., policy_digest: _Optional[str] = ..., choices: _Optional[_Iterable[_Union[RoleModelChoice, _Mapping]]] = ..., detail: _Optional[str] = ..., model_flag: _Optional[str] = ..., catalog_stale: _Optional[bool] = ..., operator_command: _Optional[str] = ..., command_literal: _Optional[bool] = ..., source_configuration_supported: _Optional[bool] = ...) -> None: ...
