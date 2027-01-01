from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Draft(_message.Message):
    __slots__ = ("id", "campaign_id", "status", "post_type_id", "body", "channel", "format", "lane", "sku", "scenario_name", "project_id", "one_off", "creative")
    ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    POST_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    SKU_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    ONE_OFF_FIELD_NUMBER: _ClassVar[int]
    CREATIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    campaign_id: str
    status: str
    post_type_id: str
    body: str
    channel: str
    format: str
    lane: str
    sku: str
    scenario_name: str
    project_id: str
    one_off: bool
    creative: CreativeContext
    def __init__(self, id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., status: _Optional[str] = ..., post_type_id: _Optional[str] = ..., body: _Optional[str] = ..., channel: _Optional[str] = ..., format: _Optional[str] = ..., lane: _Optional[str] = ..., sku: _Optional[str] = ..., scenario_name: _Optional[str] = ..., project_id: _Optional[str] = ..., one_off: _Optional[bool] = ..., creative: _Optional[_Union[CreativeContext, _Mapping]] = ...) -> None: ...

class ListDraftsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListDraftsResponse(_message.Message):
    __slots__ = ("drafts",)
    DRAFTS_FIELD_NUMBER: _ClassVar[int]
    drafts: _containers.RepeatedCompositeFieldContainer[Draft]
    def __init__(self, drafts: _Optional[_Iterable[_Union[Draft, _Mapping]]] = ...) -> None: ...

class CreateDraftRequest(_message.Message):
    __slots__ = ("campaign_id", "post_type_id", "body", "channel", "format", "lane", "sku", "scenario_name", "project_id", "idempotency_key", "one_off", "creative")
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    POST_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    SKU_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_NAME_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    ONE_OFF_FIELD_NUMBER: _ClassVar[int]
    CREATIVE_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    post_type_id: str
    body: str
    channel: str
    format: str
    lane: str
    sku: str
    scenario_name: str
    project_id: str
    idempotency_key: str
    one_off: bool
    creative: CreativeContext
    def __init__(self, campaign_id: _Optional[str] = ..., post_type_id: _Optional[str] = ..., body: _Optional[str] = ..., channel: _Optional[str] = ..., format: _Optional[str] = ..., lane: _Optional[str] = ..., sku: _Optional[str] = ..., scenario_name: _Optional[str] = ..., project_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., one_off: _Optional[bool] = ..., creative: _Optional[_Union[CreativeContext, _Mapping]] = ...) -> None: ...

class CreateDraftResponse(_message.Message):
    __slots__ = ("draft",)
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ...) -> None: ...

class DraftRevisionGuard(_message.Message):
    __slots__ = ("draft_id", "revision_id", "body_sha256", "idempotency_key")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    revision_id: str
    body_sha256: str
    idempotency_key: str
    def __init__(self, draft_id: _Optional[str] = ..., revision_id: _Optional[str] = ..., body_sha256: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class UpdateDraftBodyRequest(_message.Message):
    __slots__ = ("id", "body", "guard", "creative")
    ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    GUARD_FIELD_NUMBER: _ClassVar[int]
    CREATIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    body: str
    guard: DraftRevisionGuard
    creative: CreativeContext
    def __init__(self, id: _Optional[str] = ..., body: _Optional[str] = ..., guard: _Optional[_Union[DraftRevisionGuard, _Mapping]] = ..., creative: _Optional[_Union[CreativeContext, _Mapping]] = ...) -> None: ...

class UpdateDraftBodyResponse(_message.Message):
    __slots__ = ("draft", "revision_id")
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    revision_id: str
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ..., revision_id: _Optional[str] = ...) -> None: ...

