import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ConsoleStep(_message.Message):
    __slots__ = ("id", "title", "instructions", "url", "decision", "state")
    ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTIONS_FIELD_NUMBER: _ClassVar[int]
    URL_FIELD_NUMBER: _ClassVar[int]
    DECISION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    id: str
    title: str
    instructions: str
    url: str
    decision: str
    state: str
    def __init__(self, id: _Optional[str] = ..., title: _Optional[str] = ..., instructions: _Optional[str] = ..., url: _Optional[str] = ..., decision: _Optional[str] = ..., state: _Optional[str] = ...) -> None: ...

class Probe(_message.Message):
    __slots__ = ("id", "method", "path", "permission", "read_only")
    ID_FIELD_NUMBER: _ClassVar[int]
    METHOD_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    PERMISSION_FIELD_NUMBER: _ClassVar[int]
    READ_ONLY_FIELD_NUMBER: _ClassVar[int]
    id: str
    method: str
    path: str
    permission: str
    read_only: bool
    def __init__(self, id: _Optional[str] = ..., method: _Optional[str] = ..., path: _Optional[str] = ..., permission: _Optional[str] = ..., read_only: _Optional[bool] = ...) -> None: ...

class Workload(_message.Message):
    __slots__ = ("scenario", "offer_id", "browser_slots", "execution_seconds", "drain_seconds", "lease_seconds", "cpu_millis", "memory_mib", "compute_manager_review_path", "preflight_path", "image")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    BROWSER_SLOTS_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_SECONDS_FIELD_NUMBER: _ClassVar[int]
    DRAIN_SECONDS_FIELD_NUMBER: _ClassVar[int]
    LEASE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    CPU_MILLIS_FIELD_NUMBER: _ClassVar[int]
    MEMORY_MIB_FIELD_NUMBER: _ClassVar[int]
    COMPUTE_MANAGER_REVIEW_PATH_FIELD_NUMBER: _ClassVar[int]
    PREFLIGHT_PATH_FIELD_NUMBER: _ClassVar[int]
    IMAGE_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    offer_id: str
    browser_slots: int
    execution_seconds: int
    drain_seconds: int
    lease_seconds: int
    cpu_millis: int
    memory_mib: int
    compute_manager_review_path: str
    preflight_path: str
    image: str
    def __init__(self, scenario: _Optional[str] = ..., offer_id: _Optional[str] = ..., browser_slots: _Optional[int] = ..., execution_seconds: _Optional[int] = ..., drain_seconds: _Optional[int] = ..., lease_seconds: _Optional[int] = ..., cpu_millis: _Optional[int] = ..., memory_mib: _Optional[int] = ..., compute_manager_review_path: _Optional[str] = ..., preflight_path: _Optional[str] = ..., image: _Optional[str] = ...) -> None: ...

class Offer(_message.Message):
    __slots__ = ("id", "label", "cpu", "memory", "regions", "vcpu_count", "memory_gb", "workloads")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    CPU_FIELD_NUMBER: _ClassVar[int]
    MEMORY_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    VCPU_COUNT_FIELD_NUMBER: _ClassVar[int]
    MEMORY_GB_FIELD_NUMBER: _ClassVar[int]
    WORKLOADS_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    cpu: str
    memory: str
    regions: _containers.RepeatedScalarFieldContainer[str]
    vcpu_count: int
    memory_gb: int
    workloads: _containers.RepeatedCompositeFieldContainer[Workload]
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., cpu: _Optional[str] = ..., memory: _Optional[str] = ..., regions: _Optional[_Iterable[str]] = ..., vcpu_count: _Optional[int] = ..., memory_gb: _Optional[int] = ..., workloads: _Optional[_Iterable[_Union[Workload, _Mapping]]] = ...) -> None: ...

class Provider(_message.Message):
    __slots__ = ("id", "name", "console_url", "credential_logical_id", "credential_field", "credential_label", "credential_scopes", "console_steps", "probes", "offers", "billing_facts")
    class BillingFactsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    CONSOLE_URL_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_LOGICAL_ID_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_FIELD_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_LABEL_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_SCOPES_FIELD_NUMBER: _ClassVar[int]
    CONSOLE_STEPS_FIELD_NUMBER: _ClassVar[int]
    PROBES_FIELD_NUMBER: _ClassVar[int]
    OFFERS_FIELD_NUMBER: _ClassVar[int]
    BILLING_FACTS_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    console_url: str
    credential_logical_id: str
    credential_field: str
    credential_label: str
    credential_scopes: _containers.RepeatedScalarFieldContainer[str]
    console_steps: _containers.RepeatedCompositeFieldContainer[ConsoleStep]
    probes: _containers.RepeatedCompositeFieldContainer[Probe]
    offers: _containers.RepeatedCompositeFieldContainer[Offer]
    billing_facts: _containers.ScalarMap[str, str]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., console_url: _Optional[str] = ..., credential_logical_id: _Optional[str] = ..., credential_field: _Optional[str] = ..., credential_label: _Optional[str] = ..., credential_scopes: _Optional[_Iterable[str]] = ..., console_steps: _Optional[_Iterable[_Union[ConsoleStep, _Mapping]]] = ..., probes: _Optional[_Iterable[_Union[Probe, _Mapping]]] = ..., offers: _Optional[_Iterable[_Union[Offer, _Mapping]]] = ..., billing_facts: _Optional[_Mapping[str, str]] = ...) -> None: ...

