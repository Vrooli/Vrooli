from nutrition_planner.v1.inventory import inventory_pb2 as _inventory_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Target(_message.Message):
    __slots__ = ("id", "revision", "nutrient_id", "lower", "upper", "period", "scope", "enforcement", "provenance", "effective_from", "effective_to", "active")
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    LOWER_FIELD_NUMBER: _ClassVar[int]
    UPPER_FIELD_NUMBER: _ClassVar[int]
    PERIOD_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_FROM_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_TO_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    nutrient_id: str
    lower: str
    upper: str
    period: str
    scope: str
    enforcement: str
    provenance: str
    effective_from: str
    effective_to: str
    active: bool
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., nutrient_id: _Optional[str] = ..., lower: _Optional[str] = ..., upper: _Optional[str] = ..., period: _Optional[str] = ..., scope: _Optional[str] = ..., enforcement: _Optional[str] = ..., provenance: _Optional[str] = ..., effective_from: _Optional[str] = ..., effective_to: _Optional[str] = ..., active: _Optional[bool] = ...) -> None: ...

class ListTargetsRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListTargetsResponse(_message.Message):
    __slots__ = ("targets",)
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    targets: _containers.RepeatedCompositeFieldContainer[Target]
    def __init__(self, targets: _Optional[_Iterable[_Union[Target, _Mapping]]] = ...) -> None: ...

class CreateTargetRequest(_message.Message):
    __slots__ = ("workspace_id", "nutrient_id", "lower", "upper", "period", "scope", "enforcement", "provenance", "effective_from", "effective_to", "active")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    LOWER_FIELD_NUMBER: _ClassVar[int]
    UPPER_FIELD_NUMBER: _ClassVar[int]
    PERIOD_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_FROM_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_TO_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    nutrient_id: str
    lower: str
    upper: str
    period: str
    scope: str
    enforcement: str
    provenance: str
    effective_from: str
    effective_to: str
    active: bool
    def __init__(self, workspace_id: _Optional[str] = ..., nutrient_id: _Optional[str] = ..., lower: _Optional[str] = ..., upper: _Optional[str] = ..., period: _Optional[str] = ..., scope: _Optional[str] = ..., enforcement: _Optional[str] = ..., provenance: _Optional[str] = ..., effective_from: _Optional[str] = ..., effective_to: _Optional[str] = ..., active: _Optional[bool] = ...) -> None: ...

