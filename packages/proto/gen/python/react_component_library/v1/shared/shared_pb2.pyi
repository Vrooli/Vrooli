from google.protobuf import struct_pb2 as _struct_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class AssetReference(_message.Message):
    __slots__ = ("asset", "version")
    ASSET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    asset: str
    version: str
    def __init__(self, asset: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class CandidateReference(_message.Message):
    __slots__ = ("scenario", "design_id", "hash")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    DESIGN_ID_FIELD_NUMBER: _ClassVar[int]
    HASH_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    design_id: str
    hash: str
    def __init__(self, scenario: _Optional[str] = ..., design_id: _Optional[str] = ..., hash: _Optional[str] = ...) -> None: ...

class CandidateRefinement(_message.Message):
    __slots__ = ("round", "budget", "reason", "requested_regions", "changed_regions", "broader_change_reason")
    ROUND_FIELD_NUMBER: _ClassVar[int]
    BUDGET_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_REGIONS_FIELD_NUMBER: _ClassVar[int]
    CHANGED_REGIONS_FIELD_NUMBER: _ClassVar[int]
    BROADER_CHANGE_REASON_FIELD_NUMBER: _ClassVar[int]
    round: int
    budget: int
    reason: str
    requested_regions: _containers.RepeatedScalarFieldContainer[str]
    changed_regions: _containers.RepeatedScalarFieldContainer[str]
    broader_change_reason: str
    def __init__(self, round: _Optional[int] = ..., budget: _Optional[int] = ..., reason: _Optional[str] = ..., requested_regions: _Optional[_Iterable[str]] = ..., changed_regions: _Optional[_Iterable[str]] = ..., broader_change_reason: _Optional[str] = ...) -> None: ...

class CandidateResponse(_message.Message):
    __slots__ = ("refinement", "parent_hash", "candidate", "page", "base_hash", "sketch", "declared_regions")
    REFINEMENT_FIELD_NUMBER: _ClassVar[int]
    PARENT_HASH_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    BASE_HASH_FIELD_NUMBER: _ClassVar[int]
    SKETCH_FIELD_NUMBER: _ClassVar[int]
    DECLARED_REGIONS_FIELD_NUMBER: _ClassVar[int]
    refinement: CandidateRefinement
    parent_hash: str
    candidate: CandidateReference
    page: str
    base_hash: str
    sketch: Sketch
    declared_regions: _containers.RepeatedCompositeFieldContainer[SketchRegion]
    def __init__(self, refinement: _Optional[_Union[CandidateRefinement, _Mapping]] = ..., parent_hash: _Optional[str] = ..., candidate: _Optional[_Union[CandidateReference, _Mapping]] = ..., page: _Optional[str] = ..., base_hash: _Optional[str] = ..., sketch: _Optional[_Union[Sketch, _Mapping]] = ..., declared_regions: _Optional[_Iterable[_Union[SketchRegion, _Mapping]]] = ...) -> None: ...

class DesignConstraints(_message.Message):
    __slots__ = ("design_source", "design_source_hash", "preserve_routes", "preserve_business_behavior")
    DESIGN_SOURCE_FIELD_NUMBER: _ClassVar[int]
    DESIGN_SOURCE_HASH_FIELD_NUMBER: _ClassVar[int]
    PRESERVE_ROUTES_FIELD_NUMBER: _ClassVar[int]
    PRESERVE_BUSINESS_BEHAVIOR_FIELD_NUMBER: _ClassVar[int]
    design_source: str
    design_source_hash: str
    preserve_routes: bool
    preserve_business_behavior: bool
    def __init__(self, design_source: _Optional[str] = ..., design_source_hash: _Optional[str] = ..., preserve_routes: _Optional[bool] = ..., preserve_business_behavior: _Optional[bool] = ...) -> None: ...

class DesignIntent(_message.Message):
    __slots__ = ("constraints", "intent", "users", "primary_tasks", "target", "kit", "required_capabilities", "viewports")
    CONSTRAINTS_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    USERS_FIELD_NUMBER: _ClassVar[int]
    PRIMARY_TASKS_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    KIT_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    VIEWPORTS_FIELD_NUMBER: _ClassVar[int]
    constraints: DesignConstraints
    intent: str
    users: _containers.RepeatedScalarFieldContainer[str]
    primary_tasks: _containers.RepeatedScalarFieldContainer[str]
    target: str
    kit: str
    required_capabilities: _containers.RepeatedScalarFieldContainer[str]
    viewports: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, constraints: _Optional[_Union[DesignConstraints, _Mapping]] = ..., intent: _Optional[str] = ..., users: _Optional[_Iterable[str]] = ..., primary_tasks: _Optional[_Iterable[str]] = ..., target: _Optional[str] = ..., kit: _Optional[str] = ..., required_capabilities: _Optional[_Iterable[str]] = ..., viewports: _Optional[_Iterable[str]] = ...) -> None: ...

