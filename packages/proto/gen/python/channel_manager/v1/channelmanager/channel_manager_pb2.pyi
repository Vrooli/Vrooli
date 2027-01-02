from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class GetOverviewRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class Identity(_message.Message):
    __slots__ = ("id", "platform_id", "purpose", "environment_ref", "credential_ref", "status", "lane_grants", "handle", "display_label", "lifecycle", "automation_mode")
    ID_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_ID_FIELD_NUMBER: _ClassVar[int]
    PURPOSE_FIELD_NUMBER: _ClassVar[int]
    ENVIRONMENT_REF_FIELD_NUMBER: _ClassVar[int]
    CREDENTIAL_REF_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    LANE_GRANTS_FIELD_NUMBER: _ClassVar[int]
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_LABEL_FIELD_NUMBER: _ClassVar[int]
    LIFECYCLE_FIELD_NUMBER: _ClassVar[int]
    AUTOMATION_MODE_FIELD_NUMBER: _ClassVar[int]
    id: str
    platform_id: str
    purpose: str
    environment_ref: str
    credential_ref: str
    status: str
    lane_grants: _containers.RepeatedScalarFieldContainer[str]
    handle: str
    display_label: str
    lifecycle: str
    automation_mode: str
    def __init__(self, id: _Optional[str] = ..., platform_id: _Optional[str] = ..., purpose: _Optional[str] = ..., environment_ref: _Optional[str] = ..., credential_ref: _Optional[str] = ..., status: _Optional[str] = ..., lane_grants: _Optional[_Iterable[str]] = ..., handle: _Optional[str] = ..., display_label: _Optional[str] = ..., lifecycle: _Optional[str] = ..., automation_mode: _Optional[str] = ...) -> None: ...

class Action(_message.Message):
    __slots__ = ("id", "identity_id", "kind", "window", "status", "rolled_count")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    WINDOW_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ROLLED_COUNT_FIELD_NUMBER: _ClassVar[int]
    id: str
    identity_id: str
    kind: str
    window: str
    status: str
    rolled_count: int
    def __init__(self, id: _Optional[str] = ..., identity_id: _Optional[str] = ..., kind: _Optional[str] = ..., window: _Optional[str] = ..., status: _Optional[str] = ..., rolled_count: _Optional[int] = ...) -> None: ...

class GetOverviewResponse(_message.Message):
    __slots__ = ("identities", "actions")
    IDENTITIES_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    identities: _containers.RepeatedCompositeFieldContainer[Identity]
    actions: _containers.RepeatedCompositeFieldContainer[Action]
    def __init__(self, identities: _Optional[_Iterable[_Union[Identity, _Mapping]]] = ..., actions: _Optional[_Iterable[_Union[Action, _Mapping]]] = ...) -> None: ...

class GetManualHandoffRecordsRequest(_message.Message):
    __slots__ = ("draft_ids",)
    DRAFT_IDS_FIELD_NUMBER: _ClassVar[int]
    draft_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, draft_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class ManualReleaseRecord(_message.Message):
    __slots__ = ("id", "draft_id", "status", "platform_post_id", "published_url", "completed_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_POST_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_URL_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    status: str
    platform_post_id: str
    published_url: str
    completed_at: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., status: _Optional[str] = ..., platform_post_id: _Optional[str] = ..., published_url: _Optional[str] = ..., completed_at: _Optional[str] = ...) -> None: ...

class ManualMetricSample(_message.Message):
    __slots__ = ("id", "release_id", "draft_id", "metric", "value", "observed_at", "delivery_status")
    ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    METRIC_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    id: str
    release_id: str
    draft_id: str
    metric: str
    value: float
    observed_at: str
    delivery_status: str
    def __init__(self, id: _Optional[str] = ..., release_id: _Optional[str] = ..., draft_id: _Optional[str] = ..., metric: _Optional[str] = ..., value: _Optional[float] = ..., observed_at: _Optional[str] = ..., delivery_status: _Optional[str] = ...) -> None: ...

