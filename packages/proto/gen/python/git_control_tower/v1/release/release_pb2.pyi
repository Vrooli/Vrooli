from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class OpenDeskRequest(_message.Message):
    __slots__ = ("repository_id", "base_ref", "head_ref")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    BASE_REF_FIELD_NUMBER: _ClassVar[int]
    HEAD_REF_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    base_ref: str
    head_ref: str
    def __init__(self, repository_id: _Optional[str] = ..., base_ref: _Optional[str] = ..., head_ref: _Optional[str] = ...) -> None: ...

class GetDeskRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ...) -> None: ...

class ListDesksRequest(_message.Message):
    __slots__ = ("repository_id",)
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    def __init__(self, repository_id: _Optional[str] = ...) -> None: ...

class ListDesksResponse(_message.Message):
    __slots__ = ("desks",)
    DESKS_FIELD_NUMBER: _ClassVar[int]
    desks: _containers.RepeatedCompositeFieldContainer[ReleaseDeskSummary]
    def __init__(self, desks: _Optional[_Iterable[_Union[ReleaseDeskSummary, _Mapping]]] = ...) -> None: ...

class ReleaseDeskSummary(_message.Message):
    __slots__ = ("id", "base_ref", "head_ref", "head_commit", "updated_at", "opened_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    BASE_REF_FIELD_NUMBER: _ClassVar[int]
    HEAD_REF_FIELD_NUMBER: _ClassVar[int]
    HEAD_COMMIT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    OPENED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    base_ref: str
    head_ref: str
    head_commit: str
    updated_at: str
    opened_at: str
    def __init__(self, id: _Optional[str] = ..., base_ref: _Optional[str] = ..., head_ref: _Optional[str] = ..., head_commit: _Optional[str] = ..., updated_at: _Optional[str] = ..., opened_at: _Optional[str] = ...) -> None: ...

class RefreshDeskRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "expected_revision")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    expected_revision: int
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReleaseRefPin(_message.Message):
    __slots__ = ("ref", "commit", "version")
    REF_FIELD_NUMBER: _ClassVar[int]
    COMMIT_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    ref: str
    commit: str
    version: str
    def __init__(self, ref: _Optional[str] = ..., commit: _Optional[str] = ..., version: _Optional[str] = ...) -> None: ...

class ReleaseTotals(_message.Message):
    __slots__ = ("commits", "areas", "new_areas", "changed_areas", "removed_areas", "files_changed", "lines_added", "lines_removed", "commits_without_description", "behind_commits")
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    AREAS_FIELD_NUMBER: _ClassVar[int]
    NEW_AREAS_FIELD_NUMBER: _ClassVar[int]
    CHANGED_AREAS_FIELD_NUMBER: _ClassVar[int]
    REMOVED_AREAS_FIELD_NUMBER: _ClassVar[int]
    FILES_CHANGED_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    COMMITS_WITHOUT_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    BEHIND_COMMITS_FIELD_NUMBER: _ClassVar[int]
    commits: int
    areas: int
    new_areas: int
    changed_areas: int
    removed_areas: int
    files_changed: int
    lines_added: int
    lines_removed: int
    commits_without_description: int
    behind_commits: int
    def __init__(self, commits: _Optional[int] = ..., areas: _Optional[int] = ..., new_areas: _Optional[int] = ..., changed_areas: _Optional[int] = ..., removed_areas: _Optional[int] = ..., files_changed: _Optional[int] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ..., commits_without_description: _Optional[int] = ..., behind_commits: _Optional[int] = ...) -> None: ...

