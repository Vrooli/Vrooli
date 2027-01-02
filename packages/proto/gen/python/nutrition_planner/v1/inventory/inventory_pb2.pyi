from nutrition_planner.v1.planning import planning_pb2 as _planning_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class InventoryEvent(_message.Message):
    __slots__ = ("id", "workspace_id", "kind", "item_id", "batch_id", "amount", "unit", "recipe_id", "created_at", "amount_mode", "expression", "storage", "best_before_date", "use_soon", "lot_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_MODE_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    STORAGE_FIELD_NUMBER: _ClassVar[int]
    BEST_BEFORE_DATE_FIELD_NUMBER: _ClassVar[int]
    USE_SOON_FIELD_NUMBER: _ClassVar[int]
    LOT_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    workspace_id: str
    kind: str
    item_id: str
    batch_id: str
    amount: str
    unit: str
    recipe_id: str
    created_at: str
    amount_mode: str
    expression: str
    storage: str
    best_before_date: str
    use_soon: bool
    lot_id: str
    def __init__(self, id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., kind: _Optional[str] = ..., item_id: _Optional[str] = ..., batch_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., recipe_id: _Optional[str] = ..., created_at: _Optional[str] = ..., amount_mode: _Optional[str] = ..., expression: _Optional[str] = ..., storage: _Optional[str] = ..., best_before_date: _Optional[str] = ..., use_soon: _Optional[bool] = ..., lot_id: _Optional[str] = ...) -> None: ...

class ListEventsRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListEventsResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[InventoryEvent]
    def __init__(self, events: _Optional[_Iterable[_Union[InventoryEvent, _Mapping]]] = ...) -> None: ...

class RecordEventRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "kind", "item_id", "batch_id", "amount", "unit", "recipe_id", "created_at", "amount_mode", "expression", "storage", "best_before_date", "use_soon", "lot_id", "stock_draft_base")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_MODE_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    STORAGE_FIELD_NUMBER: _ClassVar[int]
    BEST_BEFORE_DATE_FIELD_NUMBER: _ClassVar[int]
    USE_SOON_FIELD_NUMBER: _ClassVar[int]
    LOT_ID_FIELD_NUMBER: _ClassVar[int]
    STOCK_DRAFT_BASE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    kind: str
    item_id: str
    batch_id: str
    amount: str
    unit: str
    recipe_id: str
    created_at: str
    amount_mode: str
    expression: str
    storage: str
    best_before_date: str
    use_soon: bool
    lot_id: str
    stock_draft_base: StockDraftBase
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., kind: _Optional[str] = ..., item_id: _Optional[str] = ..., batch_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., recipe_id: _Optional[str] = ..., created_at: _Optional[str] = ..., amount_mode: _Optional[str] = ..., expression: _Optional[str] = ..., storage: _Optional[str] = ..., best_before_date: _Optional[str] = ..., use_soon: _Optional[bool] = ..., lot_id: _Optional[str] = ..., stock_draft_base: _Optional[_Union[StockDraftBase, _Mapping]] = ...) -> None: ...

class StockDraftBase(_message.Message):
    __slots__ = ("latest_event_id", "matching_event_ids")
    LATEST_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    MATCHING_EVENT_IDS_FIELD_NUMBER: _ClassVar[int]
    latest_event_id: str
    matching_event_ids: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, latest_event_id: _Optional[str] = ..., matching_event_ids: _Optional[_Iterable[str]] = ...) -> None: ...

class RecordEventResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: InventoryEvent
    def __init__(self, event: _Optional[_Union[InventoryEvent, _Mapping]] = ...) -> None: ...

class Batch(_message.Message):
    __slots__ = ("id", "recipe_id", "recipe_revision", "yield_amount", "available_amount", "unit", "preparation_cost", "cost_per_serving")
    ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    YIELD_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_COST_FIELD_NUMBER: _ClassVar[int]
    COST_PER_SERVING_FIELD_NUMBER: _ClassVar[int]
    id: str
    recipe_id: str
    recipe_revision: int
    yield_amount: str
    available_amount: str
    unit: str
    preparation_cost: PreparationCost
    cost_per_serving: PreparationCost
    def __init__(self, id: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., yield_amount: _Optional[str] = ..., available_amount: _Optional[str] = ..., unit: _Optional[str] = ..., preparation_cost: _Optional[_Union[PreparationCost, _Mapping]] = ..., cost_per_serving: _Optional[_Union[PreparationCost, _Mapping]] = ...) -> None: ...

