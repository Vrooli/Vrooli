from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class OutreachOverview(_message.Message):
    __slots__ = ("owner_scenario", "approval_boundary", "store_status", "campaign_count", "lead_count", "qualified_lead_count", "held_lead_count", "failed_lead_count", "sequence_count", "prepared_packet_count", "submitted_count", "approved_count", "declined_count", "delivered_count", "uncertain_delivery_count", "failed_delivery_count", "suppression_count", "response_draft_count", "experiment_count", "experiment_assignment_count", "proof_asset_count", "rules_updated", "rules_review_status", "source_family_count", "next_actions")
    OWNER_SCENARIO_FIELD_NUMBER: _ClassVar[int]
    APPROVAL_BOUNDARY_FIELD_NUMBER: _ClassVar[int]
    STORE_STATUS_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_COUNT_FIELD_NUMBER: _ClassVar[int]
    LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    QUALIFIED_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    HELD_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    FAILED_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_COUNT_FIELD_NUMBER: _ClassVar[int]
    PREPARED_PACKET_COUNT_FIELD_NUMBER: _ClassVar[int]
    SUBMITTED_COUNT_FIELD_NUMBER: _ClassVar[int]
    APPROVED_COUNT_FIELD_NUMBER: _ClassVar[int]
    DECLINED_COUNT_FIELD_NUMBER: _ClassVar[int]
    DELIVERED_COUNT_FIELD_NUMBER: _ClassVar[int]
    UNCERTAIN_DELIVERY_COUNT_FIELD_NUMBER: _ClassVar[int]
    FAILED_DELIVERY_COUNT_FIELD_NUMBER: _ClassVar[int]
    SUPPRESSION_COUNT_FIELD_NUMBER: _ClassVar[int]
    RESPONSE_DRAFT_COUNT_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENT_ASSIGNMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    PROOF_ASSET_COUNT_FIELD_NUMBER: _ClassVar[int]
    RULES_UPDATED_FIELD_NUMBER: _ClassVar[int]
    RULES_REVIEW_STATUS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FAMILY_COUNT_FIELD_NUMBER: _ClassVar[int]
    NEXT_ACTIONS_FIELD_NUMBER: _ClassVar[int]
    owner_scenario: str
    approval_boundary: str
    store_status: str
    campaign_count: int
    lead_count: int
    qualified_lead_count: int
    held_lead_count: int
    failed_lead_count: int
    sequence_count: int
    prepared_packet_count: int
    submitted_count: int
    approved_count: int
    declined_count: int
    delivered_count: int
    uncertain_delivery_count: int
    failed_delivery_count: int
    suppression_count: int
    response_draft_count: int
    experiment_count: int
    experiment_assignment_count: int
    proof_asset_count: int
    rules_updated: str
    rules_review_status: str
    source_family_count: int
    next_actions: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, owner_scenario: _Optional[str] = ..., approval_boundary: _Optional[str] = ..., store_status: _Optional[str] = ..., campaign_count: _Optional[int] = ..., lead_count: _Optional[int] = ..., qualified_lead_count: _Optional[int] = ..., held_lead_count: _Optional[int] = ..., failed_lead_count: _Optional[int] = ..., sequence_count: _Optional[int] = ..., prepared_packet_count: _Optional[int] = ..., submitted_count: _Optional[int] = ..., approved_count: _Optional[int] = ..., declined_count: _Optional[int] = ..., delivered_count: _Optional[int] = ..., uncertain_delivery_count: _Optional[int] = ..., failed_delivery_count: _Optional[int] = ..., suppression_count: _Optional[int] = ..., response_draft_count: _Optional[int] = ..., experiment_count: _Optional[int] = ..., experiment_assignment_count: _Optional[int] = ..., proof_asset_count: _Optional[int] = ..., rules_updated: _Optional[str] = ..., rules_review_status: _Optional[str] = ..., source_family_count: _Optional[int] = ..., next_actions: _Optional[_Iterable[str]] = ...) -> None: ...