class ReleaseDesk(_message.Message):
    __slots__ = ("id", "repository_id", "revision", "base", "head", "merge_base", "merge_state", "merge_detail", "totals", "snapshot_id", "snapshot_millis", "pinned_at", "areas", "run", "themes", "draft", "privacy", "style_examples", "movement", "version", "updated_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    BASE_FIELD_NUMBER: _ClassVar[int]
    HEAD_FIELD_NUMBER: _ClassVar[int]
    MERGE_BASE_FIELD_NUMBER: _ClassVar[int]
    MERGE_STATE_FIELD_NUMBER: _ClassVar[int]
    MERGE_DETAIL_FIELD_NUMBER: _ClassVar[int]
    TOTALS_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_ID_FIELD_NUMBER: _ClassVar[int]
    SNAPSHOT_MILLIS_FIELD_NUMBER: _ClassVar[int]
    PINNED_AT_FIELD_NUMBER: _ClassVar[int]
    AREAS_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    THEMES_FIELD_NUMBER: _ClassVar[int]
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_FIELD_NUMBER: _ClassVar[int]
    STYLE_EXAMPLES_FIELD_NUMBER: _ClassVar[int]
    MOVEMENT_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    repository_id: str
    revision: int
    base: ReleaseRefPin
    head: ReleaseRefPin
    merge_base: str
    merge_state: str
    merge_detail: str
    totals: ReleaseTotals
    snapshot_id: str
    snapshot_millis: int
    pinned_at: str
    areas: _containers.RepeatedCompositeFieldContainer[ReleaseAreaRow]
    run: ReleaseRun
    themes: ReleaseThemeSet
    draft: ReleaseDraft
    privacy: ReleasePrivacy
    style_examples: _containers.RepeatedCompositeFieldContainer[ReleaseStyleExample]
    movement: DeskMovement
    version: str
    updated_at: str
    def __init__(self, id: _Optional[str] = ..., repository_id: _Optional[str] = ..., revision: _Optional[int] = ..., base: _Optional[_Union[ReleaseRefPin, _Mapping]] = ..., head: _Optional[_Union[ReleaseRefPin, _Mapping]] = ..., merge_base: _Optional[str] = ..., merge_state: _Optional[str] = ..., merge_detail: _Optional[str] = ..., totals: _Optional[_Union[ReleaseTotals, _Mapping]] = ..., snapshot_id: _Optional[str] = ..., snapshot_millis: _Optional[int] = ..., pinned_at: _Optional[str] = ..., areas: _Optional[_Iterable[_Union[ReleaseAreaRow, _Mapping]]] = ..., run: _Optional[_Union[ReleaseRun, _Mapping]] = ..., themes: _Optional[_Union[ReleaseThemeSet, _Mapping]] = ..., draft: _Optional[_Union[ReleaseDraft, _Mapping]] = ..., privacy: _Optional[_Union[ReleasePrivacy, _Mapping]] = ..., style_examples: _Optional[_Iterable[_Union[ReleaseStyleExample, _Mapping]]] = ..., movement: _Optional[_Union[DeskMovement, _Mapping]] = ..., version: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class ReleaseAreaRow(_message.Message):
    __slots__ = ("key", "path", "label", "kind", "change", "files_changed", "lines_added", "lines_removed", "commits", "tagline", "summary_state", "highlighted", "excluded", "fingerprint", "stale", "theme_id", "impact")
    KEY_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    FILES_CHANGED_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    TAGLINE_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_STATE_FIELD_NUMBER: _ClassVar[int]
    HIGHLIGHTED_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_FIELD_NUMBER: _ClassVar[int]
    FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    THEME_ID_FIELD_NUMBER: _ClassVar[int]
    IMPACT_FIELD_NUMBER: _ClassVar[int]
    key: str
    path: str
    label: str
    kind: str
    change: str
    files_changed: int
    lines_added: int
    lines_removed: int
    commits: int
    tagline: str
    summary_state: str
    highlighted: bool
    excluded: bool
    fingerprint: str
    stale: bool
    theme_id: str
    impact: int
    def __init__(self, key: _Optional[str] = ..., path: _Optional[str] = ..., label: _Optional[str] = ..., kind: _Optional[str] = ..., change: _Optional[str] = ..., files_changed: _Optional[int] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ..., commits: _Optional[int] = ..., tagline: _Optional[str] = ..., summary_state: _Optional[str] = ..., highlighted: _Optional[bool] = ..., excluded: _Optional[bool] = ..., fingerprint: _Optional[str] = ..., stale: _Optional[bool] = ..., theme_id: _Optional[str] = ..., impact: _Optional[int] = ...) -> None: ...

class ReleaseStage(_message.Message):
    __slots__ = ("state", "detail", "started_at", "finished_at", "job_id", "error", "retryable", "error_code")
    STATE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    ERROR_CODE_FIELD_NUMBER: _ClassVar[int]
    state: str
    detail: str
    started_at: str
    finished_at: str
    job_id: str
    error: str
    retryable: bool
    error_code: str
    def __init__(self, state: _Optional[str] = ..., detail: _Optional[str] = ..., started_at: _Optional[str] = ..., finished_at: _Optional[str] = ..., job_id: _Optional[str] = ..., error: _Optional[str] = ..., retryable: _Optional[bool] = ..., error_code: _Optional[str] = ...) -> None: ...

class AreaRunProgress(_message.Message):
    __slots__ = ("state", "total", "succeeded", "running", "queued", "failed", "cached", "concurrency", "tier", "started_at", "finished_at", "tokens_used", "charge_micro_usd", "charge_known", "cancelled", "eta_seconds", "waiting")
    STATE_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    SUCCEEDED_FIELD_NUMBER: _ClassVar[int]
    RUNNING_FIELD_NUMBER: _ClassVar[int]
    QUEUED_FIELD_NUMBER: _ClassVar[int]
    FAILED_FIELD_NUMBER: _ClassVar[int]
    CACHED_FIELD_NUMBER: _ClassVar[int]
    CONCURRENCY_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    STARTED_AT_FIELD_NUMBER: _ClassVar[int]
    FINISHED_AT_FIELD_NUMBER: _ClassVar[int]
    TOKENS_USED_FIELD_NUMBER: _ClassVar[int]
    CHARGE_MICRO_USD_FIELD_NUMBER: _ClassVar[int]
    CHARGE_KNOWN_FIELD_NUMBER: _ClassVar[int]
    CANCELLED_FIELD_NUMBER: _ClassVar[int]
    ETA_SECONDS_FIELD_NUMBER: _ClassVar[int]
    WAITING_FIELD_NUMBER: _ClassVar[int]
    state: str
    total: int
    succeeded: int
    running: int
    queued: int
    failed: int
    cached: int
    concurrency: int
    tier: str
    started_at: str
    finished_at: str
    tokens_used: int
    charge_micro_usd: int
    charge_known: bool
    cancelled: int
    eta_seconds: int
    waiting: str
    def __init__(self, state: _Optional[str] = ..., total: _Optional[int] = ..., succeeded: _Optional[int] = ..., running: _Optional[int] = ..., queued: _Optional[int] = ..., failed: _Optional[int] = ..., cached: _Optional[int] = ..., concurrency: _Optional[int] = ..., tier: _Optional[str] = ..., started_at: _Optional[str] = ..., finished_at: _Optional[str] = ..., tokens_used: _Optional[int] = ..., charge_micro_usd: _Optional[int] = ..., charge_known: _Optional[bool] = ..., cancelled: _Optional[int] = ..., eta_seconds: _Optional[int] = ..., waiting: _Optional[str] = ...) -> None: ...

class ReleaseRun(_message.Message):
    __slots__ = ("snapshot", "areas", "themes", "draft")
    SNAPSHOT_FIELD_NUMBER: _ClassVar[int]
    AREAS_FIELD_NUMBER: _ClassVar[int]
    THEMES_FIELD_NUMBER: _ClassVar[int]
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    snapshot: ReleaseStage
    areas: AreaRunProgress
    themes: ReleaseStage
    draft: ReleaseStage
    def __init__(self, snapshot: _Optional[_Union[ReleaseStage, _Mapping]] = ..., areas: _Optional[_Union[AreaRunProgress, _Mapping]] = ..., themes: _Optional[_Union[ReleaseStage, _Mapping]] = ..., draft: _Optional[_Union[ReleaseStage, _Mapping]] = ...) -> None: ...

class ReleaseStyleExample(_message.Message):
    __slots__ = ("version", "source", "description")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    version: str
    source: str
    description: str
    def __init__(self, version: _Optional[str] = ..., source: _Optional[str] = ..., description: _Optional[str] = ...) -> None: ...

class ReleaseTheme(_message.Message):
    __slots__ = ("id", "name", "tagline", "area_keys", "edited")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TAGLINE_FIELD_NUMBER: _ClassVar[int]
    AREA_KEYS_FIELD_NUMBER: _ClassVar[int]
    EDITED_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    tagline: str
    area_keys: _containers.RepeatedScalarFieldContainer[str]
    edited: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., tagline: _Optional[str] = ..., area_keys: _Optional[_Iterable[str]] = ..., edited: _Optional[bool] = ...) -> None: ...

class ReleaseThemeSet(_message.Message):
    __slots__ = ("themes", "unassigned_area_keys", "proposed_at", "note", "operator_moves")
    THEMES_FIELD_NUMBER: _ClassVar[int]
    UNASSIGNED_AREA_KEYS_FIELD_NUMBER: _ClassVar[int]
    PROPOSED_AT_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_MOVES_FIELD_NUMBER: _ClassVar[int]
    themes: _containers.RepeatedCompositeFieldContainer[ReleaseTheme]
    unassigned_area_keys: _containers.RepeatedScalarFieldContainer[str]
    proposed_at: str
    note: str
    operator_moves: int
    def __init__(self, themes: _Optional[_Iterable[_Union[ReleaseTheme, _Mapping]]] = ..., unassigned_area_keys: _Optional[_Iterable[str]] = ..., proposed_at: _Optional[str] = ..., note: _Optional[str] = ..., operator_moves: _Optional[int] = ...) -> None: ...

class ReleaseDraftBlock(_message.Message):
    __slots__ = ("id", "kind", "label", "text", "source_ids")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_IDS_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    label: str
    text: str
    source_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., label: _Optional[str] = ..., text: _Optional[str] = ..., source_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReleaseSectionProposal(_message.Message):
    __slots__ = ("heading", "markdown", "blocks", "created_at", "note")
    HEADING_FIELD_NUMBER: _ClassVar[int]
    MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    BLOCKS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    heading: str
    markdown: str
    blocks: _containers.RepeatedCompositeFieldContainer[ReleaseDraftBlock]
    created_at: str
    note: str
    def __init__(self, heading: _Optional[str] = ..., markdown: _Optional[str] = ..., blocks: _Optional[_Iterable[_Union[ReleaseDraftBlock, _Mapping]]] = ..., created_at: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class ReleaseDraftSection(_message.Message):
    __slots__ = ("id", "kind", "theme_id", "heading", "markdown", "blocks", "edited_by_operator", "edited_at", "generated_at", "proposal", "regenerate_state", "regenerate_error", "area_keys", "stale")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    THEME_ID_FIELD_NUMBER: _ClassVar[int]
    HEADING_FIELD_NUMBER: _ClassVar[int]
    MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    BLOCKS_FIELD_NUMBER: _ClassVar[int]
    EDITED_BY_OPERATOR_FIELD_NUMBER: _ClassVar[int]
    EDITED_AT_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    REGENERATE_STATE_FIELD_NUMBER: _ClassVar[int]
    REGENERATE_ERROR_FIELD_NUMBER: _ClassVar[int]
    AREA_KEYS_FIELD_NUMBER: _ClassVar[int]
    STALE_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    theme_id: str
    heading: str
    markdown: str
    blocks: _containers.RepeatedCompositeFieldContainer[ReleaseDraftBlock]
    edited_by_operator: bool
    edited_at: str
    generated_at: str
    proposal: ReleaseSectionProposal
    regenerate_state: str
    regenerate_error: str
    area_keys: _containers.RepeatedScalarFieldContainer[str]
    stale: bool
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., theme_id: _Optional[str] = ..., heading: _Optional[str] = ..., markdown: _Optional[str] = ..., blocks: _Optional[_Iterable[_Union[ReleaseDraftBlock, _Mapping]]] = ..., edited_by_operator: _Optional[bool] = ..., edited_at: _Optional[str] = ..., generated_at: _Optional[str] = ..., proposal: _Optional[_Union[ReleaseSectionProposal, _Mapping]] = ..., regenerate_state: _Optional[str] = ..., regenerate_error: _Optional[str] = ..., area_keys: _Optional[_Iterable[str]] = ..., stale: _Optional[bool] = ...) -> None: ...

class ReleaseDraftVersion(_message.Message):
    __slots__ = ("number", "author", "created_at", "label")
    NUMBER_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    number: int
    author: str
    created_at: str
    label: str
    def __init__(self, number: _Optional[int] = ..., author: _Optional[str] = ..., created_at: _Optional[str] = ..., label: _Optional[str] = ...) -> None: ...

class ReleaseDraft(_message.Message):
    __slots__ = ("title", "sections", "word_count", "style_version", "written_at", "versions", "edited_sections")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SECTIONS_FIELD_NUMBER: _ClassVar[int]
    WORD_COUNT_FIELD_NUMBER: _ClassVar[int]
    STYLE_VERSION_FIELD_NUMBER: _ClassVar[int]
    WRITTEN_AT_FIELD_NUMBER: _ClassVar[int]
    VERSIONS_FIELD_NUMBER: _ClassVar[int]
    EDITED_SECTIONS_FIELD_NUMBER: _ClassVar[int]
    title: str
    sections: _containers.RepeatedCompositeFieldContainer[ReleaseDraftSection]
    word_count: int
    style_version: str
    written_at: str
    versions: _containers.RepeatedCompositeFieldContainer[ReleaseDraftVersion]
    edited_sections: int
    def __init__(self, title: _Optional[str] = ..., sections: _Optional[_Iterable[_Union[ReleaseDraftSection, _Mapping]]] = ..., word_count: _Optional[int] = ..., style_version: _Optional[str] = ..., written_at: _Optional[str] = ..., versions: _Optional[_Iterable[_Union[ReleaseDraftVersion, _Mapping]]] = ..., edited_sections: _Optional[int] = ...) -> None: ...

class ReleaseSource(_message.Message):
    __slots__ = ("id", "kind", "reference", "title", "detail", "excerpt")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    reference: str
    title: str
    detail: str
    excerpt: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., reference: _Optional[str] = ..., title: _Optional[str] = ..., detail: _Optional[str] = ..., excerpt: _Optional[str] = ...) -> None: ...