class CreateTargetResponse(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: Target
    def __init__(self, target: _Optional[_Union[Target, _Mapping]] = ...) -> None: ...

class PlannedTargetDefault(_message.Message):
    __slots__ = ("nutrient_id", "lower", "upper", "enforcement", "provenance")
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    LOWER_FIELD_NUMBER: _ClassVar[int]
    UPPER_FIELD_NUMBER: _ClassVar[int]
    ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    nutrient_id: str
    lower: str
    upper: str
    enforcement: str
    provenance: str
    def __init__(self, nutrient_id: _Optional[str] = ..., lower: _Optional[str] = ..., upper: _Optional[str] = ..., enforcement: _Optional[str] = ..., provenance: _Optional[str] = ...) -> None: ...

class EnsurePlannedTargetsRequest(_message.Message):
    __slots__ = ("workspace_id", "effective_from", "defaults")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EFFECTIVE_FROM_FIELD_NUMBER: _ClassVar[int]
    DEFAULTS_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    effective_from: str
    defaults: _containers.RepeatedCompositeFieldContainer[PlannedTargetDefault]
    def __init__(self, workspace_id: _Optional[str] = ..., effective_from: _Optional[str] = ..., defaults: _Optional[_Iterable[_Union[PlannedTargetDefault, _Mapping]]] = ...) -> None: ...

class EnsurePlannedTargetsResponse(_message.Message):
    __slots__ = ("created",)
    CREATED_FIELD_NUMBER: _ClassVar[int]
    created: int
    def __init__(self, created: _Optional[int] = ...) -> None: ...

class GetTargetRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class GetTargetResponse(_message.Message):
    __slots__ = ("target",)
    TARGET_FIELD_NUMBER: _ClassVar[int]
    target: Target
    def __init__(self, target: _Optional[_Union[Target, _Mapping]] = ...) -> None: ...

class Intake(_message.Message):
    __slots__ = ("date", "nutrient_id", "planned", "actual", "recorded", "past")
    DATE_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_FIELD_NUMBER: _ClassVar[int]
    RECORDED_FIELD_NUMBER: _ClassVar[int]
    PAST_FIELD_NUMBER: _ClassVar[int]
    date: str
    nutrient_id: str
    planned: str
    actual: str
    recorded: bool
    past: bool
    def __init__(self, date: _Optional[str] = ..., nutrient_id: _Optional[str] = ..., planned: _Optional[str] = ..., actual: _Optional[str] = ..., recorded: _Optional[bool] = ..., past: _Optional[bool] = ...) -> None: ...

class EvaluateScopeRequest(_message.Message):
    __slots__ = ("workspace_id", "target_id", "target_revision", "nutrient_id", "scope", "intakes")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_REVISION_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    INTAKES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    target_id: str
    target_revision: int
    nutrient_id: str
    scope: str
    intakes: _containers.RepeatedCompositeFieldContainer[Intake]
    def __init__(self, workspace_id: _Optional[str] = ..., target_id: _Optional[str] = ..., target_revision: _Optional[int] = ..., nutrient_id: _Optional[str] = ..., scope: _Optional[str] = ..., intakes: _Optional[_Iterable[_Union[Intake, _Mapping]]] = ...) -> None: ...

class EvaluateScopeResponse(_message.Message):
    __slots__ = ("nutrient_id", "known", "complete", "unresolved", "status", "reason")
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    KNOWN_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    nutrient_id: str
    known: str
    complete: bool
    unresolved: _containers.RepeatedScalarFieldContainer[str]
    status: str
    reason: str
    def __init__(self, nutrient_id: _Optional[str] = ..., known: _Optional[str] = ..., complete: _Optional[bool] = ..., unresolved: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ...) -> None: ...

class IntakeEvent(_message.Message):
    __slots__ = ("id", "date", "recipe_id", "recipe_revision", "nutrient_id", "amount", "unit", "reason", "correction_of", "recorded_at")
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_OF_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    id: str
    date: str
    recipe_id: str
    recipe_revision: int
    nutrient_id: str
    amount: str
    unit: str
    reason: str
    correction_of: str
    recorded_at: str
    def __init__(self, id: _Optional[str] = ..., date: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., nutrient_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., reason: _Optional[str] = ..., correction_of: _Optional[str] = ..., recorded_at: _Optional[str] = ...) -> None: ...

class ListIntakesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListIntakesResponse(_message.Message):
    __slots__ = ("events",)
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    events: _containers.RepeatedCompositeFieldContainer[IntakeEvent]
    def __init__(self, events: _Optional[_Iterable[_Union[IntakeEvent, _Mapping]]] = ...) -> None: ...

class RecordIntakeRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "date", "recipe_id", "recipe_revision", "nutrient_id", "amount", "unit", "reason", "correction_of")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_OF_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    date: str
    recipe_id: str
    recipe_revision: int
    nutrient_id: str
    amount: str
    unit: str
    reason: str
    correction_of: str
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., date: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., nutrient_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., reason: _Optional[str] = ..., correction_of: _Optional[str] = ...) -> None: ...

class RecordIntakeResponse(_message.Message):
    __slots__ = ("event",)
    EVENT_FIELD_NUMBER: _ClassVar[int]
    event: IntakeEvent
    def __init__(self, event: _Optional[_Union[IntakeEvent, _Mapping]] = ...) -> None: ...

class GetCoverageRequest(_message.Message):
    __slots__ = ("workspace_id", "from_date", "to_date", "local_date", "draft_json", "local_time")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    LOCAL_DATE_FIELD_NUMBER: _ClassVar[int]
    DRAFT_JSON_FIELD_NUMBER: _ClassVar[int]
    LOCAL_TIME_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    from_date: str
    to_date: str
    local_date: str
    draft_json: str
    local_time: str
    def __init__(self, workspace_id: _Optional[str] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ..., local_date: _Optional[str] = ..., draft_json: _Optional[str] = ..., local_time: _Optional[str] = ...) -> None: ...

class GetCoverageResponse(_message.Message):
    __slots__ = ("days",)
    DAYS_FIELD_NUMBER: _ClassVar[int]
    days: _containers.RepeatedCompositeFieldContainer[DailyCoverage]
    def __init__(self, days: _Optional[_Iterable[_Union[DailyCoverage, _Mapping]]] = ...) -> None: ...

