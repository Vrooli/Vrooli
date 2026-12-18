from nutrition_planner.v1.shared import plan_eligibility_pb2 as _plan_eligibility_pb2
from nutrition_planner.v1.recipe import recipe_pb2 as _recipe_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class MealMoveAction(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    MEAL_MOVE_ACTION_UNSPECIFIED: _ClassVar[MealMoveAction]
    MEAL_MOVE_ACTION_MOVE: _ClassVar[MealMoveAction]
    MEAL_MOVE_ACTION_SWAP: _ClassVar[MealMoveAction]
    MEAL_MOVE_ACTION_REPLACE: _ClassVar[MealMoveAction]
MEAL_MOVE_ACTION_UNSPECIFIED: MealMoveAction
MEAL_MOVE_ACTION_MOVE: MealMoveAction
MEAL_MOVE_ACTION_SWAP: MealMoveAction
MEAL_MOVE_ACTION_REPLACE: MealMoveAction

class MealSlot(_message.Message):
    __slots__ = ("date", "slot_name", "mode", "locked_recipe_id", "quantity")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    MODE_FIELD_NUMBER: _ClassVar[int]
    LOCKED_RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    mode: str
    locked_recipe_id: str
    quantity: str
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ..., mode: _Optional[str] = ..., locked_recipe_id: _Optional[str] = ..., quantity: _Optional[str] = ...) -> None: ...

class GeneratePlanRequest(_message.Message):
    __slots__ = ("workspace_id", "dates", "locked_recipe_ids", "seed", "cost_weight", "effort_weight", "repetition_weight", "meal_slots", "use_profile_priorities", "required_checkout_budget")
    class LockedRecipeIdsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    DATES_FIELD_NUMBER: _ClassVar[int]
    LOCKED_RECIPE_IDS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    COST_WEIGHT_FIELD_NUMBER: _ClassVar[int]
    EFFORT_WEIGHT_FIELD_NUMBER: _ClassVar[int]
    REPETITION_WEIGHT_FIELD_NUMBER: _ClassVar[int]
    MEAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    USE_PROFILE_PRIORITIES_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_CHECKOUT_BUDGET_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    dates: _containers.RepeatedScalarFieldContainer[str]
    locked_recipe_ids: _containers.ScalarMap[str, str]
    seed: int
    cost_weight: float
    effort_weight: float
    repetition_weight: float
    meal_slots: _containers.RepeatedCompositeFieldContainer[MealSlot]
    use_profile_priorities: bool
    required_checkout_budget: CheckoutBudget
    def __init__(self, workspace_id: _Optional[str] = ..., dates: _Optional[_Iterable[str]] = ..., locked_recipe_ids: _Optional[_Mapping[str, str]] = ..., seed: _Optional[int] = ..., cost_weight: _Optional[float] = ..., effort_weight: _Optional[float] = ..., repetition_weight: _Optional[float] = ..., meal_slots: _Optional[_Iterable[_Union[MealSlot, _Mapping]]] = ..., use_profile_priorities: _Optional[bool] = ..., required_checkout_budget: _Optional[_Union[CheckoutBudget, _Mapping]] = ...) -> None: ...

class CheckoutBudget(_message.Message):
    __slots__ = ("amount", "currency")
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    CURRENCY_FIELD_NUMBER: _ClassVar[int]
    amount: str
    currency: str
    def __init__(self, amount: _Optional[str] = ..., currency: _Optional[str] = ...) -> None: ...

class GeneratePlanResponse(_message.Message):
    __slots__ = ("run_id", "draft_json", "unresolved_dates", "input_references", "current_revision")
    RUN_ID_FIELD_NUMBER: _ClassVar[int]
    DRAFT_JSON_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_DATES_FIELD_NUMBER: _ClassVar[int]
    INPUT_REFERENCES_FIELD_NUMBER: _ClassVar[int]
    CURRENT_REVISION_FIELD_NUMBER: _ClassVar[int]
    run_id: str
    draft_json: str
    unresolved_dates: _containers.RepeatedScalarFieldContainer[str]
    input_references: _containers.RepeatedScalarFieldContainer[str]
    current_revision: int
    def __init__(self, run_id: _Optional[str] = ..., draft_json: _Optional[str] = ..., unresolved_dates: _Optional[_Iterable[str]] = ..., input_references: _Optional[_Iterable[str]] = ..., current_revision: _Optional[int] = ...) -> None: ...

class GetPlanRequest(_message.Message):
    __slots__ = ("workspace_id", "from_date", "to_date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    from_date: str
    to_date: str
    def __init__(self, workspace_id: _Optional[str] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ...) -> None: ...

class GetPlanResponse(_message.Message):
    __slots__ = ("current_revision", "draft_json", "has_plan", "saved_meal_eligibility", "latest_swap_undo")
    CURRENT_REVISION_FIELD_NUMBER: _ClassVar[int]
    DRAFT_JSON_FIELD_NUMBER: _ClassVar[int]
    HAS_PLAN_FIELD_NUMBER: _ClassVar[int]
    SAVED_MEAL_ELIGIBILITY_FIELD_NUMBER: _ClassVar[int]
    LATEST_SWAP_UNDO_FIELD_NUMBER: _ClassVar[int]
    current_revision: int
    draft_json: str
    has_plan: bool
    saved_meal_eligibility: _plan_eligibility_pb2.SavedPlanAssessment
    latest_swap_undo: PlanUndo
    def __init__(self, current_revision: _Optional[int] = ..., draft_json: _Optional[str] = ..., has_plan: _Optional[bool] = ..., saved_meal_eligibility: _Optional[_Union[_plan_eligibility_pb2.SavedPlanAssessment, _Mapping]] = ..., latest_swap_undo: _Optional[_Union[PlanUndo, _Mapping]] = ...) -> None: ...

class ApplyPlanRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "draft_json")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DRAFT_JSON_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    draft_json: str
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., draft_json: _Optional[str] = ...) -> None: ...

class ApplyPlanResponse(_message.Message):
    __slots__ = ("revision", "plan_json", "undo_id")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PLAN_JSON_FIELD_NUMBER: _ClassVar[int]
    UNDO_ID_FIELD_NUMBER: _ClassVar[int]
    revision: int
    plan_json: str
    undo_id: str
    def __init__(self, revision: _Optional[int] = ..., plan_json: _Optional[str] = ..., undo_id: _Optional[str] = ...) -> None: ...