class OutreachCampaign(_message.Message):
    __slots__ = ("id", "line", "project", "title", "status", "offer_name", "offer_summary", "price_state", "audience_who", "lead_count", "qualified_lead_count", "held_lead_count", "failed_lead_count", "packet_count", "submitted_count", "approved_count", "sequence_ids", "required_gates", "proof_assets", "evidence_refs")
    ID_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    PROJECT_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    OFFER_NAME_FIELD_NUMBER: _ClassVar[int]
    OFFER_SUMMARY_FIELD_NUMBER: _ClassVar[int]
    PRICE_STATE_FIELD_NUMBER: _ClassVar[int]
    AUDIENCE_WHO_FIELD_NUMBER: _ClassVar[int]
    LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    QUALIFIED_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    HELD_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    FAILED_LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    PACKET_COUNT_FIELD_NUMBER: _ClassVar[int]
    SUBMITTED_COUNT_FIELD_NUMBER: _ClassVar[int]
    APPROVED_COUNT_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_IDS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_GATES_FIELD_NUMBER: _ClassVar[int]
    PROOF_ASSETS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REFS_FIELD_NUMBER: _ClassVar[int]
    id: str
    line: str
    project: str
    title: str
    status: str
    offer_name: str
    offer_summary: str
    price_state: str
    audience_who: str
    lead_count: int
    qualified_lead_count: int
    held_lead_count: int
    failed_lead_count: int
    packet_count: int
    submitted_count: int
    approved_count: int
    sequence_ids: _containers.RepeatedScalarFieldContainer[str]
    required_gates: _containers.RepeatedScalarFieldContainer[str]
    proof_assets: _containers.RepeatedCompositeFieldContainer[OutreachProofAsset]
    evidence_refs: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., line: _Optional[str] = ..., project: _Optional[str] = ..., title: _Optional[str] = ..., status: _Optional[str] = ..., offer_name: _Optional[str] = ..., offer_summary: _Optional[str] = ..., price_state: _Optional[str] = ..., audience_who: _Optional[str] = ..., lead_count: _Optional[int] = ..., qualified_lead_count: _Optional[int] = ..., held_lead_count: _Optional[int] = ..., failed_lead_count: _Optional[int] = ..., packet_count: _Optional[int] = ..., submitted_count: _Optional[int] = ..., approved_count: _Optional[int] = ..., sequence_ids: _Optional[_Iterable[str]] = ..., required_gates: _Optional[_Iterable[str]] = ..., proof_assets: _Optional[_Iterable[_Union[OutreachProofAsset, _Mapping]]] = ..., evidence_refs: _Optional[_Iterable[str]] = ...) -> None: ...

class OutreachLead(_message.Message):
    __slots__ = ("campaign_id", "lead_id", "display_label", "organization", "county", "tier", "score", "strategy", "status", "origin", "source_family", "source_date", "qualification", "gates")
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    LEAD_ID_FIELD_NUMBER: _ClassVar[int]
    DISPLAY_LABEL_FIELD_NUMBER: _ClassVar[int]
    ORGANIZATION_FIELD_NUMBER: _ClassVar[int]
    COUNTY_FIELD_NUMBER: _ClassVar[int]
    TIER_FIELD_NUMBER: _ClassVar[int]
    SCORE_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FAMILY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_DATE_FIELD_NUMBER: _ClassVar[int]
    QUALIFICATION_FIELD_NUMBER: _ClassVar[int]
    GATES_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    lead_id: str
    display_label: str
    organization: str
    county: str
    tier: str
    score: int
    strategy: str
    status: str
    origin: str
    source_family: str
    source_date: str
    qualification: str
    gates: _containers.RepeatedCompositeFieldContainer[OutreachGate]
    def __init__(self, campaign_id: _Optional[str] = ..., lead_id: _Optional[str] = ..., display_label: _Optional[str] = ..., organization: _Optional[str] = ..., county: _Optional[str] = ..., tier: _Optional[str] = ..., score: _Optional[int] = ..., strategy: _Optional[str] = ..., status: _Optional[str] = ..., origin: _Optional[str] = ..., source_family: _Optional[str] = ..., source_date: _Optional[str] = ..., qualification: _Optional[str] = ..., gates: _Optional[_Iterable[_Union[OutreachGate, _Mapping]]] = ...) -> None: ...