class DailyCoverage(_message.Message):
    __slots__ = ("date", "planned", "recorded", "expected", "meal_intakes", "prepared_intakes")
    DATE_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    RECORDED_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    MEAL_INTAKES_FIELD_NUMBER: _ClassVar[int]
    PREPARED_INTAKES_FIELD_NUMBER: _ClassVar[int]
    date: str
    planned: CoverageSlice
    recorded: CoverageSlice
    expected: CoverageSlice
    meal_intakes: _containers.RepeatedCompositeFieldContainer[MealIntake]
    prepared_intakes: _containers.RepeatedCompositeFieldContainer[PreparedIntakeReceipt]
    def __init__(self, date: _Optional[str] = ..., planned: _Optional[_Union[CoverageSlice, _Mapping]] = ..., recorded: _Optional[_Union[CoverageSlice, _Mapping]] = ..., expected: _Optional[_Union[CoverageSlice, _Mapping]] = ..., meal_intakes: _Optional[_Iterable[_Union[MealIntake, _Mapping]]] = ..., prepared_intakes: _Optional[_Iterable[_Union[PreparedIntakeReceipt, _Mapping]]] = ...) -> None: ...

class CoverageSlice(_message.Message):
    __slots__ = ("nutrients", "unresolved", "contributions", "supplement_overlaps")
    NUTRIENTS_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    CONTRIBUTIONS_FIELD_NUMBER: _ClassVar[int]
    SUPPLEMENT_OVERLAPS_FIELD_NUMBER: _ClassVar[int]
    nutrients: _containers.RepeatedCompositeFieldContainer[CoverageNutrient]
    unresolved: _containers.RepeatedScalarFieldContainer[str]
    contributions: _containers.RepeatedScalarFieldContainer[str]
    supplement_overlaps: _containers.RepeatedCompositeFieldContainer[SupplementOverlap]
    def __init__(self, nutrients: _Optional[_Iterable[_Union[CoverageNutrient, _Mapping]]] = ..., unresolved: _Optional[_Iterable[str]] = ..., contributions: _Optional[_Iterable[str]] = ..., supplement_overlaps: _Optional[_Iterable[_Union[SupplementOverlap, _Mapping]]] = ...) -> None: ...

class SupplementOverlap(_message.Message):
    __slots__ = ("product_name", "meal_entries", "supplement_entries")
    PRODUCT_NAME_FIELD_NUMBER: _ClassVar[int]
    MEAL_ENTRIES_FIELD_NUMBER: _ClassVar[int]
    SUPPLEMENT_ENTRIES_FIELD_NUMBER: _ClassVar[int]
    product_name: str
    meal_entries: _containers.RepeatedCompositeFieldContainer[SupplementOverlapEntry]
    supplement_entries: _containers.RepeatedCompositeFieldContainer[SupplementOverlapEntry]
    def __init__(self, product_name: _Optional[str] = ..., meal_entries: _Optional[_Iterable[_Union[SupplementOverlapEntry, _Mapping]]] = ..., supplement_entries: _Optional[_Iterable[_Union[SupplementOverlapEntry, _Mapping]]] = ...) -> None: ...

class SupplementOverlapEntry(_message.Message):
    __slots__ = ("label", "product_revision_id", "product_label", "quantity", "unit", "scheduled", "scheduled_local_time")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    PRODUCT_LABEL_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_FIELD_NUMBER: _ClassVar[int]
    SCHEDULED_LOCAL_TIME_FIELD_NUMBER: _ClassVar[int]
    label: str
    product_revision_id: str
    product_label: str
    quantity: str
    unit: str
    scheduled: bool
    scheduled_local_time: str
    def __init__(self, label: _Optional[str] = ..., product_revision_id: _Optional[str] = ..., product_label: _Optional[str] = ..., quantity: _Optional[str] = ..., unit: _Optional[str] = ..., scheduled: _Optional[bool] = ..., scheduled_local_time: _Optional[str] = ...) -> None: ...

