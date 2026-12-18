import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from buf.validate import validate_pb2 as _validate_pb2
from money_ledger.v1.ledger import ledger_pb2 as _ledger_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class NodeKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    NODE_KIND_UNSPECIFIED: _ClassVar[NodeKind]
    OFFER: _ClassVar[NodeKind]
    VARIANT: _ClassVar[NodeKind]
    CHANNEL: _ClassVar[NodeKind]
    REVENUE_LINE: _ClassVar[NodeKind]
    DELIVERABLE: _ClassVar[NodeKind]
    RAMP: _ClassVar[NodeKind]
    STREAM: _ClassVar[NodeKind]
    AUDIENCE: _ClassVar[NodeKind]

class Status(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STATUS_UNSPECIFIED: _ClassVar[Status]
    IDEA: _ClassVar[Status]
    CANDIDATE: _ClassVar[Status]
    TRIGGER_MET: _ClassVar[Status]
    ACTIVE: _ClassVar[Status]
    SHIPPED: _ClassVar[Status]
    RETIRED: _ClassVar[Status]
    PROPOSED: _ClassVar[Status]

class Verdict(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    VERDICT_UNSPECIFIED: _ClassVar[Verdict]
    SATISFIED: _ClassVar[Verdict]
    UNSATISFIED: _ClassVar[Verdict]
    UNKNOWN: _ClassVar[Verdict]

class SourceMode(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    SOURCE_MODE_UNSPECIFIED: _ClassVar[SourceMode]
    SOURCE_MODE_FIXTURE: _ClassVar[SourceMode]
    SOURCE_MODE_OPERATOR_SUPPLIED: _ClassVar[SourceMode]

class EvaluationResult(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    EVALUATION_RESULT_UNSPECIFIED: _ClassVar[EvaluationResult]
    EVALUATION_SUCCEEDED: _ClassVar[EvaluationResult]
    EVALUATION_FAILED: _ClassVar[EvaluationResult]
    EVALUATION_NOT_RUN: _ClassVar[EvaluationResult]

class DeliverableClass(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    DELIVERABLE_CLASS_UNSPECIFIED: _ClassVar[DeliverableClass]
    MARKETED: _ClassVar[DeliverableClass]
    ENABLING: _ClassVar[DeliverableClass]

class FinishBar(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FINISH_BAR_UNSPECIFIED: _ClassVar[FinishBar]
    CUSTOMER_FACING: _ClassVar[FinishBar]
    OPERATOR_FACING: _ClassVar[FinishBar]
    INTERNAL: _ClassVar[FinishBar]

class TriggerComposition(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    TRIGGER_COMPOSITION_UNSPECIFIED: _ClassVar[TriggerComposition]
    ALL: _ClassVar[TriggerComposition]
    ANY: _ClassVar[TriggerComposition]

class FactFreshness(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FACT_FRESHNESS_UNSPECIFIED: _ClassVar[FactFreshness]
    FACT_FRESHNESS_FRESH: _ClassVar[FactFreshness]
    FACT_FRESHNESS_STALE: _ClassVar[FactFreshness]
    FACT_FRESHNESS_UNKNOWN: _ClassVar[FactFreshness]
NODE_KIND_UNSPECIFIED: NodeKind
OFFER: NodeKind
VARIANT: NodeKind
CHANNEL: NodeKind
REVENUE_LINE: NodeKind
DELIVERABLE: NodeKind
RAMP: NodeKind
STREAM: NodeKind
AUDIENCE: NodeKind
STATUS_UNSPECIFIED: Status
IDEA: Status
CANDIDATE: Status
TRIGGER_MET: Status
ACTIVE: Status
SHIPPED: Status
RETIRED: Status
PROPOSED: Status
VERDICT_UNSPECIFIED: Verdict
SATISFIED: Verdict
UNSATISFIED: Verdict
UNKNOWN: Verdict
SOURCE_MODE_UNSPECIFIED: SourceMode
SOURCE_MODE_FIXTURE: SourceMode
SOURCE_MODE_OPERATOR_SUPPLIED: SourceMode
EVALUATION_RESULT_UNSPECIFIED: EvaluationResult
EVALUATION_SUCCEEDED: EvaluationResult
EVALUATION_FAILED: EvaluationResult
EVALUATION_NOT_RUN: EvaluationResult
DELIVERABLE_CLASS_UNSPECIFIED: DeliverableClass
MARKETED: DeliverableClass
ENABLING: DeliverableClass
FINISH_BAR_UNSPECIFIED: FinishBar
CUSTOMER_FACING: FinishBar
OPERATOR_FACING: FinishBar
INTERNAL: FinishBar
TRIGGER_COMPOSITION_UNSPECIFIED: TriggerComposition
ALL: TriggerComposition
ANY: TriggerComposition
FACT_FRESHNESS_UNSPECIFIED: FactFreshness
FACT_FRESHNESS_FRESH: FactFreshness
FACT_FRESHNESS_STALE: FactFreshness
FACT_FRESHNESS_UNKNOWN: FactFreshness

class Node(_message.Message):
    __slots__ = ("id", "kind", "name", "status", "trigger_id", "created_at", "actual_account_id", "release_rank", "deliverable_class", "finish_bar")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_RANK_FIELD_NUMBER: _ClassVar[int]
    DELIVERABLE_CLASS_FIELD_NUMBER: _ClassVar[int]
    FINISH_BAR_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: NodeKind
    name: str
    status: Status
    trigger_id: str
    created_at: _timestamp_pb2.Timestamp
    actual_account_id: str
    release_rank: int
    deliverable_class: DeliverableClass
    finish_bar: FinishBar
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[_Union[NodeKind, str]] = ..., name: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ..., trigger_id: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., actual_account_id: _Optional[str] = ..., release_rank: _Optional[int] = ..., deliverable_class: _Optional[_Union[DeliverableClass, str]] = ..., finish_bar: _Optional[_Union[FinishBar, str]] = ...) -> None: ...

class Edge(_message.Message):
    __slots__ = ("id", "from_id", "to_id", "kind", "intended_price_minor", "currency", "intended_price_declared")
    ID_FIELD_NUMBER: _ClassVar[int]
    FROM_ID_FIELD_NUMBER: _ClassVar[int]
    TO_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    INTENDED_PRICE_MINOR_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    INTENDED_PRICE_DECLARED_FIELD_NUMBER: _ClassVar[int]
    id: str
    from_id: str
    to_id: str
    kind: str
    intended_price_minor: int
    currency: str
    intended_price_declared: bool
    def __init__(self, id: _Optional[str] = ..., from_id: _Optional[str] = ..., to_id: _Optional[str] = ..., kind: _Optional[str] = ..., intended_price_minor: _Optional[int] = ..., currency: _Optional[str] = ..., intended_price_declared: _Optional[bool] = ...) -> None: ...

class TriggerClause(_message.Message):
    __slots__ = ("fact_name", "operator", "threshold")
    FACT_NAME_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_FIELD_NUMBER: _ClassVar[int]
    THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    fact_name: str
    operator: str
    threshold: float
    def __init__(self, fact_name: _Optional[str] = ..., operator: _Optional[str] = ..., threshold: _Optional[float] = ...) -> None: ...

class Fact(_message.Message):
    __slots__ = ("name", "value", "observed_at", "stale_after_days", "dimension")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    STALE_AFTER_DAYS_FIELD_NUMBER: _ClassVar[int]
    DIMENSION_FIELD_NUMBER: _ClassVar[int]
    name: str
    value: float
    observed_at: _timestamp_pb2.Timestamp
    stale_after_days: int
    dimension: str
    def __init__(self, name: _Optional[str] = ..., value: _Optional[float] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., stale_after_days: _Optional[int] = ..., dimension: _Optional[str] = ...) -> None: ...

class Trigger(_message.Message):
    __slots__ = ("id", "node_id", "fact_name", "operator", "threshold", "expression", "clauses", "composition")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    FACT_NAME_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_FIELD_NUMBER: _ClassVar[int]
    THRESHOLD_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    CLAUSES_FIELD_NUMBER: _ClassVar[int]
    COMPOSITION_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    fact_name: str
    operator: str
    threshold: float
    expression: str
    clauses: _containers.RepeatedCompositeFieldContainer[TriggerClause]
    composition: TriggerComposition
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., fact_name: _Optional[str] = ..., operator: _Optional[str] = ..., threshold: _Optional[float] = ..., expression: _Optional[str] = ..., clauses: _Optional[_Iterable[_Union[TriggerClause, _Mapping]]] = ..., composition: _Optional[_Union[TriggerComposition, str]] = ...) -> None: ...

class Evaluation(_message.Message):
    __slots__ = ("id", "node_id", "verdict", "fact_name", "explanation", "evaluated_at", "fact_age_seconds", "fact_names")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    FACT_NAME_FIELD_NUMBER: _ClassVar[int]
    EXPLANATION_FIELD_NUMBER: _ClassVar[int]
    EVALUATED_AT_FIELD_NUMBER: _ClassVar[int]
    FACT_AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    FACT_NAMES_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    verdict: Verdict
    fact_name: str
    explanation: str
    evaluated_at: _timestamp_pb2.Timestamp
    fact_age_seconds: int
    fact_names: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., verdict: _Optional[_Union[Verdict, str]] = ..., fact_name: _Optional[str] = ..., explanation: _Optional[str] = ..., evaluated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., fact_age_seconds: _Optional[int] = ..., fact_names: _Optional[_Iterable[str]] = ...) -> None: ...

class ProposalDecline(_message.Message):
    __slots__ = ("actor", "reason", "created_at")
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    actor: str
    reason: str
    created_at: _timestamp_pb2.Timestamp
    def __init__(self, actor: _Optional[str] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class Proposal(_message.Message):
    __slots__ = ("id", "node_id", "actor", "requested_status", "reason", "created_at", "decline_history", "evidence_reference")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REQUESTED_STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    DECLINE_HISTORY_FIELD_NUMBER: _ClassVar[int]
    EVIDENCE_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    actor: str
    requested_status: Status
    reason: str
    created_at: _timestamp_pb2.Timestamp
    decline_history: _containers.RepeatedCompositeFieldContainer[ProposalDecline]
    evidence_reference: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., actor: _Optional[str] = ..., requested_status: _Optional[_Union[Status, str]] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., decline_history: _Optional[_Iterable[_Union[ProposalDecline, _Mapping]]] = ..., evidence_reference: _Optional[str] = ...) -> None: ...

class Availability(_message.Message):
    __slots__ = ("source", "reason", "last_success_at")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    LAST_SUCCESS_AT_FIELD_NUMBER: _ClassVar[int]
    source: str
    reason: str
    last_success_at: _timestamp_pb2.Timestamp
    def __init__(self, source: _Optional[str] = ..., reason: _Optional[str] = ..., last_success_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class BoardEntry(_message.Message):
    __slots__ = ("node_id", "title", "rank_reason", "status", "actual_minor", "actuals_available", "availability")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    RANK_REASON_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_MINOR_FIELD_NUMBER: _ClassVar[int]
    ACTUALS_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    title: str
    rank_reason: str
    status: Status
    actual_minor: int
    actuals_available: bool
    availability: _containers.RepeatedCompositeFieldContainer[Availability]
    def __init__(self, node_id: _Optional[str] = ..., title: _Optional[str] = ..., rank_reason: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ..., actual_minor: _Optional[int] = ..., actuals_available: _Optional[bool] = ..., availability: _Optional[_Iterable[_Union[Availability, _Mapping]]] = ...) -> None: ...

class EvaluationCondition(_message.Message):
    __slots__ = ("last_run_at", "last_result", "nodes_scored", "age_seconds", "degraded", "reason")
    LAST_RUN_AT_FIELD_NUMBER: _ClassVar[int]
    LAST_RESULT_FIELD_NUMBER: _ClassVar[int]
    NODES_SCORED_FIELD_NUMBER: _ClassVar[int]
    AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    DEGRADED_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    last_run_at: _timestamp_pb2.Timestamp
    last_result: EvaluationResult
    nodes_scored: int
    age_seconds: int
    degraded: bool
    reason: str
    def __init__(self, last_run_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., last_result: _Optional[_Union[EvaluationResult, str]] = ..., nodes_scored: _Optional[int] = ..., age_seconds: _Optional[int] = ..., degraded: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class BoardResponse(_message.Message):
    __slots__ = ("entries", "position", "availability", "evaluation", "goals", "default_alive_gap", "posture_source", "posture_age_seconds", "observed_at")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    POSITION_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    EVALUATION_FIELD_NUMBER: _ClassVar[int]
    GOALS_FIELD_NUMBER: _ClassVar[int]
    DEFAULT_ALIVE_GAP_FIELD_NUMBER: _ClassVar[int]
    POSTURE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    POSTURE_AGE_SECONDS_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_AT_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[BoardEntry]
    position: _ledger_pb2.PositionResponse
    availability: _containers.RepeatedCompositeFieldContainer[Availability]
    evaluation: EvaluationCondition
    goals: _containers.RepeatedCompositeFieldContainer[_ledger_pb2.GoalVerdict]
    default_alive_gap: str
    posture_source: str
    posture_age_seconds: int
    observed_at: _timestamp_pb2.Timestamp
    def __init__(self, entries: _Optional[_Iterable[_Union[BoardEntry, _Mapping]]] = ..., position: _Optional[_Union[_ledger_pb2.PositionResponse, _Mapping]] = ..., availability: _Optional[_Iterable[_Union[Availability, _Mapping]]] = ..., evaluation: _Optional[_Union[EvaluationCondition, _Mapping]] = ..., goals: _Optional[_Iterable[_Union[_ledger_pb2.GoalVerdict, _Mapping]]] = ..., default_alive_gap: _Optional[str] = ..., posture_source: _Optional[str] = ..., posture_age_seconds: _Optional[int] = ..., observed_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class CreateNodeRequest(_message.Message):
    __slots__ = ("kind", "name", "status", "trigger_id", "actual_account_id", "deliverable_class", "finish_bar", "actor", "reason")
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    DELIVERABLE_CLASS_FIELD_NUMBER: _ClassVar[int]
    FINISH_BAR_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    kind: NodeKind
    name: str
    status: Status
    trigger_id: str
    actual_account_id: str
    deliverable_class: DeliverableClass
    finish_bar: FinishBar
    actor: str
    reason: str
    def __init__(self, kind: _Optional[_Union[NodeKind, str]] = ..., name: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ..., trigger_id: _Optional[str] = ..., actual_account_id: _Optional[str] = ..., deliverable_class: _Optional[_Union[DeliverableClass, str]] = ..., finish_bar: _Optional[_Union[FinishBar, str]] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class CreateNodeResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class ListNodesRequest(_message.Message):
    __slots__ = ("kind", "status")
    KIND_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    kind: NodeKind
    status: Status
    def __init__(self, kind: _Optional[_Union[NodeKind, str]] = ..., status: _Optional[_Union[Status, str]] = ...) -> None: ...

class ListNodesResponse(_message.Message):
    __slots__ = ("nodes",)
    NODES_FIELD_NUMBER: _ClassVar[int]
    nodes: _containers.RepeatedCompositeFieldContainer[Node]
    def __init__(self, nodes: _Optional[_Iterable[_Union[Node, _Mapping]]] = ...) -> None: ...

class TransitionRequest(_message.Message):
    __slots__ = ("node_id", "status", "actor")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    status: Status
    actor: str
    def __init__(self, node_id: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ..., actor: _Optional[str] = ...) -> None: ...

class MapAccountRequest(_message.Message):
    __slots__ = ("node_id", "actual_account_id", "actor", "reason")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    actual_account_id: str
    actor: str
    reason: str
    def __init__(self, node_id: _Optional[str] = ..., actual_account_id: _Optional[str] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class MapAccountResponse(_message.Message):
    __slots__ = ("node", "prior_account_id")
    NODE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_ACCOUNT_ID_FIELD_NUMBER: _ClassVar[int]
    node: Node
    prior_account_id: str
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., prior_account_id: _Optional[str] = ...) -> None: ...

class TransitionResponse(_message.Message):
    __slots__ = ("node",)
    NODE_FIELD_NUMBER: _ClassVar[int]
    node: Node
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class CreateEdgeRequest(_message.Message):
    __slots__ = ("edge",)
    EDGE_FIELD_NUMBER: _ClassVar[int]
    edge: Edge
    def __init__(self, edge: _Optional[_Union[Edge, _Mapping]] = ...) -> None: ...

class CreateEdgeResponse(_message.Message):
    __slots__ = ("edge",)
    EDGE_FIELD_NUMBER: _ClassVar[int]
    edge: Edge
    def __init__(self, edge: _Optional[_Union[Edge, _Mapping]] = ...) -> None: ...

class DeclareTriggerRequest(_message.Message):
    __slots__ = ("trigger",)
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    trigger: Trigger
    def __init__(self, trigger: _Optional[_Union[Trigger, _Mapping]] = ...) -> None: ...

class DeclareTriggerResponse(_message.Message):
    __slots__ = ("trigger",)
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    trigger: Trigger
    def __init__(self, trigger: _Optional[_Union[Trigger, _Mapping]] = ...) -> None: ...

class AddFactRequest(_message.Message):
    __slots__ = ("fact",)
    FACT_FIELD_NUMBER: _ClassVar[int]
    fact: Fact
    def __init__(self, fact: _Optional[_Union[Fact, _Mapping]] = ...) -> None: ...

class AddFactResponse(_message.Message):
    __slots__ = ("fact",)
    FACT_FIELD_NUMBER: _ClassVar[int]
    fact: Fact
    def __init__(self, fact: _Optional[_Union[Fact, _Mapping]] = ...) -> None: ...

class EvaluateRequest(_message.Message):
    __slots__ = ("dry_run",)
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    dry_run: bool
    def __init__(self, dry_run: _Optional[bool] = ...) -> None: ...

class EvaluateResponse(_message.Message):
    __slots__ = ("evaluations",)
    EVALUATIONS_FIELD_NUMBER: _ClassVar[int]
    evaluations: _containers.RepeatedCompositeFieldContainer[Evaluation]
    def __init__(self, evaluations: _Optional[_Iterable[_Union[Evaluation, _Mapping]]] = ...) -> None: ...

class PromoteRequest(_message.Message):
    __slots__ = ("node_id", "actor", "role")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    ROLE_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    actor: str
    role: str
    def __init__(self, node_id: _Optional[str] = ..., actor: _Optional[str] = ..., role: _Optional[str] = ...) -> None: ...

class PromoteResponse(_message.Message):
    __slots__ = ("proposal",)
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    proposal: Proposal
    def __init__(self, proposal: _Optional[_Union[Proposal, _Mapping]] = ...) -> None: ...

class ListProposalsRequest(_message.Message):
    __slots__ = ("node_id", "status")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    status: Status
    def __init__(self, node_id: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ...) -> None: ...

class ListProposalsResponse(_message.Message):
    __slots__ = ("proposals",)
    PROPOSALS_FIELD_NUMBER: _ClassVar[int]
    proposals: _containers.RepeatedCompositeFieldContainer[Proposal]
    def __init__(self, proposals: _Optional[_Iterable[_Union[Proposal, _Mapping]]] = ...) -> None: ...

class ListAuditRequest(_message.Message):
    __slots__ = ("node_id", "limit")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    limit: int
    def __init__(self, node_id: _Optional[str] = ..., limit: _Optional[int] = ...) -> None: ...

class CatalogAuditEntry(_message.Message):
    __slots__ = ("id", "node_id", "actor", "prior_status", "next_status", "reason", "created_at", "related_node_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    PRIOR_STATUS_FIELD_NUMBER: _ClassVar[int]
    NEXT_STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    RELATED_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    node_id: str
    actor: str
    prior_status: Status
    next_status: Status
    reason: str
    created_at: _timestamp_pb2.Timestamp
    related_node_id: str
    def __init__(self, id: _Optional[str] = ..., node_id: _Optional[str] = ..., actor: _Optional[str] = ..., prior_status: _Optional[_Union[Status, str]] = ..., next_status: _Optional[_Union[Status, str]] = ..., reason: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., related_node_id: _Optional[str] = ...) -> None: ...

class ListAuditResponse(_message.Message):
    __slots__ = ("entries", "records", "truncated")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    RECORDS_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedScalarFieldContainer[str]
    records: _containers.RepeatedCompositeFieldContainer[CatalogAuditEntry]
    truncated: bool
    def __init__(self, entries: _Optional[_Iterable[str]] = ..., records: _Optional[_Iterable[_Union[CatalogAuditEntry, _Mapping]]] = ..., truncated: _Optional[bool] = ...) -> None: ...

class FactRead(_message.Message):
    __slots__ = ("fact", "freshness")
    FACT_FIELD_NUMBER: _ClassVar[int]
    FRESHNESS_FIELD_NUMBER: _ClassVar[int]
    fact: Fact
    freshness: FactFreshness
    def __init__(self, fact: _Optional[_Union[Fact, _Mapping]] = ..., freshness: _Optional[_Union[FactFreshness, str]] = ...) -> None: ...

class ListFactsRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListFactsResponse(_message.Message):
    __slots__ = ("facts", "evaluated_at")
    FACTS_FIELD_NUMBER: _ClassVar[int]
    EVALUATED_AT_FIELD_NUMBER: _ClassVar[int]
    facts: _containers.RepeatedCompositeFieldContainer[FactRead]
    evaluated_at: _timestamp_pb2.Timestamp
    def __init__(self, facts: _Optional[_Iterable[_Union[FactRead, _Mapping]]] = ..., evaluated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class ListTriggersRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ListTriggersResponse(_message.Message):
    __slots__ = ("triggers",)
    TRIGGERS_FIELD_NUMBER: _ClassVar[int]
    triggers: _containers.RepeatedCompositeFieldContainer[Trigger]
    def __init__(self, triggers: _Optional[_Iterable[_Union[Trigger, _Mapping]]] = ...) -> None: ...

class ListEdgesRequest(_message.Message):
    __slots__ = ("node_id",)
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    def __init__(self, node_id: _Optional[str] = ...) -> None: ...

class ListEdgesResponse(_message.Message):
    __slots__ = ("edges",)
    EDGES_FIELD_NUMBER: _ClassVar[int]
    edges: _containers.RepeatedCompositeFieldContainer[Edge]
    def __init__(self, edges: _Optional[_Iterable[_Union[Edge, _Mapping]]] = ...) -> None: ...

class ProjectionRequest(_message.Message):
    __slots__ = ("projection",)
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    projection: str
    def __init__(self, projection: _Optional[str] = ...) -> None: ...

class ImportCatalogRequest(_message.Message):
    __slots__ = ("source_path", "source_mode", "apply", "actor")
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_MODE_FIELD_NUMBER: _ClassVar[int]
    APPLY_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    source_path: str
    source_mode: SourceMode
    apply: bool
    actor: str
    def __init__(self, source_path: _Optional[str] = ..., source_mode: _Optional[_Union[SourceMode, str]] = ..., apply: _Optional[bool] = ..., actor: _Optional[str] = ...) -> None: ...

class ImportFileReport(_message.Message):
    __slots__ = ("path", "read", "written", "findings", "cardinality", "node_kind")
    PATH_FIELD_NUMBER: _ClassVar[int]
    READ_FIELD_NUMBER: _ClassVar[int]
    WRITTEN_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    CARDINALITY_FIELD_NUMBER: _ClassVar[int]
    NODE_KIND_FIELD_NUMBER: _ClassVar[int]
    path: str
    read: int
    written: int
    findings: int
    cardinality: str
    node_kind: NodeKind
    def __init__(self, path: _Optional[str] = ..., read: _Optional[int] = ..., written: _Optional[int] = ..., findings: _Optional[int] = ..., cardinality: _Optional[str] = ..., node_kind: _Optional[_Union[NodeKind, str]] = ...) -> None: ...

class StatusMapEntry(_message.Message):
    __slots__ = ("path", "status", "recognized", "line")
    PATH_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    RECOGNIZED_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    path: str
    status: Status
    recognized: bool
    line: int
    def __init__(self, path: _Optional[str] = ..., status: _Optional[_Union[Status, str]] = ..., recognized: _Optional[bool] = ..., line: _Optional[int] = ...) -> None: ...

class ImportFinding(_message.Message):
    __slots__ = ("path", "reason", "blocking", "line")
    PATH_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    BLOCKING_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    path: str
    reason: str
    blocking: bool
    line: int
    def __init__(self, path: _Optional[str] = ..., reason: _Optional[str] = ..., blocking: _Optional[bool] = ..., line: _Optional[int] = ...) -> None: ...

class ImportCatalogResponse(_message.Message):
    __slots__ = ("files", "status_map", "findings", "total_findings", "applied")
    FILES_FIELD_NUMBER: _ClassVar[int]
    STATUS_MAP_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    files: _containers.RepeatedCompositeFieldContainer[ImportFileReport]
    status_map: _containers.RepeatedCompositeFieldContainer[StatusMapEntry]
    findings: _containers.RepeatedCompositeFieldContainer[ImportFinding]
    total_findings: int
    applied: bool
    def __init__(self, files: _Optional[_Iterable[_Union[ImportFileReport, _Mapping]]] = ..., status_map: _Optional[_Iterable[_Union[StatusMapEntry, _Mapping]]] = ..., findings: _Optional[_Iterable[_Union[ImportFinding, _Mapping]]] = ..., total_findings: _Optional[int] = ..., applied: _Optional[bool] = ...) -> None: ...

class MergeNodesRequest(_message.Message):
    __slots__ = ("surviving_id", "duplicate_id", "actor", "dry_run", "reason")
    SURVIVING_ID_FIELD_NUMBER: _ClassVar[int]
    DUPLICATE_ID_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    surviving_id: str
    duplicate_id: str
    actor: str
    dry_run: bool
    reason: str
    def __init__(self, surviving_id: _Optional[str] = ..., duplicate_id: _Optional[str] = ..., actor: _Optional[str] = ..., dry_run: _Optional[bool] = ..., reason: _Optional[str] = ...) -> None: ...

class MergeNodesResponse(_message.Message):
    __slots__ = ("surviving", "moved_edges", "moved_triggers", "moved_evaluations", "moved_proposals", "moved_findings", "collapsed_edge_ids", "retired")
    SURVIVING_FIELD_NUMBER: _ClassVar[int]
    MOVED_EDGES_FIELD_NUMBER: _ClassVar[int]
    MOVED_TRIGGERS_FIELD_NUMBER: _ClassVar[int]
    MOVED_EVALUATIONS_FIELD_NUMBER: _ClassVar[int]
    MOVED_PROPOSALS_FIELD_NUMBER: _ClassVar[int]
    MOVED_FINDINGS_FIELD_NUMBER: _ClassVar[int]
    COLLAPSED_EDGE_IDS_FIELD_NUMBER: _ClassVar[int]
    RETIRED_FIELD_NUMBER: _ClassVar[int]
    surviving: Node
    moved_edges: int
    moved_triggers: int
    moved_evaluations: int
    moved_proposals: int
    moved_findings: int
    collapsed_edge_ids: _containers.RepeatedScalarFieldContainer[str]
    retired: Node
    def __init__(self, surviving: _Optional[_Union[Node, _Mapping]] = ..., moved_edges: _Optional[int] = ..., moved_triggers: _Optional[int] = ..., moved_evaluations: _Optional[int] = ..., moved_proposals: _Optional[int] = ..., moved_findings: _Optional[int] = ..., collapsed_edge_ids: _Optional[_Iterable[str]] = ..., retired: _Optional[_Union[Node, _Mapping]] = ...) -> None: ...

class RenameNodeRequest(_message.Message):
    __slots__ = ("node_id", "name", "actor", "reason")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    name: str
    actor: str
    reason: str
    def __init__(self, node_id: _Optional[str] = ..., name: _Optional[str] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class RenameNodeResponse(_message.Message):
    __slots__ = ("node", "prior_name")
    NODE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_NAME_FIELD_NUMBER: _ClassVar[int]
    node: Node
    prior_name: str
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., prior_name: _Optional[str] = ...) -> None: ...

class VerifyCatalogRequest(_message.Message):
    __slots__ = ("source_path", "source_mode")
    SOURCE_PATH_FIELD_NUMBER: _ClassVar[int]
    SOURCE_MODE_FIELD_NUMBER: _ClassVar[int]
    source_path: str
    source_mode: SourceMode
    def __init__(self, source_path: _Optional[str] = ..., source_mode: _Optional[_Union[SourceMode, str]] = ...) -> None: ...

class VerifyFileReport(_message.Message):
    __slots__ = ("path", "expected", "live")
    PATH_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    LIVE_FIELD_NUMBER: _ClassVar[int]
    path: str
    expected: int
    live: int
    def __init__(self, path: _Optional[str] = ..., expected: _Optional[int] = ..., live: _Optional[int] = ...) -> None: ...

class VerifyCatalogResponse(_message.Message):
    __slots__ = ("files", "duplicate_identities", "orphan_edge_ids", "extra_node_ids", "total_drift", "reconciled", "comparable", "not_comparable_reason", "scenario_gaps")
    FILES_FIELD_NUMBER: _ClassVar[int]
    DUPLICATE_IDENTITIES_FIELD_NUMBER: _ClassVar[int]
    ORPHAN_EDGE_IDS_FIELD_NUMBER: _ClassVar[int]
    EXTRA_NODE_IDS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_DRIFT_FIELD_NUMBER: _ClassVar[int]
    RECONCILED_FIELD_NUMBER: _ClassVar[int]
    COMPARABLE_FIELD_NUMBER: _ClassVar[int]
    NOT_COMPARABLE_REASON_FIELD_NUMBER: _ClassVar[int]
    SCENARIO_GAPS_FIELD_NUMBER: _ClassVar[int]
    files: _containers.RepeatedCompositeFieldContainer[VerifyFileReport]
    duplicate_identities: _containers.RepeatedScalarFieldContainer[str]
    orphan_edge_ids: _containers.RepeatedScalarFieldContainer[str]
    extra_node_ids: _containers.RepeatedScalarFieldContainer[str]
    total_drift: int
    reconciled: bool
    comparable: bool
    not_comparable_reason: str
    scenario_gaps: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, files: _Optional[_Iterable[_Union[VerifyFileReport, _Mapping]]] = ..., duplicate_identities: _Optional[_Iterable[str]] = ..., orphan_edge_ids: _Optional[_Iterable[str]] = ..., extra_node_ids: _Optional[_Iterable[str]] = ..., total_drift: _Optional[int] = ..., reconciled: _Optional[bool] = ..., comparable: _Optional[bool] = ..., not_comparable_reason: _Optional[str] = ..., scenario_gaps: _Optional[_Iterable[str]] = ...) -> None: ...

class SpaceCell(_message.Message):
    __slots__ = ("id", "group", "question", "owner", "status", "notes")
    ID_FIELD_NUMBER: _ClassVar[int]
    GROUP_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    id: str
    group: str
    question: str
    owner: str
    status: str
    notes: str
    def __init__(self, id: _Optional[str] = ..., group: _Optional[str] = ..., question: _Optional[str] = ..., owner: _Optional[str] = ..., status: _Optional[str] = ..., notes: _Optional[str] = ...) -> None: ...

class SpaceResponse(_message.Message):
    __slots__ = ("schema_version", "projection", "owner", "denominator_confidence", "confidence_rationale", "source", "cells", "availability")
    SCHEMA_VERSION_FIELD_NUMBER: _ClassVar[int]
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    DENOMINATOR_CONFIDENCE_FIELD_NUMBER: _ClassVar[int]
    CONFIDENCE_RATIONALE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CELLS_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    schema_version: str
    projection: str
    owner: str
    denominator_confidence: str
    confidence_rationale: str
    source: str
    cells: _containers.RepeatedCompositeFieldContainer[SpaceCell]
    availability: _containers.RepeatedCompositeFieldContainer[Availability]
    def __init__(self, schema_version: _Optional[str] = ..., projection: _Optional[str] = ..., owner: _Optional[str] = ..., denominator_confidence: _Optional[str] = ..., confidence_rationale: _Optional[str] = ..., source: _Optional[str] = ..., cells: _Optional[_Iterable[_Union[SpaceCell, _Mapping]]] = ..., availability: _Optional[_Iterable[_Union[Availability, _Mapping]]] = ...) -> None: ...

class ReleaseLadderRequest(_message.Message):
    __slots__ = ("include_retired",)
    INCLUDE_RETIRED_FIELD_NUMBER: _ClassVar[int]
    include_retired: bool
    def __init__(self, include_retired: _Optional[bool] = ...) -> None: ...

class GoalImpact(_message.Message):
    __slots__ = ("goal_name", "goal_title", "deliverable_name", "projected_priority")
    GOAL_NAME_FIELD_NUMBER: _ClassVar[int]
    GOAL_TITLE_FIELD_NUMBER: _ClassVar[int]
    DELIVERABLE_NAME_FIELD_NUMBER: _ClassVar[int]
    PROJECTED_PRIORITY_FIELD_NUMBER: _ClassVar[int]
    goal_name: str
    goal_title: str
    deliverable_name: str
    projected_priority: int
    def __init__(self, goal_name: _Optional[str] = ..., goal_title: _Optional[str] = ..., deliverable_name: _Optional[str] = ..., projected_priority: _Optional[int] = ...) -> None: ...

class ReleaseLadderEntry(_message.Message):
    __slots__ = ("deliverable", "unlocked_ramps", "unlocked_streams", "audiences", "cumulative_ramps", "enablers", "goal_impacts", "readiness_goal_exists", "readiness_goal_closed", "readiness_approved_commit")
    DELIVERABLE_FIELD_NUMBER: _ClassVar[int]
    UNLOCKED_RAMPS_FIELD_NUMBER: _ClassVar[int]
    UNLOCKED_STREAMS_FIELD_NUMBER: _ClassVar[int]
    AUDIENCES_FIELD_NUMBER: _ClassVar[int]
    CUMULATIVE_RAMPS_FIELD_NUMBER: _ClassVar[int]
    ENABLERS_FIELD_NUMBER: _ClassVar[int]
    GOAL_IMPACTS_FIELD_NUMBER: _ClassVar[int]
    READINESS_GOAL_EXISTS_FIELD_NUMBER: _ClassVar[int]
    READINESS_GOAL_CLOSED_FIELD_NUMBER: _ClassVar[int]
    READINESS_APPROVED_COMMIT_FIELD_NUMBER: _ClassVar[int]
    deliverable: Node
    unlocked_ramps: _containers.RepeatedCompositeFieldContainer[Node]
    unlocked_streams: _containers.RepeatedCompositeFieldContainer[Node]
    audiences: _containers.RepeatedCompositeFieldContainer[Node]
    cumulative_ramps: _containers.RepeatedCompositeFieldContainer[Node]
    enablers: _containers.RepeatedCompositeFieldContainer[PrerequisiteNode]
    goal_impacts: _containers.RepeatedCompositeFieldContainer[GoalImpact]
    readiness_goal_exists: bool
    readiness_goal_closed: bool
    readiness_approved_commit: str
    def __init__(self, deliverable: _Optional[_Union[Node, _Mapping]] = ..., unlocked_ramps: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., unlocked_streams: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., audiences: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., cumulative_ramps: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., enablers: _Optional[_Iterable[_Union[PrerequisiteNode, _Mapping]]] = ..., goal_impacts: _Optional[_Iterable[_Union[GoalImpact, _Mapping]]] = ..., readiness_goal_exists: _Optional[bool] = ..., readiness_goal_closed: _Optional[bool] = ..., readiness_approved_commit: _Optional[str] = ...) -> None: ...

class ReleaseLadderResponse(_message.Message):
    __slots__ = ("entries", "ramps", "streams", "audiences", "enabling", "availability", "unscheduled", "generated_at")
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    RAMPS_FIELD_NUMBER: _ClassVar[int]
    STREAMS_FIELD_NUMBER: _ClassVar[int]
    AUDIENCES_FIELD_NUMBER: _ClassVar[int]
    ENABLING_FIELD_NUMBER: _ClassVar[int]
    AVAILABILITY_FIELD_NUMBER: _ClassVar[int]
    UNSCHEDULED_FIELD_NUMBER: _ClassVar[int]
    GENERATED_AT_FIELD_NUMBER: _ClassVar[int]
    entries: _containers.RepeatedCompositeFieldContainer[ReleaseLadderEntry]
    ramps: _containers.RepeatedCompositeFieldContainer[Node]
    streams: _containers.RepeatedCompositeFieldContainer[Node]
    audiences: _containers.RepeatedCompositeFieldContainer[Node]
    enabling: _containers.RepeatedCompositeFieldContainer[PrerequisiteNode]
    availability: _containers.RepeatedCompositeFieldContainer[Availability]
    unscheduled: _containers.RepeatedCompositeFieldContainer[Node]
    generated_at: _timestamp_pb2.Timestamp
    def __init__(self, entries: _Optional[_Iterable[_Union[ReleaseLadderEntry, _Mapping]]] = ..., ramps: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., streams: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., audiences: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., enabling: _Optional[_Iterable[_Union[PrerequisiteNode, _Mapping]]] = ..., availability: _Optional[_Iterable[_Union[Availability, _Mapping]]] = ..., unscheduled: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., generated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class SetReleaseRankRequest(_message.Message):
    __slots__ = ("node_id", "release_rank", "actor", "reason")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    RELEASE_RANK_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    release_rank: int
    actor: str
    reason: str
    def __init__(self, node_id: _Optional[str] = ..., release_rank: _Optional[int] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class SetReleaseRankResponse(_message.Message):
    __slots__ = ("node", "prior_release_rank")
    NODE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_RELEASE_RANK_FIELD_NUMBER: _ClassVar[int]
    node: Node
    prior_release_rank: int
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., prior_release_rank: _Optional[int] = ...) -> None: ...

class SetDeliverableClassRequest(_message.Message):
    __slots__ = ("node_id", "deliverable_class", "finish_bar", "actor", "reason")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    DELIVERABLE_CLASS_FIELD_NUMBER: _ClassVar[int]
    FINISH_BAR_FIELD_NUMBER: _ClassVar[int]
    ACTOR_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    deliverable_class: DeliverableClass
    finish_bar: FinishBar
    actor: str
    reason: str
    def __init__(self, node_id: _Optional[str] = ..., deliverable_class: _Optional[_Union[DeliverableClass, str]] = ..., finish_bar: _Optional[_Union[FinishBar, str]] = ..., actor: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class SetDeliverableClassResponse(_message.Message):
    __slots__ = ("node", "prior_class", "prior_finish_bar")
    NODE_FIELD_NUMBER: _ClassVar[int]
    PRIOR_CLASS_FIELD_NUMBER: _ClassVar[int]
    PRIOR_FINISH_BAR_FIELD_NUMBER: _ClassVar[int]
    node: Node
    prior_class: DeliverableClass
    prior_finish_bar: FinishBar
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., prior_class: _Optional[_Union[DeliverableClass, str]] = ..., prior_finish_bar: _Optional[_Union[FinishBar, str]] = ...) -> None: ...

class MeterInventoryRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class MeterInventoryEntry(_message.Message):
    __slots__ = ("limit_key", "declared_by", "bundle_keys", "byok")
    LIMIT_KEY_FIELD_NUMBER: _ClassVar[int]
    CLASS_FIELD_NUMBER: _ClassVar[int]
    DECLARED_BY_FIELD_NUMBER: _ClassVar[int]
    BUNDLE_KEYS_FIELD_NUMBER: _ClassVar[int]
    BYOK_FIELD_NUMBER: _ClassVar[int]
    limit_key: str
    declared_by: _containers.RepeatedScalarFieldContainer[str]
    bundle_keys: _containers.RepeatedScalarFieldContainer[str]
    byok: bool
    def __init__(self, limit_key: _Optional[str] = ..., declared_by: _Optional[_Iterable[str]] = ..., bundle_keys: _Optional[_Iterable[str]] = ..., byok: _Optional[bool] = ..., **kwargs) -> None: ...

class MeterInventoryResponse(_message.Message):
    __slots__ = ("meters", "undeclared_streams", "deliverable_meter_gaps", "source")
    METERS_FIELD_NUMBER: _ClassVar[int]
    UNDECLARED_STREAMS_FIELD_NUMBER: _ClassVar[int]
    DELIVERABLE_METER_GAPS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    meters: _containers.RepeatedCompositeFieldContainer[MeterInventoryEntry]
    undeclared_streams: _containers.RepeatedScalarFieldContainer[str]
    deliverable_meter_gaps: _containers.RepeatedScalarFieldContainer[str]
    source: str
    def __init__(self, meters: _Optional[_Iterable[_Union[MeterInventoryEntry, _Mapping]]] = ..., undeclared_streams: _Optional[_Iterable[str]] = ..., deliverable_meter_gaps: _Optional[_Iterable[str]] = ..., source: _Optional[str] = ...) -> None: ...

class PrerequisiteWalkRequest(_message.Message):
    __slots__ = ("stream_node_id", "max_depth", "include_shipped")
    STREAM_NODE_ID_FIELD_NUMBER: _ClassVar[int]
    MAX_DEPTH_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_SHIPPED_FIELD_NUMBER: _ClassVar[int]
    stream_node_id: str
    max_depth: int
    include_shipped: bool
    def __init__(self, stream_node_id: _Optional[str] = ..., max_depth: _Optional[int] = ..., include_shipped: _Optional[bool] = ...) -> None: ...

class PrerequisiteNode(_message.Message):
    __slots__ = ("node", "depth", "derived_urgency", "path")
    NODE_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    DERIVED_URGENCY_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    node: Node
    depth: int
    derived_urgency: int
    path: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, node: _Optional[_Union[Node, _Mapping]] = ..., depth: _Optional[int] = ..., derived_urgency: _Optional[int] = ..., path: _Optional[_Iterable[str]] = ...) -> None: ...

class PrerequisiteWalkResponse(_message.Message):
    __slots__ = ("deliverables", "unshipped", "tree", "cycle_path")
    DELIVERABLES_FIELD_NUMBER: _ClassVar[int]
    UNSHIPPED_FIELD_NUMBER: _ClassVar[int]
    TREE_FIELD_NUMBER: _ClassVar[int]
    CYCLE_PATH_FIELD_NUMBER: _ClassVar[int]
    deliverables: _containers.RepeatedCompositeFieldContainer[Node]
    unshipped: _containers.RepeatedCompositeFieldContainer[Node]
    tree: _containers.RepeatedCompositeFieldContainer[PrerequisiteNode]
    cycle_path: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, deliverables: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., unshipped: _Optional[_Iterable[_Union[Node, _Mapping]]] = ..., tree: _Optional[_Iterable[_Union[PrerequisiteNode, _Mapping]]] = ..., cycle_path: _Optional[_Iterable[str]] = ...) -> None: ...