class ReleaseClaim(_message.Message):
    __slots__ = ("text", "source_ids")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_IDS_FIELD_NUMBER: _ClassVar[int]
    text: str
    source_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, text: _Optional[str] = ..., source_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ReleaseAreaSummary(_message.Message):
    __slots__ = ("state", "tier", "tagline", "claims", "unknowns", "job_id", "error", "error_code", "retryable", "duration_ms", "completed_at", "manual", "fingerprint", "cached")
    STATE_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    TAGLINE_FIELD_NUMBER: _ClassVar[int]
    CLAIMS_FIELD_NUMBER: _ClassVar[int]
    UNKNOWNS_FIELD_NUMBER: _ClassVar[int]
    JOB_ID_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    ERROR_CODE_FIELD_NUMBER: _ClassVar[int]
    RETRYABLE_FIELD_NUMBER: _ClassVar[int]
    DURATION_MS_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    MANUAL_FIELD_NUMBER: _ClassVar[int]
    FINGERPRINT_FIELD_NUMBER: _ClassVar[int]
    CACHED_FIELD_NUMBER: _ClassVar[int]
    state: str
    tier: str
    tagline: str
    claims: _containers.RepeatedCompositeFieldContainer[ReleaseClaim]
    unknowns: _containers.RepeatedScalarFieldContainer[str]
    job_id: str
    error: str
    error_code: str
    retryable: bool
    duration_ms: int
    completed_at: str
    manual: bool
    fingerprint: str
    cached: bool
    def __init__(self, state: _Optional[str] = ..., tier: _Optional[str] = ..., tagline: _Optional[str] = ..., claims: _Optional[_Iterable[_Union[ReleaseClaim, _Mapping]]] = ..., unknowns: _Optional[_Iterable[str]] = ..., job_id: _Optional[str] = ..., error: _Optional[str] = ..., error_code: _Optional[str] = ..., retryable: _Optional[bool] = ..., duration_ms: _Optional[int] = ..., completed_at: _Optional[str] = ..., manual: _Optional[bool] = ..., fingerprint: _Optional[str] = ..., cached: _Optional[bool] = ...) -> None: ...