class DesignProposal(_message.Message):
    __slots__ = ("title", "sketch", "obligations")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SKETCH_FIELD_NUMBER: _ClassVar[int]
    OBLIGATIONS_FIELD_NUMBER: _ClassVar[int]
    title: str
    sketch: Sketch
    obligations: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, title: _Optional[str] = ..., sketch: _Optional[_Union[Sketch, _Mapping]] = ..., obligations: _Optional[_Iterable[str]] = ...) -> None: ...

class DesignSourceSnapshot(_message.Message):
    __slots__ = ("path", "content_hash", "content")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    path: str
    content_hash: str
    content: str
    def __init__(self, path: _Optional[str] = ..., content_hash: _Optional[str] = ..., content: _Optional[str] = ...) -> None: ...

class Fill(_message.Message):
    __slots__ = ("asset", "version", "placeholder", "intent")
    ASSET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    PLACEHOLDER_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    asset: str
    version: str
    placeholder: str
    intent: str
    def __init__(self, asset: _Optional[str] = ..., version: _Optional[str] = ..., placeholder: _Optional[str] = ..., intent: _Optional[str] = ...) -> None: ...

class Grid(_message.Message):
    __slots__ = ("x", "y", "w", "h")
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    W_FIELD_NUMBER: _ClassVar[int]
    H_FIELD_NUMBER: _ClassVar[int]
    x: int
    y: int
    w: int
    h: int
    def __init__(self, x: _Optional[int] = ..., y: _Optional[int] = ..., w: _Optional[int] = ..., h: _Optional[int] = ...) -> None: ...

class Placement(_message.Message):
    __slots__ = ("region", "fills", "state", "note", "intent")
    REGION_FIELD_NUMBER: _ClassVar[int]
    FILLS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    region: str
    fills: Fill
    state: str
    note: str
    intent: str
    def __init__(self, region: _Optional[str] = ..., fills: _Optional[_Union[Fill, _Mapping]] = ..., state: _Optional[str] = ..., note: _Optional[str] = ..., intent: _Optional[str] = ...) -> None: ...

class ProposeSketchRequest(_message.Message):
    __slots__ = ("target", "expected_content_hash", "intent", "candidate_limit")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_LIMIT_FIELD_NUMBER: _ClassVar[int]
    target: SketchTarget
    expected_content_hash: str
    intent: DesignIntent
    candidate_limit: int
    def __init__(self, target: _Optional[_Union[SketchTarget, _Mapping]] = ..., expected_content_hash: _Optional[str] = ..., intent: _Optional[_Union[DesignIntent, _Mapping]] = ..., candidate_limit: _Optional[int] = ...) -> None: ...

class ProposeSketchResponse(_message.Message):
    __slots__ = ("design_source", "content_hash", "candidates", "retrieval_mode", "diagnostics")
    DESIGN_SOURCE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    RETRIEVAL_MODE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    design_source: DesignSourceSnapshot
    content_hash: str
    candidates: _containers.RepeatedCompositeFieldContainer[DesignProposal]
    retrieval_mode: str
    diagnostics: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, design_source: _Optional[_Union[DesignSourceSnapshot, _Mapping]] = ..., content_hash: _Optional[str] = ..., candidates: _Optional[_Iterable[_Union[DesignProposal, _Mapping]]] = ..., retrieval_mode: _Optional[str] = ..., diagnostics: _Optional[_Iterable[str]] = ...) -> None: ...