class PreparationCost(_message.Message):
    __slots__ = ("known_amount", "priced_ingredients", "total_ingredients", "mixed_currencies")
    KNOWN_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    PRICED_INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    TOTAL_INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    MIXED_CURRENCIES_FIELD_NUMBER: _ClassVar[int]
    known_amount: str
    priced_ingredients: int
    total_ingredients: int
    mixed_currencies: bool
    def __init__(self, known_amount: _Optional[str] = ..., priced_ingredients: _Optional[int] = ..., total_ingredients: _Optional[int] = ..., mixed_currencies: _Optional[bool] = ...) -> None: ...

class PrepareRequirement(_message.Message):
    __slots__ = ("item_id", "amount", "unit")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    amount: str
    unit: str
    def __init__(self, item_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ...) -> None: ...

class PrepareBatchRequest(_message.Message):
    __slots__ = ("workspace_id", "event_id", "batch_id", "recipe_id", "recipe_revision", "yield_amount", "unit", "requirements", "review_token", "unmeasured_raw_count")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    YIELD_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENTS_FIELD_NUMBER: _ClassVar[int]
    REVIEW_TOKEN_FIELD_NUMBER: _ClassVar[int]
    UNMEASURED_RAW_COUNT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    event_id: str
    batch_id: str
    recipe_id: str
    recipe_revision: int
    yield_amount: str
    unit: str
    requirements: _containers.RepeatedCompositeFieldContainer[PrepareRequirement]
    review_token: str
    unmeasured_raw_count: int
    def __init__(self, workspace_id: _Optional[str] = ..., event_id: _Optional[str] = ..., batch_id: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., yield_amount: _Optional[str] = ..., unit: _Optional[str] = ..., requirements: _Optional[_Iterable[_Union[PrepareRequirement, _Mapping]]] = ..., review_token: _Optional[str] = ..., unmeasured_raw_count: _Optional[int] = ...) -> None: ...

class PrepareBatchResponse(_message.Message):
    __slots__ = ("batch",)
    BATCH_FIELD_NUMBER: _ClassVar[int]
    batch: Batch
    def __init__(self, batch: _Optional[_Union[Batch, _Mapping]] = ...) -> None: ...

class PreparationStockChange(_message.Message):
    __slots__ = ("item_id", "unit", "before_amount", "used_amount", "after_amount")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    BEFORE_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    USED_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AFTER_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    unit: str
    before_amount: str
    used_amount: str
    after_amount: str
    def __init__(self, item_id: _Optional[str] = ..., unit: _Optional[str] = ..., before_amount: _Optional[str] = ..., used_amount: _Optional[str] = ..., after_amount: _Optional[str] = ...) -> None: ...

class PreviewBatchPreparationResponse(_message.Message):
    __slots__ = ("review_token", "stock_changes", "coverage", "already_recorded", "preparation_cost")
    REVIEW_TOKEN_FIELD_NUMBER: _ClassVar[int]
    STOCK_CHANGES_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    ALREADY_RECORDED_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_COST_FIELD_NUMBER: _ClassVar[int]
    review_token: str
    stock_changes: _containers.RepeatedCompositeFieldContainer[PreparationStockChange]
    coverage: _planning_pb2.PreparedCoverageGroup
    already_recorded: bool
    preparation_cost: PreparationCost
    def __init__(self, review_token: _Optional[str] = ..., stock_changes: _Optional[_Iterable[_Union[PreparationStockChange, _Mapping]]] = ..., coverage: _Optional[_Union[_planning_pb2.PreparedCoverageGroup, _Mapping]] = ..., already_recorded: _Optional[bool] = ..., preparation_cost: _Optional[_Union[PreparationCost, _Mapping]] = ...) -> None: ...