class ReadinessEvidence(_message.Message):
    __slots__ = ("id", "state", "verified", "detail", "checked_at", "source_url", "source_version")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    VERIFIED_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_VERSION_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    verified: bool
    detail: str
    checked_at: _timestamp_pb2.Timestamp
    source_url: str
    source_version: str
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., verified: _Optional[bool] = ..., detail: _Optional[str] = ..., checked_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., source_url: _Optional[str] = ..., source_version: _Optional[str] = ...) -> None: ...

class PriceFact(_message.Message):
    __slots__ = ("provider", "offer_id", "region", "size", "currency", "server_minor_per_month", "ipv4_minor_per_month", "tax_basis", "source_url", "source_version", "observed_at", "expires_at")
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    OFFER_ID_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    SERVER_MINOR_PER_MONTH_FIELD_NUMBER: _ClassVar[int]
    IPV4_MINOR_PER_MONTH_FIELD_NUMBER: _ClassVar[int]
    TAX_BASIS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_VERSION_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    provider: str
    offer_id: str
    region: str
    size: str
    currency: str
    server_minor_per_month: int
    ipv4_minor_per_month: int
    tax_basis: str
    source_url: str
    source_version: str
    observed_at: _timestamp_pb2.Timestamp
    expires_at: _timestamp_pb2.Timestamp
    def __init__(self, provider: _Optional[str] = ..., offer_id: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ..., currency: _Optional[str] = ..., server_minor_per_month: _Optional[int] = ..., ipv4_minor_per_month: _Optional[int] = ..., tax_basis: _Optional[str] = ..., source_url: _Optional[str] = ..., source_version: _Optional[str] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ProviderReadiness(_message.Message):
    __slots__ = ("provider_id", "current", "evidence", "credential_status", "active_step", "ask_id", "last_answer", "purchase_enabled", "prices", "market_source_credential_status")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    CURRENT_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_STEP_FIELD_NUMBER: _ClassVar[int]
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    LAST_ANSWER_FIELD_NUMBER: _ClassVar[int]
    PURCHASE_ENABLED_FIELD_NUMBER: _ClassVar[int]
    PRICES_FIELD_NUMBER: _ClassVar[int]
    MARKET_SOURCE_CREDENTIAL_STATUS_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    current: str
    evidence: _containers.RepeatedCompositeFieldContainer[ReadinessEvidence]
    credential_status: str
    active_step: str
    ask_id: str
    last_answer: str
    purchase_enabled: bool
    prices: _containers.RepeatedCompositeFieldContainer[PriceFact]
    market_source_credential_status: str
    def __init__(self, provider_id: _Optional[str] = ..., current: _Optional[str] = ..., evidence: _Optional[_Iterable[_Union[ReadinessEvidence, _Mapping]]] = ..., credential_status: _Optional[str] = ..., active_step: _Optional[str] = ..., ask_id: _Optional[str] = ..., last_answer: _Optional[str] = ..., purchase_enabled: _Optional[bool] = ..., prices: _Optional[_Iterable[_Union[PriceFact, _Mapping]]] = ..., market_source_credential_status: _Optional[str] = ...) -> None: ...

class ListProvidersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListProvidersResponse(_message.Message):
    __slots__ = ("providers",)
    PROVIDERS_FIELD_NUMBER: _ClassVar[int]
    providers: _containers.RepeatedCompositeFieldContainer[Provider]
    def __init__(self, providers: _Optional[_Iterable[_Union[Provider, _Mapping]]] = ...) -> None: ...

class BeginSetupStepRequest(_message.Message):
    __slots__ = ("provider_id", "step_id")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    STEP_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    step_id: str
    def __init__(self, provider_id: _Optional[str] = ..., step_id: _Optional[str] = ...) -> None: ...

class BeginSetupStepResponse(_message.Message):
    __slots__ = ("ask_id", "state")
    ASK_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ask_id: str
    state: str
    def __init__(self, ask_id: _Optional[str] = ..., state: _Optional[str] = ...) -> None: ...

class GetReadinessRequest(_message.Message):
    __slots__ = ("provider_id",)
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    def __init__(self, provider_id: _Optional[str] = ...) -> None: ...

class GetReadinessResponse(_message.Message):
    __slots__ = ("readiness",)
    READINESS_FIELD_NUMBER: _ClassVar[int]
    readiness: ProviderReadiness
    def __init__(self, readiness: _Optional[_Union[ProviderReadiness, _Mapping]] = ...) -> None: ...

class VerifyProviderRequest(_message.Message):
    __slots__ = ("provider_id", "region", "size")
    PROVIDER_ID_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    provider_id: str
    region: str
    size: str
    def __init__(self, provider_id: _Optional[str] = ..., region: _Optional[str] = ..., size: _Optional[str] = ...) -> None: ...

class VerifyProviderResponse(_message.Message):
    __slots__ = ("readiness",)
    READINESS_FIELD_NUMBER: _ClassVar[int]
    readiness: ProviderReadiness
    def __init__(self, readiness: _Optional[_Union[ProviderReadiness, _Mapping]] = ...) -> None: ...
