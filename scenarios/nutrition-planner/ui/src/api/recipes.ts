import { createClient } from "@connectrpc/connect";
import type { MessageInitShape } from "@bufbuild/protobuf";
import { RecipeService, type MealCompositionSchema, type Recipe } from "@vrooli/proto-types/nutrition-planner/v1/recipe/recipe_pb";
import { transport } from "./client";

const client = createClient(RecipeService, transport);

export async function listRecipes(workspaceId: string): Promise<Recipe[]> {
  const response = await client.listRecipes({ workspaceId });
  return response.recipes;
}

export async function getRecipe(workspaceId: string, id: string): Promise<Recipe> {
  const response = await client.getRecipe({ workspaceId, id });
  if (!response.recipe) throw new Error("The API returned no recipe.");
  return response.recipe;
}

export async function getRecipeRevision(workspaceId: string, id: string, revision: bigint): Promise<Recipe> {
  const response = await client.getRecipeRevision({ workspaceId, id, revision });
  if (!response.recipe) throw new Error("The API returned no recipe revision.");
  return response.recipe;
}

export async function createRecipe(input: { workspaceId: string; name: string; notes?: string; originalText?: string; sourceUrl?: string; sourceType?: string; canonicalYield?: string; ingredients?: Recipe["ingredients"]; methods?: Recipe["methods"]; mealSlots?: string[]; idempotencyKey?: string; saveDraft?: boolean; composition?: MessageInitShape<typeof MealCompositionSchema> }): Promise<Recipe> {
  const response = await client.createRecipe({
    name: input.name,
    notes: input.notes ?? "",
    originalText: input.originalText ?? "",
    sourceUrl: input.sourceUrl ?? "",
    sourceType: input.sourceType ?? "manual",
    workspaceId: input.workspaceId,
    canonicalYield: input.canonicalYield ?? "",
    ingredients: input.ingredients ?? [],
    methods: input.methods ?? [],
    saveDraft: input.saveDraft ?? false,
    ...(input.mealSlots && { mealSlots: input.mealSlots }),
    ...(input.composition && { composition: input.composition }),
    idempotencyKey: input.idempotencyKey ?? crypto.randomUUID(),
  });
  if (!response.recipe) throw new Error("The API returned no saved meal.");
  return response.recipe;
}

export async function updateRecipe(input: { workspaceId: string; id: string; expectedRevision: bigint; name: string; notes?: string; originalText?: string; sourceUrl?: string; sourceType?: string; methods?: Recipe["methods"]; groups?: string[]; mealSlots?: string[]; requiredAppliances?: string[]; allergenEvidence?: Record<string, string>; canonicalYield?: string; servingUnit?: string; ingredients?: Recipe["ingredients"]; draftUpdatedAt?: Recipe["updatedAt"]; publishDraft?: boolean; idempotencyKey?: string }): Promise<Recipe> {
  const response = await client.updateRecipe({
    workspaceId: input.workspaceId,
    id: input.id,
    expectedRevision: input.expectedRevision,
    name: input.name,
    notes: input.notes ?? "",
    originalText: input.originalText ?? "",
    sourceUrl: input.sourceUrl ?? "",
    sourceType: input.sourceType ?? "manual",
    methods: input.methods ?? [],
    groups: input.groups ?? [],
    ...(input.mealSlots && { mealSlots: { values: input.mealSlots } }),
    requiredAppliances: input.requiredAppliances ?? [],
    allergenEvidence: input.allergenEvidence ?? {},
    canonicalYield: input.canonicalYield ?? "",
    servingUnit: input.servingUnit ?? "",
    ingredients: input.ingredients ?? [],
    draftUpdatedAt: input.draftUpdatedAt,
    publishDraft: input.publishDraft ?? false,
    idempotencyKey: input.idempotencyKey ?? crypto.randomUUID(),
  });
  if (!response.recipe) throw new Error("The API returned no updated meal.");
  return response.recipe;
}

export async function setRecipeFavorite(workspaceId: string, id: string, favorite: boolean): Promise<boolean> {
  const response = await client.setRecipeFavorite({ workspaceId, id, favorite });
  return response.favorite;
}

export async function setRecipeArchived(workspaceId: string, recipe: Recipe, archived: boolean): Promise<Recipe> {
  const response = await client.setRecipeArchived({
    workspaceId, id: recipe.id, expectedRevision: recipe.revision, archived,
    draftUpdatedAt: recipe.revision === 0n ? recipe.updatedAt : undefined,
  });
  if (!response.recipe) throw new Error("The API returned no updated meal.");
  return response.recipe;
}

export async function forkRecipeDraft(input: { workspaceId: string; sourceId: string; sourceRevision: bigint; name: string; idempotencyKey: string }): Promise<Recipe> {
  const response = await client.forkRecipeDraft(input);
  if (!response.recipe) throw new Error("The API returned no adapted draft.");
  return response.recipe;
}

type StarterRecipeInput = { workspaceId: string; sourceKey: string; sourceRevision: bigint };

export async function getStarterRecipe(input: StarterRecipeInput): Promise<Recipe> {
  const result = await client.getStarterRecipe(input);
  if (!result.recipe?.curatedSource) throw new Error("The starter recipe is unavailable.");
  return result.recipe;
}

export async function saveStarterRecipe(input: StarterRecipeInput): Promise<Recipe> {
  const result = await client.saveStarterRecipe(input);
  if (!result.recipe?.curatedSource) throw new Error("The starter recipe was not returned.");
  return result.recipe;
}