class ConsumeBatchPortionRequest(_message.Message):
    __slots__ = ("workspace_id", "event_id", "batch_id", "amount", "unit", "recipe_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    event_id: str
    batch_id: str
    amount: str
    unit: str
    recipe_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., event_id: _Optional[str] = ..., batch_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., recipe_id: _Optional[str] = ...) -> None: ...

class BatchResponse(_message.Message):
    __slots__ = ("batch",)
    BATCH_FIELD_NUMBER: _ClassVar[int]
    batch: Batch
    def __init__(self, batch: _Optional[_Union[Batch, _Mapping]] = ...) -> None: ...

class ListBatchesResponse(_message.Message):
    __slots__ = ("batches",)
    BATCHES_FIELD_NUMBER: _ClassVar[int]
    batches: _containers.RepeatedCompositeFieldContainer[Batch]
    def __init__(self, batches: _Optional[_Iterable[_Union[Batch, _Mapping]]] = ...) -> None: ...

class CorrectBatchYieldRequest(_message.Message):
    __slots__ = ("workspace_id", "event_id", "batch_id", "yield_amount", "unit")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    YIELD_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    event_id: str
    batch_id: str
    yield_amount: str
    unit: str
    def __init__(self, workspace_id: _Optional[str] = ..., event_id: _Optional[str] = ..., batch_id: _Optional[str] = ..., yield_amount: _Optional[str] = ..., unit: _Optional[str] = ...) -> None: ...

class ReceiptProposal(_message.Message):
    __slots__ = ("id", "workspace_id", "source_id", "transaction_id", "line_key", "description", "item_id", "amount", "unit", "price", "status", "event_id", "created_at", "applied_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSACTION_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    APPLIED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    workspace_id: str
    source_id: str
    transaction_id: str
    line_key: str
    description: str
    item_id: str
    amount: str
    unit: str
    price: str
    status: str
    event_id: str
    created_at: str
    applied_at: str
    def __init__(self, id: _Optional[str] = ..., workspace_id: _Optional[str] = ..., source_id: _Optional[str] = ..., transaction_id: _Optional[str] = ..., line_key: _Optional[str] = ..., description: _Optional[str] = ..., item_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., price: _Optional[str] = ..., status: _Optional[str] = ..., event_id: _Optional[str] = ..., created_at: _Optional[str] = ..., applied_at: _Optional[str] = ...) -> None: ...

class StageReceiptProposalRequest(_message.Message):
    __slots__ = ("workspace_id", "source_id", "transaction_id", "line_key", "description", "item_id", "amount", "unit", "price")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    TRANSACTION_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_id: str
    transaction_id: str
    line_key: str
    description: str
    item_id: str
    amount: str
    unit: str
    price: str
    def __init__(self, workspace_id: _Optional[str] = ..., source_id: _Optional[str] = ..., transaction_id: _Optional[str] = ..., line_key: _Optional[str] = ..., description: _Optional[str] = ..., item_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., price: _Optional[str] = ...) -> None: ...

class ListReceiptProposalsRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListReceiptProposalsResponse(_message.Message):
    __slots__ = ("proposals",)
    PROPOSALS_FIELD_NUMBER: _ClassVar[int]
    proposals: _containers.RepeatedCompositeFieldContainer[ReceiptProposal]
    def __init__(self, proposals: _Optional[_Iterable[_Union[ReceiptProposal, _Mapping]]] = ...) -> None: ...

class ApplyReceiptProposalRequest(_message.Message):
    __slots__ = ("workspace_id", "proposal_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    PROPOSAL_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    proposal_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., proposal_id: _Optional[str] = ...) -> None: ...

class ReceiptProposalResponse(_message.Message):
    __slots__ = ("proposal",)
    PROPOSAL_FIELD_NUMBER: _ClassVar[int]
    proposal: ReceiptProposal
    def __init__(self, proposal: _Optional[_Union[ReceiptProposal, _Mapping]] = ...) -> None: ...
