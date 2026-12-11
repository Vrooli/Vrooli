import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class FacetSpec(_message.Message):
    __slots__ = ("id", "label", "guidance", "retention_policy", "compaction_eligible", "resident_budget")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    GUIDANCE_FIELD_NUMBER: _ClassVar[int]
    RETENTION_POLICY_FIELD_NUMBER: _ClassVar[int]
    COMPACTION_ELIGIBLE_FIELD_NUMBER: _ClassVar[int]
    RESIDENT_BUDGET_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    guidance: str
    retention_policy: str
    compaction_eligible: bool
    resident_budget: int
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., guidance: _Optional[str] = ..., retention_policy: _Optional[str] = ..., compaction_eligible: _Optional[bool] = ..., resident_budget: _Optional[int] = ...) -> None: ...

class Scope(_message.Message):
    __slots__ = ("id", "label", "frontier_target", "wake_budget", "max_entry_lines", "facets", "wake_budget_chars", "max_entry_chars")
    ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    FRONTIER_TARGET_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_LINES_FIELD_NUMBER: _ClassVar[int]
    FACETS_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_CHARS_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_CHARS_FIELD_NUMBER: _ClassVar[int]
    id: str
    label: str
    frontier_target: int
    wake_budget: int
    max_entry_lines: int
    facets: _containers.RepeatedCompositeFieldContainer[FacetSpec]
    wake_budget_chars: int
    max_entry_chars: int
    def __init__(self, id: _Optional[str] = ..., label: _Optional[str] = ..., frontier_target: _Optional[int] = ..., wake_budget: _Optional[int] = ..., max_entry_lines: _Optional[int] = ..., facets: _Optional[_Iterable[_Union[FacetSpec, _Mapping]]] = ..., wake_budget_chars: _Optional[int] = ..., max_entry_chars: _Optional[int] = ...) -> None: ...

class CreateScopeRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: Scope
    def __init__(self, scope: _Optional[_Union[Scope, _Mapping]] = ...) -> None: ...

