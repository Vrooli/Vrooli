import type { MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import {
  type FullSetupApprovalBoundarySchema,
  type FullSetupBlockerSchema,
  type FullSetupCheckSchema,
  type FullSetupOutcomeSchema,
  type FullSetupPlanSchema,
  type FullSetupReadinessSchema,
  type FullSetupReleaseSchema,
  type FullSetupReleaseSourceSchema,
  type FullSetupSelectionSchema,
  FullSetupRecoveryState,
  type FullSetupRecoveryStatusSchema,
  FullSetupService,
  type FullSetupTargetSchema,
  type FullSetupTransitionOutcomeSchema,
  type FullSetupTransitionPlanSchema,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

export type FakeFullSetupState = "absent" | "partial" | "damaged" | "installed" | "setup-failed" | "ready" | "conflict" | "managed-minimal" | "unsupported";

export interface FakeFullSetupOptions {
  fullSetup?: FakeFullSetupState;
  /** The fixed release the installation knows about. Empty means a person must enter one. */
  fullSetupSuggestedVersion?: string;
  /** Required tools are missing: files verified, setup not ready. */
  fullSetupMissingDeps?: boolean;
  /** Which required tool is missing when fullSetupMissingDeps is set. */
  fullSetupMissingTool?: string;
  /** Exact pin per tool. An empty string or missing entry means no exact pin. */
  fullSetupDependencyVersions?: Record<string, string>;
  /** Files-only install: all tools are present but setup was not run. */
  fullSetupFilesOnly?: boolean;
  /** The first setup command after committed files fails. */
  fullSetupSetupFailure?: boolean;
  fullSetupSetupExitCode?: number;
  /** Review is blocked because the selected Go is older than this release requires. */
  fullSetupToolchainTooOld?: boolean;
  /** Fail the first review once to exercise retry. */
  fullSetupFailReviewOnce?: string;
  /** Fail the first confirm once to exercise retry after a changed review. */
  fullSetupFailConfirmOnce?: string;
  /** Something is in the way, so the plan is blocked and cannot be confirmed. */
  fullSetupBlockedPlan?: boolean;
  /** The same reviewed plan was interrupted and is being recovered. */
  fullSetupRecovering?: boolean;
  /** Allow more than one server-configured source. */
  fullSetupTwoSources?: boolean;
  /** Readiness cannot record every installed path for later removal. */
  fullSetupRemovalIncomplete?: boolean;
  /** The earlier copy kept for going back. Empty means no earlier copy is kept. */
  fullSetupRetainedVersion?: string;
  /** The same reviewed rollback was interrupted and is being recovered. */
  fullSetupRollbackRecovering?: boolean;
  fullSetupFailUpgradeReviewOnce?: string;
  fullSetupFailUpgradeConfirmOnce?: string;
  fullSetupFailRollbackReviewOnce?: string;
  fullSetupFailRollbackConfirmOnce?: string;
  /** The upgrade files did not all verify ready. */
  fullSetupUpgradePartial?: boolean;
  /** The rollback stopped partway. */
  fullSetupRollbackPartial?: boolean;
  /** GetFullSetup reports an interrupted transition that needs recovery. */
  fullSetupPendingOperation?: "upgrade" | "rollback";
  /** GetFullSetup reports corrupt or unavailable recovery evidence. */
  fullSetupRecoveryProblem?: string;
  /** Hold the next GetFullSetup after a confirm to observe the stable success state during refresh. */
  fullSetupRefreshDelayMs?: number;
  fullSetupRefreshGate?: Promise<void>;
  /** Installation confirmed but files were not verified complete. */
  fullSetupInstallFailed?: boolean;
  fullSetupInstallExitCode?: number;
}

const DIGEST_A = "a".repeat(64);
const DIGEST_B = "b".repeat(64);
const REVIEW = "f".repeat(64);
const UPGRADE_REVIEW = "c".repeat(64);
const ROLLBACK_REVIEW = "e".repeat(64);
const MB = 1024n * 1024n;
const GB = 1024n * MB;

const EXACT_TAG = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;
const PUBLISHER = /^sha256:[0-9a-f]{64}$/;
const TOOLS = ["git", "go", "node", "pnpm"] as const;
const INSTALLED_STATES: FakeFullSetupState[] = ["ready", "installed", "setup-failed", "damaged", "managed-minimal"];

interface FakeHost {
  os: string;
  arch: string;
  installDir: string;
  binaryPath: string;
  sourceRoot: string;
  sourceEntry: string;
  receiptPath: string;
  files: string;
  drive: string;
  volumeId: string;
  freeBytes: bigint;
  toolPaths: Record<string, string>;
}

const WINDOWS_HOST: FakeHost = {
  os: "windows",
  arch: "amd64",
  installDir: "C:\\Users\\person\\.vrooli\\bin",
  binaryPath: "C:\\Users\\person\\.vrooli\\bin\\vrooli.exe",
  sourceRoot: "C:\\Users\\person\\.vrooli\\source",
  sourceEntry: "C:\\Users\\person\\.vrooli\\source\\go.mod",
  receiptPath: "C:\\Users\\person\\.vrooli\\full-receipt.json",
  files: "C:\\releases\\full",
  drive: "C:",
  volumeId: "C:",
  freeBytes: 128n * GB,
  toolPaths: {
    git: "C:\\Program Files\\Git\\cmd\\git.exe",
    go: "C:\\Program Files\\Go\\bin\\go.exe",
    node: "C:\\Program Files\\nodejs\\node.exe",
    pnpm: "C:\\Users\\person\\AppData\\Local\\pnpm\\pnpm.exe",
  },
};

const LINUX_HOST: FakeHost = {
  os: "linux",
  arch: "arm64",
  installDir: "/home/person/.vrooli/bin",
  binaryPath: "/home/person/.vrooli/bin/vrooli",
  sourceRoot: "/home/person/.vrooli/source",
  sourceEntry: "/home/person/.vrooli/source/go.mod",
  receiptPath: "/home/person/.vrooli/full-receipt.json",
  files: "/media/releases/full",
  drive: "",
  volumeId: "home",
  freeBytes: 64n * GB,
  toolPaths: { git: "/usr/bin/git", go: "/usr/local/go/bin/go", node: "/usr/bin/node", pnpm: "/usr/local/bin/pnpm" },
};

interface FakeDependency {
  name: string;
  requiredBy: string;
  present: boolean;
  detail: string;
  requiredVersion: string;
}

interface Reviewed {
  sourceId: string;
  version: string;
  revision: string;
  publisher: string;
  profile: string;
  noResources: boolean;
  runSetup: boolean;
  reviewSha256: string;
}

/** The optional full local or developer installation in memory. It keeps no files and runs nothing. */
export class FakeFullSetup {
  state: FakeFullSetupState;
  readonly reviews: Omit<Reviewed, "reviewSha256">[] = [];
  readonly confirms: Reviewed[] = [];
  readonly upgradeReviews: Omit<Reviewed, "reviewSha256">[] = [];
  readonly upgradeConfirms: Reviewed[] = [];
  readonly rollbackConfirms: { reviewSha256: string }[] = [];
  rollbackReviews = 0;
  setupReads = 0;
  refreshCompleted = 0;
  verifies = 0;
  private reviewed?: Reviewed;
  private reviewedUpgrade?: Reviewed;
  private reviewedRollback: string = "";
  private failedReviewOnce = false;
  private failedConfirmOnce = false;
  private failedUpgradeReviewOnce = false;
  private failedUpgradeConfirmOnce = false;
  private failedRollbackReviewOnce = false;
  private failedRollbackConfirmOnce = false;
  private installedVersion: string;
  private installedProfile: string;
  private retainedVersion: string;
  private transitionMarker = false;
  private transitionOperation: "upgrade" | "rollback" = "upgrade";
  private pendingCleared = false;
  private delayNextRead = false;
  private filesOnly = false;
  private missingResolved = false;
  private failedSetupPlan?: Omit<Reviewed, "reviewSha256">;
  private setupFailureConsumed = false;

  constructor(private readonly options: FakeFullSetupOptions, private readonly computer: () => Computer) {
    this.state = options.fullSetup ?? "absent";
    const present = INSTALLED_STATES.includes(this.state);
    const recoveryVersion = Boolean(options.fullSetupPendingOperation) && Boolean(options.fullSetupSuggestedVersion);
    this.installedVersion = present ? (options.fullSetupSuggestedVersion || "v1.2.3") : recoveryVersion ? (options.fullSetupSuggestedVersion || "") : "";
    this.installedProfile = present || this.installedVersion ? "development" : "";
    this.retainedVersion = options.fullSetupRetainedVersion ?? "";
    this.filesOnly = Boolean(options.fullSetupFilesOnly) && this.state === "installed";
    if (this.state === "setup-failed") {
      this.failedSetupPlan = {
        sourceId: "signed", version: this.installedVersion, revision: "", publisher: "",
        profile: this.installedProfile, noResources: false, runSetup: true,
      };
      this.setupFailureConsumed = true;
    }
  }

  private versionNow(): string {
    return this.installedVersion || "v1.2.3";
  }

  private profileNow(): string {
    if (this.state === "managed-minimal") return "minimal";
    return this.installedProfile || "development";
  }

  private missingFlag(): boolean {
    if (this.missingResolved) return false;
    return Boolean(this.options.fullSetupMissingDeps) || (this.state === "installed" && !this.filesOnly);
  }

  private setupFailureMessage(): string {
    const code = this.options.fullSetupSetupExitCode ?? 2;
    return `The authenticated full setup files are installed, but the setup check exited with code ${code}. Review the same setup again or remove the owned installation.`;
  }

  private filesOnlyMessage(): string {
    return "The full local files are installed, but setup has not checked the tools. Run setup to check them.";
  }

  private host(): FakeHost {
    return this.state === "unsupported" ? LINUX_HOST : WINDOWS_HOST;
  }

  private sources(): MessageInitShape<typeof FullSetupReleaseSourceSchema>[] {
    const signed = { id: "signed", name: "Vrooli release files", detail: "Uses the signed files for this exact release." };
    if (!this.options.fullSetupTwoSources) return [signed];
    return [signed, { id: "media", name: "Files on this computer", detail: "Uses signed release files already on this computer." }];
  }

  private target(): MessageInitShape<typeof FullSetupTargetSchema> {
    const host = this.host();
    return { os: host.os, arch: host.arch };
  }

  private boundaries(): MessageInitShape<typeof FullSetupApprovalBoundarySchema>[] {
    return [
      { code: "service-creation", scope: "machine-or-user", detail: "Creating or registering a background service or scheduled task is not part of this operation; it requires its own reviewed approval.", included: false, requiresSeparateApproval: true },
      { code: "elevation", scope: "machine", detail: "No administrator or elevated privileges are requested or used; elevated effects require a separate approval boundary.", included: false, requiresSeparateApproval: true },
      { code: "restart-or-reboot", scope: "machine", detail: "This operation does not restart, log out or reboot the computer.", included: false, requiresSeparateApproval: true },
      { code: "network-and-pairing", scope: "current-account", detail: "No pairing, remote access, invitation or network trust changes happen.", included: false, requiresSeparateApproval: true },
      { code: "path-change", scope: "current-account", detail: "PATH is not changed by this operation.", included: false, requiresSeparateApproval: true },
      { code: "windows-registration", scope: "machine", detail: "Registering the Windows operator boot task or a Windows service requires a separate administrator approval; it is never automatic.", included: false, requiresSeparateApproval: true },
    ];
  }

  private dependency(name: string, profile: string, present: boolean): FakeDependency {
    const host = this.host();
    const fallback = host.os === "windows" ? `C:\\Users\\person\\bin\\${name}.exe` : `/usr/bin/${name}`;
    return {
      name,
      requiredBy: `profile ${profile} bootstrap tools`,
      present,
      detail: present ? (host.toolPaths[name] || fallback) : "not found on PATH",
      requiredVersion: this.options.fullSetupDependencyVersions?.[name] ?? "",
    };
  }

  private missingTool(): string {
    return (this.options.fullSetupMissingTool ?? "git").trim() || "git";
  }

  private dependencies(profile: string, missing: boolean): FakeDependency[] {
    return TOOLS.map((name) => this.dependency(name, profile, !(missing && name === this.missingTool())));
  }

  private checks(): MessageInitShape<typeof FullSetupCheckSchema>[] {
    const profile = this.profileNow();
    if (this.state === "managed-minimal") {
      return [{ id: "receipt", label: "Installation receipt", required: true, ok: true, detail: `release ${this.versionNow()}, revision 0123456789abcdef, profile "minimal"` }];
    }
    const intact = this.state === "ready" || this.state === "installed" || this.state === "setup-failed";
    const host = this.host();
    return [
      { id: "receipt", label: "Installation receipt", required: true, ok: true, detail: `release ${this.versionNow()}, revision 0123456789abcdef, profile "${profile}"` },
      { id: "full-profile", label: "Full profile recorded", required: true, ok: true, detail: `profile ${profile}` },
      { id: "cli-binary", label: "Vrooli CLI", required: true, ok: intact, detail: intact ? host.binaryPath : `missing or inaccessible file ${host.binaryPath}` },
      { id: "source-tree", label: "Authenticated source tree", required: true, ok: intact, detail: intact ? host.sourceEntry : `missing or inaccessible file ${host.sourceEntry}` },
      { id: "ownership-ledger", label: "Removal ownership record", required: true, ok: true, detail: "all installed paths are recorded" },
    ];
  }

  private message(): string {
    switch (this.state) {
      case "absent": return "No full local Vrooli installation is recorded on this account.";
      case "partial": return "Extracted sources exist without a full installation record; this is not a full host.";
      case "damaged": return "The recorded full installation is missing or damaged files; review the same setup to repair it.";
      case "installed": return this.missingFlag()
        ? `The full local files are intact, but required tools are missing or do not match this release: ${this.missingTool()}.`
        : this.filesOnlyMessage();
      case "setup-failed": return this.setupFailureMessage();
      case "ready": return "The local Vrooli source and required tools are ready for this account. Services and apps are configured separately.";
      case "conflict": return "this account already has a different or legacy installation; full setup will not replace or mix it";
      case "managed-minimal": return "This account has the signed minimal managed runtime; it is preserved and is not a full host.";
      case "unsupported": return "This computer is not in the supported release list.";
    }
  }

  private readinessBlockers(): MessageInitShape<typeof FullSetupBlockerSchema>[] {
    switch (this.state) {
      case "conflict": return [{ code: "existing-installation", detail: "this account already has a different or legacy installation; full setup will not replace or mix it", owner: "releaseinstall", recoverable: false }];
      case "managed-minimal": return [{ code: "managed-runtime-present", detail: "this account has the minimal managed runtime; keep it separate. Full setup will not replace or mix with it.", owner: "releaseinstall", recoverable: false }];
      case "damaged": return [{ code: "check-failed:cli-binary", detail: `missing or inaccessible file ${this.host().binaryPath}`, owner: "releaseinstall", recoverable: true }];
      case "installed": {
        const blockers: MessageInitShape<typeof FullSetupBlockerSchema>[] = [];
        if (this.filesOnly) blockers.push({ code: "setup-not-completed", detail: this.filesOnlyMessage(), owner: "releaseinstall", recoverable: true });
        if (this.missingFlag()) blockers.push({ code: `missing-dependency:${this.missingTool()}`, detail: "not found on PATH", owner: "full-setup-profile", recoverable: true });
        return blockers;
      }
      case "setup-failed": return [{ code: "setup-failed", detail: this.setupFailureMessage(), owner: "releaseinstall", recoverable: true }];
      case "partial": return [{ code: "extracted-sources-only", detail: "Extracted sources exist without a full installation record; this is not a full host.", owner: "releaseinstall", recoverable: false }];
      default: return [];
    }
  }

  private planBlockers(input: Omit<Reviewed, "reviewSha256">): MessageInitShape<typeof FullSetupBlockerSchema>[] {
    if (this.state === "conflict") return [{ code: "existing-installation", detail: "this account already has a different or legacy installation; full setup will not replace or mix it", owner: "releaseinstall", recoverable: false }];
    if (this.state === "managed-minimal") return [{ code: "managed-runtime-present", detail: "this account has the minimal managed runtime; keep it separate. Full setup will not replace or mix with it.", owner: "releaseinstall", recoverable: false }];
    if (this.state === "unsupported") {
      const target = this.target();
      return [{ code: "unsupported-target", detail: `the target ${target.os}/${target.arch} is not in the supported release matrix; no files were changed`, owner: "releaseinstall", recoverable: false }];
    }
    if (this.state === "setup-failed") {
      const pending = this.failedSetupPlan;
      if (!pending || pending.sourceId !== input.sourceId || pending.version !== input.version || pending.profile !== input.profile || pending.noResources !== input.noResources || pending.runSetup !== input.runSetup) {
        return [{ code: "different-full-setup-in-progress", detail: "an interrupted full setup exists for a different reviewed plan; review that exact plan again instead of replacing it", owner: "releaseinstall", recoverable: true }];
      }
    }
    if (this.options.fullSetupToolchainTooOld && input.runSetup) {
      return [{ code: "go-toolchain-too-old", detail: "This release needs Go 1.26.0 or later. The selected version is Go 1.21.13.", owner: "releaseinstall", recoverable: true }];
    }
    if (this.options.fullSetupBlockedPlan) return [{ code: "source-dir-occupied", detail: "the chosen source folder already exists; choose a new empty location", owner: "releaseinstall", recoverable: true }];
    return [];
  }

  private readinessRemoval(): MessageInitShape<typeof FullSetupReadinessSchema>["removal"] {
    const incomplete = Boolean(this.options.fullSetupRemovalIncomplete);
    const installed = INSTALLED_STATES.includes(this.state);
    const missingOwnership = incomplete ? [this.host().sourceRoot] : [];
    let detail = "No full setup ownership is recorded.";
    if (this.state === "managed-minimal") {
      detail = "The minimal managed runtime has its own removal owner and is kept separate from source installations.";
    } else if (installed && incomplete) {
      detail = "Some installed paths are missing from the ownership record; removal through the existing owner would be incomplete.";
    } else if (installed) {
      detail = "All installed paths are recorded in the existing ownership ledger for separate CLI uninstall review; app data is retained and minimal runtime removal stays separate.";
    }
    return {
      owner: "cliinstall ownership ledger and CLI uninstall",
      compatible: !incomplete,
      missingOwnership,
      detail,
    };
  }

  private planRemoval(): MessageInitShape<typeof FullSetupPlanSchema>["removal"] {
    return {
      owner: "cliinstall ownership ledger and CLI uninstall",
      detail: "Removal is reviewed separately through the existing installation ownership ledger; this operation removes nothing and keeps app data. Minimal runtime removal stays on its own owner and refuses source installations.",
      separateApproval: true,
      keepsAppData: true,
    };
  }

  private release(version: string): MessageInitShape<typeof FullSetupReleaseSchema> {
    const host = this.host();
    return {
      version, revision: "0123456789abcdef", channel: "stable", dirty: false, builtAt: "2026-12-29T00:00:00Z",
      sourceDigest: `sha256:${DIGEST_A}`, publisher: `sha256:${"e".repeat(64)}`, manifestSha256: DIGEST_B, targets: [`${host.os}-${host.arch}`],
    };
  }

  private unknowns() {
    return [
      { item: "temporary release download and staging", why: "the existing installer streams verified release assets to the system temporary directory before installation; that volume and filesystem allocation overhead are not measured here" },
      { item: "setup workload and toolchain acquisitions", why: "the selected profile's setup control plane may acquire tools, resources, databases, app data and models outside the signed release assets; those bytes are not measured by this plan" },
      { item: "filesystem allocation overhead", why: "per-file allocation, directory metadata and volume block alignment can differ from the measured byte totals" },
    ];
  }

  private generation(version: string, profile: string) {
    return {
      manifestSha256: DIGEST_B,
      version,
      revision: "0123456789abcdef",
      channel: "stable",
      sourceDigest: `sha256:${DIGEST_A}`,
      publisher: `sha256:${"e".repeat(64)}`,
      profile,
      target: this.target(),
      sourceTreeDigest: `sha256:${DIGEST_A}`,
      bytes: 2n * GB,
      snapshotSha256: DIGEST_B,
    };
  }

  private semver(version: string): [number, number, number] {
    const parts = version.replace(/^v/, "").split(".").map(Number);
    return [parts[0] || 0, parts[1] || 0, parts[2] || 0];
  }

  private newer(candidate: string): boolean {
    const [a, b, c] = this.semver(candidate);
    const [x, y, z] = this.semver(this.versionNow());
    if (a !== x) return a > x;
    if (b !== y) return b > y;
    return c > z;
  }

  private upgradeBlockers(input: { version: string; profile: string }): MessageInitShape<typeof FullSetupBlockerSchema>[] {
    const blockers: MessageInitShape<typeof FullSetupBlockerSchema>[] = [];
    const add = (code: string, detail: string, recoverable = false): void => {
      blockers.push({ code, detail, owner: "releaseinstall", recoverable });
    };
    if (this.state === "unsupported") {
      const target = this.target();
      add("unsupported-target", `the target ${target.os}/${target.arch} is not in the supported release matrix; no files were changed`);
      return blockers;
    }
    if (this.state !== "ready" || !this.readiness().ready) {
      add("current-installation-not-ready", "the current full installation must be verified ready with all required profile dependencies before an upgrade");
    }
    if (!this.newer(input.version)) {
      add("not-an-upgrade", "the selected release must be a newer semantic version than the verified installed release");
    }
    if (input.profile !== this.profileNow()) {
      add("incompatible-profile", "the selected profile must match the verified installed profile");
    }
    return blockers;
  }

  private rollbackBlockers(): MessageInitShape<typeof FullSetupBlockerSchema>[] {
    const blockers: MessageInitShape<typeof FullSetupBlockerSchema>[] = [];
    const add = (code: string, detail: string, recoverable = false): void => {
      blockers.push({ code, detail, owner: "releaseinstall", recoverable });
    };
    if (this.state === "unsupported") {
      const target = this.target();
      add("unsupported-target", `the target ${target.os}/${target.arch} is not in the supported release matrix; no files were changed`);
      return blockers;
    }
    const recovering = Boolean(this.options.fullSetupRollbackRecovering) || this.transitionMarker || (Boolean(this.options.fullSetupPendingOperation) && !this.pendingCleared);
    if (!recovering && (this.state !== "ready" || !this.readiness().ready)) {
      add("current-installation-not-ready", "rollback requires the current full installation to be verified ready with all required dependencies");
    }
    if (!this.retainedVersion) {
      add("no-retained-generation", "no retained known-good signed generation is recorded for this installation");
      return blockers;
    }
    if (!recovering && this.retainedVersion === this.versionNow()) {
      add("already-at-retained-generation", "the current installation is already the retained signed generation");
    }
    return blockers;
  }

  private transitionPlan(kind: "upgrade" | "rollback", input?: Omit<Reviewed, "reviewSha256">): MessageInitShape<typeof FullSetupTransitionPlanSchema> {
    const rollback = kind === "rollback";
    const blockers = rollback ? this.rollbackBlockers() : this.upgradeBlockers({ version: input?.version || "", profile: input?.profile || this.profileNow() });
    const recovering = rollback && (Boolean(this.options.fullSetupRollbackRecovering) || this.transitionMarker || (Boolean(this.options.fullSetupPendingOperation) && !this.pendingCleared));
    const state = blockers.length > 0 ? "blocked" : recovering ? "recovering" : "ready";
    const profile = rollback ? (this.retainedVersion ? this.profileNow() : "") : (input?.profile || this.profileNow());
    const hasVersions = !rollback || Boolean(this.retainedVersion);
    const fromVersion = hasVersions ? this.installedVersion : "";
    const targetVersion = rollback ? this.retainedVersion : (input?.version || "");
    const sourceId = input?.sourceId || "signed";
    const media = sourceId === "media";
    const host = this.host();
    const acquisition = rollback
      ? { acquiredBytes: 0n, downloadBytes: 0n, localBytes: 0n, reuseBytes: 0n, totalBytes: 0n }
      : { acquiredBytes: 16n * MB, downloadBytes: media ? 0n : 1_500n * MB, localBytes: media ? 1_500n * MB : 0n, reuseBytes: 0n, totalBytes: 1_500n * MB };
    const footprint = rollback
      ? { sourceArchiveBytes: 0n, sourceExpandedBytes: 0n, installedBytes: 0n, reserveBytes: 0n, volumes: [], unknowns: [] }
      : {
        sourceArchiveBytes: 300n * MB,
        sourceExpandedBytes: 900n * MB,
        installedBytes: 2n * GB,
        reserveBytes: 52_428_800n,
        volumes: [{ id: host.volumeId, uses: ["Vrooli programs and support files", "the authenticated Vrooli source", "the previous copy kept for going back"], drive: host.drive, freeBytes: host.freeBytes, peakBytes: 5n * GB, reserveBytes: 52_428_800n }],
        unknowns: this.unknowns(),
      };
    const selection: MessageInitShape<typeof FullSetupSelectionSchema> = {
      profile,
      environment: profile === "development" ? "development" : "production",
      installSource: true,
      installNodeBundle: true,
      resourceArtifacts: true,
      runSetup: !rollback,
      bootstrapTools: [...TOOLS],
      skipGeneratedPackages: false,
      skipScenarioClis: false,
      skipResourceArtifacts: false,
    };
    const currentGeneration = hasVersions ? this.generation(fromVersion, profile || this.profileNow()) : undefined;
    const retainedVersion = rollback ? this.retainedVersion : fromVersion;
    const retainedGeneration = hasVersions && retainedVersion ? this.generation(retainedVersion, profile || this.profileNow()) : undefined;
    return {
      schemaVersion: 1,
      operation: rollback ? "full_setup_rollback" : "full_setup_upgrade",
      supported: this.state !== "unsupported",
      state,
      from: this.release(fromVersion),
      release: this.release(targetVersion),
      target: this.target(),
      account: "person",
      profile,
      location: {
        sourceId: rollback ? "" : sourceId,
        releaseUrl: rollback || media ? "" : "https://releases.example/full",
        files: !rollback && media ? host.files : "",
        installDir: host.installDir,
        sourceDir: host.sourceRoot,
      },
      selection,
      acquisition,
      footprint,
      dependencies: profile ? this.dependencies(profile, rollback ? false : this.missingFlag()) : [],
      approvalBoundaries: this.boundaries(),
      currentGeneration,
      retainedGeneration,
      blockers,
      reviewSha256: rollback ? ROLLBACK_REVIEW : UPGRADE_REVIEW,
    };
  }

  private recovery(): MessageInitShape<typeof FullSetupRecoveryStatusSchema> {
    const optionOperation = this.pendingCleared ? undefined : this.options.fullSetupPendingOperation;
    const operation = this.transitionMarker
      ? (this.transitionOperation === "rollback" ? "full_setup_rollback" : "full_setup_upgrade")
      : optionOperation === "upgrade"
        ? "full_setup_upgrade"
        : optionOperation === "rollback"
          ? "full_setup_rollback" : "";
    const pending = operation !== "";
    if (this.options.fullSetupRecoveryProblem) {
      return {
        state: FullSetupRecoveryState.PROBLEM,
        pending,
        pendingOperation: operation,
        rollbackAvailable: false,
        problem: this.options.fullSetupRecoveryProblem,
      };
    }
    const available = Boolean(this.retainedVersion);
    if (pending) {
      return { state: FullSetupRecoveryState.PENDING, pending: true, pendingOperation: operation, rollbackAvailable: available, problem: "" };
    }
    if (available) {
      return { state: FullSetupRecoveryState.RETAINED, pending: false, pendingOperation: "", rollbackAvailable: true, problem: "" };
    }
    return { state: FullSetupRecoveryState.NONE, pending: false, pendingOperation: "", rollbackAvailable: false, problem: "" };
  }

  private readiness(): MessageInitShape<typeof FullSetupReadinessSchema> {
    const ready = this.state === "ready";
    const present = INSTALLED_STATES.includes(this.state);
    const host = this.host();
    const dependencies = ["ready", "installed", "setup-failed", "damaged"].includes(this.state) ? this.dependencies(this.profileNow(), this.missingFlag()) : [];
    const missing = dependencies.filter((dependency) => !dependency.present).map((dependency) => dependency.name);
    return {
      schemaVersion: 1,
      state: this.state,
      fullHost: ready,
      ready,
      account: "person",
      version: present ? this.versionNow() : "",
      revision: present ? "0123456789abcdef" : "",
      channel: present ? "stable" : "",
      sourceDigest: present ? `sha256:${DIGEST_A}` : "",
      profile: present ? this.profileNow() : "",
      installDir: present ? host.installDir : "",
      binaryPath: present ? host.binaryPath : "",
      sourceRoot: present ? host.sourceRoot : "",
      receiptPath: present ? host.receiptPath : "",
      checks: present ? this.checks() : [],
      dependencies,
      missingDependencies: missing,
      approvalBoundaries: this.boundaries(),
      removal: this.readinessRemoval(),
      blockers: this.readinessBlockers(),
      message: this.message(),
    };
  }

  private plan(input: Omit<Reviewed, "reviewSha256">): MessageInitShape<typeof FullSetupPlanSchema> {
    const blockers = this.planBlockers(input);
    const state = blockers.length > 0 ? "blocked"
      : this.options.fullSetupRecovering || this.state === "setup-failed" ? "recovering"
        : ["partial", "damaged", "installed", "ready"].includes(this.state) ? "repairing" : "fresh";
    const profile = input.profile;
    const selection: MessageInitShape<typeof FullSetupSelectionSchema> = {
      profile,
      environment: profile === "development" ? "development" : "production",
      installSource: true,
      installNodeBundle: true,
      resourceArtifacts: !input.noResources,
      runSetup: input.runSetup,
      bootstrapTools: [...TOOLS],
      skipGeneratedPackages: false,
      skipScenarioClis: false,
      skipResourceArtifacts: false,
    };
    const media = input.sourceId === "media";
    const host = this.host();
    const downloadBytes = media ? 0n : 1_500n * MB;
    const localBytes = media ? 1_500n * MB : 0n;
    return {
      schemaVersion: 1,
      operation: "full_setup",
      supported: this.state !== "unsupported",
      release: this.release(input.version),
      target: this.target(),
      account: "person",
      profile,
      location: { sourceId: input.sourceId, releaseUrl: media ? "" : "https://releases.example/full", files: media ? host.files : "", installDir: host.installDir, sourceDir: host.sourceRoot },
      selection,
      acquisition: { acquiredBytes: 16n * MB, downloadBytes, localBytes, reuseBytes: 0n, totalBytes: downloadBytes + localBytes },
      footprint: {
        sourceArchiveBytes: 300n * MB,
        sourceExpandedBytes: 900n * MB,
        installedBytes: 2n * GB,
        reserveBytes: 52_428_800n,
        volumes: [{ id: host.volumeId, uses: ["Vrooli programs and support files", "the authenticated Vrooli source", "installation records"], drive: host.drive, freeBytes: host.freeBytes, peakBytes: 3n * GB, reserveBytes: 52_428_800n }],
        unknowns: this.unknowns(),
      },
      dependencies: this.dependencies(profile, this.missingFlag()),
      approvalBoundaries: this.boundaries(),
      removal: this.planRemoval(),
      state,
      blockers,
      reviewSha256: REVIEW,
    };
  }

  routes = (router: ConnectRouter): void => {
    const profiles = ["development", "production"];
    const checkVersion = (version: string): void => {
      if (!EXACT_TAG.test(version)) throw new ConnectError("Choose an exact fixed release tag such as v1.2.3.", Code.InvalidArgument);
    };
    const checkInput = (input: { sourceId: string; version: string; publisher: string; profile: string }): void => {
      checkVersion(input.version);
      if (!this.sources().some((one) => one.id === input.sourceId)) throw new ConnectError("Choose a signed release location from the server-configured list.", Code.InvalidArgument);
      if (!profiles.includes(input.profile)) throw new ConnectError("Choose the development or production full setup profile.", Code.InvalidArgument);
      if (input.publisher !== "" && !PUBLISHER.test(input.publisher)) throw new ConnectError("Choose a publisher fingerprint written as sha256:<64 lowercase hex>.", Code.InvalidArgument);
    };

    router.service(FullSetupService, {
      getFullSetup: async () => {
        this.setupReads += 1;
        if (this.delayNextRead) {
          this.delayNextRead = false;
          if (this.options.fullSetupRefreshGate) await this.options.fullSetupRefreshGate;
          else if (this.options.fullSetupRefreshDelayMs) {
            await new Promise<void>((resolve) => { setTimeout(resolve, this.options.fullSetupRefreshDelayMs); });
          }
          this.refreshCompleted += 1;
        }
        return {
          computer: this.computer(),
          readiness: this.readiness(),
          recovery: this.recovery(),
          supported: this.state !== "unsupported",
          targetOs: this.host().os,
          targetArch: this.host().arch,
          sources: this.sources(),
          defaultSourceId: "signed",
          profiles,
          suggestedVersion: this.options.fullSetupSuggestedVersion ?? "",
          detail: this.message(),
        };
      },
      reviewFullSetup: ({ sourceId, version, revision, publisher, profile, noResources, runSetup }) => {
        const chosen = sourceId || "signed";
        const input = { sourceId: chosen, version: version.trim(), revision, publisher, profile, noResources, runSetup };
        checkInput(input);
        if (this.options.fullSetupFailReviewOnce && !this.failedReviewOnce) {
          this.failedReviewOnce = true;
          throw new ConnectError(this.options.fullSetupFailReviewOnce, Code.Unavailable);
        }
        this.reviews.push(input);
        this.reviewed = { ...input, reviewSha256: REVIEW };
        return { computer: this.computer(), plan: this.plan(input) };
      },
      confirmFullSetup: (request) => {
        const input = { sourceId: request.sourceId, version: request.version.trim(), revision: request.revision, publisher: request.publisher, profile: request.profile, noResources: request.noResources, runSetup: request.runSetup };
        checkInput(input);
        if (this.options.fullSetupFailConfirmOnce && !this.failedConfirmOnce) {
          this.failedConfirmOnce = true;
          throw new ConnectError(this.options.fullSetupFailConfirmOnce, Code.FailedPrecondition);
        }
        const kept = this.reviewed;
        if (!kept || request.reviewSha256 !== kept.reviewSha256 || kept.version !== input.version || kept.profile !== input.profile || kept.sourceId !== input.sourceId || kept.noResources !== input.noResources || kept.runSetup !== input.runSetup) {
          throw new ConnectError("The reviewed full setup, location, release or cost changed. Review the new plan.", Code.FailedPrecondition);
        }
        const plan = this.plan(input);
        if ((plan.blockers ?? []).length > 0 || !plan.supported) throw new ConnectError("Something is in the way. Nothing was installed.", Code.FailedPrecondition);
        this.confirms.push({ ...input, reviewSha256: request.reviewSha256 });
        this.delayNextRead = true;
        const host = this.host();
        if (this.options.fullSetupInstallFailed) {
          this.state = "partial";
          const failed: MessageInitShape<typeof FullSetupOutcomeSchema> = {
            plan,
            result: { installDir: host.installDir, binaryPath: host.binaryPath, sourceRoot: host.sourceRoot, receiptPath: host.receiptPath, release: plan.release },
            receiptPath: host.receiptPath,
            setupRan: input.runSetup,
            setupExitCode: this.options.fullSetupInstallExitCode ?? 2,
            verification: this.readiness(),
            complete: false,
            message: "The full setup did not finish. Check what is missing, then try again.",
          };
          return { computer: this.computer(), outcome: failed };
        }
        if (this.options.fullSetupSetupFailure && !this.setupFailureConsumed) {
          this.setupFailureConsumed = true;
          this.installedVersion = input.version;
          this.installedProfile = input.profile;
          this.filesOnly = false;
          this.state = "setup-failed";
          this.failedSetupPlan = { ...input };
          const code = this.options.fullSetupSetupExitCode ?? 2;
          const failed: MessageInitShape<typeof FullSetupOutcomeSchema> = {
            plan,
            result: { installDir: host.installDir, binaryPath: host.binaryPath, sourceRoot: host.sourceRoot, receiptPath: host.receiptPath, release: plan.release },
            receiptPath: host.receiptPath,
            setupRan: true,
            setupExitCode: code,
            verification: this.readiness(),
            complete: false,
            message: `The reviewed files were installed, but the setup check exited with code ${code}. Correct the issue, then run the check again.`,
          };
          return { computer: this.computer(), outcome: failed };
        }
        const bootstrapTools = this.filesOnly && input.runSetup;
        this.installedVersion = input.version;
        this.installedProfile = input.profile;
        this.filesOnly = !input.runSetup;
        if (bootstrapTools) this.missingResolved = true;
        this.failedSetupPlan = undefined;
        this.state = (this.options.fullSetupMissingDeps && !this.missingResolved) || !input.runSetup ? "installed" : "ready";
        const outcome: MessageInitShape<typeof FullSetupOutcomeSchema> = {
          plan,
          result: { installDir: host.installDir, binaryPath: host.binaryPath, sourceRoot: host.sourceRoot, receiptPath: host.receiptPath, release: plan.release },
          receiptPath: host.receiptPath,
          setupRan: input.runSetup,
          setupExitCode: 0,
          verification: this.readiness(),
          complete: true,
          message: this.state === "ready"
            ? "Installed the reviewed files; the required tools match this release."
            : this.options.fullSetupMissingDeps
              ? "Installed, but some required tools are missing or do not match this release."
              : "Installed the reviewed full local files; setup has not checked the tools.",
        };
        return { computer: this.computer(), outcome };
      },
      reviewFullSetupUpgrade: ({ sourceId, version, revision, publisher, profile, noResources, runSetup }) => {
        const chosen = sourceId || "signed";
        const input = { sourceId: chosen, version: version.trim(), revision, publisher, profile, noResources, runSetup };
        checkInput(input);
        if (this.options.fullSetupFailUpgradeReviewOnce && !this.failedUpgradeReviewOnce) {
          this.failedUpgradeReviewOnce = true;
          throw new ConnectError(this.options.fullSetupFailUpgradeReviewOnce, Code.Unavailable);
        }
        const plan = this.transitionPlan("upgrade", input);
        this.upgradeReviews.push(input);
        this.reviewedUpgrade = { ...input, reviewSha256: UPGRADE_REVIEW };
        return { computer: this.computer(), plan };
      },
      confirmFullSetupUpgrade: (request) => {
        const input = { sourceId: request.sourceId, version: request.version.trim(), revision: request.revision, publisher: request.publisher, profile: request.profile, noResources: request.noResources, runSetup: request.runSetup };
        checkInput(input);
        const changed = "The reviewed full setup transition, location, release or cost changed. Review the new plan.";
        if (this.options.fullSetupFailUpgradeConfirmOnce && !this.failedUpgradeConfirmOnce) {
          this.failedUpgradeConfirmOnce = true;
          throw new ConnectError(this.options.fullSetupFailUpgradeConfirmOnce, Code.FailedPrecondition);
        }
        const kept = this.reviewedUpgrade;
        if (!kept || request.reviewSha256 !== kept.reviewSha256 || kept.version !== input.version || kept.profile !== input.profile || kept.sourceId !== input.sourceId || kept.noResources !== input.noResources || kept.runSetup !== input.runSetup) {
          throw new ConnectError(changed, Code.FailedPrecondition);
        }
        const plan = this.transitionPlan("upgrade", input);
        if ((plan.blockers ?? []).length > 0 || !plan.supported) {
          throw new ConnectError("full setup upgrade is blocked: " + (plan.blockers ?? []).map((one) => one.detail).join("; "), Code.FailedPrecondition);
        }
        this.upgradeConfirms.push({ ...input, reviewSha256: request.reviewSha256 });
        this.delayNextRead = true;
        const host = this.host();
        const oldVersion = this.installedVersion;
        this.installedVersion = input.version;
        this.installedProfile = input.profile;
        this.retainedVersion = oldVersion;
        if (this.options.fullSetupUpgradePartial) {
          this.state = "damaged";
          this.transitionMarker = true;
          this.transitionOperation = "upgrade";
        } else {
          this.state = "ready";
          this.transitionMarker = false;
          this.pendingCleared = true;
        }
        const outcome: MessageInitShape<typeof FullSetupTransitionOutcomeSchema> = {
          plan,
          result: { installDir: host.installDir, binaryPath: host.binaryPath, sourceRoot: host.sourceRoot, receiptPath: host.receiptPath, release: plan.release },
          receiptPath: host.receiptPath,
          verification: this.readiness(),
          complete: !this.options.fullSetupUpgradePartial,
          message: this.options.fullSetupUpgradePartial
            ? "The full setup upgrade did not complete. The known-good signed generation is retained; review rollback to restore it."
            : "Upgraded the reviewed files to the signed release and kept the previous copy for going back.",
        };
        return { computer: this.computer(), outcome };
      },
      reviewFullSetupRollback: () => {
        if (this.options.fullSetupFailRollbackReviewOnce && !this.failedRollbackReviewOnce) {
          this.failedRollbackReviewOnce = true;
          throw new ConnectError(this.options.fullSetupFailRollbackReviewOnce, Code.Unavailable);
        }
        const plan = this.transitionPlan("rollback");
        this.rollbackReviews += 1;
        this.reviewedRollback = ROLLBACK_REVIEW;
        return { computer: this.computer(), plan };
      },
      confirmFullSetupRollback: (request) => {
        const changed = "The reviewed full setup rollback, retained generation or files changed. Review the new plan.";
        if (this.options.fullSetupFailRollbackConfirmOnce && !this.failedRollbackConfirmOnce) {
          this.failedRollbackConfirmOnce = true;
          throw new ConnectError(this.options.fullSetupFailRollbackConfirmOnce, Code.FailedPrecondition);
        }
        if (!this.reviewedRollback || request.reviewSha256 !== this.reviewedRollback) {
          throw new ConnectError(changed, Code.FailedPrecondition);
        }
        const plan = this.transitionPlan("rollback");
        if ((plan.blockers ?? []).length > 0 || !plan.supported) {
          throw new ConnectError("full setup rollback is blocked: " + (plan.blockers ?? []).map((one) => one.detail).join("; "), Code.FailedPrecondition);
        }
        this.rollbackConfirms.push({ reviewSha256: request.reviewSha256 });
        this.delayNextRead = true;
        const host = this.host();
        if (this.options.fullSetupRollbackPartial) {
          this.transitionMarker = true;
          this.transitionOperation = "rollback";
        } else {
          this.installedVersion = this.retainedVersion;
          this.retainedVersion = this.installedVersion;
          this.transitionMarker = false;
          this.pendingCleared = true;
        }
        this.state = "ready";
        const outcome: MessageInitShape<typeof FullSetupTransitionOutcomeSchema> = {
          plan,
          result: { installDir: host.installDir, binaryPath: host.binaryPath, sourceRoot: host.sourceRoot, receiptPath: host.receiptPath, release: plan.release },
          receiptPath: host.receiptPath,
          verification: this.readiness(),
          complete: !this.options.fullSetupRollbackPartial,
          message: this.options.fullSetupRollbackPartial
            ? "Rollback stopped while restoring an exact retained file. Retry the same reviewed plan."
            : "Restored the kept copy and preserved app data and unrelated files.",
        };
        return { computer: this.computer(), outcome };
      },
      verifyFullSetup: () => {
        this.verifies += 1;
        return { computer: this.computer(), readiness: this.readiness() };
      },
    });
  };
}