class RenderCandidateRequest(_message.Message):
    __slots__ = ("candidate", "missing_label", "failed_label", "kit", "theme", "direction", "preview_state")
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    MISSING_LABEL_FIELD_NUMBER: _ClassVar[int]
    FAILED_LABEL_FIELD_NUMBER: _ClassVar[int]
    KIT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_STATE_FIELD_NUMBER: _ClassVar[int]
    candidate: CandidateReference
    missing_label: str
    failed_label: str
    kit: str
    theme: str
    direction: str
    preview_state: str
    def __init__(self, candidate: _Optional[_Union[CandidateReference, _Mapping]] = ..., missing_label: _Optional[str] = ..., failed_label: _Optional[str] = ..., kit: _Optional[str] = ..., theme: _Optional[str] = ..., direction: _Optional[str] = ..., preview_state: _Optional[str] = ...) -> None: ...

class RenderFixture(_message.Message):
    __slots__ = ("target", "asset", "version", "state", "field", "prop")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    ASSET_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    FIELD_FIELD_NUMBER: _ClassVar[int]
    PROP_FIELD_NUMBER: _ClassVar[int]
    target: str
    asset: str
    version: str
    state: str
    field: str
    prop: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, target: _Optional[str] = ..., asset: _Optional[str] = ..., version: _Optional[str] = ..., state: _Optional[str] = ..., field: _Optional[str] = ..., prop: _Optional[_Iterable[str]] = ...) -> None: ...

class RenderRegion(_message.Message):
    __slots__ = ("parent", "story", "template_region", "id", "export", "slot", "optional")
    PARENT_FIELD_NUMBER: _ClassVar[int]
    STORY_FIELD_NUMBER: _ClassVar[int]
    TEMPLATE_REGION_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPORT_FIELD_NUMBER: _ClassVar[int]
    SLOT_FIELD_NUMBER: _ClassVar[int]
    OPTIONAL_FIELD_NUMBER: _ClassVar[int]
    parent: str
    story: str
    template_region: str
    id: str
    export: str
    slot: _containers.RepeatedScalarFieldContainer[str]
    optional: bool
    def __init__(self, parent: _Optional[str] = ..., story: _Optional[str] = ..., template_region: _Optional[str] = ..., id: _Optional[str] = ..., export: _Optional[str] = ..., slot: _Optional[_Iterable[str]] = ..., optional: _Optional[bool] = ...) -> None: ...

class RenderSettings(_message.Message):
    __slots__ = ("template_export", "regions", "bindings", "fixtures")
    TEMPLATE_EXPORT_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    FIXTURES_FIELD_NUMBER: _ClassVar[int]
    template_export: str
    regions: _containers.RepeatedCompositeFieldContainer[RenderRegion]
    bindings: _struct_pb2.Struct
    fixtures: _containers.RepeatedCompositeFieldContainer[RenderFixture]
    def __init__(self, template_export: _Optional[str] = ..., regions: _Optional[_Iterable[_Union[RenderRegion, _Mapping]]] = ..., bindings: _Optional[_Union[_struct_pb2.Struct, _Mapping]] = ..., fixtures: _Optional[_Iterable[_Union[RenderFixture, _Mapping]]] = ...) -> None: ...

class Sketch(_message.Message):
    __slots__ = ("viewport", "template", "placements", "unplaced", "notes", "regions", "render", "intent")
    VIEWPORT_FIELD_NUMBER: _ClassVar[int]
    TEMPLATE_FIELD_NUMBER: _ClassVar[int]
    PLACEMENTS_FIELD_NUMBER: _ClassVar[int]
    UNPLACED_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    REGIONS_FIELD_NUMBER: _ClassVar[int]
    RENDER_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    viewport: str
    template: AssetReference
    placements: _containers.RepeatedCompositeFieldContainer[Placement]
    unplaced: _containers.RepeatedCompositeFieldContainer[UnplacedItem]
    notes: _containers.RepeatedCompositeFieldContainer[SketchNote]
    regions: _containers.RepeatedCompositeFieldContainer[SketchRegion]
    render: RenderSettings
    intent: DesignIntent
    def __init__(self, viewport: _Optional[str] = ..., template: _Optional[_Union[AssetReference, _Mapping]] = ..., placements: _Optional[_Iterable[_Union[Placement, _Mapping]]] = ..., unplaced: _Optional[_Iterable[_Union[UnplacedItem, _Mapping]]] = ..., notes: _Optional[_Iterable[_Union[SketchNote, _Mapping]]] = ..., regions: _Optional[_Iterable[_Union[SketchRegion, _Mapping]]] = ..., render: _Optional[_Union[RenderSettings, _Mapping]] = ..., intent: _Optional[_Union[DesignIntent, _Mapping]] = ...) -> None: ...