class GetManualHandoffRecordsResponse(_message.Message):
    __slots__ = ("releases", "metric_samples", "draft_ids")
    RELEASES_FIELD_NUMBER: _ClassVar[int]
    METRIC_SAMPLES_FIELD_NUMBER: _ClassVar[int]
    DRAFT_IDS_FIELD_NUMBER: _ClassVar[int]
    releases: _containers.RepeatedCompositeFieldContainer[ManualReleaseRecord]
    metric_samples: _containers.RepeatedCompositeFieldContainer[ManualMetricSample]
    draft_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, releases: _Optional[_Iterable[_Union[ManualReleaseRecord, _Mapping]]] = ..., metric_samples: _Optional[_Iterable[_Union[ManualMetricSample, _Mapping]]] = ..., draft_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class GetEligibilityRequest(_message.Message):
    __slots__ = ("identity_id", "lane", "destination", "action", "format_kind", "route")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    FORMAT_KIND_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    lane: str
    destination: str
    action: str
    format_kind: str
    route: str
    def __init__(self, identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., destination: _Optional[str] = ..., action: _Optional[str] = ..., format_kind: _Optional[str] = ..., route: _Optional[str] = ...) -> None: ...

class GetEligibilityResponse(_message.Message):
    __slots__ = ("eligibility", "reason", "identity_revision", "destination", "route", "checked_at", "expires_at", "repair", "platform_id", "action", "format_kind", "supported_formats", "descriptor_captured_at", "source_references", "daily_ceiling", "attested_at", "lane")
    ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_REVISION_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    REPAIR_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    FORMAT_KIND_FIELD_NUMBER: _ClassVar[int]
    SUPPORTED_FORMATS_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTOR_CAPTURED_AT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REFERENCES_FIELD_NUMBER: _ClassVar[int]
    DAILY_CEILING_FIELD_NUMBER: _ClassVar[int]
    ATTESTED_AT_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    eligibility: str
    reason: str
    identity_revision: str
    destination: str
    route: str
    checked_at: str
    expires_at: str
    repair: str
    platform_id: str
    action: str
    format_kind: str
    supported_formats: _containers.RepeatedScalarFieldContainer[str]
    descriptor_captured_at: str
    source_references: _containers.RepeatedScalarFieldContainer[str]
    daily_ceiling: int
    attested_at: str
    lane: str
    def __init__(self, eligibility: _Optional[str] = ..., reason: _Optional[str] = ..., identity_revision: _Optional[str] = ..., destination: _Optional[str] = ..., route: _Optional[str] = ..., checked_at: _Optional[str] = ..., expires_at: _Optional[str] = ..., repair: _Optional[str] = ..., platform_id: _Optional[str] = ..., action: _Optional[str] = ..., format_kind: _Optional[str] = ..., supported_formats: _Optional[_Iterable[str]] = ..., descriptor_captured_at: _Optional[str] = ..., source_references: _Optional[_Iterable[str]] = ..., daily_ceiling: _Optional[int] = ..., attested_at: _Optional[str] = ..., lane: _Optional[str] = ...) -> None: ...

class SubmitReleaseRequest(_message.Message):
    __slots__ = ("identity_id", "lane", "draft_id", "idempotency_key", "asset_ids", "disclosure_visible", "draft_revision_id", "package_digest", "decision_id")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ASSET_IDS_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_VISIBLE_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    lane: str
    draft_id: str
    idempotency_key: str
    asset_ids: _containers.RepeatedScalarFieldContainer[str]
    disclosure_visible: bool
    draft_revision_id: str
    package_digest: str
    decision_id: str
    def __init__(self, identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., draft_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., asset_ids: _Optional[_Iterable[str]] = ..., disclosure_visible: _Optional[bool] = ..., draft_revision_id: _Optional[str] = ..., package_digest: _Optional[str] = ..., decision_id: _Optional[str] = ...) -> None: ...