class ReleaseCountDelta(_message.Message):
    __slots__ = ("before", "after", "added", "removed")
    BEFORE_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    ADDED_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    before: int
    after: int
    added: _containers.RepeatedScalarFieldContainer[str]
    removed: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, before: _Optional[int] = ..., after: _Optional[int] = ..., added: _Optional[_Iterable[str]] = ..., removed: _Optional[_Iterable[str]] = ...) -> None: ...

class ReleaseDocDelta(_message.Message):
    __slots__ = ("path", "change", "tagline", "headings_added", "headings_removed", "excerpt", "lines_added", "lines_removed")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CHANGE_FIELD_NUMBER: _ClassVar[int]
    TAGLINE_FIELD_NUMBER: _ClassVar[int]
    HEADINGS_ADDED_FIELD_NUMBER: _ClassVar[int]
    HEADINGS_REMOVED_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    path: str
    change: str
    tagline: str
    headings_added: _containers.RepeatedScalarFieldContainer[str]
    headings_removed: _containers.RepeatedScalarFieldContainer[str]
    excerpt: str
    lines_added: int
    lines_removed: int
    def __init__(self, path: _Optional[str] = ..., change: _Optional[str] = ..., tagline: _Optional[str] = ..., headings_added: _Optional[_Iterable[str]] = ..., headings_removed: _Optional[_Iterable[str]] = ..., excerpt: _Optional[str] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ...) -> None: ...

