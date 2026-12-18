from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ListDistributionsRequest(_message.Message):
    __slots__ = ("scenario", "repository_context", "limit")
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    REPOSITORY_CONTEXT_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    scenario: str
    repository_context: str
    limit: int
    def __init__(self, scenario: _Optional[str] = ..., repository_context: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class ListDistributionsResponse(_message.Message):
    __slots__ = ("available", "source_of_truth", "freshness", "unavailable_reason", "distributions")
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_OF_TRUTH_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    DISTRIBUTIONS_FIELD_NUMBER: _ClassVar[int]
    available: bool
    source_of_truth: str
    freshness: str
    unavailable_reason: str
    distributions: _containers.RepeatedCompositeFieldContainer[Distribution]
    def __init__(self, available: _Optional[bool] = ..., source_of_truth: _Optional[str] = ..., freshness: _Optional[str] = ..., unavailable_reason: _Optional[str] = ..., distributions: _Optional[_Iterable[_Union[Distribution, _Mapping]]] = ...) -> None: ...

class GetDistributionDetailsRequest(_message.Message):
    __slots__ = ("distribution_id",)
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    def __init__(self, distribution_id: _Optional[str] = ...) -> None: ...

class Distribution(_message.Message):
    __slots__ = ("distribution_id", "scenario", "source_digest", "closure_digest", "recipe_digest", "policy_digest", "artifact_id", "artifact_digest", "verification_status", "verification_receipt", "deployment_manager_decision", "publication_status", "destination", "destination_revision", "readback_receipt", "drift_state", "source_of_truth", "source_timestamp", "freshness", "updated_at", "workflow_url", "target_kind", "target_id", "layout_profile")
    DISTRIBUTION_ID_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CLOSURE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECIPE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    POLICY_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    DEPLOYMENT_MANAGER_DECISION_FIELD_NUMBER: _ClassVar[int]
    PUBLICATION_STATUS_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_REVISION_FIELD_NUMBER: _ClassVar[int]
    READBACK_RECEIPT_FIELD_NUMBER: _ClassVar[int]
    DRIFT_STATE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_OF_TRUTH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_URL_FIELD_NUMBER: _ClassVar[int]
    TARGET_KIND_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    LAYOUT_PROFILE_FIELD_NUMBER: _ClassVar[int]
    distribution_id: str
    scenario: str
    source_digest: str
    closure_digest: str
    recipe_digest: str
    policy_digest: str
    artifact_id: str
    artifact_digest: str
    verification_status: str
    verification_receipt: str
    deployment_manager_decision: str
    publication_status: str
    destination: str
    destination_revision: str
    readback_receipt: str
    drift_state: str
    source_of_truth: str
    source_timestamp: str
    freshness: str
    updated_at: str
    workflow_url: str
    target_kind: str
    target_id: str
    layout_profile: str
    def __init__(self, distribution_id: _Optional[str] = ..., scenario: _Optional[str] = ..., source_digest: _Optional[str] = ..., closure_digest: _Optional[str] = ..., recipe_digest: _Optional[str] = ..., policy_digest: _Optional[str] = ..., artifact_id: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., verification_status: _Optional[str] = ..., verification_receipt: _Optional[str] = ..., deployment_manager_decision: _Optional[str] = ..., publication_status: _Optional[str] = ..., destination: _Optional[str] = ..., destination_revision: _Optional[str] = ..., readback_receipt: _Optional[str] = ..., drift_state: _Optional[str] = ..., source_of_truth: _Optional[str] = ..., source_timestamp: _Optional[str] = ..., freshness: _Optional[str] = ..., updated_at: _Optional[str] = ..., workflow_url: _Optional[str] = ..., target_kind: _Optional[str] = ..., target_id: _Optional[str] = ..., layout_profile: _Optional[str] = ...) -> None: ...

class DistributionDetails(_message.Message):
    __slots__ = ("distribution", "contents", "exclusions", "unresolved_obligations", "runtime_requirements", "handoff", "drift", "available", "unavailable_reason")
    DISTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    CONTENTS_FIELD_NUMBER: _ClassVar[int]
    EXCLUSIONS_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_OBLIGATIONS_FIELD_NUMBER: _ClassVar[int]
    RUNTIME_REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    HANDOFF_FIELD_NUMBER: _ClassVar[int]
    DRIFT_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    distribution: Distribution
    contents: _containers.RepeatedCompositeFieldContainer[DistributionContent]
    exclusions: _containers.RepeatedCompositeFieldContainer[DistributionExclusion]
    unresolved_obligations: _containers.RepeatedScalarFieldContainer[str]
    runtime_requirements: _containers.RepeatedScalarFieldContainer[str]
    handoff: PublicationHandoff
    drift: DistributionDrift
    available: bool
    unavailable_reason: str
    def __init__(self, distribution: _Optional[_Union[Distribution, _Mapping]] = ..., contents: _Optional[_Iterable[_Union[DistributionContent, _Mapping]]] = ..., exclusions: _Optional[_Iterable[_Union[DistributionExclusion, _Mapping]]] = ..., unresolved_obligations: _Optional[_Iterable[str]] = ..., runtime_requirements: _Optional[_Iterable[str]] = ..., handoff: _Optional[_Union[PublicationHandoff, _Mapping]] = ..., drift: _Optional[_Union[DistributionDrift, _Mapping]] = ..., available: _Optional[bool] = ..., unavailable_reason: _Optional[str] = ...) -> None: ...

class DistributionContent(_message.Message):
    __slots__ = ("path", "source_path", "category", "digest", "size_bytes")
    PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    DIGEST_FIELD_NUMBER: _ClassVar[int]
    SIZE_BYTES_FIELD_NUMBER: _ClassVar[int]
    path: str
    source_path: str
    category: str
    digest: str
    size_bytes: int
    def __init__(self, path: _Optional[str] = ..., source_path: _Optional[str] = ..., category: _Optional[str] = ..., digest: _Optional[str] = ..., size_bytes: _Optional[int] = ...) -> None: ...

class DistributionExclusion(_message.Message):
    __slots__ = ("path", "category", "safe_reason")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CATEGORY_FIELD_NUMBER: _ClassVar[int]
    SAFE_REASON_FIELD_NUMBER: _ClassVar[int]
    path: str
    category: str
    safe_reason: str
    def __init__(self, path: _Optional[str] = ..., category: _Optional[str] = ..., safe_reason: _Optional[str] = ...) -> None: ...

class PublicationHandoff(_message.Message):
    __slots__ = ("status", "artifact_id", "artifact_digest", "destination", "human_action", "readback_oracle", "preconditions", "approval_reference", "source_of_truth", "freshness")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_ID_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    HUMAN_ACTION_FIELD_NUMBER: _ClassVar[int]
    READBACK_ORACLE_FIELD_NUMBER: _ClassVar[int]
    PRECONDITIONS_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_OF_TRUTH_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    status: str
    artifact_id: str
    artifact_digest: str
    destination: str
    human_action: str
    readback_oracle: str
    preconditions: _containers.RepeatedScalarFieldContainer[str]
    approval_reference: str
    source_of_truth: str
    freshness: str
    def __init__(self, status: _Optional[str] = ..., artifact_id: _Optional[str] = ..., artifact_digest: _Optional[str] = ..., destination: _Optional[str] = ..., human_action: _Optional[str] = ..., readback_oracle: _Optional[str] = ..., preconditions: _Optional[_Iterable[str]] = ..., approval_reference: _Optional[str] = ..., source_of_truth: _Optional[str] = ..., freshness: _Optional[str] = ...) -> None: ...

class DistributionDrift(_message.Message):
    __slots__ = ("state", "source_changed", "destination_changed", "current_source_digest", "recorded_source_digest", "current_artifact_digest", "recorded_artifact_digest", "actions", "source_of_truth", "freshness")
    STATE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_CHANGED_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_CHANGED_FIELD_NUMBER: _ClassVar[int]
    CURRENT_SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECORDED_SOURCE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    CURRENT_ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    RECORDED_ARTIFACT_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_OF_TRUTH_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    state: str
    source_changed: bool
    destination_changed: bool
    current_source_digest: str
    recorded_source_digest: str
    current_artifact_digest: str
    recorded_artifact_digest: str
    actions: _containers.RepeatedScalarFieldContainer[str]
    source_of_truth: str
    freshness: str
    def __init__(self, state: _Optional[str] = ..., source_changed: _Optional[bool] = ..., destination_changed: _Optional[bool] = ..., current_source_digest: _Optional[str] = ..., recorded_source_digest: _Optional[str] = ..., current_artifact_digest: _Optional[str] = ..., recorded_artifact_digest: _Optional[str] = ..., actions: _Optional[_Iterable[str]] = ..., source_of_truth: _Optional[str] = ..., freshness: _Optional[str] = ...) -> None: ...
