import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import containers as _containers
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class Recipe(_message.Message):
    __slots__ = ("id", "revision", "name", "notes", "source_url", "source_type", "original_text", "status", "created_at", "updated_at", "methods", "groups", "required_appliances", "allergen_evidence", "canonical_yield", "serving_unit", "ingredients", "meal_slots", "favorite", "adapted_from", "curated_source", "archived")
    class AllergenEvidenceEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TYPE_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_TEXT_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    CREATED_AT_FIELD_NUMBER: _ClassVar[int]
    UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    METHODS_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_APPLIANCES_FIELD_NUMBER: _ClassVar[int]
    ALLERGEN_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_YIELD_FIELD_NUMBER: _ClassVar[int]
    SERVING_UNIT_FIELD_NUMBER: _ClassVar[int]
    INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    MEAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    ADAPTED_FROM_FIELD_NUMBER: _ClassVar[int]
    CURATED_SOURCE_FIELD_NUMBER: _ClassVar[int]
    ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    id: str
    revision: int
    name: str
    notes: str
    source_url: str
    source_type: str
    original_text: str
    status: str
    created_at: _timestamp_pb2.Timestamp
    updated_at: _timestamp_pb2.Timestamp
    methods: _containers.RepeatedCompositeFieldContainer[RecipeMethod]
    groups: _containers.RepeatedScalarFieldContainer[str]
    required_appliances: _containers.RepeatedScalarFieldContainer[str]
    allergen_evidence: _containers.ScalarMap[str, str]
    canonical_yield: str
    serving_unit: str
    ingredients: _containers.RepeatedCompositeFieldContainer[RecipeIngredient]
    meal_slots: _containers.RepeatedScalarFieldContainer[str]
    favorite: bool
    adapted_from: RecipeOrigin
    curated_source: CuratedRecipeSource
    archived: bool
    def __init__(self, id: _Optional[str] = ..., revision: _Optional[int] = ..., name: _Optional[str] = ..., notes: _Optional[str] = ..., source_url: _Optional[str] = ..., source_type: _Optional[str] = ..., original_text: _Optional[str] = ..., status: _Optional[str] = ..., created_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., methods: _Optional[_Iterable[_Union[RecipeMethod, _Mapping]]] = ..., groups: _Optional[_Iterable[str]] = ..., required_appliances: _Optional[_Iterable[str]] = ..., allergen_evidence: _Optional[_Mapping[str, str]] = ..., canonical_yield: _Optional[str] = ..., serving_unit: _Optional[str] = ..., ingredients: _Optional[_Iterable[_Union[RecipeIngredient, _Mapping]]] = ..., meal_slots: _Optional[_Iterable[str]] = ..., favorite: _Optional[bool] = ..., adapted_from: _Optional[_Union[RecipeOrigin, _Mapping]] = ..., curated_source: _Optional[_Union[CuratedRecipeSource, _Mapping]] = ..., archived: _Optional[bool] = ...) -> None: ...

class RecipeOrigin(_message.Message):
    __slots__ = ("recipe_id", "revision")
    RECIPE_ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    recipe_id: str
    revision: int
    def __init__(self, recipe_id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class CuratedRecipeSource(_message.Message):
    __slots__ = ("key", "revision", "attribution", "rights")
    KEY_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTION_FIELD_NUMBER: _ClassVar[int]
    RIGHTS_FIELD_NUMBER: _ClassVar[int]
    key: str
    revision: int
    attribution: str
    rights: str
    def __init__(self, key: _Optional[str] = ..., revision: _Optional[int] = ..., attribution: _Optional[str] = ..., rights: _Optional[str] = ...) -> None: ...

class GetStarterRecipeRequest(_message.Message):
    __slots__ = ("workspace_id", "source_key", "source_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KEY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_key: str
    source_revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., source_key: _Optional[str] = ..., source_revision: _Optional[int] = ...) -> None: ...

class GetStarterRecipeResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class SaveStarterRecipeRequest(_message.Message):
    __slots__ = ("workspace_id", "source_key", "source_revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_KEY_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_key: str
    source_revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., source_key: _Optional[str] = ..., source_revision: _Optional[int] = ...) -> None: ...

class SaveStarterRecipeResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class SetRecipeFavoriteRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "favorite")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    favorite: bool
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., favorite: _Optional[bool] = ...) -> None: ...

class SetRecipeFavoriteResponse(_message.Message):
    __slots__ = ("favorite",)
    FAVORITE_FIELD_NUMBER: _ClassVar[int]
    favorite: bool
    def __init__(self, favorite: _Optional[bool] = ...) -> None: ...

class SetRecipeArchivedRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "expected_revision", "archived", "draft_updated_at")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    ARCHIVED_FIELD_NUMBER: _ClassVar[int]
    DRAFT_UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    expected_revision: int
    archived: bool
    draft_updated_at: _timestamp_pb2.Timestamp
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., archived: _Optional[bool] = ..., draft_updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ...) -> None: ...

class SetRecipeArchivedResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class ForkRecipeDraftRequest(_message.Message):
    __slots__ = ("workspace_id", "source_id", "source_revision", "name", "idempotency_key")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_REVISION_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    source_id: str
    source_revision: int
    name: str
    idempotency_key: str
    def __init__(self, workspace_id: _Optional[str] = ..., source_id: _Optional[str] = ..., source_revision: _Optional[int] = ..., name: _Optional[str] = ..., idempotency_key: _Optional[str] = ...) -> None: ...

class ForkRecipeDraftResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class RecipeIngredient(_message.Message):
    __slots__ = ("id", "name", "amount", "unit", "discrete", "preparation", "catalog_revision_id", "catalog_revision")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    DISCRETE_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_FIELD_NUMBER: _ClassVar[int]
    CATALOG_REVISION_ID_FIELD_NUMBER: _ClassVar[int]
    CATALOG_REVISION_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    amount: str
    unit: str
    discrete: bool
    preparation: str
    catalog_revision_id: str
    catalog_revision: int
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., amount: _Optional[str] = ..., unit: _Optional[str] = ..., discrete: _Optional[bool] = ..., preparation: _Optional[str] = ..., catalog_revision_id: _Optional[str] = ..., catalog_revision: _Optional[int] = ...) -> None: ...

class RecipeMethod(_message.Message):
    __slots__ = ("id", "name", "steps", "preparation_mode", "required_appliances", "required_cookware", "required_tools", "required_device_functions", "batchable", "reheat_minutes", "max_batch_servings", "composition")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    PREPARATION_MODE_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_APPLIANCES_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_COOKWARE_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_TOOLS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_DEVICE_FUNCTIONS_FIELD_NUMBER: _ClassVar[int]
    BATCHABLE_FIELD_NUMBER: _ClassVar[int]
    REHEAT_MINUTES_FIELD_NUMBER: _ClassVar[int]
    MAX_BATCH_SERVINGS_FIELD_NUMBER: _ClassVar[int]
    COMPOSITION_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    steps: _containers.RepeatedCompositeFieldContainer[RecipeStep]
    preparation_mode: str
    required_appliances: _containers.RepeatedScalarFieldContainer[str]
    required_cookware: _containers.RepeatedScalarFieldContainer[str]
    required_tools: _containers.RepeatedScalarFieldContainer[str]
    required_device_functions: _containers.RepeatedScalarFieldContainer[str]
    batchable: bool
    reheat_minutes: int
    max_batch_servings: str
    composition: MealComposition
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., steps: _Optional[_Iterable[_Union[RecipeStep, _Mapping]]] = ..., preparation_mode: _Optional[str] = ..., required_appliances: _Optional[_Iterable[str]] = ..., required_cookware: _Optional[_Iterable[str]] = ..., required_tools: _Optional[_Iterable[str]] = ..., required_device_functions: _Optional[_Iterable[str]] = ..., batchable: _Optional[bool] = ..., reheat_minutes: _Optional[int] = ..., max_batch_servings: _Optional[str] = ..., composition: _Optional[_Union[MealComposition, _Mapping]] = ...) -> None: ...

class MealComposition(_message.Message):
    __slots__ = ("family", "choices", "assembly_instruction")
    FAMILY_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    ASSEMBLY_INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    family: str
    choices: _containers.RepeatedCompositeFieldContainer[ComponentChoice]
    assembly_instruction: str
    def __init__(self, family: _Optional[str] = ..., choices: _Optional[_Iterable[_Union[ComponentChoice, _Mapping]]] = ..., assembly_instruction: _Optional[str] = ...) -> None: ...

class ComponentChoice(_message.Message):
    __slots__ = ("slot", "source", "method_id", "servings", "source_name")
    SLOT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    METHOD_ID_FIELD_NUMBER: _ClassVar[int]
    SERVINGS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_NAME_FIELD_NUMBER: _ClassVar[int]
    slot: str
    source: RecipeOrigin
    method_id: str
    servings: str
    source_name: str
    def __init__(self, slot: _Optional[str] = ..., source: _Optional[_Union[RecipeOrigin, _Mapping]] = ..., method_id: _Optional[str] = ..., servings: _Optional[str] = ..., source_name: _Optional[str] = ...) -> None: ...

