import { exploreRecipes, applyPlan, generatePlan, getPlan } from "../../api/planning";
import { saveStarterRecipe } from "../../api/recipes";
import { nextSevenDates } from "../../lib/dates";

export async function buildFirstWeek(workspaceId: string, slots: readonly string[]) {
  const dates = nextSevenDates();
  const range = { workspaceId, fromDate: dates[0], toDate: dates[6] };
  const existing = await getPlan(range);
  if (existing.hasPlan) return { created: false as const, reason: "existing" as const };

  const mealSlots = dates.flatMap((date) => slots.map((slotName) => ({ date, slotName, mode: "flexible", quantity: "1" })));
  let draft = await generatePlan({ workspaceId, dates: [...dates], mealSlots });
  if (draft.unresolved.length) {
    // The planner generates from the private collection. On first setup, eligible
    // curated starters are a safe way to fill gaps without silently relaxing the
    // user's food rules; they retain their source attribution when saved.
    const unresolved = [...new Map(draft.unresolved.map((slot) => [`${slot.date}\u0000${slot.slotName ?? ""}`, slot])).values()];
    const candidates = await Promise.all(unresolved.map((slot) => exploreRecipes(workspaceId, slot.date, slot.slotName)));
    const starterByKey = new Map<string, { key: string; revision: bigint }>();
    for (const candidateSet of candidates) {
      for (const candidate of candidateSet.starterCandidates) {
        const source = candidate.curatedSource;
        if (source?.key && source.revision > 0n) starterByKey.set(source.key, { key: source.key, revision: source.revision });
      }
    }
    await Promise.all([...starterByKey.values()].map((source) => saveStarterRecipe({
      workspaceId, sourceKey: source.key, sourceRevision: source.revision,
    })));
    draft = await generatePlan({ workspaceId, dates: [...dates], mealSlots });
  }
  if (draft.unresolved.length || draft.occurrences.length !== mealSlots.length ||
    draft.occurrences.some((occurrence) => !occurrence.recipeId || !occurrence.recipeRevision)) {
    return { created: false as const, reason: "incomplete" as const, draft };
  }
  await applyPlan({ workspaceId, expectedRevision: draft.currentRevision, draft });
  return { created: true as const, dates, count: draft.occurrences.length };
}