class DraftAttachment(_message.Message):
    __slots__ = ("id", "draft_id", "asset_id", "role", "aspect_ratio", "alt_text", "position", "content_sha256", "byte_length", "release_version", "rights_ref", "disclosure", "media_type", "producing_scenario", "producer_version", "width", "height", "ai_generated", "language")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    ASPECT_RATIO_FIELD_NUMBER: _ClassVar[int]
    ALT_TEXT_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    BYTE_LENGTH_FIELD_NUMBER: _ClassVar[int]
    RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_REF_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    MEDIA_TYPE_FIELD_NUMBER: _ClassVar[int]
    PRODUCING_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_VERSION_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    AI_GENERATED_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    asset_id: str
    role: str
    aspect_ratio: str
    alt_text: str
    position: int
    content_sha256: str
    byte_length: int
    release_version: str
    rights_ref: str
    disclosure: str
    media_type: str
    producing_scenario: str
    producer_version: str
    width: int
    height: int
    ai_generated: bool
    language: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., role: _Optional[str] = ..., aspect_ratio: _Optional[str] = ..., alt_text: _Optional[str] = ..., position: _Optional[int] = ..., content_sha256: _Optional[str] = ..., byte_length: _Optional[int] = ..., release_version: _Optional[str] = ..., rights_ref: _Optional[str] = ..., disclosure: _Optional[str] = ..., media_type: _Optional[str] = ..., producing_scenario: _Optional[str] = ..., producer_version: _Optional[str] = ..., width: _Optional[int] = ..., height: _Optional[int] = ..., ai_generated: _Optional[bool] = ..., language: _Optional[str] = ...) -> None: ...

class AttachReleasedAssetRequest(_message.Message):
    __slots__ = ("draft_id", "asset_id", "role", "aspect_ratio", "alt_text", "position", "language", "guard")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    ASPECT_RATIO_FIELD_NUMBER: _ClassVar[int]
    ALT_TEXT_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    GUARD_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    asset_id: str
    role: str
    aspect_ratio: str
    alt_text: str
    position: int
    language: str
    guard: DraftRevisionGuard
    def __init__(self, draft_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., role: _Optional[str] = ..., aspect_ratio: _Optional[str] = ..., alt_text: _Optional[str] = ..., position: _Optional[int] = ..., language: _Optional[str] = ..., guard: _Optional[_Union[DraftRevisionGuard, _Mapping]] = ...) -> None: ...

class AttachReleasedAssetResponse(_message.Message):
    __slots__ = ("attachment",)
    ATTACHMENT_FIELD_NUMBER: _ClassVar[int]
    attachment: DraftAttachment
    def __init__(self, attachment: _Optional[_Union[DraftAttachment, _Mapping]] = ...) -> None: ...

class ListDraftAttachmentsRequest(_message.Message):
    __slots__ = ("draft_id",)
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    def __init__(self, draft_id: _Optional[str] = ...) -> None: ...

class ListDraftAttachmentsResponse(_message.Message):
    __slots__ = ("attachments",)
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    attachments: _containers.RepeatedCompositeFieldContainer[DraftAttachment]
    def __init__(self, attachments: _Optional[_Iterable[_Union[DraftAttachment, _Mapping]]] = ...) -> None: ...

class CommissionAgentWorkRequest(_message.Message):
    __slots__ = ("draft_id", "action")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    action: str
    def __init__(self, draft_id: _Optional[str] = ..., action: _Optional[str] = ...) -> None: ...

class CommissionAgentWorkResponse(_message.Message):
    __slots__ = ("commission_id", "task_id", "run_id", "status")
    COMMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    TASK_ID_FIELD_NUMBER: _ClassVar[int]
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    commission_id: str
    task_id: str
    run_id: str
    status: str
    def __init__(self, commission_id: _Optional[str] = ..., task_id: _Optional[str] = ..., run_id: _Optional[str] = ..., status: _Optional[str] = ...) -> None: ...

class GetAgentWorkResultRequest(_message.Message):
    __slots__ = ("commission_id",)
    COMMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    commission_id: str
    def __init__(self, commission_id: _Optional[str] = ...) -> None: ...

class GetAgentWorkResultResponse(_message.Message):
    __slots__ = ("run_id", "status", "body")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    status: str
    body: str
    def __init__(self, run_id: _Optional[str] = ..., status: _Optional[str] = ..., body: _Optional[str] = ...) -> None: ...

