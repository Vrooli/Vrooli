from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Commitment(_message.Message):
    __slots__ = ("id", "result", "definition_of_done", "promised_boundary", "timezone", "beneficiary", "assumptions", "scope_exclusions", "state", "risk", "acknowledgment_status", "created_at_unix_seconds", "updated_at_unix_seconds", "revision", "goal_id", "portfolio_ref", "upstream")
    ID_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_OF_DONE_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    BENEFICIARY_FIELD_NUMBER: _ClassVar[int]
    ASSUMPTIONS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_EXCLUSIONS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    RISK_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_REF_FIELD_NUMBER: _ClassVar[int]
    UPSTREAM_FIELD_NUMBER: _ClassVar[int]
    id: str
    result: str
    definition_of_done: str
    promised_boundary: str
    timezone: str
    beneficiary: str
    assumptions: str
    scope_exclusions: str
    state: str
    risk: str
    acknowledgment_status: str
    created_at_unix_seconds: int
    updated_at_unix_seconds: int
    revision: int
    goal_id: str
    portfolio_ref: str
    upstream: UpstreamChange
    def __init__(self, id: _Optional[str] = ..., result: _Optional[str] = ..., definition_of_done: _Optional[str] = ..., promised_boundary: _Optional[str] = ..., timezone: _Optional[str] = ..., beneficiary: _Optional[str] = ..., assumptions: _Optional[str] = ..., scope_exclusions: _Optional[str] = ..., state: _Optional[str] = ..., risk: _Optional[str] = ..., acknowledgment_status: _Optional[str] = ..., created_at_unix_seconds: _Optional[int] = ..., updated_at_unix_seconds: _Optional[int] = ..., revision: _Optional[int] = ..., goal_id: _Optional[str] = ..., portfolio_ref: _Optional[str] = ..., upstream: _Optional[_Union[UpstreamChange, _Mapping]] = ...) -> None: ...

class UpstreamChange(_message.Message):
    __slots__ = ("portfolio_ref", "kind", "boundary", "title")
    PORTFOLIO_REF_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    portfolio_ref: str
    kind: str
    boundary: str
    title: str
    def __init__(self, portfolio_ref: _Optional[str] = ..., kind: _Optional[str] = ..., boundary: _Optional[str] = ..., title: _Optional[str] = ...) -> None: ...

