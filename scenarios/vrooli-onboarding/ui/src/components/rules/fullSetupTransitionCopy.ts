import {
  FullSetupRecoveryState,
  type FullSetupRecoveryStatus,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../../i18n";

export interface RecoveryDecision {
  pending: boolean;
  problem: boolean;
  interrupted: boolean;
  showRecovery: boolean;
  rollbackAvailable: boolean;
  titleKey: string;
  notice: string;
  tone?: "bad";
}

function pendingOperationKey(operation: string): "upgrade" | "rollback" | "other" {
  if (operation === "full_setup_upgrade") return "upgrade";
  if (operation === "full_setup_rollback") return "rollback";
  return "other";
}

function problemKey(problem: string): "recordUnreadable" | "historyUnreadable" | "retainedUnavailable" | "retainedUnreadable" | "fallback" {
  switch (problem) {
    case "transition-record-unreadable": return "recordUnreadable";
    case "transition-history-unreadable": return "historyUnreadable";
    case "retained-generation-unavailable": return "retainedUnavailable";
    case "retained-generation-unreadable": return "retainedUnreadable";
    default: return "fallback";
  }
}

/** Decide recovery, retained and problem actions only from the typed status from GetFullSetup. */
export function recoveryDecision(recovery: FullSetupRecoveryStatus | undefined, readyCopy: boolean): RecoveryDecision {
  const state = recovery?.state ?? FullSetupRecoveryState.UNSPECIFIED;
  const problem = state === FullSetupRecoveryState.PROBLEM;
  const pending = !problem && (state === FullSetupRecoveryState.PENDING || Boolean(recovery?.pending));
  const hasRetained = !problem && Boolean(recovery?.rollbackAvailable);
  const rollbackAvailable = hasRetained && (pending || (state === FullSetupRecoveryState.RETAINED && readyCopy));
  const notice = problem
    ? t(`fullSetup.problem.${problemKey(recovery?.problem || "")}`)
    : pending
      ? hasRetained
        ? t(`fullSetup.pendingRecovery.${pendingOperationKey(recovery?.pendingOperation || "")}`)
        : t("fullSetup.pendingRecovery.unavailable")
      : "";
  return {
    pending,
    problem,
    interrupted: problem || pending || Boolean(recovery?.pending),
    showRecovery: pending || problem || rollbackAvailable,
    rollbackAvailable,
    titleKey: pending ? "fullSetup.recoveryTitle" : problem ? "fullSetup.recoveryProblemTitle" : "fullSetup.change",
    notice,
    tone: problem || (pending && !hasRetained) ? "bad" : undefined,
  };
}
