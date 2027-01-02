from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ApplicationAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    APPLICATION_ACTION_UNSPECIFIED: _ClassVar[ApplicationAction]
    APPLICATION_ACTION_ACCEPT_MAPPING: _ClassVar[ApplicationAction]
    APPLICATION_ACTION_DISPATCH: _ClassVar[ApplicationAction]
    APPLICATION_ACTION_RECONCILE: _ClassVar[ApplicationAction]
    APPLICATION_ACTION_CANCEL: _ClassVar[ApplicationAction]
APPLICATION_ACTION_UNSPECIFIED: ApplicationAction
APPLICATION_ACTION_ACCEPT_MAPPING: ApplicationAction
APPLICATION_ACTION_DISPATCH: ApplicationAction
APPLICATION_ACTION_RECONCILE: ApplicationAction
APPLICATION_ACTION_CANCEL: ApplicationAction

class ListProposalsRequest(_message.Message):
    __slots__ = ("world_id", "cursor")
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    CURSOR_FIELD_NUMBER: _ClassVar[int]
    world_id: str
    cursor: str
    def __init__(self, world_id: _Optional[str] = ..., cursor: _Optional[str] = ...) -> None: ...

class ListProposalsResponse(_message.Message):
    __slots__ = ("proposals", "next_cursor")
    PROPOSALS_FIELD_NUMBER: _ClassVar[int]
    NEXT_CURSOR_FIELD_NUMBER: _ClassVar[int]
    proposals: _containers.RepeatedCompositeFieldContainer[ProposalSummary]
    next_cursor: str
    def __init__(self, proposals: _Optional[_Iterable[_Union[ProposalSummary, _Mapping]]] = ..., next_cursor: _Optional[str] = ...) -> None: ...

class ProposalSummary(_message.Message):
    __slots__ = ("id", "revision", "title", "world_id", "world_revision", "created_at", "state", "entry_count", "manifest_digest")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    WORLD_REVISION_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    ENTRY_COUNT_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    title: str
    world_id: str
    world_revision: int
    created_at: str
    state: str
    entry_count: int
    manifest_digest: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., title: _Optional[str] = ..., world_id: _Optional[str] = ..., world_revision: _Optional[int] = ..., created_at: _Optional[str] = ..., state: _Optional[str] = ..., entry_count: _Optional[int] = ..., manifest_digest: _Optional[str] = ...) -> None: ...

class GetProposalRequest(_message.Message):
    __slots__ = ("id", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class ReadContentRequest(_message.Message):
    __slots__ = ("id", "revision", "path", "base", "offset", "expected_digest")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    BASE_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    path: str
    base: bool
    offset: int
    expected_digest: str
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., path: _Optional[str] = ..., base: _Optional[bool] = ..., offset: _Optional[int] = ..., expected_digest: _Optional[str] = ...) -> None: ...

class ReadContentResponse(_message.Message):
    __slots__ = ("text", "digest", "mode", "next_offset", "size", "absent")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    NEXT_OFFSET_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    ABSENT_FIELD_NUMBER: _ClassVar[int]
    text: str
    digest: str
    mode: str
    next_offset: int
    size: int
    absent: bool
    def __init__(self, text: _Optional[str] = ..., digest: _Optional[str] = ..., mode: _Optional[str] = ..., next_offset: _Optional[int] = ..., size: _Optional[int] = ..., absent: _Optional[bool] = ...) -> None: ...

class EntryInput(_message.Message):
    __slots__ = ("path", "text", "remove", "base_digest", "base_mode", "requires")
    PATH_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    REMOVE_FIELD_NUMBER: _ClassVar[int]
    BASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    BASE_MODE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_FIELD_NUMBER: _ClassVar[int]
    path: str
    text: str
    remove: bool
    base_digest: str
    base_mode: str
    requires: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, path: _Optional[str] = ..., text: _Optional[str] = ..., remove: _Optional[bool] = ..., base_digest: _Optional[str] = ..., base_mode: _Optional[str] = ..., requires: _Optional[_Iterable[str]] = ...) -> None: ...

class ReviseProposalRequest(_message.Message):
    __slots__ = ("request_id", "id", "expected_revision", "world_id", "world_revision", "title", "rationale", "plan_ref", "entries", "acceptance")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    WORLD_ID_FIELD_NUMBER: _ClassVar[int]
    WORLD_REVISION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    PLAN_REF_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    ACCEPTANCE_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    id: str
    expected_revision: int
    world_id: str
    world_revision: int
    title: str
    rationale: str
    plan_ref: str
    entries: _containers.RepeatedCompositeFieldContainer[EntryInput]
    acceptance: str
    def __init__(self, request_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., world_id: _Optional[str] = ..., world_revision: _Optional[int] = ..., title: _Optional[str] = ..., rationale: _Optional[str] = ..., plan_ref: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[EntryInput, _Mapping]]] = ..., acceptance: _Optional[str] = ...) -> None: ...