class CommitmentRevision(_message.Message):
    __slots__ = ("id", "commitment_id", "promised_boundary", "assumptions", "scope_exclusions", "reason", "acknowledgment_status", "created_at_unix_seconds", "revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    ASSUMPTIONS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_EXCLUSIONS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_UNIX_SECONDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    commitment_id: str
    promised_boundary: str
    assumptions: str
    scope_exclusions: str
    reason: str
    acknowledgment_status: str
    created_at_unix_seconds: int
    revision: int
    def __init__(self, id: _Optional[str] = ..., commitment_id: _Optional[str] = ..., promised_boundary: _Optional[str] = ..., assumptions: _Optional[str] = ..., scope_exclusions: _Optional[str] = ..., reason: _Optional[str] = ..., acknowledgment_status: _Optional[str] = ..., created_at_unix_seconds: _Optional[int] = ..., revision: _Optional[int] = ...) -> None: ...

class ListCommitmentsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListCommitmentsResponse(_message.Message):
    __slots__ = ("commitments",)
    COMMITMENTS_FIELD_NUMBER: _ClassVar[int]
    commitments: _containers.RepeatedCompositeFieldContainer[Commitment]
    def __init__(self, commitments: _Optional[_Iterable[_Union[Commitment, _Mapping]]] = ...) -> None: ...

class ListCommitmentRevisionsRequest(_message.Message):
    __slots__ = ("commitment_id",)
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    def __init__(self, commitment_id: _Optional[str] = ...) -> None: ...

class ListCommitmentRevisionsResponse(_message.Message):
    __slots__ = ("revisions",)
    REVISIONS_FIELD_NUMBER: _ClassVar[int]
    revisions: _containers.RepeatedCompositeFieldContainer[CommitmentRevision]
    def __init__(self, revisions: _Optional[_Iterable[_Union[CommitmentRevision, _Mapping]]] = ...) -> None: ...

class CreateCommitmentRequest(_message.Message):
    __slots__ = ("result", "definition_of_done", "promised_boundary", "timezone", "beneficiary", "assumptions", "scope_exclusions", "state", "goal_id", "portfolio_ref")
    RESULT_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_OF_DONE_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    TIMEZONE_FIELD_NUMBER: _ClassVar[int]
    BENEFICIARY_FIELD_NUMBER: _ClassVar[int]
    ASSUMPTIONS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_EXCLUSIONS_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_REF_FIELD_NUMBER: _ClassVar[int]
    result: str
    definition_of_done: str
    promised_boundary: str
    timezone: str
    beneficiary: str
    assumptions: str
    scope_exclusions: str
    state: str
    goal_id: str
    portfolio_ref: str
    def __init__(self, result: _Optional[str] = ..., definition_of_done: _Optional[str] = ..., promised_boundary: _Optional[str] = ..., timezone: _Optional[str] = ..., beneficiary: _Optional[str] = ..., assumptions: _Optional[str] = ..., scope_exclusions: _Optional[str] = ..., state: _Optional[str] = ..., goal_id: _Optional[str] = ..., portfolio_ref: _Optional[str] = ...) -> None: ...

class CreateCommitmentResponse(_message.Message):
    __slots__ = ("commitment",)
    COMMITMENT_FIELD_NUMBER: _ClassVar[int]
    commitment: Commitment
    def __init__(self, commitment: _Optional[_Union[Commitment, _Mapping]] = ...) -> None: ...

class UpdateCommitmentStateRequest(_message.Message):
    __slots__ = ("id", "state", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    state: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., state: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class UpdateCommitmentStateResponse(_message.Message):
    __slots__ = ("commitment",)
    COMMITMENT_FIELD_NUMBER: _ClassVar[int]
    commitment: Commitment
    def __init__(self, commitment: _Optional[_Union[Commitment, _Mapping]] = ...) -> None: ...

class ReviseCommitmentRequest(_message.Message):
    __slots__ = ("id", "promised_boundary", "assumptions", "scope_exclusions", "reason", "acknowledgment_status", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    PROMISED_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    ASSUMPTIONS_FIELD_NUMBER: _ClassVar[int]
    SCOPE_EXCLUSIONS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ACKNOWLEDGMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    promised_boundary: str
    assumptions: str
    scope_exclusions: str
    reason: str
    acknowledgment_status: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., promised_boundary: _Optional[str] = ..., assumptions: _Optional[str] = ..., scope_exclusions: _Optional[str] = ..., reason: _Optional[str] = ..., acknowledgment_status: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReviseCommitmentResponse(_message.Message):
    __slots__ = ("commitment", "revision")
    COMMITMENT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    commitment: Commitment
    revision: CommitmentRevision
    def __init__(self, commitment: _Optional[_Union[Commitment, _Mapping]] = ..., revision: _Optional[_Union[CommitmentRevision, _Mapping]] = ...) -> None: ...

class CommitmentWorkLinks(_message.Message):
    __slots__ = ("commitment_id", "work_item_ids", "revision")
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    work_item_ids: _containers.RepeatedScalarFieldContainer[str]
    revision: int
    def __init__(self, commitment_id: _Optional[str] = ..., work_item_ids: _Optional[_Iterable[str]] = ..., revision: _Optional[int] = ...) -> None: ...

class GetCommitmentWorkLinksRequest(_message.Message):
    __slots__ = ("commitment_id",)
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    def __init__(self, commitment_id: _Optional[str] = ...) -> None: ...

class GetCommitmentWorkLinksResponse(_message.Message):
    __slots__ = ("links",)
    LINKS_FIELD_NUMBER: _ClassVar[int]
    links: CommitmentWorkLinks
    def __init__(self, links: _Optional[_Union[CommitmentWorkLinks, _Mapping]] = ...) -> None: ...

class ReplaceCommitmentWorkLinksRequest(_message.Message):
    __slots__ = ("commitment_id", "work_item_ids", "expected_revision")
    COMMITMENT_ID_FIELD_NUMBER: _ClassVar[int]
    WORK_ITEM_IDS_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    commitment_id: str
    work_item_ids: _containers.RepeatedScalarFieldContainer[str]
    expected_revision: int
    def __init__(self, commitment_id: _Optional[str] = ..., work_item_ids: _Optional[_Iterable[str]] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ReplaceCommitmentWorkLinksResponse(_message.Message):
    __slots__ = ("links",)
    LINKS_FIELD_NUMBER: _ClassVar[int]
    links: CommitmentWorkLinks
    def __init__(self, links: _Optional[_Union[CommitmentWorkLinks, _Mapping]] = ...) -> None: ...

class LinkCommitmentRequest(_message.Message):
    __slots__ = ("id", "goal_id", "portfolio_ref", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    GOAL_ID_FIELD_NUMBER: _ClassVar[int]
    PORTFOLIO_REF_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    goal_id: str
    portfolio_ref: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., goal_id: _Optional[str] = ..., portfolio_ref: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class LinkCommitmentResponse(_message.Message):
    __slots__ = ("commitment",)
    COMMITMENT_FIELD_NUMBER: _ClassVar[int]
    commitment: Commitment
    def __init__(self, commitment: _Optional[_Union[Commitment, _Mapping]] = ...) -> None: ...

class ResolveUpstreamChangeRequest(_message.Message):
    __slots__ = ("id", "choice", "expected_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    CHOICE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    choice: str
    expected_revision: int
    def __init__(self, id: _Optional[str] = ..., choice: _Optional[str] = ..., expected_revision: _Optional[int] = ...) -> None: ...

class ResolveUpstreamChangeResponse(_message.Message):
    __slots__ = ("commitment", "revision")
    COMMITMENT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    commitment: Commitment
    revision: CommitmentRevision
    def __init__(self, commitment: _Optional[_Union[Commitment, _Mapping]] = ..., revision: _Optional[_Union[CommitmentRevision, _Mapping]] = ...) -> None: ...

class ListCommitmentsForWorkRequest(_message.Message):
    __slots__ = ("work_item_id",)
    WORK_ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    work_item_id: str
    def __init__(self, work_item_id: _Optional[str] = ...) -> None: ...

class ListCommitmentsForWorkResponse(_message.Message):
    __slots__ = ("commitments",)
    COMMITMENTS_FIELD_NUMBER: _ClassVar[int]
    commitments: _containers.RepeatedCompositeFieldContainer[Commitment]
    def __init__(self, commitments: _Optional[_Iterable[_Union[Commitment, _Mapping]]] = ...) -> None: ...