class DependentSwapChoice(_message.Message):
    __slots__ = ("date", "slot_name", "replacement_recipe_id", "replacement_recipe_revision", "leave_unresolved")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    LEAVE_UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    replacement_recipe_id: str
    replacement_recipe_revision: int
    leave_unresolved: bool
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ..., replacement_recipe_id: _Optional[str] = ..., replacement_recipe_revision: _Optional[int] = ..., leave_unresolved: _Optional[bool] = ...) -> None: ...

class PreviewSwapRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "date", "replacement_recipe_id", "replace_matching_future", "slot_name", "unlock_selected", "dependent_choices")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    REPLACE_MATCHING_FUTURE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    UNLOCK_SELECTED_FIELD_NUMBER: _ClassVar[int]
    DEPENDENT_CHOICES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    date: str
    replacement_recipe_id: str
    replace_matching_future: bool
    slot_name: str
    unlock_selected: bool
    dependent_choices: _containers.RepeatedCompositeFieldContainer[DependentSwapChoice]
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., date: _Optional[str] = ..., replacement_recipe_id: _Optional[str] = ..., replace_matching_future: _Optional[bool] = ..., slot_name: _Optional[str] = ..., unlock_selected: _Optional[bool] = ..., dependent_choices: _Optional[_Iterable[_Union[DependentSwapChoice, _Mapping]]] = ...) -> None: ...

class PreviewSwapResponse(_message.Message):
    __slots__ = ("revision", "preview_json", "affected_dates")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    AFFECTED_DATES_FIELD_NUMBER: _ClassVar[int]
    revision: int
    preview_json: str
    affected_dates: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, revision: _Optional[int] = ..., preview_json: _Optional[str] = ..., affected_dates: _Optional[_Iterable[str]] = ...) -> None: ...

class PlanSlotRef(_message.Message):
    __slots__ = ("date", "slot_name")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ...) -> None: ...

class PreviewMealMoveRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "source", "destination", "action")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    DESTINATION_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    source: PlanSlotRef
    destination: PlanSlotRef
    action: MealMoveAction
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., source: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., destination: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., action: _Optional[_Union[MealMoveAction, str]] = ...) -> None: ...

class PreviewMealMoveResponse(_message.Message):
    __slots__ = ("revision", "preview_json")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    revision: int
    preview_json: str
    def __init__(self, revision: _Optional[int] = ..., preview_json: _Optional[str] = ...) -> None: ...

class PreviewMealPortionsRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "meal", "recipe_id", "recipe_revision", "portions", "method_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    MEAL_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PORTIONS_FIELD_NUMBER: _ClassVar[int]
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    meal: PlanSlotRef
    recipe_id: str
    recipe_revision: int
    portions: str
    method_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., meal: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., portions: _Optional[str] = ..., method_id: _Optional[str] = ...) -> None: ...

class PreviewMealPortionsResponse(_message.Message):
    __slots__ = ("revision", "preview_json")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    revision: int
    preview_json: str
    def __init__(self, revision: _Optional[int] = ..., preview_json: _Optional[str] = ...) -> None: ...

class PlanUndo(_message.Message):
    __slots__ = ("id", "applied_revision", "scope")
    ID_FIELD_NUMBER: _ClassVar[int]
    APPLIED_REVISION_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    id: str
    applied_revision: int
    scope: _containers.RepeatedCompositeFieldContainer[PlanSlotRef]
    def __init__(self, id: _Optional[str] = ..., applied_revision: _Optional[int] = ..., scope: _Optional[_Iterable[_Union[PlanSlotRef, _Mapping]]] = ...) -> None: ...