class ReleaseCommitSeries(_message.Message):
    __slots__ = ("title", "count", "first_commit", "last_commit", "first_at", "last_at", "without_description")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMIT_FIELD_NUMBER: _ClassVar[int]
    LAST_COMMIT_FIELD_NUMBER: _ClassVar[int]
    FIRST_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_AT_FIELD_NUMBER: _ClassVar[int]
    WITHOUT_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    title: str
    count: int
    first_commit: str
    last_commit: str
    first_at: str
    last_at: str
    without_description: int
    def __init__(self, title: _Optional[str] = ..., count: _Optional[int] = ..., first_commit: _Optional[str] = ..., last_commit: _Optional[str] = ..., first_at: _Optional[str] = ..., last_at: _Optional[str] = ..., without_description: _Optional[int] = ...) -> None: ...

class ReleaseActivityBucket(_message.Message):
    __slots__ = ("week_start", "commits")
    WEEK_START_FIELD_NUMBER: _ClassVar[int]
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    week_start: str
    commits: int
    def __init__(self, week_start: _Optional[str] = ..., commits: _Optional[int] = ...) -> None: ...

class ReleaseFactSheet(_message.Message):
    __slots__ = ("files_added", "files_modified", "files_deleted", "lines_added", "lines_removed", "commits", "commits_without_description", "cli_commands", "api_methods", "ui_pages", "tests", "readme", "prd", "series", "activity", "first_commit_at", "last_commit_at", "files_renamed")
    FILES_ADDED_FIELD_NUMBER: _ClassVar[int]
    FILES_MODIFIED_FIELD_NUMBER: _ClassVar[int]
    FILES_DELETED_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    COMMITS_WITHOUT_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    CLI_COMMANDS_FIELD_NUMBER: _ClassVar[int]
    API_METHODS_FIELD_NUMBER: _ClassVar[int]
    UI_PAGES_FIELD_NUMBER: _ClassVar[int]
    TESTS_FIELD_NUMBER: _ClassVar[int]
    README_FIELD_NUMBER: _ClassVar[int]
    PRD_FIELD_NUMBER: _ClassVar[int]
    SERIES_FIELD_NUMBER: _ClassVar[int]
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMIT_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_COMMIT_AT_FIELD_NUMBER: _ClassVar[int]
    FILES_RENAMED_FIELD_NUMBER: _ClassVar[int]
    files_added: int
    files_modified: int
    files_deleted: int
    lines_added: int
    lines_removed: int
    commits: int
    commits_without_description: int
    cli_commands: ReleaseCountDelta
    api_methods: ReleaseCountDelta
    ui_pages: ReleaseCountDelta
    tests: ReleaseCountDelta
    readme: ReleaseDocDelta
    prd: ReleaseDocDelta
    series: _containers.RepeatedCompositeFieldContainer[ReleaseCommitSeries]
    activity: _containers.RepeatedCompositeFieldContainer[ReleaseActivityBucket]
    first_commit_at: str
    last_commit_at: str
    files_renamed: int
    def __init__(self, files_added: _Optional[int] = ..., files_modified: _Optional[int] = ..., files_deleted: _Optional[int] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ..., commits: _Optional[int] = ..., commits_without_description: _Optional[int] = ..., cli_commands: _Optional[_Union[ReleaseCountDelta, _Mapping]] = ..., api_methods: _Optional[_Union[ReleaseCountDelta, _Mapping]] = ..., ui_pages: _Optional[_Union[ReleaseCountDelta, _Mapping]] = ..., tests: _Optional[_Union[ReleaseCountDelta, _Mapping]] = ..., readme: _Optional[_Union[ReleaseDocDelta, _Mapping]] = ..., prd: _Optional[_Union[ReleaseDocDelta, _Mapping]] = ..., series: _Optional[_Iterable[_Union[ReleaseCommitSeries, _Mapping]]] = ..., activity: _Optional[_Iterable[_Union[ReleaseActivityBucket, _Mapping]]] = ..., first_commit_at: _Optional[str] = ..., last_commit_at: _Optional[str] = ..., files_renamed: _Optional[int] = ...) -> None: ...