class CoverageNutrient(_message.Message):
    __slots__ = ("nutrient_id", "known", "unit", "complete", "unresolved", "sources", "targets")
    NUTRIENT_ID_FIELD_NUMBER: _ClassVar[int]
    KNOWN_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    SOURCES_FIELD_NUMBER: _ClassVar[int]
    TARGETS_FIELD_NUMBER: _ClassVar[int]
    nutrient_id: str
    known: str
    unit: str
    complete: bool
    unresolved: _containers.RepeatedScalarFieldContainer[str]
    sources: _containers.RepeatedCompositeFieldContainer[CoverageSource]
    targets: _containers.RepeatedCompositeFieldContainer[CoverageTarget]
    def __init__(self, nutrient_id: _Optional[str] = ..., known: _Optional[str] = ..., unit: _Optional[str] = ..., complete: _Optional[bool] = ..., unresolved: _Optional[_Iterable[str]] = ..., sources: _Optional[_Iterable[_Union[CoverageSource, _Mapping]]] = ..., targets: _Optional[_Iterable[_Union[CoverageTarget, _Mapping]]] = ...) -> None: ...

class CoverageSource(_message.Message):
    __slots__ = ("label", "reference", "kind")
    LABEL_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    label: str
    reference: str
    kind: str
    def __init__(self, label: _Optional[str] = ..., reference: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class CoverageTarget(_message.Message):
    __slots__ = ("lower", "upper", "status", "reason", "provenance", "enforcement")
    LOWER_FIELD_NUMBER: _ClassVar[int]
    UPPER_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    PROVENANCE_FIELD_NUMBER: _ClassVar[int]
    ENFORCEMENT_FIELD_NUMBER: _ClassVar[int]
    lower: str
    upper: str
    status: str
    reason: str
    provenance: str
    enforcement: str
    def __init__(self, lower: _Optional[str] = ..., upper: _Optional[str] = ..., status: _Optional[str] = ..., reason: _Optional[str] = ..., provenance: _Optional[str] = ..., enforcement: _Optional[str] = ...) -> None: ...

class GetRecipeCoverageRequest(_message.Message):
    __slots__ = ("workspace_id", "recipe_id", "recipe_revision", "quantity")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    recipe_id: str
    recipe_revision: int
    quantity: str
    def __init__(self, workspace_id: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., quantity: _Optional[str] = ...) -> None: ...

class GetRecipeCoverageResponse(_message.Message):
    __slots__ = ("coverage",)
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    coverage: CoverageSlice
    def __init__(self, coverage: _Optional[_Union[CoverageSlice, _Mapping]] = ...) -> None: ...

class MealIntake(_message.Message):
    __slots__ = ("slot_name", "recipe_id", "recipe_revision", "quantity", "remaining_quantity", "eaten_minute")
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    REMAINING_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    EATEN_MINUTE_FIELD_NUMBER: _ClassVar[int]
    slot_name: str
    recipe_id: str
    recipe_revision: int
    quantity: str
    remaining_quantity: str
    eaten_minute: int
    def __init__(self, slot_name: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., quantity: _Optional[str] = ..., remaining_quantity: _Optional[str] = ..., eaten_minute: _Optional[int] = ...) -> None: ...

class SetMealIntakeRequest(_message.Message):
    __slots__ = ("workspace_id", "date", "slot_name", "expected_plan_revision", "recipe_id", "recipe_revision", "quantity", "remaining_quantity", "undo", "expected_intake", "eaten_minute", "logged_at")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    REMAINING_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    UNDO_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_INTAKE_FIELD_NUMBER: _ClassVar[int]
    EATEN_MINUTE_FIELD_NUMBER: _ClassVar[int]
    LOGGED_AT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    date: str
    slot_name: str
    expected_plan_revision: int
    recipe_id: str
    recipe_revision: int
    quantity: str
    remaining_quantity: str
    undo: bool
    expected_intake: MealIntake
    eaten_minute: int
    logged_at: str
    def __init__(self, workspace_id: _Optional[str] = ..., date: _Optional[str] = ..., slot_name: _Optional[str] = ..., expected_plan_revision: _Optional[int] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., quantity: _Optional[str] = ..., remaining_quantity: _Optional[str] = ..., undo: _Optional[bool] = ..., expected_intake: _Optional[_Union[MealIntake, _Mapping]] = ..., eaten_minute: _Optional[int] = ..., logged_at: _Optional[str] = ...) -> None: ...

class SetMealIntakeResponse(_message.Message):
    __slots__ = ("intake",)
    INTAKE_FIELD_NUMBER: _ClassVar[int]
    intake: MealIntake
    def __init__(self, intake: _Optional[_Union[MealIntake, _Mapping]] = ...) -> None: ...

class PreparedIntakeReceipt(_message.Message):
    __slots__ = ("id", "batch_id", "date", "slot_name", "recipe_id", "recipe_revision", "quantity", "correction_of", "recorded_at", "preparation_cost")
    ID_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    CORRECTION_OF_FIELD_NUMBER: _ClassVar[int]
    RECORDED_AT_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_COST_FIELD_NUMBER: _ClassVar[int]
    id: str
    batch_id: str
    date: str
    slot_name: str
    recipe_id: str
    recipe_revision: int
    quantity: str
    correction_of: str
    recorded_at: str
    preparation_cost: _inventory_pb2.PreparationCost
    def __init__(self, id: _Optional[str] = ..., batch_id: _Optional[str] = ..., date: _Optional[str] = ..., slot_name: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., quantity: _Optional[str] = ..., correction_of: _Optional[str] = ..., recorded_at: _Optional[str] = ..., preparation_cost: _Optional[_Union[_inventory_pb2.PreparationCost, _Mapping]] = ...) -> None: ...

class RecordPreparedIntakeRequest(_message.Message):
    __slots__ = ("workspace_id", "operation_id", "date", "slot_name", "recipe_id", "recipe_revision", "expected_plan_revision", "batch_id", "quantity")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    BATCH_ID_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    operation_id: str
    date: str
    slot_name: str
    recipe_id: str
    recipe_revision: int
    expected_plan_revision: int
    batch_id: str
    quantity: str
    def __init__(self, workspace_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., date: _Optional[str] = ..., slot_name: _Optional[str] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., expected_plan_revision: _Optional[int] = ..., batch_id: _Optional[str] = ..., quantity: _Optional[str] = ...) -> None: ...

class UndoPreparedIntakeRequest(_message.Message):
    __slots__ = ("workspace_id", "operation_id", "intake_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    OPERATION_ID_FIELD_NUMBER: _ClassVar[int]
    INTAKE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    operation_id: str
    intake_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., operation_id: _Optional[str] = ..., intake_id: _Optional[str] = ...) -> None: ...

class PreparedIntakeResponse(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: PreparedIntakeReceipt
    def __init__(self, receipt: _Optional[_Union[PreparedIntakeReceipt, _Mapping]] = ...) -> None: ...

class Activity(_message.Message):
    __slots__ = ("id", "date", "description", "energy_kcal")
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ENERGY_KCAL_FIELD_NUMBER: _ClassVar[int]
    id: str
    date: str
    description: str
    energy_kcal: str
    def __init__(self, id: _Optional[str] = ..., date: _Optional[str] = ..., description: _Optional[str] = ..., energy_kcal: _Optional[str] = ...) -> None: ...

class ListActivitiesRequest(_message.Message):
    __slots__ = ("workspace_id", "date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    date: str
    def __init__(self, workspace_id: _Optional[str] = ..., date: _Optional[str] = ...) -> None: ...

class ListActivitiesResponse(_message.Message):
    __slots__ = ("activities",)
    ACTIVITIES_FIELD_NUMBER: _ClassVar[int]
    activities: _containers.RepeatedCompositeFieldContainer[Activity]
    def __init__(self, activities: _Optional[_Iterable[_Union[Activity, _Mapping]]] = ...) -> None: ...

class RecordActivityRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "date", "description", "energy_kcal")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    ENERGY_KCAL_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    date: str
    description: str
    energy_kcal: str
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., date: _Optional[str] = ..., description: _Optional[str] = ..., energy_kcal: _Optional[str] = ...) -> None: ...

class RecordActivityResponse(_message.Message):
    __slots__ = ("activity",)
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    activity: Activity
    def __init__(self, activity: _Optional[_Union[Activity, _Mapping]] = ...) -> None: ...

class DeleteActivityRequest(_message.Message):
    __slots__ = ("workspace_id", "id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class DeleteActivityResponse(_message.Message):
    __slots__ = ("activity",)
    ACTIVITY_FIELD_NUMBER: _ClassVar[int]
    activity: Activity
    def __init__(self, activity: _Optional[_Union[Activity, _Mapping]] = ...) -> None: ...
