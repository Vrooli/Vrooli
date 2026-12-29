from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Readiness(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    READINESS_UNSPECIFIED: _ClassVar[Readiness]
    READINESS_AVAILABLE: _ClassVar[Readiness]
    READINESS_CANDIDATE: _ClassVar[Readiness]
    READINESS_EXPERIMENTAL: _ClassVar[Readiness]
    READINESS_WATCH: _ClassVar[Readiness]

class CommercialUse(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    COMMERCIAL_USE_UNSPECIFIED: _ClassVar[CommercialUse]
    COMMERCIAL_USE_ALLOWED: _ClassVar[CommercialUse]
    COMMERCIAL_USE_DISALLOWED: _ClassVar[CommercialUse]
    COMMERCIAL_USE_UNKNOWN: _ClassVar[CommercialUse]
READINESS_UNSPECIFIED: Readiness
READINESS_AVAILABLE: Readiness
READINESS_CANDIDATE: Readiness
READINESS_EXPERIMENTAL: Readiness
READINESS_WATCH: Readiness
COMMERCIAL_USE_UNSPECIFIED: CommercialUse
COMMERCIAL_USE_ALLOWED: CommercialUse
COMMERCIAL_USE_DISALLOWED: CommercialUse
COMMERCIAL_USE_UNKNOWN: CommercialUse

class Platform(_message.Message):
    __slots__ = ("os", "arch", "accelerated", "free_vram_gb", "ram_gb", "cpu_limit")
    OS_FIELD_NUMBER: _ClassVar[int]
    ARCH_FIELD_NUMBER: _ClassVar[int]
    ACCELERATED_FIELD_NUMBER: _ClassVar[int]
    FREE_VRAM_GB_FIELD_NUMBER: _ClassVar[int]
    RAM_GB_FIELD_NUMBER: _ClassVar[int]
    CPU_LIMIT_FIELD_NUMBER: _ClassVar[int]
    os: str
    arch: str
    accelerated: bool
    free_vram_gb: float
    ram_gb: int
    cpu_limit: int
    def __init__(self, os: _Optional[str] = ..., arch: _Optional[str] = ..., accelerated: _Optional[bool] = ..., free_vram_gb: _Optional[float] = ..., ram_gb: _Optional[int] = ..., cpu_limit: _Optional[int] = ...) -> None: ...

class Hardware(_message.Message):
    __slots__ = ("cpu_capable", "gpu_required", "min_vram_gb", "min_ram_gb", "os_arch")
    CPU_CAPABLE_FIELD_NUMBER: _ClassVar[int]
    GPU_REQUIRED_FIELD_NUMBER: _ClassVar[int]
    MIN_VRAM_GB_FIELD_NUMBER: _ClassVar[int]
    MIN_RAM_GB_FIELD_NUMBER: _ClassVar[int]
    OS_ARCH_FIELD_NUMBER: _ClassVar[int]
    cpu_capable: bool
    gpu_required: bool
    min_vram_gb: float
    min_ram_gb: float
    os_arch: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, cpu_capable: _Optional[bool] = ..., gpu_required: _Optional[bool] = ..., min_vram_gb: _Optional[float] = ..., min_ram_gb: _Optional[float] = ..., os_arch: _Optional[_Iterable[str]] = ...) -> None: ...

class Benchmarks(_message.Message):
    __slots__ = ("wer", "sim", "rtf", "notes")
    WER_FIELD_NUMBER: _ClassVar[int]
    SIM_FIELD_NUMBER: _ClassVar[int]
    RTF_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    wer: float
    sim: float
    rtf: float
    notes: str
    def __init__(self, wer: _Optional[float] = ..., sim: _Optional[float] = ..., rtf: _Optional[float] = ..., notes: _Optional[str] = ...) -> None: ...

class ModelRecord(_message.Message):
    __slots__ = ("id", "name", "provider_ids", "engine_ids", "capability", "runtime", "languages", "size_mb_approx", "params", "license", "commercial_use", "license_notes", "source_url", "source_repo", "readiness", "roles", "default_eligible", "is_default", "allow_default", "hardware", "benchmarks", "notes", "engine_defaults", "runtime_model_id", "artifact_resource", "artifact_name", "qualification_status", "qualification_note")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_IDS_FIELD_NUMBER: _ClassVar[int]
    ENGINE_IDS_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_FIELD_NUMBER: _ClassVar[int]
    LANGUAGES_FIELD_NUMBER: _ClassVar[int]
    SIZE_MB_APPROX_FIELD_NUMBER: _ClassVar[int]
    PARAMS_FIELD_NUMBER: _ClassVar[int]
    LICENSE_FIELD_NUMBER: _ClassVar[int]
    COMMERCIAL_USE_FIELD_NUMBER: _ClassVar[int]
    LICENSE_NOTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REPO_FIELD_NUMBER: _ClassVar[int]
    READINESS_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    IS_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    ALLOW_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    HARDWARE_FIELD_NUMBER: _ClassVar[int]
    BENCHMARKS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    ENGINE_DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_RESOURCE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_NAME_FIELD_NUMBER: _ClassVar[int]
    QUALIFICATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    QUALIFICATION_NOTE_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    provider_ids: _containers.RepeatedScalarFieldContainer[str]
    engine_ids: _containers.RepeatedScalarFieldContainer[str]
    capability: str
    runtime: str
    languages: _containers.RepeatedScalarFieldContainer[str]
    size_mb_approx: float
    params: str
    license: str
    commercial_use: CommercialUse
    license_notes: str
    source_url: str
    source_repo: str
    readiness: Readiness
    roles: _containers.RepeatedScalarFieldContainer[str]
    default_eligible: bool
    is_default: bool
    allow_default: bool
    hardware: Hardware
    benchmarks: Benchmarks
    notes: str
    engine_defaults: _containers.RepeatedScalarFieldContainer[str]
    runtime_model_id: str
    artifact_resource: str
    artifact_name: str
    qualification_status: str
    qualification_note: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., provider_ids: _Optional[_Iterable[str]] = ..., engine_ids: _Optional[_Iterable[str]] = ..., capability: _Optional[str] = ..., runtime: _Optional[str] = ..., languages: _Optional[_Iterable[str]] = ..., size_mb_approx: _Optional[float] = ..., params: _Optional[str] = ..., license: _Optional[str] = ..., commercial_use: _Optional[_Union[CommercialUse, str]] = ..., license_notes: _Optional[str] = ..., source_url: _Optional[str] = ..., source_repo: _Optional[str] = ..., readiness: _Optional[_Union[Readiness, str]] = ..., roles: _Optional[_Iterable[str]] = ..., default_eligible: _Optional[bool] = ..., is_default: _Optional[bool] = ..., allow_default: _Optional[bool] = ..., hardware: _Optional[_Union[Hardware, _Mapping]] = ..., benchmarks: _Optional[_Union[Benchmarks, _Mapping]] = ..., notes: _Optional[str] = ..., engine_defaults: _Optional[_Iterable[str]] = ..., runtime_model_id: _Optional[str] = ..., artifact_resource: _Optional[str] = ..., artifact_name: _Optional[str] = ..., qualification_status: _Optional[str] = ..., qualification_note: _Optional[str] = ...) -> None: ...