class ReleaseOmission(_message.Message):
    __slots__ = ("path", "reason")
    PATH_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    path: str
    reason: str
    def __init__(self, path: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class ReleaseArea(_message.Message):
    __slots__ = ("row", "facts", "summary", "sources", "omissions", "manual_summary")
    ROW_FIELD_NUMBER: _ClassVar[int]
    FACTS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    OMISSIONS_FIELD_NUMBER: _ClassVar[int]
    MANUAL_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    row: ReleaseAreaRow
    facts: ReleaseFactSheet
    summary: ReleaseAreaSummary
    sources: _containers.RepeatedCompositeFieldContainer[ReleaseSource]
    omissions: _containers.RepeatedCompositeFieldContainer[ReleaseOmission]
    manual_summary: str
    def __init__(self, row: _Optional[_Union[ReleaseAreaRow, _Mapping]] = ..., facts: _Optional[_Union[ReleaseFactSheet, _Mapping]] = ..., summary: _Optional[_Union[ReleaseAreaSummary, _Mapping]] = ..., sources: _Optional[_Iterable[_Union[ReleaseSource, _Mapping]]] = ..., omissions: _Optional[_Iterable[_Union[ReleaseOmission, _Mapping]]] = ..., manual_summary: _Optional[str] = ...) -> None: ...

class GetAreaRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "area_key")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    AREA_KEY_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    area_key: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., area_key: _Optional[str] = ...) -> None: ...

class ReadAreaEvidenceRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "area_key", "kind", "page_token", "page_size", "file_path", "expected_merge_base", "expected_head")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    AREA_KEY_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_MERGE_BASE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_HEAD_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    area_key: str
    kind: str
    page_token: str
    page_size: int
    file_path: str
    expected_merge_base: str
    expected_head: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., area_key: _Optional[str] = ..., kind: _Optional[str] = ..., page_token: _Optional[str] = ..., page_size: _Optional[int] = ..., file_path: _Optional[str] = ..., expected_merge_base: _Optional[str] = ..., expected_head: _Optional[str] = ...) -> None: ...

class ReleaseEvidenceFile(_message.Message):
    __slots__ = ("path", "old_path", "status", "lines_added", "lines_removed", "binary")
    PATH_FIELD_NUMBER: _ClassVar[int]
    OLD_PATH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LINES_ADDED_FIELD_NUMBER: _ClassVar[int]
    LINES_REMOVED_FIELD_NUMBER: _ClassVar[int]
    BINARY_FIELD_NUMBER: _ClassVar[int]
    path: str
    old_path: str
    status: str
    lines_added: int
    lines_removed: int
    binary: bool
    def __init__(self, path: _Optional[str] = ..., old_path: _Optional[str] = ..., status: _Optional[str] = ..., lines_added: _Optional[int] = ..., lines_removed: _Optional[int] = ..., binary: _Optional[bool] = ...) -> None: ...

class ReleaseEvidenceCommit(_message.Message):
    __slots__ = ("commit", "title", "author", "authored_at", "has_description")
    COMMIT_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    AUTHORED_AT_FIELD_NUMBER: _ClassVar[int]
    HAS_DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    commit: str
    title: str
    author: str
    authored_at: str
    has_description: bool
    def __init__(self, commit: _Optional[str] = ..., title: _Optional[str] = ..., author: _Optional[str] = ..., authored_at: _Optional[str] = ..., has_description: _Optional[bool] = ...) -> None: ...

class ReadAreaEvidenceResponse(_message.Message):
    __slots__ = ("files", "commits", "next_page_token", "total", "patch")
    FILES_FIELD_NUMBER: _ClassVar[int]
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PAGE_TOKEN_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FIELD_NUMBER: _ClassVar[int]
    PATCH_FIELD_NUMBER: _ClassVar[int]
    files: _containers.RepeatedCompositeFieldContainer[ReleaseEvidenceFile]
    commits: _containers.RepeatedCompositeFieldContainer[ReleaseEvidenceCommit]
    next_page_token: str
    total: int
    patch: str
    def __init__(self, files: _Optional[_Iterable[_Union[ReleaseEvidenceFile, _Mapping]]] = ..., commits: _Optional[_Iterable[_Union[ReleaseEvidenceCommit, _Mapping]]] = ..., next_page_token: _Optional[str] = ..., total: _Optional[int] = ..., patch: _Optional[str] = ...) -> None: ...

class MarkAreaRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "area_key", "highlighted", "excluded", "manual_summary", "clear_manual_summary", "expected_revision")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    AREA_KEY_FIELD_NUMBER: _ClassVar[int]
    HIGHLIGHTED_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_FIELD_NUMBER: _ClassVar[int]
    MANUAL_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    CLEAR_MANUAL_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    area_key: str
    highlighted: bool
    excluded: bool
    manual_summary: str
    clear_manual_summary: bool
    expected_revision: int
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., area_key: _Optional[str] = ..., highlighted: _Optional[bool] = ..., excluded: _Optional[bool] = ..., manual_summary: _Optional[str] = ..., clear_manual_summary: _Optional[bool] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UpdateThemesRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "expected_revision", "themes")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    THEMES_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    expected_revision: int
    themes: _containers.RepeatedCompositeFieldContainer[ReleaseTheme]
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., themes: _Optional[_Iterable[_Union[ReleaseTheme, _Mapping]]] = ...) -> None: ...

class EditSectionRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "section_id", "heading", "markdown", "expected_revision", "title_only", "title")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    SECTION_ID_FIELD_NUMBER: _ClassVar[int]
    HEADING_FIELD_NUMBER: _ClassVar[int]
    MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_ONLY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    section_id: str
    heading: str
    markdown: str
    expected_revision: int
    title_only: bool
    title: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., section_id: _Optional[str] = ..., heading: _Optional[str] = ..., markdown: _Optional[str] = ..., expected_revision: _Optional[int] = ..., title_only: _Optional[bool] = ..., title: _Optional[str] = ...) -> None: ...

class ResolveSectionProposalRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "section_id", "accept", "expected_revision")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    SECTION_ID_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    section_id: str
    accept: bool
    expected_revision: int
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., section_id: _Optional[str] = ..., accept: _Optional[bool] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReleasePrivacyFinding(_message.Message):
    __slots__ = ("id", "category", "excerpt", "section_id", "section_heading", "message", "resolution", "suggested_action")
    ID_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    EXCERPT_FIELD_NUMBER: _ClassVar[int]
    SECTION_ID_FIELD_NUMBER: _ClassVar[int]
    SECTION_HEADING_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    RESOLUTION_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_ACTION_FIELD_NUMBER: _ClassVar[int]
    id: str
    category: str
    excerpt: str
    section_id: str
    section_heading: str
    message: str
    resolution: str
    suggested_action: str
    def __init__(self, id: _Optional[str] = ..., category: _Optional[str] = ..., excerpt: _Optional[str] = ..., section_id: _Optional[str] = ..., section_heading: _Optional[str] = ..., message: _Optional[str] = ..., resolution: _Optional[str] = ..., suggested_action: _Optional[str] = ...) -> None: ...

class ReleasePrivacy(_message.Message):
    __slots__ = ("passed", "open", "findings", "checked_at", "body_digest")
    PASSED_FIELD_NUMBER: _ClassVar[int]
    OPEN_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    BODY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    passed: bool
    open: int
    findings: _containers.RepeatedCompositeFieldContainer[ReleasePrivacyFinding]
    checked_at: str
    body_digest: str
    def __init__(self, passed: _Optional[bool] = ..., open: _Optional[int] = ..., findings: _Optional[_Iterable[_Union[ReleasePrivacyFinding, _Mapping]]] = ..., checked_at: _Optional[str] = ..., body_digest: _Optional[str] = ...) -> None: ...

class ResolvePrivacyFindingRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "finding_id", "action", "expected_revision")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    FINDING_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    finding_id: str
    action: str
    expected_revision: int
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., finding_id: _Optional[str] = ..., action: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class SetReleaseVersionRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "version", "expected_revision")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    version: str
    expected_revision: int
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., version: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class StartAreaSummariesRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "request_key", "tier", "area_keys")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    AREA_KEYS_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    request_key: str
    tier: str
    area_keys: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., request_key: _Optional[str] = ..., tier: _Optional[str] = ..., area_keys: _Optional[_Iterable[str]] = ...) -> None: ...

class ProposeThemesRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "request_key", "note")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    request_key: str
    note: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., request_key: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class WriteDraftRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "request_key", "note")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    request_key: str
    note: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., request_key: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class RegenerateSectionRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "section_id", "request_key", "note")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    SECTION_ID_FIELD_NUMBER: _ClassVar[int]
    REQUEST_KEY_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    section_id: str
    request_key: str
    note: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., section_id: _Optional[str] = ..., request_key: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class DeskMovement(_message.Message):
    __slots__ = ("moved", "head_ref", "pinned_head", "current_head", "new_commits", "affected_area_keys", "base_moved", "pinned_base", "current_base", "checked_at", "rewritten", "detail")
    MOVED_FIELD_NUMBER: _ClassVar[int]
    HEAD_REF_FIELD_NUMBER: _ClassVar[int]
    PINNED_HEAD_FIELD_NUMBER: _ClassVar[int]
    CURRENT_HEAD_FIELD_NUMBER: _ClassVar[int]
    NEW_COMMITS_FIELD_NUMBER: _ClassVar[int]
    AFFECTED_AREA_KEYS_FIELD_NUMBER: _ClassVar[int]
    BASE_MOVED_FIELD_NUMBER: _ClassVar[int]
    PINNED_BASE_FIELD_NUMBER: _ClassVar[int]
    CURRENT_BASE_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    REWRITTEN_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    moved: bool
    head_ref: str
    pinned_head: str
    current_head: str
    new_commits: int
    affected_area_keys: _containers.RepeatedScalarFieldContainer[str]
    base_moved: bool
    pinned_base: str
    current_base: str
    checked_at: str
    rewritten: bool
    detail: str
    def __init__(self, moved: _Optional[bool] = ..., head_ref: _Optional[str] = ..., pinned_head: _Optional[str] = ..., current_head: _Optional[str] = ..., new_commits: _Optional[int] = ..., affected_area_keys: _Optional[_Iterable[str]] = ..., base_moved: _Optional[bool] = ..., pinned_base: _Optional[str] = ..., current_base: _Optional[str] = ..., checked_at: _Optional[str] = ..., rewritten: _Optional[bool] = ..., detail: _Optional[str] = ...) -> None: ...