class RecipeStep(_message.Message):
    __slots__ = ("id", "instruction", "depends_on", "inputs", "outputs", "equipment", "settings", "active_minutes", "passive_minutes", "title", "allocations")
    ID_FIELD_NUMBER: _ClassVar[int]
    INSTRUCTION_FIELD_NUMBER: _ClassVar[int]
    DEPENDS_ON_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    EQUIPMENT_FIELD_NUMBER: _ClassVar[int]
    SETTINGS_FIELD_NUMBER: _ClassVar[int]
    ACTIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    PASSIVE_MINUTES_FIELD_NUMBER: _ClassVar[int]
    TITLE_FIELD_NUMBER: _ClassVar[int]
    ALLOCATIONS_FIELD_NUMBER: _ClassVar[int]
    id: str
    instruction: str
    depends_on: _containers.RepeatedScalarFieldContainer[str]
    inputs: _containers.RepeatedScalarFieldContainer[str]
    outputs: _containers.RepeatedScalarFieldContainer[str]
    equipment: _containers.RepeatedScalarFieldContainer[str]
    settings: _containers.RepeatedScalarFieldContainer[str]
    active_minutes: int
    passive_minutes: int
    title: str
    allocations: _containers.RepeatedCompositeFieldContainer[RecipeIngredientAllocation]
    def __init__(self, id: _Optional[str] = ..., instruction: _Optional[str] = ..., depends_on: _Optional[_Iterable[str]] = ..., inputs: _Optional[_Iterable[str]] = ..., outputs: _Optional[_Iterable[str]] = ..., equipment: _Optional[_Iterable[str]] = ..., settings: _Optional[_Iterable[str]] = ..., active_minutes: _Optional[int] = ..., passive_minutes: _Optional[int] = ..., title: _Optional[str] = ..., allocations: _Optional[_Iterable[_Union[RecipeIngredientAllocation, _Mapping]]] = ...) -> None: ...

class RecipeIngredientAllocation(_message.Message):
    __slots__ = ("ingredient_id", "amount")
    INGREDIENT_ID_FIELD_NUMBER: _ClassVar[int]
    AMOUNT_FIELD_NUMBER: _ClassVar[int]
    ingredient_id: str
    amount: str
    def __init__(self, ingredient_id: _Optional[str] = ..., amount: _Optional[str] = ...) -> None: ...

class ListRecipesRequest(_message.Message):
    __slots__ = ("workspace_id",)
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    def __init__(self, workspace_id: _Optional[str] = ...) -> None: ...

class ListRecipesResponse(_message.Message):
    __slots__ = ("recipes",)
    RECIPES_FIELD_NUMBER: _ClassVar[int]
    recipes: _containers.RepeatedCompositeFieldContainer[Recipe]
    def __init__(self, recipes: _Optional[_Iterable[_Union[Recipe, _Mapping]]] = ...) -> None: ...

class CreateRecipeRequest(_message.Message):
    __slots__ = ("name", "notes", "source_url", "original_text", "source_type", "workspace_id", "idempotency_key", "methods", "groups", "required_appliances", "allergen_evidence", "canonical_yield", "serving_unit", "ingredients", "meal_slots", "save_draft", "composition")
    class AllergenEvidenceEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    NAME_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TYPE_FIELD_NUMBER: _ClassVar[int]
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    METHODS_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_APPLIANCES_FIELD_NUMBER: _ClassVar[int]
    ALLERGEN_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_YIELD_FIELD_NUMBER: _ClassVar[int]
    SERVING_UNIT_FIELD_NUMBER: _ClassVar[int]
    INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    MEAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    SAVE_DRAFT_FIELD_NUMBER: _ClassVar[int]
    COMPOSITION_FIELD_NUMBER: _ClassVar[int]
    name: str
    notes: str
    source_url: str
    original_text: str
    source_type: str
    workspace_id: str
    idempotency_key: str
    methods: _containers.RepeatedCompositeFieldContainer[RecipeMethod]
    groups: _containers.RepeatedScalarFieldContainer[str]
    required_appliances: _containers.RepeatedScalarFieldContainer[str]
    allergen_evidence: _containers.ScalarMap[str, str]
    canonical_yield: str
    serving_unit: str
    ingredients: _containers.RepeatedCompositeFieldContainer[RecipeIngredient]
    meal_slots: _containers.RepeatedScalarFieldContainer[str]
    save_draft: bool
    composition: MealComposition
    def __init__(self, name: _Optional[str] = ..., notes: _Optional[str] = ..., source_url: _Optional[str] = ..., original_text: _Optional[str] = ..., source_type: _Optional[str] = ..., workspace_id: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., methods: _Optional[_Iterable[_Union[RecipeMethod, _Mapping]]] = ..., groups: _Optional[_Iterable[str]] = ..., required_appliances: _Optional[_Iterable[str]] = ..., allergen_evidence: _Optional[_Mapping[str, str]] = ..., canonical_yield: _Optional[str] = ..., serving_unit: _Optional[str] = ..., ingredients: _Optional[_Iterable[_Union[RecipeIngredient, _Mapping]]] = ..., meal_slots: _Optional[_Iterable[str]] = ..., save_draft: _Optional[bool] = ..., composition: _Optional[_Union[MealComposition, _Mapping]] = ...) -> None: ...

class CreateRecipeResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class GetRecipeRequest(_message.Message):
    __slots__ = ("workspace_id", "id")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ...) -> None: ...

class GetRecipeResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class GetRecipeRevisionRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "revision")
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    REVISION_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    revision: int
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., revision: _Optional[int] = ...) -> None: ...

class GetRecipeRevisionResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...

class UpdateRecipeRequest(_message.Message):
    __slots__ = ("workspace_id", "id", "expected_revision", "name", "notes", "source_url", "original_text", "source_type", "idempotency_key", "methods", "groups", "required_appliances", "allergen_evidence", "canonical_yield", "serving_unit", "ingredients", "meal_slots", "draft_updated_at", "publish_draft")
    class AllergenEvidenceEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    WORKSPACE_ID_FIELD_NUMBER: _ClassVar[int]
    ID_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_REVISION_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    SOURCE_URL_FIELD_NUMBER: _ClassVar[int]
    ORIGINAL_TEXT_FIELD_NUMBER: _ClassVar[int]
    SOURCE_TYPE_FIELD_NUMBER: _ClassVar[int]
    IDEMPOTENCY_KEY_FIELD_NUMBER: _ClassVar[int]
    METHODS_FIELD_NUMBER: _ClassVar[int]
    GROUPS_FIELD_NUMBER: _ClassVar[int]
    REQUIRED_APPLIANCES_FIELD_NUMBER: _ClassVar[int]
    ALLERGEN_EVIDENCE_FIELD_NUMBER: _ClassVar[int]
    CANONICAL_YIELD_FIELD_NUMBER: _ClassVar[int]
    SERVING_UNIT_FIELD_NUMBER: _ClassVar[int]
    INGREDIENTS_FIELD_NUMBER: _ClassVar[int]
    MEAL_SLOTS_FIELD_NUMBER: _ClassVar[int]
    DRAFT_UPDATED_AT_FIELD_NUMBER: _ClassVar[int]
    PUBLISH_DRAFT_FIELD_NUMBER: _ClassVar[int]
    workspace_id: str
    id: str
    expected_revision: int
    name: str
    notes: str
    source_url: str
    original_text: str
    source_type: str
    idempotency_key: str
    methods: _containers.RepeatedCompositeFieldContainer[RecipeMethod]
    groups: _containers.RepeatedScalarFieldContainer[str]
    required_appliances: _containers.RepeatedScalarFieldContainer[str]
    allergen_evidence: _containers.ScalarMap[str, str]
    canonical_yield: str
    serving_unit: str
    ingredients: _containers.RepeatedCompositeFieldContainer[RecipeIngredient]
    meal_slots: MealSlotSelection
    draft_updated_at: _timestamp_pb2.Timestamp
    publish_draft: bool
    def __init__(self, workspace_id: _Optional[str] = ..., id: _Optional[str] = ..., expected_revision: _Optional[int] = ..., name: _Optional[str] = ..., notes: _Optional[str] = ..., source_url: _Optional[str] = ..., original_text: _Optional[str] = ..., source_type: _Optional[str] = ..., idempotency_key: _Optional[str] = ..., methods: _Optional[_Iterable[_Union[RecipeMethod, _Mapping]]] = ..., groups: _Optional[_Iterable[str]] = ..., required_appliances: _Optional[_Iterable[str]] = ..., allergen_evidence: _Optional[_Mapping[str, str]] = ..., canonical_yield: _Optional[str] = ..., serving_unit: _Optional[str] = ..., ingredients: _Optional[_Iterable[_Union[RecipeIngredient, _Mapping]]] = ..., meal_slots: _Optional[_Union[MealSlotSelection, _Mapping]] = ..., draft_updated_at: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping]] = ..., publish_draft: _Optional[bool] = ...) -> None: ...

class MealSlotSelection(_message.Message):
    __slots__ = ("values",)
    VALUES_FIELD_NUMBER: _ClassVar[int]
    values: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, values: _Optional[_Iterable[str]] = ...) -> None: ...

class UpdateRecipeResponse(_message.Message):
    __slots__ = ("recipe",)
    RECIPE_FIELD_NUMBER: _ClassVar[int]
    recipe: Recipe
    def __init__(self, recipe: _Optional[_Union[Recipe, _Mapping]] = ...) -> None: ...