class AdoptAgentSuggestionRequest(_message.Message):
    __slots__ = ("commission_id", "body")
    COMMISSION_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    commission_id: str
    body: str
    def __init__(self, commission_id: _Optional[str] = ..., body: _Optional[str] = ...) -> None: ...

class AdoptAgentSuggestionResponse(_message.Message):
    __slots__ = ("draft",)
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ...) -> None: ...

class SubmitReleaseDraftRequest(_message.Message):
    __slots__ = ("id", "identity_id", "lane", "idempotency_key", "disclosure_visible", "draft_revision_id", "package_digest", "decision_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_VISIBLE_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    identity_id: str
    lane: str
    idempotency_key: str
    disclosure_visible: bool
    draft_revision_id: str
    package_digest: str
    decision_id: str
    def __init__(self, id: _Optional[str] = ..., identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., disclosure_visible: _Optional[bool] = ..., draft_revision_id: _Optional[str] = ..., package_digest: _Optional[str] = ..., decision_id: _Optional[str] = ...) -> None: ...

class SubmitReleaseDraftResponse(_message.Message):
    __slots__ = ("draft", "release_id", "action_id", "release_status")
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTION_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_STATUS_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    release_id: str
    action_id: str
    release_status: str
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ..., release_id: _Optional[str] = ..., action_id: _Optional[str] = ..., release_status: _Optional[str] = ...) -> None: ...

class RecordReleaseOutcomeRequest(_message.Message):
    __slots__ = ("receipt_id", "draft_id", "status", "platform_post_id", "published_url", "published_at", "draft_revision_id", "observation_id", "evidence_source", "package_digest", "attempt_id", "observed_at", "first_comment_status")
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_POST_ID_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_URL_FIELD_NUMBER: _ClassVar[int]
    PUBLISHED_AT_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_ID_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    ATTEMPT_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_STATUS_FIELD_NUMBER: _ClassVar[int]
    receipt_id: str
    draft_id: str
    status: str
    platform_post_id: str
    published_url: str
    published_at: str
    draft_revision_id: str
    observation_id: str
    evidence_source: str
    package_digest: str
    attempt_id: str
    observed_at: str
    first_comment_status: str
    def __init__(self, receipt_id: _Optional[str] = ..., draft_id: _Optional[str] = ..., status: _Optional[str] = ..., platform_post_id: _Optional[str] = ..., published_url: _Optional[str] = ..., published_at: _Optional[str] = ..., draft_revision_id: _Optional[str] = ..., observation_id: _Optional[str] = ..., evidence_source: _Optional[str] = ..., package_digest: _Optional[str] = ..., attempt_id: _Optional[str] = ..., observed_at: _Optional[str] = ..., first_comment_status: _Optional[str] = ...) -> None: ...

class RecordReleaseOutcomeResponse(_message.Message):
    __slots__ = ("draft", "publish_record_id", "receipt_id", "draft_revision_id", "observation_id")
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    PUBLISH_RECORD_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    OBSERVATION_ID_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    publish_record_id: str
    receipt_id: str
    draft_revision_id: str
    observation_id: str
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ..., publish_record_id: _Optional[str] = ..., receipt_id: _Optional[str] = ..., draft_revision_id: _Optional[str] = ..., observation_id: _Optional[str] = ...) -> None: ...

class TransitionDraftRequest(_message.Message):
    __slots__ = ("id", "event")
    ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_FIELD_NUMBER: _ClassVar[int]
    id: str
    event: str
    def __init__(self, id: _Optional[str] = ..., event: _Optional[str] = ...) -> None: ...

class TransitionDraftResponse(_message.Message):
    __slots__ = ("draft",)
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ...) -> None: ...

class ApproveDraftRequest(_message.Message):
    __slots__ = ("id", "identity_id", "lane", "expected_revision_id", "expected_body", "intent", "expected_package_digest")
    ID_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_BODY_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    id: str
    identity_id: str
    lane: str
    expected_revision_id: str
    expected_body: str
    intent: ReleaseIntent
    expected_package_digest: str
    def __init__(self, id: _Optional[str] = ..., identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., expected_revision_id: _Optional[str] = ..., expected_body: _Optional[str] = ..., intent: _Optional[_Union[ReleaseIntent, _Mapping]] = ..., expected_package_digest: _Optional[str] = ...) -> None: ...