class ReleaseReceipt(_message.Message):
    __slots__ = ("id", "draft_id", "action_id", "status", "platform_post_id", "published_url", "first_comment_status", "draft_revision_id", "package_digest", "decision_id", "scheduled_at", "attempt_id", "next_action", "outcome_source", "delivery_status", "observation_id", "preview", "published_at", "attempt_status", "delivery_error", "observations", "approved_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_POST_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_URL_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTION_FIELD_NUMBER: _ClassVar[int]
    OUTCOME_SOURCE_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_ID_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_STATUS_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_ERROR_FIELD_NUMBER: _ClassVar[int]
    OBSERVATIONS_FIELD_NUMBER: _ClassVar[int]
    APPROVED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    action_id: str
    status: str
    platform_post_id: str
    published_url: str
    first_comment_status: str
    draft_revision_id: str
    package_digest: str
    decision_id: str
    scheduled_at: str
    attempt_id: str
    next_action: str
    outcome_source: str
    delivery_status: str
    observation_id: str
    preview: ReleasePreview
    published_at: str
    attempt_status: str
    delivery_error: str
    observations: _containers.RepeatedCompositeFieldContainer[ReleaseObservation]
    approved_at: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., action_id: _Optional[str] = ..., status: _Optional[str] = ..., platform_post_id: _Optional[str] = ..., published_url: _Optional[str] = ..., first_comment_status: _Optional[str] = ..., draft_revision_id: _Optional[str] = ..., package_digest: _Optional[str] = ..., decision_id: _Optional[str] = ..., scheduled_at: _Optional[str] = ..., attempt_id: _Optional[str] = ..., next_action: _Optional[str] = ..., outcome_source: _Optional[str] = ..., delivery_status: _Optional[str] = ..., observation_id: _Optional[str] = ..., preview: _Optional[_Union[ReleasePreview, _Mapping]] = ..., published_at: _Optional[str] = ..., attempt_status: _Optional[str] = ..., delivery_error: _Optional[str] = ..., observations: _Optional[_Iterable[_Union[ReleaseObservation, _Mapping]]] = ..., approved_at: _Optional[str] = ...) -> None: ...

class ReleaseObservation(_message.Message):
    __slots__ = ("id", "source", "observed_at", "published_at", "delivery_status", "first_comment_status")
    ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    DELIVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    id: str
    source: str
    observed_at: str
    published_at: str
    delivery_status: str
    first_comment_status: str
    def __init__(self, id: _Optional[str] = ..., source: _Optional[str] = ..., observed_at: _Optional[str] = ..., published_at: _Optional[str] = ..., delivery_status: _Optional[str] = ..., first_comment_status: _Optional[str] = ...) -> None: ...

class SubmitReleaseResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: ReleaseReceipt
    def __init__(self, receipt: _Optional[_Union[ReleaseReceipt, _Mapping]] = ...) -> None: ...

class DeliverReleaseOutcomeRequest(_message.Message):
    __slots__ = ("release_id",)
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    def __init__(self, release_id: _Optional[str] = ...) -> None: ...

class DeliverReleaseOutcomeResponse(_message.Message):
    __slots__ = ("delivery_status",)
    DELIVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    delivery_status: str
    def __init__(self, delivery_status: _Optional[str] = ...) -> None: ...

class DeliverMetricSampleRequest(_message.Message):
    __slots__ = ("sample_id",)
    SAMPLE_ID_FIELD_NUMBER: _ClassVar[int]
    sample_id: str
    def __init__(self, sample_id: _Optional[str] = ...) -> None: ...

class DeliverMetricSampleResponse(_message.Message):
    __slots__ = ("delivery_status",)
    DELIVERY_STATUS_FIELD_NUMBER: _ClassVar[int]
    delivery_status: str
    def __init__(self, delivery_status: _Optional[str] = ...) -> None: ...

