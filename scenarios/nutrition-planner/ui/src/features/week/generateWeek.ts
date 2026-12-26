import { Code, ConnectError } from "@connectrpc/connect";
import { generatePlan, type CheckoutBudget, type PlanDraft } from "../../api/planning";
import { getProfile } from "../../api/profile";
import { firstWeekSlots, mealSlotsFromOnboardingDraft } from "../onboarding/mealSlotDraft";

export async function generateWeek(workspaceId: string, dates: string[], base?: PlanDraft, budget?: CheckoutBudget | null, intent: "fill" | "replan" = "replan") {
  let configured: string[] = [];
  try {
    configured = mealSlotsFromOnboardingDraft((await getProfile(workspaceId))?.draftJson);
  } catch (err) {
    if (!(err instanceof ConnectError) || err.code !== Code.NotFound) throw err;
  }

  const saved = base?.occurrences ?? [];
  const mealSlots = dates.flatMap(date => {
    const existing = saved.filter(item => item.date === date).map(item => ({
      date, slotName: item.slotName ?? "dinner", mode: item.mode ?? "flexible", quantity: item.quantity ?? "1",
      lockedRecipeId: item.locked || intent === "fill" ? item.recipeId : "",
    }));
    if (!existing.length) return firstWeekSlots([date], configured);
    const missing = configured.filter(name => !existing.some(slot => slot.slotName === name));
    return missing.length ? [...existing, ...firstWeekSlots([date], missing)] : existing;
  });
  const requiredCheckoutBudget = budget ? { amount: budget.amount, currency: budget.currency } : undefined;
  const proposal = await generatePlan({ workspaceId, dates, mealSlots, requiredCheckoutBudget });
  if (intent !== "fill" || !base) return proposal;
  if (proposal.currentRevision !== base.currentRevision) throw new ConnectError("Plan changed", Code.Aborted);

  // Applying a proposal replaces whole dates. Keep the exact saved revision, portions,
  // leftover links and original lock state, even when a requested slot was unresolved.
  const occupied = (item: { date: string; slotName?: string }) => saved.some(previous =>
    previous.date === item.date && (previous.slotName ?? "dinner") === (item.slotName ?? "dinner"));
  return { ...proposal, occurrences: [...saved, ...proposal.occurrences.filter(item => !occupied(item))] };
}
