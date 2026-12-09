import starterArtwork from "./starterArtwork";
import thirdPartyArtwork from "./thirdPartyArtwork";

type Rendition = { src: string; contentHash: string; width?: number; height?: number };
type RecipeCompatibility = { recipeId: string } | { starterRecipeKey: string };
export type Appearance = "light" | "evening";

export type MealMediaRecord = Rendition & {
  id: string;
  kind?: "editorial" | "scene";
  thumbnail?: Rendition;
  source: {
    kind: "licensed" | "owned";
    reference: string;
    rights: string;
    generated?: boolean;
    inspiration?: boolean;
    attribution?: { creator: string; licenseLabel: string; licenseUrl: string; sourceUrl: string };
  };
  approval: { status: "approved" | "pending" | "rejected"; reviewer: string; reviewedAt: string };
  compatibility: RecipeCompatibility & { recipeRevision: number; additionalRecipeRevisions?: readonly number[]; appearance: Appearance | "any" };
  crop: { focalPoint: { x: number; y: number }; bounds: { x: number; y: number; width: number; height: number } };
};

export const mealMediaInventory: readonly MealMediaRecord[] = [...starterArtwork, ...thirdPartyArtwork];

function matchesRecipe(compatibility: RecipeCompatibility, recipeId: string) {
  if ("recipeId" in compatibility) return compatibility.recipeId === recipeId;
  // Starter recipes use the workspace UUID or one of the two built-in workspace IDs.
  const key = /^nooch-starter-(?:nooch-demo|nooch-daily|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})-([a-z0-9-]+)$/.exec(recipeId)?.[1];
  return key === compatibility.starterRecipeKey;
}

function validRendition(record: Partial<Rendition>) {
  return typeof record.src === "string" && typeof record.contentHash === "string" && /^sha256:[a-f0-9]{64}$/i.test(record.contentHash) && /^\/assets\/meal-media\/[a-z0-9][a-z0-9.-]*\.webp$/.test(record.src) && !record.src.includes("..");
}

function hasText(value: string | undefined) {
  return typeof value === "string" && value.trim().length > 0;
}

function validCrop(crop: Partial<MealMediaRecord["crop"]> | undefined) {
  const focal = crop?.focalPoint;
  const bounds = crop?.bounds;
  if (!focal || !bounds) return false;
  return [focal.x, focal.y, bounds.x, bounds.y, bounds.width, bounds.height].every(Number.isFinite) &&
    focal.x >= 0 && focal.x <= 1 && focal.y >= 0 && focal.y <= 1 &&
    bounds.x >= 0 && bounds.y >= 0 && bounds.width > 0 && bounds.height > 0 &&
    bounds.x + bounds.width <= 1 && bounds.y + bounds.height <= 1;
}

function complete(record: Partial<MealMediaRecord>, recipeId: string, recipeRevision: number, appearance: Appearance) {
  const { source, approval, compatibility, crop } = record;
  return Boolean(
    hasText(record.id) && validRendition(record) && (!record.thumbnail || validRendition(record.thumbnail)) &&
    source && ["licensed", "owned"].includes(source.kind) && hasText(source.reference) && hasText(source.rights) &&
    approval?.status === "approved" && hasText(approval.reviewer) && Number.isFinite(Date.parse(approval.reviewedAt)) &&
    compatibility && matchesRecipe(compatibility, recipeId) &&
    (compatibility.recipeRevision === recipeRevision || compatibility.additionalRecipeRevisions?.includes(recipeRevision)) &&
    (compatibility.appearance === appearance || compatibility.appearance === "any") && validCrop(crop),
  );
}

export function selectMealMedia(records: readonly MealMediaRecord[], recipeId: string, recipeRevision: number, appearance: Appearance, preferScene = false) {
  return records
    .filter((record) => (preferScene || record.kind !== "scene") && complete(record, recipeId, recipeRevision, appearance))
    .sort((a, b) => Number(b.kind === "scene") - Number(a.kind === "scene")
      || Number(b.compatibility.appearance === appearance) - Number(a.compatibility.appearance === appearance)
      || a.id.localeCompare(b.id))[0];
}