class AssignAutomationRequest(_message.Message):
    __slots__ = ("identity_id", "session_profile_ref", "enabled_action_kinds", "operator_note", "workflow_ref", "consumer_profile_key")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    SESSION_PROFILE_REF_FIELD_NUMBER: _ClassVar[int]
    ENABLED_ACTION_KINDS_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_NOTE_FIELD_NUMBER: _ClassVar[int]
    WORKFLOW_REF_FIELD_NUMBER: _ClassVar[int]
    CONSUMER_PROFILE_KEY_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    session_profile_ref: str
    enabled_action_kinds: _containers.RepeatedScalarFieldContainer[str]
    operator_note: str
    workflow_ref: str
    consumer_profile_key: str
    def __init__(self, identity_id: _Optional[str] = ..., session_profile_ref: _Optional[str] = ..., enabled_action_kinds: _Optional[_Iterable[str]] = ..., operator_note: _Optional[str] = ..., workflow_ref: _Optional[str] = ..., consumer_profile_key: _Optional[str] = ...) -> None: ...

class AssignAutomationResponse(_message.Message):
    __slots__ = ("identity_id",)
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    def __init__(self, identity_id: _Optional[str] = ...) -> None: ...

class DispatchBrowserActionRequest(_message.Message):
    __slots__ = ("action_id",)
    ACTION_ID_FIELD_NUMBER: _ClassVar[int]
    action_id: str
    def __init__(self, action_id: _Optional[str] = ...) -> None: ...

class DispatchBrowserActionResponse(_message.Message):
    __slots__ = ("execution_id",)
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    def __init__(self, execution_id: _Optional[str] = ...) -> None: ...

class GetBrowserExecutionReviewRequest(_message.Message):
    __slots__ = ("action_id",)
    ACTION_ID_FIELD_NUMBER: _ClassVar[int]
    action_id: str
    def __init__(self, action_id: _Optional[str] = ...) -> None: ...

class GetBrowserExecutionReviewResponse(_message.Message):
    __slots__ = ("execution_id", "status", "failure", "artifact_refs")
    EXECUTION_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    ARTIFACT_REFS_FIELD_NUMBER: _ClassVar[int]
    execution_id: str
    status: str
    failure: str
    artifact_refs: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, execution_id: _Optional[str] = ..., status: _Optional[str] = ..., failure: _Optional[str] = ..., artifact_refs: _Optional[_Iterable[str]] = ...) -> None: ...

class ActivateIdentityRequest(_message.Message):
    __slots__ = ("identity_id", "destination", "lanes", "proof_ref", "expires_at", "expected_revision", "disconnect", "workspace_profile_id")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    LANES_FIELD_NUMBER: _ClassVar[int]
    PROOF_REF_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DISCONNECT_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_PROFILE_ID_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    destination: str
    lanes: _containers.RepeatedScalarFieldContainer[str]
    proof_ref: str
    expires_at: str
    expected_revision: str
    disconnect: bool
    workspace_profile_id: str
    def __init__(self, identity_id: _Optional[str] = ..., destination: _Optional[str] = ..., lanes: _Optional[_Iterable[str]] = ..., proof_ref: _Optional[str] = ..., expires_at: _Optional[str] = ..., expected_revision: _Optional[str] = ..., disconnect: _Optional[bool] = ..., workspace_profile_id: _Optional[str] = ...) -> None: ...