class PreviewPlanUndoRequest(_message.Message):
    __slots__ = ("workspace_id", "undo_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    UNDO_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    undo_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., undo_id: _Optional[str] = ...) -> None: ...

class PreviewPlanUndoResponse(_message.Message):
    __slots__ = ("review_token", "preview_json")
    REVIEW_TOKEN_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    review_token: str
    preview_json: str
    def __init__(self, review_token: _Optional[str] = ..., preview_json: _Optional[str] = ...) -> None: ...

class UndoPlanSwapRequest(_message.Message):
    __slots__ = ("workspace_id", "undo_id", "review_token")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    UNDO_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_TOKEN_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    undo_id: str
    review_token: str
    def __init__(self, workspace_id: _Optional[str] = ..., undo_id: _Optional[str] = ..., review_token: _Optional[str] = ...) -> None: ...

class UndoPlanSwapResponse(_message.Message):
    __slots__ = ("revision",)
    REVISION_FIELD_NUMBER: _ClassVar[int]
    revision: int
    def __init__(self, revision: _Optional[int] = ...) -> None: ...

class GetPreparedCoverageRequest(_message.Message):
    __slots__ = ("workspace_id", "from_date", "to_date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    from_date: str
    to_date: str
    def __init__(self, workspace_id: _Optional[str] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ...) -> None: ...

class GetPreparedCoverageResponse(_message.Message):
    __slots__ = ("revision", "groups")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    revision: int
    groups: _containers.RepeatedCompositeFieldContainer[PreparedCoverageGroup]
    def __init__(self, revision: _Optional[int] = ..., groups: _Optional[_Iterable[_Union[PreparedCoverageGroup, _Mapping]]] = ...) -> None: ...

class PreparedCoverageGroup(_message.Message):
    __slots__ = ("source", "recipe_id", "recipe_name", "recipe_revision", "unit", "batch_ids", "planned", "actual", "available", "shortfall", "reservations")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    BATCH_IDS_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    SHORTFALL_FIELD_NUMBER: _ClassVar[int]
    RESERVATIONS_FIELD_NUMBER: _ClassVar[int]
    source: PlanSlotRef
    recipe_id: str
    recipe_name: str
    recipe_revision: int
    unit: str
    batch_ids: _containers.RepeatedScalarFieldContainer[str]
    planned: str
    actual: str
    available: str
    shortfall: str
    reservations: _containers.RepeatedCompositeFieldContainer[PreparedReservation]
    def __init__(self, source: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., recipe_id: _Optional[str] = ..., recipe_name: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., unit: _Optional[str] = ..., batch_ids: _Optional[_Iterable[str]] = ..., planned: _Optional[str] = ..., actual: _Optional[str] = ..., available: _Optional[str] = ..., shortfall: _Optional[str] = ..., reservations: _Optional[_Iterable[_Union[PreparedReservation, _Mapping]]] = ...) -> None: ...

class PreparedReservation(_message.Message):
    __slots__ = ("meal", "planned", "covered", "taken", "shortfall", "locked", "can_repair", "state")
    MEAL_FIELD_NUMBER: _ClassVar[int]
    PLANNED_FIELD_NUMBER: _ClassVar[int]
    COVERED_FIELD_NUMBER: _ClassVar[int]
    TAKEN_FIELD_NUMBER: _ClassVar[int]
    SHORTFALL_FIELD_NUMBER: _ClassVar[int]
    LOCKED_FIELD_NUMBER: _ClassVar[int]
    CAN_REPAIR_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    meal: PlanSlotRef
    planned: str
    covered: str
    taken: str
    shortfall: str
    locked: bool
    can_repair: bool
    state: str
    def __init__(self, meal: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., planned: _Optional[str] = ..., covered: _Optional[str] = ..., taken: _Optional[str] = ..., shortfall: _Optional[str] = ..., locked: _Optional[bool] = ..., can_repair: _Optional[bool] = ..., state: _Optional[str] = ...) -> None: ...

class PreviewPreparedRepairRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "source", "meal", "action", "replacement_recipe_id", "replacement_recipe_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    MEAL_FIELD_NUMBER: _ClassVar[int]
    ACTION_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    source: PlanSlotRef
    meal: PlanSlotRef
    action: str
    replacement_recipe_id: str
    replacement_recipe_revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., source: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., meal: _Optional[_Union[PlanSlotRef, _Mapping]] = ..., action: _Optional[str] = ..., replacement_recipe_id: _Optional[str] = ..., replacement_recipe_revision: _Optional[int] = ...) -> None: ...

class PreviewPreparedRepairResponse(_message.Message):
    __slots__ = ("revision", "preview_json")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    PREVIEW_JSON_FIELD_NUMBER: _ClassVar[int]
    revision: int
    preview_json: str
    def __init__(self, revision: _Optional[int] = ..., preview_json: _Optional[str] = ...) -> None: ...

class ExploreRecipesRequest(_message.Message):
    __slots__ = ("workspace_id", "recommendation_date", "recommendation_slot_name")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATION_DATE_FIELD_NUMBER: _ClassVar[int]
    RECOMMENDATION_SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    recommendation_date: str
    recommendation_slot_name: str
    def __init__(self, workspace_id: _Optional[str] = ..., recommendation_date: _Optional[str] = ..., recommendation_slot_name: _Optional[str] = ...) -> None: ...

class ExploreFitReason(_message.Message):
    __slots__ = ("code", "rule", "reference", "message", "method_id")
    CODE_FIELD_NUMBER: _ClassVar[int]
    RULE_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    code: str
    rule: str
    reference: str
    message: str
    method_id: str
    def __init__(self, code: _Optional[str] = ..., rule: _Optional[str] = ..., reference: _Optional[str] = ..., message: _Optional[str] = ..., method_id: _Optional[str] = ...) -> None: ...

class ExploreMethodAssessment(_message.Message):
    __slots__ = ("method_id", "method_name", "status", "reasons", "required_appliances", "active_minutes", "elapsed_minutes")
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    METHOD_NAME_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_APPLIANCES_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    ELAPSED_MINUTES_FIELD_NUMBER: _ClassVar[int]
    method_id: str
    method_name: str
    status: str
    reasons: _containers.RepeatedCompositeFieldContainer[ExploreFitReason]
    required_appliances: _containers.RepeatedScalarFieldContainer[str]
    active_minutes: int
    elapsed_minutes: int
    def __init__(self, method_id: _Optional[str] = ..., method_name: _Optional[str] = ..., status: _Optional[str] = ..., reasons: _Optional[_Iterable[_Union[ExploreFitReason, _Mapping]]] = ..., required_appliances: _Optional[_Iterable[str]] = ..., active_minutes: _Optional[int] = ..., elapsed_minutes: _Optional[int] = ...) -> None: ...

class ExploreRecipeCandidate(_message.Message):
    __slots__ = ("recipe_id", "name", "recipe_revision", "fit_reasons", "summary", "method_assessments", "favorite", "ingredient_names", "ingredient_ids", "curated_source")
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    FIT_REASONS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    METHOD_ASSESSMENTS_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    INGREDIENT_NAMES_FIELD_NUMBER: _ClassVar[int]
    INGREDIENT_IDS_FIELD_NUMBER: _ClassVar[int]
    CURATED_SOURCE_FIELD_NUMBER: _ClassVar[int]
    recipe_id: str
    name: str
    recipe_revision: int
    fit_reasons: _containers.RepeatedCompositeFieldContainer[ExploreFitReason]
    summary: str
    method_assessments: _containers.RepeatedCompositeFieldContainer[ExploreMethodAssessment]
    favorite: bool
    ingredient_names: _containers.RepeatedScalarFieldContainer[str]
    ingredient_ids: _containers.RepeatedScalarFieldContainer[str]
    curated_source: _recipe_pb2.CuratedRecipeSource
    def __init__(self, recipe_id: _Optional[str] = ..., name: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., fit_reasons: _Optional[_Iterable[_Union[ExploreFitReason, _Mapping]]] = ..., summary: _Optional[str] = ..., method_assessments: _Optional[_Iterable[_Union[ExploreMethodAssessment, _Mapping]]] = ..., favorite: _Optional[bool] = ..., ingredient_names: _Optional[_Iterable[str]] = ..., ingredient_ids: _Optional[_Iterable[str]] = ..., curated_source: _Optional[_Union[_recipe_pb2.CuratedRecipeSource, _Mapping]] = ...) -> None: ...

class ExploreRecipesResponse(_message.Message):
    __slots__ = ("plan_revision", "profile_revision", "profile_configured", "candidates", "blocking_reasons", "saved_recipe_count", "household_servings", "starter_candidates")
    PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    PROFILE_REVISION_FIELD_NUMBER: _ClassVar[int]
    PROFILE_CONFIGURED_FIELD_NUMBER: _ClassVar[int]
    CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    BLOCKING_REASONS_FIELD_NUMBER: _ClassVar[int]
    SAVED_RECIPE_COUNT_FIELD_NUMBER: _ClassVar[int]
    HOUSEHOLD_SERVINGS_FIELD_NUMBER: _ClassVar[int]
    STARTER_CANDIDATES_FIELD_NUMBER: _ClassVar[int]
    plan_revision: int
    profile_revision: int
    profile_configured: bool
    candidates: _containers.RepeatedCompositeFieldContainer[ExploreRecipeCandidate]
    blocking_reasons: _containers.RepeatedCompositeFieldContainer[ExploreFitReason]
    saved_recipe_count: int
    household_servings: int
    starter_candidates: _containers.RepeatedCompositeFieldContainer[ExploreRecipeCandidate]
    def __init__(self, plan_revision: _Optional[int] = ..., profile_revision: _Optional[int] = ..., profile_configured: _Optional[bool] = ..., candidates: _Optional[_Iterable[_Union[ExploreRecipeCandidate, _Mapping]]] = ..., blocking_reasons: _Optional[_Iterable[_Union[ExploreFitReason, _Mapping]]] = ..., saved_recipe_count: _Optional[int] = ..., household_servings: _Optional[int] = ..., starter_candidates: _Optional[_Iterable[_Union[ExploreRecipeCandidate, _Mapping]]] = ...) -> None: ...

class GetShoppingPreviewRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "from_date", "to_date", "purchase_review_id", "time_zone")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    PURCHASE_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    TIME_ZONE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    from_date: str
    to_date: str
    purchase_review_id: str
    time_zone: str
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ..., purchase_review_id: _Optional[str] = ..., time_zone: _Optional[str] = ...) -> None: ...

class ExportGroceriesPDFRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "from_date", "to_date", "page_size")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    FROM_DATE_FIELD_NUMBER: _ClassVar[int]
    TO_DATE_FIELD_NUMBER: _ClassVar[int]
    PAGE_SIZE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    from_date: str
    to_date: str
    page_size: str
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., from_date: _Optional[str] = ..., to_date: _Optional[str] = ..., page_size: _Optional[str] = ...) -> None: ...

class ExportGroceriesPDFResponse(_message.Message):
    __slots__ = ("filename", "content", "revision")
    FILENAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    filename: str
    content: bytes
    revision: int
    def __init__(self, filename: _Optional[str] = ..., content: _Optional[bytes] = ..., revision: _Optional[int] = ...) -> None: ...

class ShoppingLine(_message.Message):
    __slots__ = ("key", "label", "need", "stock", "missing", "package_count", "price", "source_recipe_ids", "checked", "portion_cost", "checkout_total", "actual_spend", "have_this", "actual_quantity", "actual_unit", "actual_price", "purchase_omitted", "manual", "aisle", "manual_fulfilled", "manual_removed", "pickup", "remaining_to_pick_up", "pickup_unit", "pickup_amount", "available_stock", "pickup_mismatch")
    KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    NEED_FIELD_NUMBER: _ClassVar[int]
    STOCK_FIELD_NUMBER: _ClassVar[int]
    MISSING_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_COUNT_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    SOURCE_RECIPE_IDS_FIELD_NUMBER: _ClassVar[int]
    CHECKED_FIELD_NUMBER: _ClassVar[int]
    PORTION_COST_FIELD_NUMBER: _ClassVar[int]
    CHECKOUT_TOTAL_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_SPEND_FIELD_NUMBER: _ClassVar[int]
    HAVE_THIS_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_UNIT_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_PRICE_FIELD_NUMBER: _ClassVar[int]
    PURCHASE_OMITTED_FIELD_NUMBER: _ClassVar[int]
    MANUAL_FIELD_NUMBER: _ClassVar[int]
    AISLE_FIELD_NUMBER: _ClassVar[int]
    MANUAL_FULFILLED_FIELD_NUMBER: _ClassVar[int]
    MANUAL_REMOVED_FIELD_NUMBER: _ClassVar[int]
    PICKUP_FIELD_NUMBER: _ClassVar[int]
    REMAINING_TO_PICK_UP_FIELD_NUMBER: _ClassVar[int]
    PICKUP_UNIT_FIELD_NUMBER: _ClassVar[int]
    PICKUP_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_STOCK_FIELD_NUMBER: _ClassVar[int]
    PICKUP_MISMATCH_FIELD_NUMBER: _ClassVar[int]
    key: str
    label: str
    need: str
    stock: str
    missing: str
    package_count: str
    price: str
    source_recipe_ids: _containers.RepeatedScalarFieldContainer[str]
    checked: bool
    portion_cost: str
    checkout_total: str
    actual_spend: str
    have_this: bool
    actual_quantity: str
    actual_unit: str
    actual_price: str
    purchase_omitted: bool
    manual: bool
    aisle: str
    manual_fulfilled: str
    manual_removed: bool
    pickup: ShoppingPickup
    remaining_to_pick_up: str
    pickup_unit: str
    pickup_amount: str
    available_stock: str
    pickup_mismatch: bool
    def __init__(self, key: _Optional[str] = ..., label: _Optional[str] = ..., need: _Optional[str] = ..., stock: _Optional[str] = ..., missing: _Optional[str] = ..., package_count: _Optional[str] = ..., price: _Optional[str] = ..., source_recipe_ids: _Optional[_Iterable[str]] = ..., checked: _Optional[bool] = ..., portion_cost: _Optional[str] = ..., checkout_total: _Optional[str] = ..., actual_spend: _Optional[str] = ..., have_this: _Optional[bool] = ..., actual_quantity: _Optional[str] = ..., actual_unit: _Optional[str] = ..., actual_price: _Optional[str] = ..., purchase_omitted: _Optional[bool] = ..., manual: _Optional[bool] = ..., aisle: _Optional[str] = ..., manual_fulfilled: _Optional[str] = ..., manual_removed: _Optional[bool] = ..., pickup: _Optional[_Union[ShoppingPickup, _Mapping]] = ..., remaining_to_pick_up: _Optional[str] = ..., pickup_unit: _Optional[str] = ..., pickup_amount: _Optional[str] = ..., available_stock: _Optional[str] = ..., pickup_mismatch: _Optional[bool] = ...) -> None: ...