class Entry(_message.Message):
    __slots__ = ("path", "owner", "kind", "operation", "base_digest", "base_mode", "base_size", "digest", "size", "requires", "findings")
    PATH_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    OPERATION_FIELD_NUMBER: _ClassVar[int]
    BASE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    BASE_MODE_FIELD_NUMBER: _ClassVar[int]
    BASE_SIZE_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    SIZE_FIELD_NUMBER: _ClassVar[int]
    REQUIRES_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    path: str
    owner: str
    kind: str
    operation: str
    base_digest: str
    base_mode: str
    base_size: int
    digest: str
    size: int
    requires: _containers.RepeatedScalarFieldContainer[str]
    findings: _containers.RepeatedCompositeFieldContainer[Finding]
    def __init__(self, path: _Optional[str] = ..., owner: _Optional[str] = ..., kind: _Optional[str] = ..., operation: _Optional[str] = ..., base_digest: _Optional[str] = ..., base_mode: _Optional[str] = ..., base_size: _Optional[int] = ..., digest: _Optional[str] = ..., size: _Optional[int] = ..., requires: _Optional[_Iterable[str]] = ..., findings: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ...) -> None: ...

class Finding(_message.Message):
    __slots__ = ("severity", "code", "message")
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    severity: str
    code: str
    message: str
    def __init__(self, severity: _Optional[str] = ..., code: _Optional[str] = ..., message: _Optional[str] = ...) -> None: ...

class Proposal(_message.Message):
    __slots__ = ("summary", "repository", "parent_revision", "rationale", "plan_ref", "entries", "selection", "receipts", "head_revision", "acceptance", "author", "limitations")
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_FIELD_NUMBER: _ClassVar[int]
    PARENT_REVISION_FIELD_NUMBER: _ClassVar[int]
    RATIONALE_FIELD_NUMBER: _ClassVar[int]
    PLAN_REF_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    SELECTION_FIELD_NUMBER: _ClassVar[int]
    RECEIPTS_FIELD_NUMBER: _ClassVar[int]
    HEAD_REVISION_FIELD_NUMBER: _ClassVar[int]
    ACCEPTANCE_FIELD_NUMBER: _ClassVar[int]
    AUTHOR_FIELD_NUMBER: _ClassVar[int]
    LIMITATIONS_FIELD_NUMBER: _ClassVar[int]
    summary: ProposalSummary
    repository: str
    parent_revision: int
    rationale: str
    plan_ref: str
    entries: _containers.RepeatedCompositeFieldContainer[Entry]
    selection: Selection
    receipts: _containers.RepeatedCompositeFieldContainer[EntryReceipt]
    head_revision: int
    acceptance: str
    author: str
    limitations: _containers.RepeatedCompositeFieldContainer[Finding]
    def __init__(self, summary: _Optional[_Union[ProposalSummary, _Mapping]] = ..., repository: _Optional[str] = ..., parent_revision: _Optional[int] = ..., rationale: _Optional[str] = ..., plan_ref: _Optional[str] = ..., entries: _Optional[_Iterable[_Union[Entry, _Mapping]]] = ..., selection: _Optional[_Union[Selection, _Mapping]] = ..., receipts: _Optional[_Iterable[_Union[EntryReceipt, _Mapping]]] = ..., head_revision: _Optional[int] = ..., acceptance: _Optional[str] = ..., author: _Optional[str] = ..., limitations: _Optional[_Iterable[_Union[Finding, _Mapping]]] = ...) -> None: ...

class ReviewSelectionRequest(_message.Message):
    __slots__ = ("request_id", "id", "revision", "manifest_digest", "paths", "note")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_DIGEST_FIELD_NUMBER: _ClassVar[int]
    PATHS_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    id: str
    revision: int
    manifest_digest: str
    paths: _containers.RepeatedScalarFieldContainer[str]
    note: str
    def __init__(self, request_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ..., manifest_digest: _Optional[str] = ..., paths: _Optional[_Iterable[str]] = ..., note: _Optional[str] = ...) -> None: ...

class Selection(_message.Message):
    __slots__ = ("digest", "paths", "reviewed_at", "note", "reviewer")
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    PATHS_FIELD_NUMBER: _ClassVar[int]
    REVIEWED_AT_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    REVIEWER_FIELD_NUMBER: _ClassVar[int]
    digest: str
    paths: _containers.RepeatedScalarFieldContainer[str]
    reviewed_at: str
    note: str
    reviewer: str
    def __init__(self, digest: _Optional[str] = ..., paths: _Optional[_Iterable[str]] = ..., reviewed_at: _Optional[str] = ..., note: _Optional[str] = ..., reviewer: _Optional[str] = ...) -> None: ...

class ApplySelectionRequest(_message.Message):
    __slots__ = ("request_id", "id", "revision", "selection_digest", "action", "grant_ref")
    REQUEST_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    SELECTION_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    GRANT_REF_FIELD_NUMBER: _ClassVar[int]
    request_id: str
    id: str
    revision: int
    selection_digest: str
    action: ApplicationAction
    grant_ref: str
    def __init__(self, request_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ..., selection_digest: _Optional[str] = ..., action: _Optional[_Union[ApplicationAction, str]] = ..., grant_ref: _Optional[str] = ...) -> None: ...

class EntryReceipt(_message.Message):
    __slots__ = ("path", "operation_id", "state", "receipt_ref", "detail", "updated_at")
    PATH_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_REF_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    path: str
    operation_id: str
    state: str
    receipt_ref: str
    detail: str
    updated_at: str
    def __init__(self, path: _Optional[str] = ..., operation_id: _Optional[str] = ..., state: _Optional[str] = ..., receipt_ref: _Optional[str] = ..., detail: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...