class SketchNote(_message.Message):
    __slots__ = ("scope", "text")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    scope: str
    text: str
    def __init__(self, scope: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class SketchRegion(_message.Message):
    __slots__ = ("locked", "origin", "id", "note", "elements", "grid")
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    GRID_FIELD_NUMBER: _ClassVar[int]
    locked: bool
    origin: str
    id: str
    note: str
    elements: _containers.RepeatedScalarFieldContainer[str]
    grid: Grid
    def __init__(self, locked: _Optional[bool] = ..., origin: _Optional[str] = ..., id: _Optional[str] = ..., note: _Optional[str] = ..., elements: _Optional[_Iterable[str]] = ..., grid: _Optional[_Union[Grid, _Mapping]] = ...) -> None: ...

class SketchTarget(_message.Message):
    __slots__ = ("scenario", "page")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PAGE_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    page: str
    def __init__(self, scenario: _Optional[str] = ..., page: _Optional[str] = ...) -> None: ...

class UnplacedItem(_message.Message):
    __slots__ = ("was", "reason", "region", "placement")
    WAS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    was: str
    reason: str
    region: str
    placement: Placement
    def __init__(self, was: _Optional[str] = ..., reason: _Optional[str] = ..., region: _Optional[str] = ..., placement: _Optional[_Union[Placement, _Mapping]] = ...) -> None: ...

class CompositionGap(_message.Message):
    __slots__ = ("region", "code", "message", "required")
    REGION_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_FIELD_NUMBER: _ClassVar[int]
    region: str
    code: str
    message: str
    required: bool
    def __init__(self, region: _Optional[str] = ..., code: _Optional[str] = ..., message: _Optional[str] = ..., required: _Optional[bool] = ...) -> None: ...

class CompositionRenderTarget(_message.Message):
    __slots__ = ("input_hashes", "revision", "render_hash", "html_sha256", "inputs_sha256", "kind", "kit", "theme", "direction")
    class InputHashesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    INPUT_HASHES_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    HTML_SHA256_FIELD_NUMBER: _ClassVar[int]
    INPUTS_SHA256_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    KIT_FIELD_NUMBER: _ClassVar[int]
    THEME_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    input_hashes: _containers.ScalarMap[str, str]
    revision: str
    render_hash: str
    html_sha256: str
    inputs_sha256: str
    kind: str
    kit: str
    theme: str
    direction: str
    def __init__(self, input_hashes: _Optional[_Mapping[str, str]] = ..., revision: _Optional[str] = ..., render_hash: _Optional[str] = ..., html_sha256: _Optional[str] = ..., inputs_sha256: _Optional[str] = ..., kind: _Optional[str] = ..., kit: _Optional[str] = ..., theme: _Optional[str] = ..., direction: _Optional[str] = ...) -> None: ...

class GetCompositionBundleResponse(_message.Message):
    __slots__ = ("revision", "source", "js", "sha256", "warnings", "gaps")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    JS_FIELD_NUMBER: _ClassVar[int]
    SHA256_FIELD_NUMBER: _ClassVar[int]
    WARNINGS_FIELD_NUMBER: _ClassVar[int]
    GAPS_FIELD_NUMBER: _ClassVar[int]
    revision: str
    source: str
    js: str
    sha256: str
    warnings: _containers.RepeatedScalarFieldContainer[str]
    gaps: _containers.RepeatedCompositeFieldContainer[CompositionGap]
    def __init__(self, revision: _Optional[str] = ..., source: _Optional[str] = ..., js: _Optional[str] = ..., sha256: _Optional[str] = ..., warnings: _Optional[_Iterable[str]] = ..., gaps: _Optional[_Iterable[_Union[CompositionGap, _Mapping]]] = ...) -> None: ...

class RenderCompositionResponse(_message.Message):
    __slots__ = ("bundle", "html", "render_hash", "target")
    BUNDLE_FIELD_NUMBER: _ClassVar[int]
    HTML_FIELD_NUMBER: _ClassVar[int]
    RENDER_HASH_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    bundle: GetCompositionBundleResponse
    html: str
    render_hash: str
    target: CompositionRenderTarget
    def __init__(self, bundle: _Optional[_Union[GetCompositionBundleResponse, _Mapping]] = ..., html: _Optional[str] = ..., render_hash: _Optional[str] = ..., target: _Optional[_Union[CompositionRenderTarget, _Mapping]] = ...) -> None: ...