class ApproveDraftResponse(_message.Message):
    __slots__ = ("draft", "decision_id", "package_digest")
    DRAFT_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    draft: Draft
    decision_id: str
    package_digest: str
    def __init__(self, draft: _Optional[_Union[Draft, _Mapping]] = ..., decision_id: _Optional[str] = ..., package_digest: _Optional[str] = ...) -> None: ...

class DraftCurrentRevision(_message.Message):
    __slots__ = ("draft_id", "status", "body", "revision_id", "revision_actor_kind", "revision_capacity", "created_at", "review_run_id", "review_at", "approval_actor_kind", "approval_capacity", "approved_at", "has_stored_revision", "has_applicable_review", "has_applicable_approval", "body_sha256")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ACTOR_KIND_FIELD_NUMBER: _ClassVar[int]
    REVISION_CAPACITY_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    REVIEW_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_AT_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_ACTOR_KIND_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_CAPACITY_FIELD_NUMBER: _ClassVar[int]
    APPROVED_AT_FIELD_NUMBER: _ClassVar[int]
    HAS_STORED_REVISION_FIELD_NUMBER: _ClassVar[int]
    HAS_APPLICABLE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    HAS_APPLICABLE_APPROVAL_FIELD_NUMBER: _ClassVar[int]
    BODY_SHA256_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    status: str
    body: str
    revision_id: str
    revision_actor_kind: str
    revision_capacity: str
    created_at: str
    review_run_id: str
    review_at: str
    approval_actor_kind: str
    approval_capacity: str
    approved_at: str
    has_stored_revision: bool
    has_applicable_review: bool
    has_applicable_approval: bool
    body_sha256: str
    def __init__(self, draft_id: _Optional[str] = ..., status: _Optional[str] = ..., body: _Optional[str] = ..., revision_id: _Optional[str] = ..., revision_actor_kind: _Optional[str] = ..., revision_capacity: _Optional[str] = ..., created_at: _Optional[str] = ..., review_run_id: _Optional[str] = ..., review_at: _Optional[str] = ..., approval_actor_kind: _Optional[str] = ..., approval_capacity: _Optional[str] = ..., approved_at: _Optional[str] = ..., has_stored_revision: _Optional[bool] = ..., has_applicable_review: _Optional[bool] = ..., has_applicable_approval: _Optional[bool] = ..., body_sha256: _Optional[str] = ...) -> None: ...

class GetDraftCurrentRevisionRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetDraftCurrentRevisionResponse(_message.Message):
    __slots__ = ("current_revision",)
    CURRENT_REVISION_FIELD_NUMBER: _ClassVar[int]
    current_revision: DraftCurrentRevision
    def __init__(self, current_revision: _Optional[_Union[DraftCurrentRevision, _Mapping]] = ...) -> None: ...

class DraftRevisionSnapshot(_message.Message):
    __slots__ = ("draft_id", "revision_id", "body", "actor_kind", "capacity", "created_at", "attachments", "creative")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    ACTOR_KIND_FIELD_NUMBER: _ClassVar[int]
    CAPACITY_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    CREATIVE_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    revision_id: str
    body: str
    actor_kind: str
    capacity: str
    created_at: str
    attachments: _containers.RepeatedCompositeFieldContainer[DraftAttachment]
    creative: CreativeContext
    def __init__(self, draft_id: _Optional[str] = ..., revision_id: _Optional[str] = ..., body: _Optional[str] = ..., actor_kind: _Optional[str] = ..., capacity: _Optional[str] = ..., created_at: _Optional[str] = ..., attachments: _Optional[_Iterable[_Union[DraftAttachment, _Mapping]]] = ..., creative: _Optional[_Union[CreativeContext, _Mapping]] = ...) -> None: ...