class GetReleaseRequest(_message.Message):
    __slots__ = ("release_id", "idempotency_key")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    idempotency_key: str
    def __init__(self, release_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class WorkspaceReleaseRequest(_message.Message):
    __slots__ = ("post_id", "workspace_revision", "identity_id", "lane", "expires_at", "scheduled_at", "package_digest", "idempotency_key")
    POST_ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_REVISION_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_AT_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    post_id: int
    workspace_revision: int
    identity_id: str
    lane: str
    expires_at: str
    scheduled_at: str
    package_digest: str
    idempotency_key: str
    def __init__(self, post_id: _Optional[int] = ..., workspace_revision: _Optional[int] = ..., identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., expires_at: _Optional[str] = ..., scheduled_at: _Optional[str] = ..., package_digest: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ReleaseControlRequest(_message.Message):
    __slots__ = ("release_id", "package_digest")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    package_digest: str
    def __init__(self, release_id: _Optional[str] = ..., package_digest: _Optional[str] = ...) -> None: ...

class ReportPublicationRequest(_message.Message):
    __slots__ = ("release_id", "attempt_id", "platform_post_id", "published_url", "published_at", "first_comment_status", "first_comment_evidence")
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_POST_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_URL_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    release_id: str
    attempt_id: str
    platform_post_id: str
    published_url: str
    published_at: str
    first_comment_status: str
    first_comment_evidence: str
    def __init__(self, release_id: _Optional[str] = ..., attempt_id: _Optional[str] = ..., platform_post_id: _Optional[str] = ..., published_url: _Optional[str] = ..., published_at: _Optional[str] = ..., first_comment_status: _Optional[str] = ..., first_comment_evidence: _Optional[str] = ...) -> None: ...

class ReleasePreview(_message.Message):
    __slots__ = ("body", "title", "destination_url", "destination", "route", "identity_id", "identity_revision", "lane", "visibility", "time_zone", "expires_at", "disclosure", "first_comment", "format_kind", "media", "origin", "platform_id", "workspace_post_id")
    BODY_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_URL_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_REVISION_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_FIELD_NUMBER: _ClassVar[int]
    FORMAT_KIND_FIELD_NUMBER: _ClassVar[int]
    MEDIA_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_POST_ID_FIELD_NUMBER: _ClassVar[int]
    body: str
    title: str
    destination_url: str
    destination: str
    route: str
    identity_id: str
    identity_revision: str
    lane: str
    visibility: str
    time_zone: str
    expires_at: str
    disclosure: str
    first_comment: str
    format_kind: str
    media: _containers.RepeatedCompositeFieldContainer[ReleaseMedia]
    origin: str
    platform_id: str
    workspace_post_id: int
    def __init__(self, body: _Optional[str] = ..., title: _Optional[str] = ..., destination_url: _Optional[str] = ..., destination: _Optional[str] = ..., route: _Optional[str] = ..., identity_id: _Optional[str] = ..., identity_revision: _Optional[str] = ..., lane: _Optional[str] = ..., visibility: _Optional[str] = ..., time_zone: _Optional[str] = ..., expires_at: _Optional[str] = ..., disclosure: _Optional[str] = ..., first_comment: _Optional[str] = ..., format_kind: _Optional[str] = ..., media: _Optional[_Iterable[_Union[ReleaseMedia, _Mapping]]] = ..., origin: _Optional[str] = ..., platform_id: _Optional[str] = ..., workspace_post_id: _Optional[int] = ...) -> None: ...

class ReleaseMedia(_message.Message):
    __slots__ = ("asset_id", "role", "media_type", "content_sha256", "release_version", "alt_text", "language", "byte_length", "width", "height")
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    ALT_TEXT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    BYTE_LENGTH_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    asset_id: str
    role: str
    media_type: str
    content_sha256: str
    release_version: str
    alt_text: str
    language: str
    byte_length: int
    width: int
    height: int
    def __init__(self, asset_id: _Optional[str] = ..., role: _Optional[str] = ..., media_type: _Optional[str] = ..., content_sha256: _Optional[str] = ..., release_version: _Optional[str] = ..., alt_text: _Optional[str] = ..., language: _Optional[str] = ..., byte_length: _Optional[int] = ..., width: _Optional[int] = ..., height: _Optional[int] = ...) -> None: ...
