import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  type CompanionBlocker,
  CompanionBlockerSchema,
  type CompanionChoicePlan,
  CompanionChoicePlanSchema,
  type CompanionChoiceStatus,
  CompanionChoiceStatusSchema,
  CompanionChoiceState as ChoiceState,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

export type FakeCompanionState = "off" | "available" | "blocked" | "unsupported";

export interface FakeCompanionBlocker {
  code: string;
  detail: string;
  setupPath: string;
  retryable?: boolean;
}

export interface FakeCompanionChoiceOptions {
  companionChoice?: FakeCompanionState;
  companionSelected?: boolean;
  companionCanEnable?: boolean;
  companionCanDisable?: boolean;
  companionVerified?: boolean;
  companionVersion?: string;
  companionReleaseVersion?: string;
  companionServiceInstalled?: boolean;
  companionServiceRunning?: boolean;
  companionManagedConnection?: boolean;
  companionBlockers?: FakeCompanionBlocker[];
  companionReviewError?: string;
  companionReviewErrorCode?: Code;
  companionConfirmError?: string;
  companionConfirmErrorCode?: Code;
  companionGrantAccess?: boolean;
  companionPlanSummary?: string;
  companionPlanAction?: "enable" | "disable" | "no_change" | "blocked";
}

export const COMPANION_SHA = "9".repeat(64);
const REVIEW_ENABLE = "e".repeat(64);
const REVIEW_DISABLE = "f".repeat(64);
const REVIEW_OTHER = "c".repeat(64);

const enumOf = (state: FakeCompanionState): ChoiceState => {
  switch (state) {
    case "available": return ChoiceState.AVAILABLE;
    case "blocked": return ChoiceState.BLOCKED;
    case "unsupported": return ChoiceState.UNSUPPORTED;
    default: return ChoiceState.OFF;
  }
};

const defaultSummary = (action: string, available: boolean): string => {
  if (action === "enable") return "Turns on desktop availability for this computer. The existing agent service is restarted, and local owner approval is still needed.";
  if (action === "disable") return "Turns off desktop availability for this computer. Existing permissions and open sessions are not changed by this choice.";
  if (action === "blocked") return "This computer cannot be turned on for desktop sharing yet.";
  return available ? "Desktop availability is already on for this computer." : "Desktop availability is already off for this computer.";
};

/** In-memory typed adapter for the optional desktop availability API. It runs nothing. */
export class FakeCompanionChoice {
  state: FakeCompanionState;
  selected: boolean;
  readonly reads: string[] = [];
  readonly reviews: { available: boolean }[] = [];
  readonly confirms: { available: boolean; reviewSha256: string }[] = [];
  private reviewed?: { available: boolean; reviewSha256: string; plan: CompanionChoicePlan };

  constructor(
    private readonly options: FakeCompanionChoiceOptions,
    private readonly computer: () => Computer,
    private readonly managedConnection: () => boolean = () => false,
  ) {
    this.state = options.companionChoice ?? (managedConnection() ? "blocked" : "off");
    this.selected = options.companionSelected ?? (this.state === "available");
  }

  private blockers(): FakeCompanionBlocker[] {
    if (this.options.companionBlockers) return this.options.companionBlockers;
    if (this.state === "unsupported") {
      return [{ code: "unsupported_platform", detail: "This Onboarding switch is only for Windows x64.", setupPath: "On GNOME or KDE Wayland, run Vrooli setup with Device Control in your desktop login." }];
    }
    if (this.state === "blocked") {
      if (this.managedConnection()) {
        return [{
          code: "managed_connection_look_only",
          detail: "The small look-only Windows connection cannot be turned on for desktop sharing.",
          setupPath: "Use the full local Windows installation with the desktop companion option.",
        }];
      }
      return [{
        code: "companion_not_verified",
        detail: "The matching signed release with the desktop companion is not verified here.",
        setupPath: "Review the matching signed release first.",
      }];
    }
    return [];
  }

  private blockerMessages(): CompanionBlocker[] {
    return this.blockers().map((blocker) => create(CompanionBlockerSchema, {
      code: blocker.code,
      detail: blocker.detail,
      setupPath: blocker.setupPath,
      retryable: blocker.retryable ?? false,
    }));
  }