class GetDraftRevisionRequest(_message.Message):
    __slots__ = ("draft_id", "revision_id")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    revision_id: str
    def __init__(self, draft_id: _Optional[str] = ..., revision_id: _Optional[str] = ...) -> None: ...

class GetDraftRevisionResponse(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: DraftRevisionSnapshot
    def __init__(self, revision: _Optional[_Union[DraftRevisionSnapshot, _Mapping]] = ...) -> None: ...

class ReleaseIntent(_message.Message):
    __slots__ = ("identity_id", "lane", "destination", "route", "visibility", "destination_url", "scheduled_at", "expires_at", "time_zone", "disclosure", "first_comment", "editorial_package_id", "brand_version", "title")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_URL_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_FIELD_NUMBER: _ClassVar[int]
    EDITORIAL_PACKAGE_ID_FIELD_NUMBER: _ClassVar[int]
    BRAND_VERSION_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    lane: str
    destination: str
    route: str
    visibility: str
    destination_url: str
    scheduled_at: str
    expires_at: str
    time_zone: str
    disclosure: str
    first_comment: str
    editorial_package_id: str
    brand_version: str
    title: str
    def __init__(self, identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., destination: _Optional[str] = ..., route: _Optional[str] = ..., visibility: _Optional[str] = ..., destination_url: _Optional[str] = ..., scheduled_at: _Optional[str] = ..., expires_at: _Optional[str] = ..., time_zone: _Optional[str] = ..., disclosure: _Optional[str] = ..., first_comment: _Optional[str] = ..., editorial_package_id: _Optional[str] = ..., brand_version: _Optional[str] = ..., title: _Optional[str] = ...) -> None: ...

class GetReleaseReadinessRequest(_message.Message):
    __slots__ = ("draft_id", "intent")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    INTENT_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    intent: ReleaseIntent
    def __init__(self, draft_id: _Optional[str] = ..., intent: _Optional[_Union[ReleaseIntent, _Mapping]] = ...) -> None: ...

class ReadinessReason(_message.Message):
    __slots__ = ("owner", "code", "action", "evidence")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    owner: str
    code: str
    action: str
    evidence: str
    def __init__(self, owner: _Optional[str] = ..., code: _Optional[str] = ..., action: _Optional[str] = ..., evidence: _Optional[str] = ...) -> None: ...

class GetReleaseReadinessResponse(_message.Message):
    __slots__ = ("as_of", "work_scope", "decision", "reasons", "next_private_action", "approval", "execution", "customer_outcome", "external_action_allowed", "preview", "draft_status", "review_run_id", "eligibility_checked_at", "eligibility_expires_at", "channel", "handoff_key", "release_id", "evidence_source", "observed_at", "receipt_revision_id", "receipt_package_digest")
    AS_OF_FIELD_NUMBER: _ClassVar[int]
    WORK_SCOPE_FIELD_NUMBER: _ClassVar[int]
    DECISION_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    NEXT_PRIVATE_ACTION_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_FIELD_NUMBER: _ClassVar[int]
    EXECUTION_FIELD_NUMBER: _ClassVar[int]
    CUSTOMER_OUTCOME_FIELD_NUMBER: _ClassVar[int]
    EXTERNAL_ACTION_ALLOWED_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_FIELD_NUMBER: _ClassVar[int]
    DRAFT_STATUS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_RUN_ID_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_CHECKED_AT_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    CHANNEL_FIELD_NUMBER: _ClassVar[int]
    HANDOFF_KEY_FIELD_NUMBER: _ClassVar[int]
    RELEASE_ID_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    RECEIPT_PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    as_of: str
    work_scope: str
    decision: str
    reasons: _containers.RepeatedCompositeFieldContainer[ReadinessReason]
    next_private_action: str
    approval: str
    execution: str
    customer_outcome: str
    external_action_allowed: bool
    preview: ResolveApprovedReleaseResponse
    draft_status: str
    review_run_id: str
    eligibility_checked_at: str
    eligibility_expires_at: str
    channel: str
    handoff_key: str
    release_id: str
    evidence_source: str
    observed_at: str
    receipt_revision_id: str
    receipt_package_digest: str
    def __init__(self, as_of: _Optional[str] = ..., work_scope: _Optional[str] = ..., decision: _Optional[str] = ..., reasons: _Optional[_Iterable[_Union[ReadinessReason, _Mapping]]] = ..., next_private_action: _Optional[str] = ..., approval: _Optional[str] = ..., execution: _Optional[str] = ..., customer_outcome: _Optional[str] = ..., external_action_allowed: _Optional[bool] = ..., preview: _Optional[_Union[ResolveApprovedReleaseResponse, _Mapping]] = ..., draft_status: _Optional[str] = ..., review_run_id: _Optional[str] = ..., eligibility_checked_at: _Optional[str] = ..., eligibility_expires_at: _Optional[str] = ..., channel: _Optional[str] = ..., handoff_key: _Optional[str] = ..., release_id: _Optional[str] = ..., evidence_source: _Optional[str] = ..., observed_at: _Optional[str] = ..., receipt_revision_id: _Optional[str] = ..., receipt_package_digest: _Optional[str] = ...) -> None: ...

class ResolveApprovedReleaseRequest(_message.Message):
    __slots__ = ("draft_id", "draft_revision_id", "package_digest", "decision_id")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    draft_revision_id: str
    package_digest: str
    decision_id: str
    def __init__(self, draft_id: _Optional[str] = ..., draft_revision_id: _Optional[str] = ..., package_digest: _Optional[str] = ..., decision_id: _Optional[str] = ...) -> None: ...

class ResolveApprovedReleaseResponse(_message.Message):
    __slots__ = ("draft_id", "draft_revision_id", "package_digest", "decision_id", "identity_id", "lane", "body", "approved_at", "scheduled_at", "expires_at", "first_comment", "route", "identity_revision", "destination_url", "visibility", "time_zone", "campaign_id", "project_id", "disclosure_visible", "attachments", "destination", "format_kind", "disclosure", "editorial_package_id", "editorial_package_digest", "brand_version", "platform_id", "title", "source_work_id", "brand_id", "brand_digest")
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    DECISION_ID_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    APPROVED_AT_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_AT_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_AT_FIELD_NUMBER: _ClassVar[int]
    FIRST_COMMENT_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    IDENTITY_REVISION_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_URL_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_VISIBLE_FIELD_NUMBER: _ClassVar[int]
    ATTACHMENTS_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    FORMAT_KIND_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    EDITORIAL_PACKAGE_ID_FIELD_NUMBER: _ClassVar[int]
    EDITORIAL_PACKAGE_DIGEST_FIELD_NUMBER: _ClassVar[int]
    BRAND_VERSION_FIELD_NUMBER: _ClassVar[int]
    PLATFORM_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_WORK_ID_FIELD_NUMBER: _ClassVar[int]
    BRAND_ID_FIELD_NUMBER: _ClassVar[int]
    BRAND_DIGEST_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    draft_revision_id: str
    package_digest: str
    decision_id: str
    identity_id: str
    lane: str
    body: str
    approved_at: str
    scheduled_at: str
    expires_at: str
    first_comment: str
    route: str
    identity_revision: str
    destination_url: str
    visibility: str
    time_zone: str
    campaign_id: str
    project_id: str
    disclosure_visible: bool
    attachments: _containers.RepeatedCompositeFieldContainer[DraftAttachment]
    destination: str
    format_kind: str
    disclosure: str
    editorial_package_id: str
    editorial_package_digest: str
    brand_version: str
    platform_id: str
    title: str
    source_work_id: str
    brand_id: str
    brand_digest: str
    def __init__(self, draft_id: _Optional[str] = ..., draft_revision_id: _Optional[str] = ..., package_digest: _Optional[str] = ..., decision_id: _Optional[str] = ..., identity_id: _Optional[str] = ..., lane: _Optional[str] = ..., body: _Optional[str] = ..., approved_at: _Optional[str] = ..., scheduled_at: _Optional[str] = ..., expires_at: _Optional[str] = ..., first_comment: _Optional[str] = ..., route: _Optional[str] = ..., identity_revision: _Optional[str] = ..., destination_url: _Optional[str] = ..., visibility: _Optional[str] = ..., time_zone: _Optional[str] = ..., campaign_id: _Optional[str] = ..., project_id: _Optional[str] = ..., disclosure_visible: _Optional[bool] = ..., attachments: _Optional[_Iterable[_Union[DraftAttachment, _Mapping]]] = ..., destination: _Optional[str] = ..., format_kind: _Optional[str] = ..., disclosure: _Optional[str] = ..., editorial_package_id: _Optional[str] = ..., editorial_package_digest: _Optional[str] = ..., brand_version: _Optional[str] = ..., platform_id: _Optional[str] = ..., title: _Optional[str] = ..., source_work_id: _Optional[str] = ..., brand_id: _Optional[str] = ..., brand_digest: _Optional[str] = ...) -> None: ...

class RecordStudioReturnRequest(_message.Message):
    __slots__ = ("guard", "project_id", "campaign_id", "asset_id", "expected_content_sha256", "producing_scenario", "producer_version", "role", "alt_text", "position", "aspect_ratio", "brief", "parent_return_id", "language")
    GUARD_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_CONTENT_SHA256_FIELD_NUMBER: _ClassVar[int]
    PRODUCING_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    PRODUCER_VERSION_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    ALT_TEXT_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    ASPECT_RATIO_FIELD_NUMBER: _ClassVar[int]
    BRIEF_FIELD_NUMBER: _ClassVar[int]
    PARENT_RETURN_ID_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    guard: DraftRevisionGuard
    project_id: str
    campaign_id: str
    asset_id: str
    expected_content_sha256: str
    producing_scenario: str
    producer_version: str
    role: str
    alt_text: str
    position: int
    aspect_ratio: str
    brief: str
    parent_return_id: str
    language: str
    def __init__(self, guard: _Optional[_Union[DraftRevisionGuard, _Mapping]] = ..., project_id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., asset_id: _Optional[str] = ..., expected_content_sha256: _Optional[str] = ..., producing_scenario: _Optional[str] = ..., producer_version: _Optional[str] = ..., role: _Optional[str] = ..., alt_text: _Optional[str] = ..., position: _Optional[int] = ..., aspect_ratio: _Optional[str] = ..., brief: _Optional[str] = ..., parent_return_id: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class StudioReturn(_message.Message):
    __slots__ = ("id", "draft_id", "project_id", "campaign_id", "base_revision_id", "disposition", "candidate", "returned_at", "revision_id", "correction", "brief", "parent_return_id", "asset_status")
    ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    BASE_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    CANDIDATE_FIELD_NUMBER: _ClassVar[int]
    RETURNED_AT_FIELD_NUMBER: _ClassVar[int]
    REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_FIELD_NUMBER: _ClassVar[int]
    BRIEF_FIELD_NUMBER: _ClassVar[int]
    PARENT_RETURN_ID_FIELD_NUMBER: _ClassVar[int]
    ASSET_STATUS_FIELD_NUMBER: _ClassVar[int]
    id: str
    draft_id: str
    project_id: str
    campaign_id: str
    base_revision_id: str
    disposition: str
    candidate: DraftAttachment
    returned_at: str
    revision_id: str
    correction: str
    brief: str
    parent_return_id: str
    asset_status: str
    def __init__(self, id: _Optional[str] = ..., draft_id: _Optional[str] = ..., project_id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., base_revision_id: _Optional[str] = ..., disposition: _Optional[str] = ..., candidate: _Optional[_Union[DraftAttachment, _Mapping]] = ..., returned_at: _Optional[str] = ..., revision_id: _Optional[str] = ..., correction: _Optional[str] = ..., brief: _Optional[str] = ..., parent_return_id: _Optional[str] = ..., asset_status: _Optional[str] = ...) -> None: ...

class RecordStudioReturnResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: StudioReturn
    def __init__(self, result: _Optional[_Union[StudioReturn, _Mapping]] = ...) -> None: ...

class DecideStudioReturnRequest(_message.Message):
    __slots__ = ("return_id", "guard", "disposition", "correction", "expected_release_version", "companions")
    RETURN_ID_FIELD_NUMBER: _ClassVar[int]
    GUARD_FIELD_NUMBER: _ClassVar[int]
    DISPOSITION_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    COMPANIONS_FIELD_NUMBER: _ClassVar[int]
    return_id: str
    guard: DraftRevisionGuard
    disposition: str
    correction: str
    expected_release_version: str
    companions: _containers.RepeatedCompositeFieldContainer[CompanionSelection]
    def __init__(self, return_id: _Optional[str] = ..., guard: _Optional[_Union[DraftRevisionGuard, _Mapping]] = ..., disposition: _Optional[str] = ..., correction: _Optional[str] = ..., expected_release_version: _Optional[str] = ..., companions: _Optional[_Iterable[_Union[CompanionSelection, _Mapping]]] = ...) -> None: ...

class CompanionSelection(_message.Message):
    __slots__ = ("return_id", "expected_release_version")
    RETURN_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_RELEASE_VERSION_FIELD_NUMBER: _ClassVar[int]
    return_id: str
    expected_release_version: str
    def __init__(self, return_id: _Optional[str] = ..., expected_release_version: _Optional[str] = ...) -> None: ...

class DecideStudioReturnResponse(_message.Message):
    __slots__ = ("result",)
    RESULT_FIELD_NUMBER: _ClassVar[int]
    result: StudioReturn
    def __init__(self, result: _Optional[_Union[StudioReturn, _Mapping]] = ...) -> None: ...

class ListStudioReturnsRequest(_message.Message):
    __slots__ = ("draft_id",)
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    def __init__(self, draft_id: _Optional[str] = ...) -> None: ...

class ListStudioReturnsResponse(_message.Message):
    __slots__ = ("results",)
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    results: _containers.RepeatedCompositeFieldContainer[StudioReturn]
    def __init__(self, results: _Optional[_Iterable[_Union[StudioReturn, _Mapping]]] = ...) -> None: ...

class CreativeContext(_message.Message):
    __slots__ = ("title", "destination_url", "source_work_id", "disclosure", "brand_id", "brand_version")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_WORK_ID_FIELD_NUMBER: _ClassVar[int]
    DISCLOSURE_FIELD_NUMBER: _ClassVar[int]
    BRAND_ID_FIELD_NUMBER: _ClassVar[int]
    BRAND_VERSION_FIELD_NUMBER: _ClassVar[int]
    title: str
    destination_url: str
    source_work_id: str
    disclosure: str
    brand_id: str
    brand_version: str
    def __init__(self, title: _Optional[str] = ..., destination_url: _Optional[str] = ..., source_work_id: _Optional[str] = ..., disclosure: _Optional[str] = ..., brand_id: _Optional[str] = ..., brand_version: _Optional[str] = ...) -> None: ...

class ListReleaseTargetsRequest(_message.Message):
    __slots__ = ("draft_id",)
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    draft_id: str
    def __init__(self, draft_id: _Optional[str] = ...) -> None: ...

class ReleaseTargetChoice(_message.Message):
    __slots__ = ("identity_id", "label", "destination", "lane", "route", "eligibility", "reason")
    IDENTITY_ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    LANE_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    identity_id: str
    label: str
    destination: str
    lane: str
    route: str
    eligibility: str
    reason: str
    def __init__(self, identity_id: _Optional[str] = ..., label: _Optional[str] = ..., destination: _Optional[str] = ..., lane: _Optional[str] = ..., route: _Optional[str] = ..., eligibility: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class ListReleaseTargetsResponse(_message.Message):
    __slots__ = ("targets",)
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    targets: _containers.RepeatedCompositeFieldContainer[ReleaseTargetChoice]
    def __init__(self, targets: _Optional[_Iterable[_Union[ReleaseTargetChoice, _Mapping]]] = ...) -> None: ...