class ListMovedCommitsResponse(_message.Message):
    __slots__ = ("commits", "truncated")
    COMMITS_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    commits: _containers.RepeatedCompositeFieldContainer[ReleaseEvidenceCommit]
    truncated: bool
    def __init__(self, commits: _Optional[_Iterable[_Union[ReleaseEvidenceCommit, _Mapping]]] = ..., truncated: _Optional[bool] = ...) -> None: ...

class PublishCapability(_message.Message):
    __slots__ = ("available", "state", "reason", "connection_state")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CONNECTION_STATE_FIELD_NUMBER: _ClassVar[int]
    available: bool
    state: str
    reason: str
    connection_state: str
    def __init__(self, available: _Optional[bool] = ..., state: _Optional[str] = ..., reason: _Optional[str] = ..., connection_state: _Optional[str] = ...) -> None: ...

class ReleaseHandoff(_message.Message):
    __slots__ = ("title", "body_markdown", "version", "suggested_version", "version_reason", "alternative_version", "alternative_reason", "destination", "compare_url", "copy_unlocked", "copy_locked_reason", "release_path", "release_file_exists", "body_digest", "github_publish", "word_count", "privacy", "repository_name")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    BODY_MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SUGGESTED_VERSION_FIELD_NUMBER: _ClassVar[int]
    VERSION_REASON_FIELD_NUMBER: _ClassVar[int]
    ALTERNATIVE_VERSION_FIELD_NUMBER: _ClassVar[int]
    ALTERNATIVE_REASON_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    COMPARE_URL_FIELD_NUMBER: _ClassVar[int]
    COPY_UNLOCKED_FIELD_NUMBER: _ClassVar[int]
    COPY_LOCKED_REASON_FIELD_NUMBER: _ClassVar[int]
    RELEASE_PATH_FIELD_NUMBER: _ClassVar[int]
    RELEASE_FILE_EXISTS_FIELD_NUMBER: _ClassVar[int]
    BODY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    GITHUB_PUBLISH_FIELD_NUMBER: _ClassVar[int]
    WORD_COUNT_FIELD_NUMBER: _ClassVar[int]
    PRIVACY_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_NAME_FIELD_NUMBER: _ClassVar[int]
    title: str
    body_markdown: str
    version: str
    suggested_version: str
    version_reason: str
    alternative_version: str
    alternative_reason: str
    destination: str
    compare_url: str
    copy_unlocked: bool
    copy_locked_reason: str
    release_path: str
    release_file_exists: bool
    body_digest: str
    github_publish: PublishCapability
    word_count: int
    privacy: ReleasePrivacy
    repository_name: str
    def __init__(self, title: _Optional[str] = ..., body_markdown: _Optional[str] = ..., version: _Optional[str] = ..., suggested_version: _Optional[str] = ..., version_reason: _Optional[str] = ..., alternative_version: _Optional[str] = ..., alternative_reason: _Optional[str] = ..., destination: _Optional[str] = ..., compare_url: _Optional[str] = ..., copy_unlocked: _Optional[bool] = ..., copy_locked_reason: _Optional[str] = ..., release_path: _Optional[str] = ..., release_file_exists: _Optional[bool] = ..., body_digest: _Optional[str] = ..., github_publish: _Optional[_Union[PublishCapability, _Mapping]] = ..., word_count: _Optional[int] = ..., privacy: _Optional[_Union[ReleasePrivacy, _Mapping]] = ..., repository_name: _Optional[str] = ...) -> None: ...

class SaveReleaseFileRequest(_message.Message):
    __slots__ = ("repository_id", "desk_id", "intent_id", "version", "expected_body_digest")
    REPOSITORY_ID_FIELD_NUMBER: _ClassVar[int]
    DESK_ID_FIELD_NUMBER: _ClassVar[int]
    INTENT_ID_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    repository_id: str
    desk_id: str
    intent_id: str
    version: str
    expected_body_digest: str
    def __init__(self, repository_id: _Optional[str] = ..., desk_id: _Optional[str] = ..., intent_id: _Optional[str] = ..., version: _Optional[str] = ..., expected_body_digest: _Optional[str] = ...) -> None: ...

class SaveReleaseFileResponse(_message.Message):
    __slots__ = ("path", "content_hash", "bytes_written", "staged", "timestamp")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    BYTES_WRITTEN_FIELD_NUMBER: _ClassVar[int]
    STAGED_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    path: str
    content_hash: str
    bytes_written: int
    staged: bool
    timestamp: str
    def __init__(self, path: _Optional[str] = ..., content_hash: _Optional[str] = ..., bytes_written: _Optional[int] = ..., staged: _Optional[bool] = ..., timestamp: _Optional[str] = ...) -> None: ...