class GetShoppingPreviewResponse(_message.Message):
    __slots__ = ("revision", "lines", "latest_purchase_review", "aisle_order", "manual_history", "purchase_lookup", "added_quantities", "preparations", "actual_spend", "demand_changes")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    LATEST_PURCHASE_REVIEW_FIELD_NUMBER: _ClassVar[int]
    AISLE_ORDER_FIELD_NUMBER: _ClassVar[int]
    MANUAL_HISTORY_FIELD_NUMBER: _ClassVar[int]
    PURCHASE_LOOKUP_FIELD_NUMBER: _ClassVar[int]
    ADDED_QUANTITIES_FIELD_NUMBER: _ClassVar[int]
    PREPARATIONS_FIELD_NUMBER: _ClassVar[int]
    ACTUAL_SPEND_FIELD_NUMBER: _ClassVar[int]
    DEMAND_CHANGES_FIELD_NUMBER: _ClassVar[int]
    revision: int
    lines: _containers.RepeatedCompositeFieldContainer[ShoppingLine]
    latest_purchase_review: ShoppingPurchaseReview
    aisle_order: _containers.RepeatedScalarFieldContainer[str]
    manual_history: _containers.RepeatedCompositeFieldContainer[ShoppingLine]
    purchase_lookup: ShoppingPurchaseLookup
    added_quantities: _containers.RepeatedCompositeFieldContainer[ShoppingAddedQuantity]
    preparations: _containers.RepeatedCompositeFieldContainer[ShoppingPreparation]
    actual_spend: ShoppingActualSpend
    demand_changes: _containers.RepeatedCompositeFieldContainer[ShoppingDemandChange]
    def __init__(self, revision: _Optional[int] = ..., lines: _Optional[_Iterable[_Union[ShoppingLine, _Mapping]]] = ..., latest_purchase_review: _Optional[_Union[ShoppingPurchaseReview, _Mapping]] = ..., aisle_order: _Optional[_Iterable[str]] = ..., manual_history: _Optional[_Iterable[_Union[ShoppingLine, _Mapping]]] = ..., purchase_lookup: _Optional[_Union[ShoppingPurchaseLookup, _Mapping]] = ..., added_quantities: _Optional[_Iterable[_Union[ShoppingAddedQuantity, _Mapping]]] = ..., preparations: _Optional[_Iterable[_Union[ShoppingPreparation, _Mapping]]] = ..., actual_spend: _Optional[_Union[ShoppingActualSpend, _Mapping]] = ..., demand_changes: _Optional[_Iterable[_Union[ShoppingDemandChange, _Mapping]]] = ...) -> None: ...

class ShoppingDemandChange(_message.Message):
    __slots__ = ("line_key", "label", "kind", "before_need", "after_need", "change_amount", "unit")
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    BEFORE_NEED_FIELD_NUMBER: _ClassVar[int]
    AFTER_NEED_FIELD_NUMBER: _ClassVar[int]
    CHANGE_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    line_key: str
    label: str
    kind: str
    before_need: str
    after_need: str
    change_amount: str
    unit: str
    def __init__(self, line_key: _Optional[str] = ..., label: _Optional[str] = ..., kind: _Optional[str] = ..., before_need: _Optional[str] = ..., after_need: _Optional[str] = ..., change_amount: _Optional[str] = ..., unit: _Optional[str] = ...) -> None: ...

class ShoppingActualSpend(_message.Message):
    __slots__ = ("known_amount", "priced_lines", "total_lines")
    KNOWN_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    PRICED_LINES_FIELD_NUMBER: _ClassVar[int]
    TOTAL_LINES_FIELD_NUMBER: _ClassVar[int]
    known_amount: str
    priced_lines: int
    total_lines: int
    def __init__(self, known_amount: _Optional[str] = ..., priced_lines: _Optional[int] = ..., total_lines: _Optional[int] = ...) -> None: ...

class ShoppingAddedQuantity(_message.Message):
    __slots__ = ("line_key", "label", "amount", "unit")
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    line_key: str
    label: str
    amount: str
    unit: str
    def __init__(self, line_key: _Optional[str] = ..., label: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ...) -> None: ...

class ShoppingPreparation(_message.Message):
    __slots__ = ("recipe_id", "recipe_revision", "recipe_name", "prep_quantity", "source", "leftovers")
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_REVISION_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    PREP_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    LEFTOVERS_FIELD_NUMBER: _ClassVar[int]
    recipe_id: str
    recipe_revision: int
    recipe_name: str
    prep_quantity: str
    source: ShoppingMealAllocation
    leftovers: _containers.RepeatedCompositeFieldContainer[ShoppingMealAllocation]
    def __init__(self, recipe_id: _Optional[str] = ..., recipe_revision: _Optional[int] = ..., recipe_name: _Optional[str] = ..., prep_quantity: _Optional[str] = ..., source: _Optional[_Union[ShoppingMealAllocation, _Mapping]] = ..., leftovers: _Optional[_Iterable[_Union[ShoppingMealAllocation, _Mapping]]] = ...) -> None: ...

class ShoppingMealAllocation(_message.Message):
    __slots__ = ("date", "slot_name", "quantity")
    DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    date: str
    slot_name: str
    quantity: str
    def __init__(self, date: _Optional[str] = ..., slot_name: _Optional[str] = ..., quantity: _Optional[str] = ...) -> None: ...

class ShoppingPurchaseLookup(_message.Message):
    __slots__ = ("receipt",)
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    receipt: ShoppingPurchaseReview
    def __init__(self, receipt: _Optional[_Union[ShoppingPurchaseReview, _Mapping]] = ...) -> None: ...

