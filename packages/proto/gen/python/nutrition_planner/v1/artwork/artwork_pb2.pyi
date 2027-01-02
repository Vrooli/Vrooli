from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ArtworkKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTWORK_KIND_UNSPECIFIED: _ClassVar[ArtworkKind]
    ARTWORK_KIND_MEAL: _ClassVar[ArtworkKind]
    ARTWORK_KIND_SCENE: _ClassVar[ArtworkKind]

class ArtworkAppearance(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTWORK_APPEARANCE_UNSPECIFIED: _ClassVar[ArtworkAppearance]
    ARTWORK_APPEARANCE_LIGHT: _ClassVar[ArtworkAppearance]
    ARTWORK_APPEARANCE_EVENING: _ClassVar[ArtworkAppearance]

class ArtworkState(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTWORK_STATE_UNSPECIFIED: _ClassVar[ArtworkState]
    ARTWORK_STATE_QUOTED: _ClassVar[ArtworkState]
    ARTWORK_STATE_QUEUED: _ClassVar[ArtworkState]
    ARTWORK_STATE_SUBMITTING: _ClassVar[ArtworkState]
    ARTWORK_STATE_RUNNING: _ClassVar[ArtworkState]
    ARTWORK_STATE_AWAITING_REVIEW: _ClassVar[ArtworkState]
    ARTWORK_STATE_APPROVED: _ClassVar[ArtworkState]
    ARTWORK_STATE_AVAILABLE: _ClassVar[ArtworkState]
    ARTWORK_STATE_REJECTED: _ClassVar[ArtworkState]
    ARTWORK_STATE_FAILED: _ClassVar[ArtworkState]
    ARTWORK_STATE_CANCELED: _ClassVar[ArtworkState]
    ARTWORK_STATE_CANCEL_PENDING: _ClassVar[ArtworkState]

class ArtworkAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    ARTWORK_ACTION_UNSPECIFIED: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_ACCEPT: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_CONTINUE: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_CANCEL: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_APPROVE: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_REJECT: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_ACTIVATE: _ClassVar[ArtworkAction]
    ARTWORK_ACTION_DEACTIVATE: _ClassVar[ArtworkAction]
ARTWORK_KIND_UNSPECIFIED: ArtworkKind
ARTWORK_KIND_MEAL: ArtworkKind
ARTWORK_KIND_SCENE: ArtworkKind
ARTWORK_APPEARANCE_UNSPECIFIED: ArtworkAppearance
ARTWORK_APPEARANCE_LIGHT: ArtworkAppearance
ARTWORK_APPEARANCE_EVENING: ArtworkAppearance
ARTWORK_STATE_UNSPECIFIED: ArtworkState
ARTWORK_STATE_QUOTED: ArtworkState
ARTWORK_STATE_QUEUED: ArtworkState
ARTWORK_STATE_SUBMITTING: ArtworkState
ARTWORK_STATE_RUNNING: ArtworkState
ARTWORK_STATE_AWAITING_REVIEW: ArtworkState
ARTWORK_STATE_APPROVED: ArtworkState
ARTWORK_STATE_AVAILABLE: ArtworkState
ARTWORK_STATE_REJECTED: ArtworkState
ARTWORK_STATE_FAILED: ArtworkState
ARTWORK_STATE_CANCELED: ArtworkState
ARTWORK_STATE_CANCEL_PENDING: ArtworkState
ARTWORK_ACTION_UNSPECIFIED: ArtworkAction
ARTWORK_ACTION_ACCEPT: ArtworkAction
ARTWORK_ACTION_CONTINUE: ArtworkAction
ARTWORK_ACTION_CANCEL: ArtworkAction
ARTWORK_ACTION_APPROVE: ArtworkAction
ARTWORK_ACTION_REJECT: ArtworkAction
ARTWORK_ACTION_ACTIVATE: ArtworkAction
ARTWORK_ACTION_DEACTIVATE: ArtworkAction

class ArtworkScope(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ArtworkTarget(_message.Message):
    __slots__ = ("recipe_id", "recipe_revision", "kind", "appearance")
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    APPEARANCE_FIELD_NUMBER: _ClassVar[int]
    recipe_id: str
    recipe_revision: int
    kind: ArtworkKind
    appearance: ArtworkAppearance
    def __init__(self, recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., kind: _Optional[_Union[ArtworkKind, str]] = ..., appearance: _Optional[_Union[ArtworkAppearance, str]] = ...) -> None: ...

class ArtworkJob(_message.Message):
    __slots__ = ("id", "target", "recipe_name", "visual_prompt", "model_id", "state", "quote_expires_at", "maximum_provider_charge_cents", "detail", "content_sha256", "width", "height", "execution_tier", "image_tools_job_id", "rights_basis", "content_type")
    ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    VISUAL_PROMPT_FIELD_NUMBER: _ClassVar[int]
    MODEL_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    QUOTE_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    MAXIMUM_PROVIDER_CHARGE_CENTS_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_TIER_FIELD_NUMBER: _ClassVar[int]
    IMAGE_TOOLS_JOB_ID_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_BASIS_FIELD_NUMBER: _ClassVar[int]
    CONTENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    id: str
    target: ArtworkTarget
    recipe_name: str
    visual_prompt: str
    model_id: str
    state: ArtworkState
    quote_expires_at: str
    maximum_provider_charge_cents: int
    detail: str
    content_sha256: str
    width: int
    height: int
    execution_tier: str
    image_tools_job_id: str
    rights_basis: str
    content_type: str
    def __init__(self, id: _Optional[str] = ..., target: _Optional[_Union[ArtworkTarget, _Mapping]] = ..., recipe_name: _Optional[str] = ..., visual_prompt: _Optional[str] = ..., model_id: _Optional[str] = ..., state: _Optional[_Union[ArtworkState, str]] = ..., quote_expires_at: _Optional[str] = ..., maximum_provider_charge_cents: _Optional[int] = ..., detail: _Optional[str] = ..., content_sha256: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., execution_tier: _Optional[str] = ..., image_tools_job_id: _Optional[str] = ..., rights_basis: _Optional[str] = ..., content_type: _Optional[str] = ...) -> None: ...

class ArtworkSettings(_message.Message):
    __slots__ = ("local_generation_enabled", "local_model_ready", "capability_detail", "jobs")
    LOCAL_GENERATION_ENABLED_FIELD_NUMBER: _ClassVar[int]
    LOCAL_MODEL_READY_FIELD_NUMBER: _ClassVar[int]
    CAPABILITY_DETAIL_FIELD_NUMBER: _ClassVar[int]
    JOBS_FIELD_NUMBER: _ClassVar[int]
    local_generation_enabled: bool
    local_model_ready: bool
    capability_detail: str
    jobs: _containers.RepeatedCompositeFieldContainer[ArtworkJob]
    def __init__(self, local_generation_enabled: _Optional[bool] = ..., local_model_ready: _Optional[bool] = ..., capability_detail: _Optional[str] = ..., jobs: _Optional[_Iterable[_Union[ArtworkJob, _Mapping]]] = ...) -> None: ...

class SetArtworkPermissionRequest(_message.Message):
    __slots__ = ("workspace_id", "local_generation_enabled")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LOCAL_GENERATION_ENABLED_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    local_generation_enabled: bool
    def __init__(self, workspace_id: _Optional[str] = ..., local_generation_enabled: _Optional[bool] = ...) -> None: ...

class QuoteArtworkRequest(_message.Message):
    __slots__ = ("workspace_id", "target", "visual_summary", "variation_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VISUAL_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    VARIATION_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    target: ArtworkTarget
    visual_summary: str
    variation_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., target: _Optional[_Union[ArtworkTarget, _Mapping]] = ..., visual_summary: _Optional[str] = ..., variation_id: _Optional[str] = ...) -> None: ...

class UpdateArtworkRequest(_message.Message):
    __slots__ = ("workspace_id", "job_id", "action")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    job_id: str
    action: ArtworkAction
    def __init__(self, workspace_id: _Optional[str] = ..., job_id: _Optional[str] = ..., action: _Optional[_Union[ArtworkAction, str]] = ...) -> None: ...

class ListActiveArtworkResponse(_message.Message):
    __slots__ = ("assets",)
    ASSETS_FIELD_NUMBER: _ClassVar[int]
    assets: _containers.RepeatedCompositeFieldContainer[ArtworkJob]
    def __init__(self, assets: _Optional[_Iterable[_Union[ArtworkJob, _Mapping]]] = ...) -> None: ...