  private status(): CompanionChoiceStatus {
    const verified = this.options.companionVerified ?? (this.state !== "unsupported");
    const canEnable = this.options.companionCanEnable ?? (this.state !== "unsupported" && this.state !== "blocked" && !this.selected);
    const canDisable = this.options.companionCanDisable ?? (this.selected && this.state !== "unsupported");
    return create(CompanionChoiceStatusSchema, {
      supported: this.state !== "unsupported",
      state: enumOf(this.state),
      selected: this.selected,
      policyRevision: this.selected ? "policy-rev-1" : "",
      companionVerified: verified,
      companionVersion: verified ? this.options.companionVersion ?? "v1.2.3" : "",
      companionSha256: verified ? COMPANION_SHA : "",
      releaseVersion: verified ? this.options.companionReleaseVersion ?? "v1.2.3" : "",
      agentServiceInstalled: this.options.companionServiceInstalled ?? true,
      agentServiceRunning: this.options.companionServiceRunning ?? true,
      agentServiceOptedIn: this.selected,
      agentServiceName: "Bridge agent",
      managedConnection: this.options.companionManagedConnection ?? this.managedConnection(),
      blockers: this.blockerMessages(),
      canEnable,
      canDisable,
      requiresLocalOwnerPrompt: this.state === "available" || this.selected,
      grantsAccess: false,
      detail: this.state === "unsupported" ? "This Onboarding switch is only for Windows x64."
        : this.state === "blocked" ? "This computer cannot be turned on for desktop sharing yet."
          : this.state === "available" ? "This computer is available for desktop sharing."
            : "Desktop availability is off for this computer.",
    });
  }

  private local(target: string): void {
    if (target !== "" && target !== "local") throw new ConnectError("Desktop availability is only for the local computer.", Code.FailedPrecondition);
  }

  get(target: string): { computer: Computer; status: CompanionChoiceStatus } {
    this.local(target);
    this.reads.push(target);
    return { computer: this.computer(), status: this.status() };
  }

  review(target: string, available: boolean): { computer: Computer; plan: CompanionChoicePlan } {
    this.local(target);
    this.reviews.push({ available });
    if (this.options.companionReviewError) throw new ConnectError(this.options.companionReviewError, this.options.companionReviewErrorCode ?? Code.FailedPrecondition);
    const current = this.status();
    const action = this.options.companionPlanAction ?? (!available
      ? (this.selected ? "disable" : "no_change")
      : (current.canEnable && current.supported && current.companionVerified ? "enable" : "blocked"));
    const nextState: FakeCompanionState = action === "enable" ? "available"
      : action === "disable" ? "off"
        : action === "blocked" ? "blocked"
          : this.selected ? "available" : "off";
    const reviewSha256 = action === "enable" ? REVIEW_ENABLE
      : action === "disable" ? REVIEW_DISABLE
        : REVIEW_OTHER;
    const plan = create(CompanionChoicePlanSchema, {
      available,
      action,
      summary: this.options.companionPlanSummary ?? defaultSummary(action, available),
      state: enumOf(nextState),
      blockers: action === "blocked" ? this.blockerMessages() : [],
      reviewSha256,
      restartsAgentService: action === "enable" || action === "disable",
      requiresLocalOwnerPrompt: action === "enable",
      grantsAccess: this.options.companionGrantAccess ?? false,
      companionVerified: current.companionVerified,
      companionSha256: current.companionSha256,
      companionVersion: current.companionVersion,
      policyRevision: this.selected ? "policy-rev-1" : "",
    });
    this.reviewed = { available, reviewSha256, plan };
    return { computer: this.computer(), plan };
  }

  confirm(target: string, available: boolean, reviewSha256: string): { computer: Computer; plan: CompanionChoicePlan; status: CompanionChoiceStatus; changed: boolean } {
    this.local(target);
    this.confirms.push({ available, reviewSha256 });
    if (this.options.companionConfirmError) throw new ConnectError(this.options.companionConfirmError, this.options.companionConfirmErrorCode ?? Code.FailedPrecondition);
    const reviewed = this.reviewed;
    if (!reviewed || reviewed.available !== available || reviewed.reviewSha256 !== reviewSha256) {
      throw new ConnectError("The reviewed choice changed. Review it again.", Code.FailedPrecondition);
    }
    if (reviewed.plan.action !== "enable" && reviewed.plan.action !== "disable") {
      throw new ConnectError("This choice cannot be confirmed as reviewed.", Code.FailedPrecondition);
    }
    if (reviewed.plan.action === "enable") {
      this.selected = true;
      this.state = "available";
    } else {
      this.selected = false;
      this.state = "off";
    }
    const next = this.status();
    const plan = { ...reviewed.plan, state: next.state, policyRevision: next.policyRevision };
    this.reviewed = undefined;
    return { computer: this.computer(), plan, status: next, changed: true };
  }
}