class ListShoppingAcquisitionsRequest(_message.Message):
    __slots__ = ("workspace_id", "before_review_id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    BEFORE_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    before_review_id: str
    def __init__(self, workspace_id: _Optional[str] = ..., before_review_id: _Optional[str] = ...) -> None: ...

class ListShoppingAcquisitionsResponse(_message.Message):
    __slots__ = ("acquisitions", "next_before_review_id")
    ACQUISITIONS_FIELD_NUMBER: _ClassVar[int]
    NEXT_BEFORE_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    acquisitions: _containers.RepeatedCompositeFieldContainer[ShoppingAcquisition]
    next_before_review_id: str
    def __init__(self, acquisitions: _Optional[_Iterable[_Union[ShoppingAcquisition, _Mapping]]] = ..., next_before_review_id: _Optional[str] = ...) -> None: ...

class ShoppingAcquisition(_message.Message):
    __slots__ = ("receipt", "stock")
    RECEIPT_FIELD_NUMBER: _ClassVar[int]
    STOCK_FIELD_NUMBER: _ClassVar[int]
    receipt: ShoppingPurchaseReview
    stock: _containers.RepeatedCompositeFieldContainer[ShoppingAcquisitionStock]
    def __init__(self, receipt: _Optional[_Union[ShoppingPurchaseReview, _Mapping]] = ..., stock: _Optional[_Iterable[_Union[ShoppingAcquisitionStock, _Mapping]]] = ...) -> None: ...

class ShoppingAcquisitionStock(_message.Message):
    __slots__ = ("line_key", "unit", "stock_event_id", "before_amount", "after_amount", "current_amount", "planned_amount", "outstanding_amount", "available_after_prep", "preparation_date", "label")
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    STOCK_EVENT_ID_FIELD_NUMBER: _ClassVar[int]
    BEFORE_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AFTER_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    CURRENT_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    PLANNED_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    OUTSTANDING_AMOUNT_FIELD_NUMBER: _ClassVar[int]
    AVAILABLE_AFTER_PREP_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_DATE_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    line_key: str
    unit: str
    stock_event_id: str
    before_amount: str
    after_amount: str
    current_amount: str
    planned_amount: str
    outstanding_amount: str
    available_after_prep: str
    preparation_date: str
    label: str
    def __init__(self, line_key: _Optional[str] = ..., unit: _Optional[str] = ..., stock_event_id: _Optional[str] = ..., before_amount: _Optional[str] = ..., after_amount: _Optional[str] = ..., current_amount: _Optional[str] = ..., planned_amount: _Optional[str] = ..., outstanding_amount: _Optional[str] = ..., available_after_prep: _Optional[str] = ..., preparation_date: _Optional[str] = ..., label: _Optional[str] = ...) -> None: ...

class SetShoppingCheckedRequest(_message.Message):
    __slots__ = ("workspace_id", "line_key", "checked", "expected_plan_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    CHECKED_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    line_key: str
    checked: bool
    expected_plan_revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., line_key: _Optional[str] = ..., checked: _Optional[bool] = ..., expected_plan_revision: _Optional[int] = ...) -> None: ...

class SetShoppingCheckedResponse(_message.Message):
    __slots__ = ("checked",)
    CHECKED_FIELD_NUMBER: _ClassVar[int]
    checked: bool
    def __init__(self, checked: _Optional[bool] = ...) -> None: ...

class ShoppingPickup(_message.Message):
    __slots__ = ("id", "amount", "unit", "stock_compatible", "planned_need", "planned_unit")
    ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    STOCK_COMPATIBLE_FIELD_NUMBER: _ClassVar[int]
    PLANNED_NEED_FIELD_NUMBER: _ClassVar[int]
    PLANNED_UNIT_FIELD_NUMBER: _ClassVar[int]
    id: str
    amount: str
    unit: str
    stock_compatible: bool
    planned_need: str
    planned_unit: str
    def __init__(self, id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., stock_compatible: _Optional[bool] = ..., planned_need: _Optional[str] = ..., planned_unit: _Optional[str] = ...) -> None: ...

class SetShoppingPickupRequest(_message.Message):
    __slots__ = ("workspace_id", "line_key", "pickup_id", "expected_pickup_id", "amount", "unit", "expected_plan_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    PICKUP_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PICKUP_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PLAN_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    line_key: str
    pickup_id: str
    expected_pickup_id: str
    amount: str
    unit: str
    expected_plan_revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., line_key: _Optional[str] = ..., pickup_id: _Optional[str] = ..., expected_pickup_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., expected_plan_revision: _Optional[int] = ...) -> None: ...

class SetShoppingPickupResponse(_message.Message):
    __slots__ = ("pickup",)
    PICKUP_FIELD_NUMBER: _ClassVar[int]
    pickup: ShoppingPickup
    def __init__(self, pickup: _Optional[_Union[ShoppingPickup, _Mapping]] = ...) -> None: ...

class SetShoppingHaveThisRequest(_message.Message):
    __slots__ = ("workspace_id", "line_key", "have_this")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    HAVE_THIS_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    line_key: str
    have_this: bool
    def __init__(self, workspace_id: _Optional[str] = ..., line_key: _Optional[str] = ..., have_this: _Optional[bool] = ...) -> None: ...

class SetShoppingHaveThisResponse(_message.Message):
    __slots__ = ("have_this",)
    HAVE_THIS_FIELD_NUMBER: _ClassVar[int]
    have_this: bool
    def __init__(self, have_this: _Optional[bool] = ...) -> None: ...

class ShoppingPurchaseActual(_message.Message):
    __slots__ = ("line_key", "item_id", "amount", "unit", "price", "omitted", "label", "pickup_id", "purchase_only")
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    PRICE_FIELD_NUMBER: _ClassVar[int]
    OMITTED_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    PICKUP_ID_FIELD_NUMBER: _ClassVar[int]
    PURCHASE_ONLY_FIELD_NUMBER: _ClassVar[int]
    line_key: str
    item_id: str
    amount: str
    unit: str
    price: str
    omitted: bool
    label: str
    pickup_id: str
    purchase_only: bool
    def __init__(self, line_key: _Optional[str] = ..., item_id: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., price: _Optional[str] = ..., omitted: _Optional[bool] = ..., label: _Optional[str] = ..., pickup_id: _Optional[str] = ..., purchase_only: _Optional[bool] = ...) -> None: ...

class ConfirmShoppingPurchasesRequest(_message.Message):
    __slots__ = ("workspace_id", "review_id", "lines")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    review_id: str
    lines: _containers.RepeatedCompositeFieldContainer[ShoppingPurchaseActual]
    def __init__(self, workspace_id: _Optional[str] = ..., review_id: _Optional[str] = ..., lines: _Optional[_Iterable[_Union[ShoppingPurchaseActual, _Mapping]]] = ...) -> None: ...

class ConfirmShoppingPurchasesResponse(_message.Message):
    __slots__ = ("confirmed",)
    CONFIRMED_FIELD_NUMBER: _ClassVar[int]
    confirmed: bool
    def __init__(self, confirmed: _Optional[bool] = ...) -> None: ...

class ShoppingPurchaseReview(_message.Message):
    __slots__ = ("review_id", "created_at", "lines", "recovery_available", "recovered_at", "replacement_review_id")
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    RECOVERY_AVAILABLE_FIELD_NUMBER: _ClassVar[int]
    RECOVERED_AT_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    review_id: str
    created_at: str
    lines: _containers.RepeatedCompositeFieldContainer[ShoppingPurchaseActual]
    recovery_available: bool
    recovered_at: str
    replacement_review_id: str
    def __init__(self, review_id: _Optional[str] = ..., created_at: _Optional[str] = ..., lines: _Optional[_Iterable[_Union[ShoppingPurchaseActual, _Mapping]]] = ..., recovery_available: _Optional[bool] = ..., recovered_at: _Optional[str] = ..., replacement_review_id: _Optional[str] = ...) -> None: ...

class RecoverShoppingPurchaseRequest(_message.Message):
    __slots__ = ("workspace_id", "review_id", "replacement_review_id", "lines", "expected_preview_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    REPLACEMENT_REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_PREVIEW_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    review_id: str
    replacement_review_id: str
    lines: _containers.RepeatedCompositeFieldContainer[ShoppingPurchaseActual]
    expected_preview_revision: str
    def __init__(self, workspace_id: _Optional[str] = ..., review_id: _Optional[str] = ..., replacement_review_id: _Optional[str] = ..., lines: _Optional[_Iterable[_Union[ShoppingPurchaseActual, _Mapping]]] = ..., expected_preview_revision: _Optional[str] = ...) -> None: ...

class RecoverShoppingPurchaseResponse(_message.Message):
    __slots__ = ("recovered",)
    RECOVERED_FIELD_NUMBER: _ClassVar[int]
    recovered: bool
    def __init__(self, recovered: _Optional[bool] = ...) -> None: ...

class PreviewShoppingPurchaseCorrectionRequest(_message.Message):
    __slots__ = ("workspace_id", "review_id", "lines")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    REVIEW_ID_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    review_id: str
    lines: _containers.RepeatedCompositeFieldContainer[ShoppingPurchaseActual]
    def __init__(self, workspace_id: _Optional[str] = ..., review_id: _Optional[str] = ..., lines: _Optional[_Iterable[_Union[ShoppingPurchaseActual, _Mapping]]] = ...) -> None: ...

class PreviewShoppingPurchaseCorrectionResponse(_message.Message):
    __slots__ = ("revision", "stock_impacts")
    REVISION_FIELD_NUMBER: _ClassVar[int]
    STOCK_IMPACTS_FIELD_NUMBER: _ClassVar[int]
    revision: str
    stock_impacts: _containers.RepeatedCompositeFieldContainer[ShoppingPurchaseStockImpact]
    def __init__(self, revision: _Optional[str] = ..., stock_impacts: _Optional[_Iterable[_Union[ShoppingPurchaseStockImpact, _Mapping]]] = ...) -> None: ...

class ShoppingPurchaseStockImpact(_message.Message):
    __slots__ = ("item_id", "label", "unit", "stock_before", "stock_after", "recorded_use", "shortfall")
    ITEM_ID_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    STOCK_BEFORE_FIELD_NUMBER: _ClassVar[int]
    STOCK_AFTER_FIELD_NUMBER: _ClassVar[int]
    RECORDED_USE_FIELD_NUMBER: _ClassVar[int]
    SHORTFALL_FIELD_NUMBER: _ClassVar[int]
    item_id: str
    label: str
    unit: str
    stock_before: str
    stock_after: str
    recorded_use: str
    shortfall: str
    def __init__(self, item_id: _Optional[str] = ..., label: _Optional[str] = ..., unit: _Optional[str] = ..., stock_before: _Optional[str] = ..., stock_after: _Optional[str] = ..., recorded_use: _Optional[str] = ..., shortfall: _Optional[str] = ...) -> None: ...

class RecordFeedbackRequest(_message.Message):
    __slots__ = ("workspace_id", "expected_revision", "date", "recipe_id", "portion", "minutes")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    PORTION_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    expected_revision: int
    date: str
    recipe_id: str
    portion: str
    minutes: int
    def __init__(self, workspace_id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., date: _Optional[str] = ..., recipe_id: _Optional[str] = ..., portion: _Optional[str] = ..., minutes: _Optional[int] = ...) -> None: ...

class RecordFeedbackResponse(_message.Message):
    __slots__ = ("date", "recipe_id", "portion", "minutes")
    DATE_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    PORTION_FIELD_NUMBER: _ClassVar[int]
    MINUTES_FIELD_NUMBER: _ClassVar[int]
    date: str
    recipe_id: str
    portion: str
    minutes: int
    def __init__(self, date: _Optional[str] = ..., recipe_id: _Optional[str] = ..., portion: _Optional[str] = ..., minutes: _Optional[int] = ...) -> None: ...

class UndoFeedbackRequest(_message.Message):
    __slots__ = ("workspace_id", "date")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    DATE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    date: str
    def __init__(self, workspace_id: _Optional[str] = ..., date: _Optional[str] = ...) -> None: ...

class UndoFeedbackResponse(_message.Message):
    __slots__ = ("undone",)
    UNDONE_FIELD_NUMBER: _ClassVar[int]
    undone: bool
    def __init__(self, undone: _Optional[bool] = ...) -> None: ...

class RecordMealPreferenceRequest(_message.Message):
    __slots__ = ("workspace_id", "event_key", "recipe_id", "source", "meal_date", "slot_name", "signal")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    EVENT_KEY_FIELD_NUMBER: _ClassVar[int]
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    MEAL_DATE_FIELD_NUMBER: _ClassVar[int]
    SLOT_NAME_FIELD_NUMBER: _ClassVar[int]
    SIGNAL_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    event_key: str
    recipe_id: str
    source: str
    meal_date: str
    slot_name: str
    signal: str
    def __init__(self, workspace_id: _Optional[str] = ..., event_key: _Optional[str] = ..., recipe_id: _Optional[str] = ..., source: _Optional[str] = ..., meal_date: _Optional[str] = ..., slot_name: _Optional[str] = ..., signal: _Optional[str] = ...) -> None: ...

class RecordMealPreferenceResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class GetMealPreferencesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class RecentEffortFeedback(_message.Message):
    __slots__ = ("meal_days", "expires_on")
    MEAL_DAYS_FIELD_NUMBER: _ClassVar[int]
    EXPIRES_ON_FIELD_NUMBER: _ClassVar[int]
    meal_days: int
    expires_on: str
    def __init__(self, meal_days: _Optional[int] = ..., expires_on: _Optional[str] = ...) -> None: ...

class MealPreference(_message.Message):
    __slots__ = ("recipe_id", "recipe_name", "excluded", "learned_signal", "cooldown_until", "recent_effort_feedback")
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    RECIPE_NAME_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_FIELD_NUMBER: _ClassVar[int]
    LEARNED_SIGNAL_FIELD_NUMBER: _ClassVar[int]
    COOLDOWN_UNTIL_FIELD_NUMBER: _ClassVar[int]
    RECENT_EFFORT_FEEDBACK_FIELD_NUMBER: _ClassVar[int]
    recipe_id: str
    recipe_name: str
    excluded: bool
    learned_signal: str
    cooldown_until: str
    recent_effort_feedback: RecentEffortFeedback
    def __init__(self, recipe_id: _Optional[str] = ..., recipe_name: _Optional[str] = ..., excluded: _Optional[bool] = ..., learned_signal: _Optional[str] = ..., cooldown_until: _Optional[str] = ..., recent_effort_feedback: _Optional[_Union[RecentEffortFeedback, _Mapping]] = ...) -> None: ...

class GetMealPreferencesResponse(_message.Message):
    __slots__ = ("cooldown_days", "meals", "quick_active_minutes", "cross_slot_frequency", "slot_pairs")
    COOLDOWN_DAYS_FIELD_NUMBER: _ClassVar[int]
    MEALS_FIELD_NUMBER: _ClassVar[int]
    QUICK_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CROSS_SLOT_FREQUENCY_FIELD_NUMBER: _ClassVar[int]
    SLOT_PAIRS_FIELD_NUMBER: _ClassVar[int]
    cooldown_days: int
    meals: _containers.RepeatedCompositeFieldContainer[MealPreference]
    quick_active_minutes: int
    cross_slot_frequency: int
    slot_pairs: _containers.RepeatedCompositeFieldContainer[MealSlotPairPreference]
    def __init__(self, cooldown_days: _Optional[int] = ..., meals: _Optional[_Iterable[_Union[MealPreference, _Mapping]]] = ..., quick_active_minutes: _Optional[int] = ..., cross_slot_frequency: _Optional[int] = ..., slot_pairs: _Optional[_Iterable[_Union[MealSlotPairPreference, _Mapping]]] = ...) -> None: ...

class MealSlotPairPreference(_message.Message):
    __slots__ = ("suggested_slot", "target_slot", "frequency")
    SUGGESTED_SLOT_FIELD_NUMBER: _ClassVar[int]
    TARGET_SLOT_FIELD_NUMBER: _ClassVar[int]
    FREQUENCY_FIELD_NUMBER: _ClassVar[int]
    suggested_slot: str
    target_slot: str
    frequency: int
    def __init__(self, suggested_slot: _Optional[str] = ..., target_slot: _Optional[str] = ..., frequency: _Optional[int] = ...) -> None: ...

class UpdateMealPreferencesRequest(_message.Message):
    __slots__ = ("workspace_id", "cooldown_days", "reset_learned", "quick_active_minutes", "cross_slot_frequency", "slot_pairs")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    COOLDOWN_DAYS_FIELD_NUMBER: _ClassVar[int]
    RESET_LEARNED_FIELD_NUMBER: _ClassVar[int]
    QUICK_ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    CROSS_SLOT_FREQUENCY_FIELD_NUMBER: _ClassVar[int]
    SLOT_PAIRS_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    cooldown_days: int
    reset_learned: bool
    quick_active_minutes: int
    cross_slot_frequency: int
    slot_pairs: _containers.RepeatedCompositeFieldContainer[MealSlotPairPreference]
    def __init__(self, workspace_id: _Optional[str] = ..., cooldown_days: _Optional[int] = ..., reset_learned: _Optional[bool] = ..., quick_active_minutes: _Optional[int] = ..., cross_slot_frequency: _Optional[int] = ..., slot_pairs: _Optional[_Iterable[_Union[MealSlotPairPreference, _Mapping]]] = ...) -> None: ...

class AddManualShoppingItemRequest(_message.Message):
    __slots__ = ("workspace_id", "line_key", "label", "amount", "unit", "aisle")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    AISLE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    line_key: str
    label: str
    amount: str
    unit: str
    aisle: str
    def __init__(self, workspace_id: _Optional[str] = ..., line_key: _Optional[str] = ..., label: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., aisle: _Optional[str] = ...) -> None: ...

class AddManualShoppingItemResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetManualShoppingItemRemovedRequest(_message.Message):
    __slots__ = ("workspace_id", "line_key", "removed")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    line_key: str
    removed: bool
    def __init__(self, workspace_id: _Optional[str] = ..., line_key: _Optional[str] = ..., removed: _Optional[bool] = ...) -> None: ...

class SetManualShoppingItemRemovedResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class SetShoppingAislesRequest(_message.Message):
    __slots__ = ("workspace_id", "aisle_order", "line_key", "aisle")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    AISLE_ORDER_FIELD_NUMBER: _ClassVar[int]
    LINE_KEY_FIELD_NUMBER: _ClassVar[int]
    AISLE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    aisle_order: _containers.RepeatedScalarFieldContainer[str]
    line_key: str
    aisle: str
    def __init__(self, workspace_id: _Optional[str] = ..., aisle_order: _Optional[_Iterable[str]] = ..., line_key: _Optional[str] = ..., aisle: _Optional[str] = ...) -> None: ...

class SetShoppingAislesResponse(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...