class OutreachGate(_message.Message):
    __slots__ = ("gate", "status", "evidence_ref", "evidence_date")
    GATE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REF_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_DATE_FIELD_NUMBER: _ClassVar[int]
    gate: str
    status: str
    evidence_ref: str
    evidence_date: str
    def __init__(self, gate: _Optional[str] = ..., status: _Optional[str] = ..., evidence_ref: _Optional[str] = ..., evidence_date: _Optional[str] = ...) -> None: ...

class OutreachProofAsset(_message.Message):
    __slots__ = ("name", "path", "status", "campaign_ids")
    NAME_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_IDS_FIELD_NUMBER: _ClassVar[int]
    name: str
    path: str
    status: str
    campaign_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, name: _Optional[str] = ..., path: _Optional[str] = ..., status: _Optional[str] = ..., campaign_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class OutreachPacket(_message.Message):
    __slots__ = ("proposal_id", "campaign_id", "lead_id", "draft_id", "draft_revision", "state", "kind", "created_at", "updated_at")
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    LEAD_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_REVISION_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    proposal_id: str
    campaign_id: str
    lead_id: str
    draft_id: str
    draft_revision: str
    state: str
    kind: str
    created_at: str
    updated_at: str
    def __init__(self, proposal_id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., lead_id: _Optional[str] = ..., draft_id: _Optional[str] = ..., draft_revision: _Optional[str] = ..., state: _Optional[str] = ..., kind: _Optional[str] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class OutreachExperimentArm(_message.Message):
    __slots__ = ("arm", "strategy", "sequence_id", "weight", "lead_count")
    ARM_FIELD_NUMBER: _ClassVar[int]
    STRATEGY_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_ID_FIELD_NUMBER: _ClassVar[int]
    WEIGHT_FIELD_NUMBER: _ClassVar[int]
    LEAD_COUNT_FIELD_NUMBER: _ClassVar[int]
    arm: str
    strategy: str
    sequence_id: str
    weight: int
    lead_count: int
    def __init__(self, arm: _Optional[str] = ..., strategy: _Optional[str] = ..., sequence_id: _Optional[str] = ..., weight: _Optional[int] = ..., lead_count: _Optional[int] = ...) -> None: ...

class OutreachExperiment(_message.Message):
    __slots__ = ("id", "campaign_id", "name", "mode", "status", "arms", "assignment_count", "created_at", "updated_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ARMS_FIELD_NUMBER: _ClassVar[int]
    ASSIGNMENT_COUNT_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    campaign_id: str
    name: str
    mode: str
    status: str
    arms: _containers.RepeatedCompositeFieldContainer[OutreachExperimentArm]
    assignment_count: int
    created_at: str
    updated_at: str
    def __init__(self, id: _Optional[str] = ..., campaign_id: _Optional[str] = ..., name: _Optional[str] = ..., mode: _Optional[str] = ..., status: _Optional[str] = ..., arms: _Optional[_Iterable[_Union[OutreachExperimentArm, _Mapping]]] = ..., assignment_count: _Optional[int] = ..., created_at: _Optional[str] = ..., updated_at: _Optional[str] = ...) -> None: ...

class GetOutreachOverviewRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetOutreachOverviewResponse(_message.Message):
    __slots__ = ("overview",)
    OVERVIEW_FIELD_NUMBER: _ClassVar[int]
    overview: OutreachOverview
    def __init__(self, overview: _Optional[_Union[OutreachOverview, _Mapping]] = ...) -> None: ...

class ListOutreachCampaignsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListOutreachCampaignsResponse(_message.Message):
    __slots__ = ("campaigns",)
    CAMPAIGNS_FIELD_NUMBER: _ClassVar[int]
    campaigns: _containers.RepeatedCompositeFieldContainer[OutreachCampaign]
    def __init__(self, campaigns: _Optional[_Iterable[_Union[OutreachCampaign, _Mapping]]] = ...) -> None: ...

class GetOutreachCampaignRequest(_message.Message):
    __slots__ = ("id",)
    ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    def __init__(self, id: _Optional[str] = ...) -> None: ...

class GetOutreachCampaignResponse(_message.Message):
    __slots__ = ("campaign", "leads")
    CAMPAIGN_FIELD_NUMBER: _ClassVar[int]
    LEADS_FIELD_NUMBER: _ClassVar[int]
    campaign: OutreachCampaign
    leads: _containers.RepeatedCompositeFieldContainer[OutreachLead]
    def __init__(self, campaign: _Optional[_Union[OutreachCampaign, _Mapping]] = ..., leads: _Optional[_Iterable[_Union[OutreachLead, _Mapping]]] = ...) -> None: ...

class ListOutreachLeadsRequest(_message.Message):
    __slots__ = ("campaign_id", "qualification")
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    QUALIFICATION_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    qualification: str
    def __init__(self, campaign_id: _Optional[str] = ..., qualification: _Optional[str] = ...) -> None: ...

class ListOutreachLeadsResponse(_message.Message):
    __slots__ = ("leads",)
    LEADS_FIELD_NUMBER: _ClassVar[int]
    leads: _containers.RepeatedCompositeFieldContainer[OutreachLead]
    def __init__(self, leads: _Optional[_Iterable[_Union[OutreachLead, _Mapping]]] = ...) -> None: ...

class ListOutreachPacketsRequest(_message.Message):
    __slots__ = ("campaign_id", "lead_id", "state")
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    LEAD_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    lead_id: str
    state: str
    def __init__(self, campaign_id: _Optional[str] = ..., lead_id: _Optional[str] = ..., state: _Optional[str] = ...) -> None: ...

class ListOutreachPacketsResponse(_message.Message):
    __slots__ = ("packets",)
    PACKETS_FIELD_NUMBER: _ClassVar[int]
    packets: _containers.RepeatedCompositeFieldContainer[OutreachPacket]
    def __init__(self, packets: _Optional[_Iterable[_Union[OutreachPacket, _Mapping]]] = ...) -> None: ...

class ListOutreachProofAssetsRequest(_message.Message):
    __slots__ = ("campaign_id",)
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    def __init__(self, campaign_id: _Optional[str] = ...) -> None: ...

class ListOutreachProofAssetsResponse(_message.Message):
    __slots__ = ("proof_assets",)
    PROOF_ASSETS_FIELD_NUMBER: _ClassVar[int]
    proof_assets: _containers.RepeatedCompositeFieldContainer[OutreachProofAsset]
    def __init__(self, proof_assets: _Optional[_Iterable[_Union[OutreachProofAsset, _Mapping]]] = ...) -> None: ...

class ListOutreachExperimentsRequest(_message.Message):
    __slots__ = ("campaign_id",)
    CAMPAIGN_ID_FIELD_NUMBER: _ClassVar[int]
    campaign_id: str
    def __init__(self, campaign_id: _Optional[str] = ...) -> None: ...

class ListOutreachExperimentsResponse(_message.Message):
    __slots__ = ("experiments",)
    EXPERIMENTS_FIELD_NUMBER: _ClassVar[int]
    experiments: _containers.RepeatedCompositeFieldContainer[OutreachExperiment]
    def __init__(self, experiments: _Optional[_Iterable[_Union[OutreachExperiment, _Mapping]]] = ...) -> None: ...
