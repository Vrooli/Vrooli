import { DrillStatus, type RecoveryDrill } from "../../api/drills";
import type { Plan } from "../../api/plans";

/** The newest drill of one unit. The API lists drills newest first. */
export function latestDrill(drills: readonly RecoveryDrill[], planId: string, targetId: string, destinationId: string) {
  return drills.find((drill) => drill.planId === planId && drill.targetId === targetId && drill.destinationId === destinationId);
}

/**
 * The copies of enabled plans whose newest drill ended without a result. Each
 * one's `error` says why. That is no statement about the copy itself.
 */
export function copiesNotTested(plans: readonly Plan[], drills: readonly RecoveryDrill[]): RecoveryDrill[] {
  return plans.filter((plan) => plan.enabled).flatMap((plan) => plan.targetIds.flatMap((targetId) => plan.destinationIds.flatMap((destinationId) => {
    const latest = latestDrill(drills, plan.id, targetId, destinationId);
    return latest && latest.status === DrillStatus.NOT_TESTED && !latest.retiredAt ? [latest] : [];
  })));
}
