from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AIParams(_message.Message):
    __slots__ = ("prompt", "negative_prompt", "seed", "width", "height", "steps", "cfg_scale", "variations", "strength", "scale", "model_override", "allow_byok", "auto_scan_nsfw", "realism", "face_aware", "consent_affirmed", "adapters", "quality_policy", "fallback_policy", "priority", "allow_reclaim", "openrouter_role", "require_gpu", "force_cpu", "op_params", "auto_acquire", "max_wait_seconds", "max_cost_usd", "preserve_identity", "edit_style", "sell", "host", "public", "private_ok", "terms_ok", "away_ok", "cost_ok")
    PROMPT_FIELD_NUMBER: _ClassVar[int]
    NEGATIVE_PROMPT_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    CFG_SCALE_FIELD_NUMBER: _ClassVar[int]
    VARIATIONS_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    SCALE_FIELD_NUMBER: _ClassVar[int]
    MODEL_OVERRIDE_FIELD_NUMBER: _ClassVar[int]
    ALLOW_BYOK_FIELD_NUMBER: _ClassVar[int]
    AUTO_SCAN_NSFW_FIELD_NUMBER: _ClassVar[int]
    REALISM_FIELD_NUMBER: _ClassVar[int]
    FACE_AWARE_FIELD_NUMBER: _ClassVar[int]
    CONSENT_AFFIRMED_FIELD_NUMBER: _ClassVar[int]
    ADAPTERS_FIELD_NUMBER: _ClassVar[int]
    QUALITY_POLICY_FIELD_NUMBER: _ClassVar[int]
    FALLBACK_POLICY_FIELD_NUMBER: _ClassVar[int]
    PRIORITY_FIELD_NUMBER: _ClassVar[int]
    ALLOW_RECLAIM_FIELD_NUMBER: _ClassVar[int]
    OPENROUTER_ROLE_FIELD_NUMBER: _ClassVar[int]
    REQUIRE_GPU_FIELD_NUMBER: _ClassVar[int]
    FORCE_CPU_FIELD_NUMBER: _ClassVar[int]
    OP_PARAMS_FIELD_NUMBER: _ClassVar[int]
    AUTO_ACQUIRE_FIELD_NUMBER: _ClassVar[int]
    MAX_WAIT_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MAX_COST_USD_FIELD_NUMBER: _ClassVar[int]
    PRESERVE_IDENTITY_FIELD_NUMBER: _ClassVar[int]
    EDIT_STYLE_FIELD_NUMBER: _ClassVar[int]
    SELL_FIELD_NUMBER: _ClassVar[int]
    HOST_FIELD_NUMBER: _ClassVar[int]
    PUBLIC_FIELD_NUMBER: _ClassVar[int]
    PRIVATE_OK_FIELD_NUMBER: _ClassVar[int]
    TERMS_OK_FIELD_NUMBER: _ClassVar[int]
    AWAY_OK_FIELD_NUMBER: _ClassVar[int]
    COST_OK_FIELD_NUMBER: _ClassVar[int]
    prompt: str
    negative_prompt: str
    seed: int
    width: int
    height: int
    steps: int
    cfg_scale: float
    variations: int
    strength: float
    scale: int
    model_override: str
    allow_byok: bool
    auto_scan_nsfw: bool
    realism: float
    face_aware: bool
    consent_affirmed: bool
    adapters: _containers.RepeatedCompositeFieldContainer[AdapterRef]
    quality_policy: str
    fallback_policy: str
    priority: str
    allow_reclaim: bool
    openrouter_role: str
    require_gpu: bool
    force_cpu: bool
    op_params: _struct_pb2.Struct
    auto_acquire: bool
    max_wait_seconds: int
    max_cost_usd: float
    preserve_identity: bool
    edit_style: str
    sell: bool
    host: bool
    public: bool
    private_ok: bool
    terms_ok: bool
    away_ok: bool
    cost_ok: bool
    def __init__(self, prompt: _Optional[str] = ..., negative_prompt: _Optional[str] = ..., seed: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., steps: _Optional[int] = ..., cfg_scale: _Optional[float] = ..., variations: _Optional[int] = ..., strength: _Optional[float] = ..., scale: _Optional[int] = ..., model_override: _Optional[str] = ..., allow_byok: _Optional[bool] = ..., auto_scan_nsfw: _Optional[bool] = ..., realism: _Optional[float] = ..., face_aware: _Optional[bool] = ..., consent_affirmed: _Optional[bool] = ..., adapters: _Optional[_Iterable[_Union[AdapterRef, _Mapping]]] = ..., quality_policy: _Optional[str] = ..., fallback_policy: _Optional[str] = ..., priority: _Optional[str] = ..., allow_reclaim: _Optional[bool] = ..., openrouter_role: _Optional[str] = ..., require_gpu: _Optional[bool] = ..., force_cpu: _Optional[bool] = ..., op_params: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., auto_acquire: _Optional[bool] = ..., max_wait_seconds: _Optional[int] = ..., max_cost_usd: _Optional[float] = ..., preserve_identity: _Optional[bool] = ..., edit_style: _Optional[str] = ..., sell: _Optional[bool] = ..., host: _Optional[bool] = ..., public: _Optional[bool] = ..., private_ok: _Optional[bool] = ..., terms_ok: _Optional[bool] = ..., away_ok: _Optional[bool] = ..., cost_ok: _Optional[bool] = ...) -> None: ...

class AdapterRef(_message.Message):
    __slots__ = ("adapter_id", "scale", "conditioning_image_key", "preprocessor_override", "license_terms_accepted")
    ADAPTER_ID_FIELD_NUMBER: _ClassVar[int]
    SCALE_FIELD_NUMBER: _ClassVar[int]
    CONDITIONING_IMAGE_KEY_FIELD_NUMBER: _ClassVar[int]
    PREPROCESSOR_OVERRIDE_FIELD_NUMBER: _ClassVar[int]
    LICENSE_TERMS_ACCEPTED_FIELD_NUMBER: _ClassVar[int]
    adapter_id: str
    scale: float
    conditioning_image_key: str
    preprocessor_override: str
    license_terms_accepted: bool
    def __init__(self, adapter_id: _Optional[str] = ..., scale: _Optional[float] = ..., conditioning_image_key: _Optional[str] = ..., preprocessor_override: _Optional[str] = ..., license_terms_accepted: _Optional[bool] = ...) -> None: ...

class SubmitAIResponse(_message.Message):
    __slots__ = ("job_id", "estimated_seconds", "model_id", "tier", "warnings")
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ESTIMATED_SECONDS_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    job_id: str
    estimated_seconds: int
    model_id: str
    tier: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, job_id: _Optional[str] = ..., estimated_seconds: _Optional[int] = ..., model_id: _Optional[str] = ..., tier: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ...) -> None: ...
