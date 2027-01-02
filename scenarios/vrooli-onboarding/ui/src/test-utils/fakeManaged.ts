import type { MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import {
  type ManagedActionSchema,
  type ManagedPlanSchema,
  type ManagedRemovalPlanSchema,
  type ManagedRollbackPlanSchema,
  ManagedRuntimeState,
  type ManagedReleaseSourceSchema,
  ManagedService,
  type ManagedVersionSchema,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { FakeCompanionChoice, type FakeCompanionChoiceOptions } from "./fakeCompanionChoice";

export type FakeManagedState = "none" | "installed" | "damaged" | "external" | "unsupported";

export interface FakeManagedOptions extends FakeCompanionChoiceOptions {
  managed?: FakeManagedState;
  /** An earlier checked release is kept for going back. */
  managedPrevious?: boolean;
  /** Managed runtime removal outcome for UI tests. Defaults to removed. */
  managedRemoval?: "removed" | "partial";
  /** Fixed tag reported by the running release, when there is one. */
  managedSuggestedVersion?: string;
  /** Installed release tag for wrong-version fixture cases. */
  managedCurrentVersion?: string;
  /** Fail the first managed review once to exercise retry. */
  managedFailReviewOnce?: string;
  /** Fail every managed review with this message, for example missing signed media. */
  managedReviewError?: string;
}

export const MANAGED_PUBLISHER = `sha256:${"e".repeat(64)}`;

const DIGEST_A = "a".repeat(64);
const DIGEST_B = "b".repeat(64);
const DIGEST_C = "c".repeat(64);
const REVIEW = "d".repeat(64);

/** The optional Windows connection in memory. It keeps no files and runs nothing. */
export class FakeManaged {
  state: FakeManagedState;
  previous = false;
  currentVersion: string;
  currentManifest = DIGEST_A;
  previousVersion = "v1.1.0";
  previousManifest = DIGEST_C;
  readonly reviews: { version: string; repair: boolean; sourceId: string }[] = [];
  readonly confirms: { version: string; repair: boolean; sourceId: string; reviewSha256: string }[] = [];
  readonly rollbackConfirms: { current: string; previous: string; reviewSha256: string }[] = [];
  readonly removalConfirms: { reviewSha256: string; approveIrreversible: boolean }[] = [];
  readonly companion: FakeCompanionChoice;
  private reviewed?: { version: string; repair: boolean; sourceId: string; reviewSha256: string };
  private failedReviewOnce = false;

  constructor(private readonly options: FakeManagedOptions, private readonly computer: () => Computer) {
    this.state = options.managed ?? "none";
    this.currentVersion = options.managedCurrentVersion ?? "v1.2.3";
    this.previous = options.managedPrevious ?? (this.state === "installed" || this.state === "damaged");
    this.companion = new FakeCompanionChoice(options, computer, () => this.state === "installed");
  }

  private version(version: string, manifest: string): MessageInitShape<typeof ManagedVersionSchema> {
    return { version, revision: "0123456789abcdef", manifestSha256: manifest, binaryPath: `C:\\Users\\person\\.vrooli\\bin\\${manifest}\\vrooli.exe`, previousSha256: this.previous ? this.previousManifest : "" };
  }

  private actions(): MessageInitShape<typeof ManagedActionSchema>[] {
    const unavailable = (reason: string) => ["install", "update", "repair", "rollback", "remove"].map((id) => ({ id, available: false, reason }));
    switch (this.state) {
      case "unsupported": return unavailable("The managed connection is for Windows x64. Apps that work offline keep working without it.");
      case "external": return unavailable("This account already has a different installation. The managed connection keeps it separate and does not replace it.");
      case "installed": return [
        { id: "install", available: false, reason: "A managed connection is already installed for this account." },
        { id: "update", available: true, reason: "Review a newer fixed release to update." },
        { id: "repair", available: false, reason: "Only needed when the selected release is missing or damaged." },
        { id: "rollback", available: this.previous, reason: this.previous ? "Go back to the release kept before this one." : "No earlier release is kept on this account." },
        { id: "remove", available: true, reason: "Review removing only this verified managed runtime and its receipt. Your apps' data stays." },
      ];
      case "damaged": return [
        { id: "install", available: false, reason: "This account already has a managed connection. Repair it or go back to the release kept before it." },
        { id: "update", available: false, reason: "Repair the selected release before changing versions." },
        { id: "repair", available: true, reason: "Review the same fixed release to restore the selected copy." },
        { id: "rollback", available: this.previous, reason: this.previous ? "Go back to the release kept before this one." : "No earlier release is kept on this account." },
        { id: "remove", available: false, reason: "Repair the installed release before removing it; its damaged bytes cannot be verified safely." },
      ];
      default: return [
        { id: "install", available: true, reason: "Install the minimal Windows connection from a fixed release." },
        { id: "update", available: false, reason: "Install the managed connection first." },
        { id: "repair", available: false, reason: "Only needed when an installed release is missing or damaged." },
        { id: "rollback", available: false, reason: "No earlier release is kept on this account." },
        { id: "remove", available: false, reason: "Install the managed connection first." },
      ];
    }
  }

  private removalPlan(): MessageInitShape<typeof ManagedRemovalPlanSchema> {
    return {
      version: this.currentVersion, revision: "0123456789abcdef", manifestSha256: this.currentManifest,
      previousSha256: this.previous ? this.previousManifest : "",
      binaryPath: `C:\\Users\\person\\.vrooli\\bin\\${this.currentManifest}\\vrooli.exe`,
      installDir: `C:\\Users\\person\\.vrooli\\bin\\${this.currentManifest}`,
      previousDir: this.previous ? `C:\\Users\\person\\.vrooli\\bin\\${this.previousManifest}` : "",
      receiptPath: "C:\\Users\\person\\.vrooli\\release-receipt.json",
      removedBytes: 20_000_000n, retainedBytes: 4096n,
      goes: [{ label: `Managed runtime ${this.currentVersion}`, detail: `C:\\Users\\person\\.vrooli\\bin\\${this.currentManifest}`, bytes: 20_000_000n }],
      retained: [{ label: "Your work and keys", detail: "C:\\Users\\person\\.vrooli\\data", bytes: 4096n }],
      reviewSha256: REVIEW,
    };
  }

  private plan(version: string, repair: boolean): MessageInitShape<typeof ManagedPlanSchema> {
    return {
      targetOs: "windows", targetArch: "amd64", profile: "minimal", version, revision: "0123456789abcdef",
      manifestSha256: DIGEST_A, previousSha256: this.state === "installed" && !repair ? this.currentManifest : repair ? DIGEST_A : "",
      acquiredBytes: 8_000_000n, downloadBytes: 14_000_000n, localBytes: 0n, retainedBytes: 22_000_000n, reuseBytes: 0n, repair,
      volumes: [{ id: "C:", uses: ["the managed runtime"], drive: "C:", freeBytes: 64_000_000_000n, peakBytes: 25_000_000n, reserveBytes: 52_428_800n }],
      reviewSha256: REVIEW,
    };
  }

  private checkVersion(version: string): void {
    if (!/^v\d+\.\d+\.\d+$/.test(version)) throw new ConnectError("Choose a fixed release tag such as v1.2.3.", Code.InvalidArgument);
  }

  routes = (router: ConnectRouter): void => {
    const sources: MessageInitShape<typeof ManagedReleaseSourceSchema>[] = [
      { id: "signed", name: "Signed Vrooli release", detail: `Downloads the signed files for this exact release, proven by publisher ${MANAGED_PUBLISHER}.` },
      { id: "media", name: "Files already on this computer", detail: "Uses signed release files already on this computer." },
    ];
    router.service(ManagedService, {
      getManagedRuntime: () => {
        const state = this.state === "none" ? ManagedRuntimeState.NONE
          : this.state === "installed" ? ManagedRuntimeState.INSTALLED
            : this.state === "damaged" ? ManagedRuntimeState.DAMAGED
              : this.state === "external" ? ManagedRuntimeState.EXTERNAL : ManagedRuntimeState.UNSUPPORTED;
        return {
          computer: this.computer(), state, supported: this.state !== "unsupported", targetOs: this.state === "unsupported" ? "linux" : "windows", targetArch: "amd64",
          current: this.state === "none" || this.state === "external" ? undefined : this.version(this.currentVersion, this.currentManifest),
          previous: this.previous && this.state !== "none" && this.state !== "external" && this.state !== "unsupported" ? this.version(this.previousVersion, this.previousManifest) : undefined,
          detail: this.state === "external" ? "This account already has a different installation. The managed connection keeps it separate and does not replace it."
            : this.state === "unsupported" ? "The managed connection is for Windows x64. Apps that work offline keep working without it."
              : this.state === "damaged" ? "The installed release is missing or damaged. Repair it or go back to the release kept before it."
                : "The managed connection is optional and small. It fixes the minimal setup. Apps that work offline keep working without it.",
          actions: this.actions(), sources, defaultSourceId: "signed", rollbackAvailable: this.previous && (this.state === "installed" || this.state === "damaged"),
          suggestedVersion: this.options.managedSuggestedVersion ?? "",
        };
      },
      reviewManagedRuntime: ({ version, repair, sourceId }) => {
        if (this.options.managedFailReviewOnce && !this.failedReviewOnce) {
          this.failedReviewOnce = true;
          throw new ConnectError(this.options.managedFailReviewOnce, Code.Unavailable);
        }
        this.checkVersion(version);
        const chosen = sourceId || "signed";
        if (chosen !== "signed" && chosen !== "media") throw new ConnectError("Choose a release location from the available list.", Code.InvalidArgument);
        if (this.options.managedReviewError) throw new ConnectError(this.options.managedReviewError, Code.FailedPrecondition);
        this.reviews.push({ version, repair, sourceId: chosen });
        this.reviewed = { version, repair, sourceId: chosen, reviewSha256: REVIEW };
        return { computer: this.computer(), plan: this.plan(version, repair), sourceId: chosen };
      },
      confirmManagedRuntime: ({ version, repair, sourceId, reviewSha256 }) => {
        this.checkVersion(version);
        const chosen = sourceId || "signed";
        if (reviewSha256 !== REVIEW || !this.reviewed || this.reviewed.version !== version || this.reviewed.repair !== repair || this.reviewed.sourceId !== chosen) {
          throw new ConnectError("The reviewed release changed. Review it again.", Code.FailedPrecondition);
        }
        this.confirms.push({ version, repair, sourceId: chosen, reviewSha256 });
        this.state = "installed";
        this.currentVersion = version;
        this.currentManifest = DIGEST_A;
        return { computer: this.computer(), plan: this.plan(version, repair), installed: this.version(version, DIGEST_A), state: ManagedRuntimeState.INSTALLED };
      },
      reviewManagedRollback: () => {
        if (!this.previous) throw new ConnectError("There is no kept earlier release to go back to.", Code.FailedPrecondition);
        const plan: MessageInitShape<typeof ManagedRollbackPlanSchema> = {
          currentVersion: this.currentVersion, currentManifestSha256: this.currentManifest,
          previousVersion: this.previousVersion, previousManifestSha256: this.previousManifest, reviewSha256: DIGEST_B,
        };
        return { computer: this.computer(), plan };
      },
      reviewManagedRemoval: () => {
        if (this.state !== "installed") throw new ConnectError("There is no verified managed runtime to remove.", Code.FailedPrecondition);
        return { computer: this.computer(), plan: this.removalPlan() };
      },
      confirmManagedRemoval: ({ reviewSha256, approveIrreversible }) => {
        if (this.state !== "installed") throw new ConnectError("There is no verified managed runtime to remove.", Code.FailedPrecondition);
        if (!approveIrreversible) throw new ConnectError("Separate explicit approval of irreversible removal is required.", Code.InvalidArgument);
        if (reviewSha256 !== REVIEW) throw new ConnectError("The managed runtime changed. Review the removal again.", Code.FailedPrecondition);
        this.removalConfirms.push({ reviewSha256, approveIrreversible });
        const partial = this.options.managedRemoval === "partial";
        if (!partial) this.state = "none";
        return {
          computer: this.computer(), plan: this.removalPlan(), complete: !partial, retryable: partial,
          message: partial ? "Removal stopped partway. Close programs using it and retry the same review."
            : "Removed the verified managed runtime and kept your apps' data.",
          removed: [{ label: `Managed runtime ${this.currentVersion}`, detail: `C:\\Users\\person\\.vrooli\\bin\\${this.currentManifest}`, bytes: 20_000_000n }],
          remaining: partial ? [{ label: "Retained earlier runtime", detail: `C:\\Users\\person\\.vrooli\\bin\\${this.previousManifest}` }] : [],
          retained: [{ label: "Your work and keys", detail: "C:\\Users\\person\\.vrooli\\data", bytes: 4096n }],
        };
      },
      confirmManagedRollback: ({ currentManifestSha256, previousManifestSha256, reviewSha256 }) => {
        if (!this.previous || currentManifestSha256 !== this.currentManifest || previousManifestSha256 !== this.previousManifest || reviewSha256 !== DIGEST_B) {
          throw new ConnectError("The reviewed release or its recovery copy changed. Review it again.", Code.FailedPrecondition);
        }
        this.rollbackConfirms.push({ current: currentManifestSha256, previous: previousManifestSha256, reviewSha256 });
        this.currentVersion = this.previousVersion;
        this.currentManifest = this.previousManifest;
        this.previous = false;
        return { computer: this.computer(), installed: this.version(this.currentVersion, this.currentManifest), state: ManagedRuntimeState.INSTALLED };
      },
      getCompanionChoice: ({ target }) => this.companion.get(target),
      reviewCompanionChoice: ({ target, available }) => this.companion.review(target, available),
      confirmCompanionChoice: ({ target, available, reviewSha256 }) => this.companion.confirm(target, available, reviewSha256),
    });
  };
}