class CreateScopeResponse(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: Scope
    def __init__(self, scope: _Optional[_Union[Scope, _Mapping]] = ...) -> None: ...

class ListScopesRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: str
    def __init__(self, scope: _Optional[str] = ...) -> None: ...

class ListScopesResponse(_message.Message):
    __slots__ = ("scopes",)
    SCOPES_FIELD_NUMBER: _ClassVar[int]
    scopes: _containers.RepeatedCompositeFieldContainer[Scope]
    def __init__(self, scopes: _Optional[_Iterable[_Union[Scope, _Mapping]]] = ...) -> None: ...

class PolicySnapshot(_message.Message):
    __slots__ = ("frontier_target", "wake_budget_lines", "wake_budget_chars", "max_entry_lines", "max_entry_chars", "frontier_target_origin", "wake_budget_lines_origin", "wake_budget_chars_origin", "max_entry_lines_origin", "max_entry_chars_origin")
    FRONTIER_TARGET_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_LINES_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_CHARS_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_LINES_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_CHARS_FIELD_NUMBER: _ClassVar[int]
    FRONTIER_TARGET_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_LINES_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_CHARS_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_LINES_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_CHARS_ORIGIN_FIELD_NUMBER: _ClassVar[int]
    frontier_target: int
    wake_budget_lines: int
    wake_budget_chars: int
    max_entry_lines: int
    max_entry_chars: int
    frontier_target_origin: str
    wake_budget_lines_origin: str
    wake_budget_chars_origin: str
    max_entry_lines_origin: str
    max_entry_chars_origin: str
    def __init__(self, frontier_target: _Optional[int] = ..., wake_budget_lines: _Optional[int] = ..., wake_budget_chars: _Optional[int] = ..., max_entry_lines: _Optional[int] = ..., max_entry_chars: _Optional[int] = ..., frontier_target_origin: _Optional[str] = ..., wake_budget_lines_origin: _Optional[str] = ..., wake_budget_chars_origin: _Optional[str] = ..., max_entry_lines_origin: _Optional[str] = ..., max_entry_chars_origin: _Optional[str] = ...) -> None: ...

class GetPolicyRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: str
    def __init__(self, scope: _Optional[str] = ...) -> None: ...

class GetPolicyResponse(_message.Message):
    __slots__ = ("effective", "defaults", "liveness", "enrichment")
    EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    LIVENESS_FIELD_NUMBER: _ClassVar[int]
    ENRICHMENT_FIELD_NUMBER: _ClassVar[int]
    effective: PolicySnapshot
    defaults: PolicySnapshot
    liveness: CompactionLiveness
    enrichment: EnrichmentLiveness
    def __init__(self, effective: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., defaults: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., liveness: _Optional[_Union[CompactionLiveness, _Mapping]] = ..., enrichment: _Optional[_Union[EnrichmentLiveness, _Mapping]] = ...) -> None: ...

class EnrichmentLiveness(_message.Message):
    __slots__ = ("pending_embeddings", "pending_classifications", "oldest_pending_entry_at", "deferred_embeddings", "deferred_classifications")
    PENDING_EMBEDDINGS_FIELD_NUMBER: _ClassVar[int]
    PENDING_CLASSIFICATIONS_FIELD_NUMBER: _ClassVar[int]
    OLDEST_PENDING_ENTRY_AT_FIELD_NUMBER: _ClassVar[int]
    DEFERRED_EMBEDDINGS_FIELD_NUMBER: _ClassVar[int]
    DEFERRED_CLASSIFICATIONS_FIELD_NUMBER: _ClassVar[int]
    pending_embeddings: int
    pending_classifications: int
    oldest_pending_entry_at: str
    deferred_embeddings: int
    deferred_classifications: int
    def __init__(self, pending_embeddings: _Optional[int] = ..., pending_classifications: _Optional[int] = ..., oldest_pending_entry_at: _Optional[str] = ..., deferred_embeddings: _Optional[int] = ..., deferred_classifications: _Optional[int] = ...) -> None: ...

class CompactionLiveness(_message.Message):
    __slots__ = ("unsummarized_leaf_count", "oldest_unsummarized_leaf_at", "last_summary_at")
    UNSUMMARIZED_LEAF_COUNT_FIELD_NUMBER: _ClassVar[int]
    OLDEST_UNSUMMARIZED_LEAF_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_SUMMARY_AT_FIELD_NUMBER: _ClassVar[int]
    unsummarized_leaf_count: int
    oldest_unsummarized_leaf_at: str
    last_summary_at: str
    def __init__(self, unsummarized_leaf_count: _Optional[int] = ..., oldest_unsummarized_leaf_at: _Optional[str] = ..., last_summary_at: _Optional[str] = ...) -> None: ...

class SetPolicyRequest(_message.Message):
    __slots__ = ("scope", "frontier_target", "wake_budget_lines", "wake_budget_chars", "max_entry_lines", "max_entry_chars")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    FRONTIER_TARGET_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_LINES_FIELD_NUMBER: _ClassVar[int]
    WAKE_BUDGET_CHARS_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_LINES_FIELD_NUMBER: _ClassVar[int]
    MAX_ENTRY_CHARS_FIELD_NUMBER: _ClassVar[int]
    scope: str
    frontier_target: int
    wake_budget_lines: int
    wake_budget_chars: int
    max_entry_lines: int
    max_entry_chars: int
    def __init__(self, scope: _Optional[str] = ..., frontier_target: _Optional[int] = ..., wake_budget_lines: _Optional[int] = ..., wake_budget_chars: _Optional[int] = ..., max_entry_lines: _Optional[int] = ..., max_entry_chars: _Optional[int] = ...) -> None: ...

class SetPolicyResponse(_message.Message):
    __slots__ = ("effective", "defaults", "liveness")
    EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    LIVENESS_FIELD_NUMBER: _ClassVar[int]
    effective: PolicySnapshot
    defaults: PolicySnapshot
    liveness: CompactionLiveness
    def __init__(self, effective: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., defaults: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., liveness: _Optional[_Union[CompactionLiveness, _Mapping]] = ...) -> None: ...

class ResetPolicyRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: str
    def __init__(self, scope: _Optional[str] = ...) -> None: ...

class ResetPolicyResponse(_message.Message):
    __slots__ = ("effective", "defaults", "liveness")
    EFFECTIVE_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    LIVENESS_FIELD_NUMBER: _ClassVar[int]
    effective: PolicySnapshot
    defaults: PolicySnapshot
    liveness: CompactionLiveness
    def __init__(self, effective: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., defaults: _Optional[_Union[PolicySnapshot, _Mapping]] = ..., liveness: _Optional[_Union[CompactionLiveness, _Mapping]] = ...) -> None: ...

class CorpusGrant(_message.Message):
    __slots__ = ("principal_kind", "subject", "permissions", "expires_at", "provider", "issuer", "realm")
    PRINCIPAL_KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    PERMISSIONS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    PROVIDER_FIELD_NUMBER: _ClassVar[int]
    ISSUER_FIELD_NUMBER: _ClassVar[int]
    REALM_FIELD_NUMBER: _ClassVar[int]
    principal_kind: str
    subject: str
    permissions: _containers.RepeatedScalarFieldContainer[str]
    expires_at: _timestamp_pb2.Timestamp
    provider: str
    issuer: str
    realm: str
    def __init__(self, principal_kind: _Optional[str] = ..., subject: _Optional[str] = ..., permissions: _Optional[_Iterable[str]] = ..., expires_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., provider: _Optional[str] = ..., issuer: _Optional[str] = ..., realm: _Optional[str] = ...) -> None: ...

class CorpusAccessPolicy(_message.Message):
    __slots__ = ("mode", "tenant", "owner", "valid_until", "grants", "owner_provider", "owner_issuer", "owner_realm")
    MODE_FIELD_NUMBER: _ClassVar[int]
    TENANT_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    VALID_UNTIL_FIELD_NUMBER: _ClassVar[int]
    GRANTS_FIELD_NUMBER: _ClassVar[int]
    OWNER_PROVIDER_FIELD_NUMBER: _ClassVar[int]
    OWNER_ISSUER_FIELD_NUMBER: _ClassVar[int]
    OWNER_REALM_FIELD_NUMBER: _ClassVar[int]
    mode: str
    tenant: str
    owner: str
    valid_until: _timestamp_pb2.Timestamp
    grants: _containers.RepeatedCompositeFieldContainer[CorpusGrant]
    owner_provider: str
    owner_issuer: str
    owner_realm: str
    def __init__(self, mode: _Optional[str] = ..., tenant: _Optional[str] = ..., owner: _Optional[str] = ..., valid_until: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., grants: _Optional[_Iterable[_Union[CorpusGrant, _Mapping]]] = ..., owner_provider: _Optional[str] = ..., owner_issuer: _Optional[str] = ..., owner_realm: _Optional[str] = ...) -> None: ...

class GetCorpusAccessRequest(_message.Message):
    __slots__ = ("scope",)
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    scope: str
    def __init__(self, scope: _Optional[str] = ...) -> None: ...

class GetCorpusAccessResponse(_message.Message):
    __slots__ = ("policy", "revision")
    POLICY_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    policy: CorpusAccessPolicy
    revision: int
    def __init__(self, policy: _Optional[_Union[CorpusAccessPolicy, _Mapping]] = ..., revision: _Optional[int] = ...) -> None: ...

class ReplaceCorpusAccessRequest(_message.Message):
    __slots__ = ("scope", "policy", "expected_revision", "reason")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    POLICY_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    scope: str
    policy: CorpusAccessPolicy
    expected_revision: int
    reason: str
    def __init__(self, scope: _Optional[str] = ..., policy: _Optional[_Union[CorpusAccessPolicy, _Mapping]] = ..., expected_revision: _Optional[int] = ..., reason: _Optional[str] = ...) -> None: ...

class ReplaceCorpusAccessResponse(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: int
    def __init__(self, revision: _Optional[int] = ...) -> None: ...