class ListModelsRequest(_message.Message):
    __slots__ = ("capability", "language", "commercial_only", "only_ready", "platform")
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    COMMERCIAL_ONLY_FIELD_NUMBER: _ClassVar[int]
    ONLY_READY_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    capability: str
    language: str
    commercial_only: bool
    only_ready: bool
    platform: Platform
    def __init__(self, capability: _Optional[str] = ..., language: _Optional[str] = ..., commercial_only: _Optional[bool] = ..., only_ready: _Optional[bool] = ..., platform: _Optional[_Union[Platform, _Mapping]] = ...) -> None: ...

class ListModelsResponse(_message.Message):
    __slots__ = ("models",)
    MODELS_FIELD_NUMBER: _ClassVar[int]
    models: _containers.RepeatedCompositeFieldContainer[ModelRecord]
    def __init__(self, models: _Optional[_Iterable[_Union[ModelRecord, _Mapping]]] = ...) -> None: ...

class ResolveModelRequest(_message.Message):
    __slots__ = ("capability", "language", "commercial", "platform", "engine_id", "require_local_batch")
    CAPABILITY_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    COMMERCIAL_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_FIELD_NUMBER: _ClassVar[int]
    ENGINE_ID_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_LOCAL_BATCH_FIELD_NUMBER: _ClassVar[int]
    capability: str
    language: str
    commercial: bool
    platform: Platform
    engine_id: str
    require_local_batch: bool
    def __init__(self, capability: _Optional[str] = ..., language: _Optional[str] = ..., commercial: _Optional[bool] = ..., platform: _Optional[_Union[Platform, _Mapping]] = ..., engine_id: _Optional[str] = ..., require_local_batch: _Optional[bool] = ...) -> None: ...

class ResolveModelResponse(_message.Message):
    __slots__ = ("model", "explanation")
    MODEL_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    model: ModelRecord
    explanation: str
    def __init__(self, model: _Optional[_Union[ModelRecord, _Mapping]] = ..., explanation: _Optional[str] = ...) -> None: ...
