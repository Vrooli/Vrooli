import { Code, ConnectError } from "@connectrpc/connect";
import {
  HostCatalogKind as Kind,
  HostCatalogOperation as Operation,
  HostCatalogState as State,
  PortableMediaOperation as MediaOperation,
  PortableMediaSource as MediaSource,
  SafeguardDisposition,
} from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";

const MB = 1024n * 1024n;
const GYAN_FFMPEG_9_1 = "https://www.gyan.dev/ffmpeg/builds/packages/ffmpeg-9.1-essentials_build.zip";
const FFMPEG_9_1_SHA256 = "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd";
const FFMPEG_9_1_DOWNLOAD = 119467219n;
const FFMPEG_9_1_INSTALL = 345175907n;
const FFMPEG_9_1_DIR = "C:\\Users\\you\\.vrooli\\opt\\ffmpeg-portable\\9.1-windows-x64";

export type FakeAccountTool = "missing" | "ready" | "blocked" | "space" | "unsupported" | "stale" | "changed_on_apply" | "plan_failed" | "apply_failed" | "no_flag";

export interface FakeHostCatalogOptions {
  /** A small hand-made catalog, or a large one for sorting and responsiveness. */
  hostCatalog?: "small" | "large";
  /** One optional account tool with the generated account-tool operation (or deliberately without it). */
  accountTool?: FakeAccountTool;
  accountToolName?: string;
  hostCatalogNote?: string;
  portableMedia?: "missing" | "ready" | "drifted" | "unsupported" | "not_applicable" | "not_known" | "plan_blocked" | "changed_on_apply";
  /** Server-side refusals during controlled removal of the verified copy. */
  portableRemoval?: "stale_on_apply" | "protected";
  /** Refuse every catalog read with this code, to exercise honest recovery. */
  hostCatalogError?: "unavailable" | "permission_denied";
}

interface GuardSource {
  name: string;
  plainName?: string;
  plainLine?: string;
  description?: string;
  reason?: string;
  required?: boolean;
  risk?: string;
  privilege?: string;
  status?: string;
  detail?: string;
  remediation?: string;
  disposition?: SafeguardDisposition;
  configSchema?: Record<string, unknown>;
  config?: Record<string, unknown>;
}

const guardState = (guard: GuardSource): State => {
  switch (guard.disposition) {
    case SafeguardDisposition.READY: return State.READY;
    case SafeguardDisposition.MISSING: return State.MISSING;
    case SafeguardDisposition.PERMISSION_DENIED: return State.PERMISSION_DENIED;
    case SafeguardDisposition.CONTENT_MISMATCH: return State.CONTENT_MISMATCH;
    case SafeguardDisposition.DEFERRED: return State.DEFERRED;
    case SafeguardDisposition.UNSUPPORTED: return State.UNSUPPORTED;
    case SafeguardDisposition.NOT_APPLICABLE: return State.NOT_APPLICABLE;
    default: return State.NOT_KNOWN;
  }
};

const settingsOf = (guard: GuardSource): boolean => {
  const schema = guard.configSchema;
  if (!schema || typeof schema !== "object") return false;
  const properties = schema.properties;
  return Boolean(properties && typeof properties === "object" && Object.keys(properties as Record<string, unknown>).length);
};

const hashOf = (text: string): string => {
  let hash = 2166136261;
  for (let at = 0; at < text.length; at++) hash = Math.imul(hash ^ text.charCodeAt(at), 16777619);
  return (hash >>> 0).toString(16).padStart(8, "0");
};

const ADJECTIVES = ["Quiet", "Bright", "Small", "Warm", "Open", "Plain", "Clear", "Easy", "Local", "Steady", "Simple", "Calm", "Useful", "Light", "Gentle", "Nearby"];
const NOUNS = ["helper", "reader", "viewer", "notes", "index", "search", "print", "scanner", "player", "recorder", "mapping", "timeline"];

const EXTRA_STATES = [
  State.READY, State.MISSING, State.DEFERRED, State.NOT_APPLICABLE, State.UNSUPPORTED,
  State.PERMISSION_DENIED, State.CONTENT_MISMATCH, State.NOT_KNOWN,
];

/** The optional catalog and reviewed portable video tools in memory. It changes no files. */
export class FakeHostCatalog {
  readonly plans: { source: MediaSource; archivePath: string }[] = [];
  readonly applies: { source: MediaSource; archivePath: string; reviewSha256: string; approve: boolean }[] = [];
  readonly removalPlans: { reviewSha256: string }[] = [];
  readonly removalApplies: { reviewSha256: string; approve: boolean }[] = [];
  readonly accountToolPlans: { name: string }[] = [];
  readonly accountToolApplies: { name: string; reviewSha256: string; approve: boolean }[] = [];
  rechecks = 0;
  private accountInstalled: boolean;
  private accountEpoch = 0;
  private accountChanged = false;
  private installed: boolean;
  private epoch = 0;
  private changed = false;
  private removalEpoch = 0;
  private removalChanged = false;

  constructor(
    private readonly options: FakeHostCatalogOptions,
    private readonly computer: () => { target: string; [key: string]: unknown },
    private readonly guards: () => readonly GuardSource[],
  ) {
    this.installed = options.portableMedia === "ready";
    this.accountInstalled = options.accountTool === "ready";
  }

  private current() {
    const option = this.options.portableMedia ?? "missing";
    const status = this.installed ? "ready"
      : option === "drifted" ? "drifted"
        : option === "unsupported" ? "unsupported"
          : option === "not_applicable" ? "not_applicable"
            : option === "not_known" ? "not_known"
              : "missing";
    const ready = status === "ready";
    const detail = status === "ready"
      ? "FFmpeg and FFprobe are ready for your user account."
      : status === "drifted"
        ? "The installed video tools do not match the approved files."
        : status === "unsupported"
          ? "The video tools are not available on this computer."
          : status === "not_applicable"
            ? "These video tools are not needed on this computer."
            : status === "not_known"
              ? "Vrooli could not check the video tools."
              : "FFmpeg and FFprobe are not installed yet.";
    const remediation = status === "ready"
      ? ""
      : status === "drifted"
        ? "Review and install the approved video tools again."
        : status === "unsupported"
          ? "You can use your computer's own tools instead."
          : status === "not_applicable" || status === "not_known"
            ? "Nothing needs to be changed here."
            : "Review the video tools to add them for your user account.";
    return {
      status, detail, remediation, ffmpegReady: ready, ffprobeReady: ready,
      ffmpegVersion: ready ? "9.1" : "", ffprobeVersion: ready ? "9.1" : "",
      installDir: ready ? FFMPEG_9_1_DIR : "",
      license: "GPL-3.0-or-later", systemChanges: false, pathChanges: false,
    };
  }

  private action(): "install" | "keep" | "blocked" {
    if (this.options.portableMedia === "plan_blocked") return "blocked";
    return this.current().status === "ready" ? "keep" : "install";
  }

  private digest(source: MediaSource, archivePath: string): string {
    return `media-${this.action()}-${source === MediaSource.LOCAL_ARCHIVE ? "local" : "pinned"}-${hashOf(archivePath)}-${this.epoch}`;
  }

  private portableItem() {
    const current = this.current();
    const state = current.status === "ready" ? State.READY
      : current.status === "drifted" ? State.CONTENT_MISMATCH
        : current.status === "unsupported" ? State.UNSUPPORTED
          : current.status === "not_applicable" ? State.NOT_APPLICABLE
            : current.status === "not_known" ? State.NOT_KNOWN
              : State.MISSING;
    return {
      id: "portable_ffmpeg", kind: Kind.TOOL, name: "portable_ffmpeg",
      plainName: "Video tools (FFmpeg and FFprobe)",
      plainLine: "Adds FFmpeg 9.1 and FFprobe for your user account without changing system settings or PATH.",
      description: "Optional video tools kept in your own Vrooli folder.",
      reason: "", notes: "", required: false, selected: state === State.READY,
      state, stateDetail: current.detail, remediation: current.remediation,
      risk: "medium", privilege: "user", bundling: "optional", platforms: ["windows", "linux", "darwin"],
      costKnown: true, downloadBytes: FFMPEG_9_1_DOWNLOAD, installBytes: FFMPEG_9_1_INSTALL,
      costNote: "Measured from the FFmpeg 9.1 Essentials archive from Gyan.", operations: [Operation.PORTABLE_MEDIA],
      actionability: "You can review and install these video tools here for your user account.",
      source: "portable_media", configSchema: {}, config: {},
    };
  }

  private accountToolNameValue(): string {
    return (this.options.accountToolName ?? "go").trim();
  }

  private accountAction(): "install" | "keep" | "blocked" {
    if (["blocked", "space", "unsupported"].includes(this.options.accountTool ?? "")) return "blocked";
    return this.accountInstalled ? "keep" : "install";
  }

  private accountReason(): string {
    switch (this.options.accountTool) {
      case "space": return "space";
      case "unsupported": return "unsupported";
      case "blocked": return "occupied";
      default: return "";
    }
  }

  private accountDigest(): string {
    return `account-${this.accountAction()}-${this.accountToolNameValue()}-${this.accountEpoch}`;
  }

  private accountPlan() {
    const action = this.accountAction();
    return {
      name: this.accountToolNameValue(),
      version: "1.26.0",
      action,
      sha256: "c".repeat(64),
      reviewSha256: this.accountDigest(),
      reason: this.accountReason(),
      downloadBytes: action === "install" ? 68157440n : 0n,
      installedBytes: 272629760n,
      requiredBytes: 524288000n,
    };
  }

  private accountToolItem() {
    const option = this.options.accountTool;
    if (!option) return undefined;
    const name = this.accountToolNameValue();
    const installed = this.accountInstalled;
    const unsupported = option === "unsupported";
    const state = installed ? State.READY : unsupported ? State.UNSUPPORTED : State.MISSING;
    return {
      id: `tool:${name}`, kind: Kind.TOOL, name,
      plainName: name ? `${name.charAt(0).toUpperCase()}${name.slice(1)}` : "Tool",
      plainLine: `Adds ${name} for your user account only without changing system settings or PATH.`,
      description: `Optional ${name} kept for your user account.`,
      reason: "", notes: "", required: false, selected: installed, state,
      stateDetail: installed ? `${name} 1.26.0 is ready for your user account.` : `${name} is not installed for your user account yet.`,
      remediation: installed ? "" : `Review ${name} to add it for your user account.`,
      risk: "medium", privilege: "user", bundling: "optional", platforms: ["windows", "linux", "darwin"],
      costKnown: true, downloadBytes: installed ? 0n : 68157440n, installBytes: 272629760n,
      costNote: "Measured from the included tool details.",
      operations: option === "no_flag" ? [] : [Operation.ACCOUNT_TOOL],
      actionability: `You can review and add ${name} here for your user account.`,
      source: "embedded_tool", configSchema: {}, config: {},
    };
  }

  private baseItems() {
    const items: NonNullable<ReturnType<FakeHostCatalog["accountToolItem"]>>[] = [this.portableItem()];
    items.push({
      id: "tool:ffmpeg", kind: Kind.TOOL, name: "ffmpeg",
      plainName: "FFmpeg from the system", plainLine: "A system-wide copy managed outside Advanced setup.",
      description: "System packages are left to the operating system.", reason: "", notes: "",
      required: false, selected: false, state: State.READY, stateDetail: "A system copy was found.", remediation: "",
      risk: "medium", privilege: "admin", bundling: "system", platforms: ["windows", "linux", "darwin"],
      costKnown: false, downloadBytes: 0n, installBytes: 0n,
      costNote: "Cost is not measured for a system-wide copy.", operations: [],
      actionability: "System packages are not installed from Advanced setup, so there is nothing to change here.",
      source: "embedded_tool", configSchema: {}, config: {},
    });
    const account = this.accountToolItem();
    if (account) items.push(account);
    items.push({
      id: "resource:local-ai", kind: Kind.RESOURCE, name: "local-ai",
      plainName: "Local AI", plainLine: "Runs models on this computer for apps that think.",
      description: "A shared part that starts only when an app needs it.", reason: "", notes: "",
      required: false, selected: false, state: State.DEFERRED, stateDetail: "Only starts when an app needs it.", remediation: "",
      risk: "medium", privilege: "user", bundling: "optional", platforms: ["windows", "linux", "darwin"],
      costKnown: false, downloadBytes: 0n, installBytes: 0n,
      costNote: "Size is measured when an app asks for it.", operations: [],
      actionability: "Shared parts are managed with apps under Apps > Shared parts.",
      source: "catalog_resource", configSchema: {}, config: {},
    });
    for (const guard of this.guards()) {
      if (!["clock", "agent_session_containment", "host_hardening", "nvidia_driver"].includes(guard.name)) continue;
      const hasSettings = settingsOf(guard);
      const state = guardState(guard);
      items.push({
        id: `safeguard:${guard.name}`, kind: Kind.SAFEGUARD, name: guard.name,
        plainName: guard.plainName || "", plainLine: guard.plainLine || "",
        description: guard.description || "", reason: guard.reason || "", notes: "",
        required: Boolean(guard.required), selected: Boolean(guard.required) || guard.status === "opted_in",
        state, stateDetail: guard.detail || "", remediation: guard.remediation || "",
        risk: guard.risk || "low", privilege: guard.privilege || "user", bundling: "included",
        platforms: ["windows", "linux", "darwin"], costKnown: false, downloadBytes: 0n, installBytes: 0n,
        costNote: "Included with Vrooli. There is no separate download.", operations: hasSettings ? [Operation.SAFEGUARD_CONFIG] : [],
        actionability: hasSettings
          ? "Change these settings here or under Changes to this computer."
          : state === State.NOT_APPLICABLE
            ? "This safeguard is not needed on this computer, so there is nothing to change."
            : "This safeguard has no settings to change here.",
        source: "embedded_safeguard", configSchema: guard.configSchema || {}, config: guard.config || {},
      });
    }
    return items;
  }

  private items() {
    const items = this.baseItems();
    if (this.options.hostCatalog !== "large") return items;
    for (let at = 0; at < 44; at++) {
      const kind = [Kind.TOOL, Kind.RESOURCE, Kind.SAFEGUARD][at % 3] ?? Kind.TOOL;
      const state = EXTRA_STATES[at % EXTRA_STATES.length] ?? State.READY;
      const name = `${ADJECTIVES[at % ADJECTIVES.length]} ${NOUNS[at % NOUNS.length]} ${at + 1}`;
      items.push({
        id: `${kind === Kind.TOOL ? "tool" : kind === Kind.RESOURCE ? "resource" : "safeguard"}:extra-${at + 1}`,
        kind, name: `extra-${at + 1}`, plainName: `${name[0]?.toUpperCase() ?? ""}${name.slice(1)}`,
        plainLine: "An extra optional item for checking search, sorting and large lists.",
        description: "A larger catalog row used only by the local fixture.", reason: "", notes: "",
        required: false, selected: state === State.READY, state,
        stateDetail: state === State.READY ? "Ready on this computer." : state === State.MISSING ? "Not set up yet." : "",
        remediation: state === State.MISSING ? "Open its owner before changing it." : "",
        risk: at % 5 === 0 ? "high" : at % 2 === 0 ? "medium" : "low",
        privilege: at % 7 === 0 ? "admin" : "user", bundling: "optional",
        platforms: ["windows", "linux", "darwin"], costKnown: at % 4 === 0, downloadBytes: at % 4 === 0 ? BigInt(at + 1) * MB : 0n,
        installBytes: at % 4 === 0 ? BigInt(at + 2) * MB : 0n,
        costNote: at % 4 === 0 ? "Measured in the local fixture." : "Cost is not measured for this fixture row.",
        operations: [], actionability: "This row has no supported change in Advanced setup, so it only gives information.",
        source: kind === Kind.SAFEGUARD ? "embedded_safeguard" : "embedded_tool",
        configSchema: {}, config: {},
      });
    }
    return items;
  }

  private removalDigest(): string {
    return `media-remove-${this.removalEpoch}`;
  }

  private removalPlan() {
    const reviewSha256 = this.removalDigest();
    this.removalPlans.push({ reviewSha256 });
    return {
      reviewSha256, action: "remove", source: MediaSource.UNSPECIFIED, version: "9.1",
      archiveSha256: FFMPEG_9_1_SHA256, license: "GPL-3.0-or-later",
      downloadBytes: 0n, installBytes: 0n, costKnown: false,
      installDir: FFMPEG_9_1_DIR, files: ["ffmpeg.exe", "ffprobe.exe"],
      summary: "Removes only the verified FFmpeg 9.1 files (ffmpeg.exe and ffprobe.exe) and the Vrooli receipt from your own folder. Extra, changed, linked, system and unrelated files stay.",
      risk: "medium", privilege: "user", systemChanges: false, pathChanges: false, networkRequired: false,
      blockedReason: "", sourceNote: "Removes only the verified private copy. PATH and this computer's settings stay as they are.",
    };
  }

  handlers() {
    return {
      listHostCatalog: (request: { query?: string }) => {
        if (this.options.hostCatalogError === "unavailable") throw new ConnectError("The list of optional items did not answer.", Code.Unavailable);
        if (this.options.hostCatalogError === "permission_denied") throw new ConnectError("You may not read optional items here.", Code.PermissionDenied);
        const terms = (request.query ?? "").trim().toLowerCase().split(/\s+/).filter(Boolean);
        const items = this.items().filter((item) => {
          if (!terms.length) return true;
          const text = `${item.id} ${item.name} ${item.plainName} ${item.plainLine} ${item.description} ${item.reason}`.toLowerCase();
          return terms.every((term) => text.includes(term));
        });
        return { computer: this.computer(), items, catalogNote: this.options.hostCatalogNote ?? "" };
      },
      planPortableMedia: (request: { source?: MediaSource; archivePath?: string; operation?: MediaOperation }) => {
        const operation = request.operation ?? MediaOperation.UNSPECIFIED;
        if (![MediaOperation.UNSPECIFIED, MediaOperation.INSTALL, MediaOperation.REMOVE].includes(operation)) {
          throw new ConnectError("Unknown portable media operation.", Code.InvalidArgument);
        }
        if (operation === MediaOperation.REMOVE) {
          if (request.source !== undefined && request.source !== MediaSource.UNSPECIFIED) throw new ConnectError("Removal takes no source.", Code.InvalidArgument);
          if ((request.archivePath ?? "") !== "") throw new ConnectError("Removal takes no archive path.", Code.InvalidArgument);
          if (this.options.portableRemoval === "protected") throw new ConnectError("This copy has extra or changed files, so Vrooli will not remove it. Nothing was removed.", Code.FailedPrecondition);
          if (!this.installed) throw new ConnectError("Only a verified optional copy can be removed. Nothing was removed.", Code.FailedPrecondition);
          return { plan: this.removalPlan(), current: this.current() };
        }
        const source = request.source === MediaSource.LOCAL_ARCHIVE ? MediaSource.LOCAL_ARCHIVE : MediaSource.PINNED;
        const archivePath = source === MediaSource.LOCAL_ARCHIVE ? request.archivePath ?? "" : "";
        this.plans.push({ source, archivePath });
        if (source === MediaSource.LOCAL_ARCHIVE && !archivePath) throw new ConnectError("Choose a zip file on this computer.", Code.InvalidArgument);
        const action = this.action();
        const blocked = action === "blocked";
        const plan = {
          reviewSha256: this.digest(source, archivePath), action, source,
          version: "9.1", archiveSha256: FFMPEG_9_1_SHA256, license: "GPL-3.0-or-later",
          downloadBytes: source === MediaSource.LOCAL_ARCHIVE ? 0n : FFMPEG_9_1_DOWNLOAD,
          installBytes: FFMPEG_9_1_INSTALL, costKnown: true,
          installDir: FFMPEG_9_1_DIR,
          files: ["ffmpeg.exe", "ffprobe.exe"],
          summary: action === "keep"
            ? "FFmpeg 9.1 and FFprobe are already installed for your user account."
            : "Adds FFmpeg 9.1 and FFprobe in your own Vrooli folder for this user account. No system settings or PATH changes.",
          risk: "medium", privilege: "user", systemChanges: false, pathChanges: false,
          networkRequired: source === MediaSource.PINNED,
          blockedReason: blocked ? "These video tools are not available on this computer." : "",
          sourceNote: source === MediaSource.LOCAL_ARCHIVE
            ? "Exact FFmpeg 9.1 Essentials ZIP on this computer. Vrooli checks its fingerprint and size. Not a signature check."
            : `Exact FFmpeg 9.1 Essentials build from Gyan (${GYAN_FFMPEG_9_1}). Vrooli checks its fingerprint and size. Not a signature check.`,
        };
        return { plan, current: this.current() };
      },
      applyPortableMedia: (request: { source?: MediaSource; archivePath?: string; reviewSha256?: string; approve?: boolean; operation?: MediaOperation }) => {
        const operation = request.operation ?? MediaOperation.UNSPECIFIED;
        if (![MediaOperation.UNSPECIFIED, MediaOperation.INSTALL, MediaOperation.REMOVE].includes(operation)) {
          throw new ConnectError("Unknown portable media operation.", Code.InvalidArgument);
        }
        if (operation === MediaOperation.REMOVE) {
          if (request.source !== undefined && request.source !== MediaSource.UNSPECIFIED) throw new ConnectError("Removal takes no source.", Code.InvalidArgument);
          if ((request.archivePath ?? "") !== "") throw new ConnectError("Removal takes no archive path.", Code.InvalidArgument);
          this.removalApplies.push({ reviewSha256: request.reviewSha256 ?? "", approve: Boolean(request.approve) });
          if (!request.approve) throw new ConnectError("Separate approval is required before removing the video tools.", Code.InvalidArgument);
          if (this.options.portableRemoval === "protected") throw new ConnectError("This copy has extra or changed files, so Vrooli will not remove it. Nothing was removed.", Code.FailedPrecondition);
          if (!this.installed) throw new ConnectError("Only a verified optional copy can be removed. Nothing was removed.", Code.FailedPrecondition);
          if (this.options.portableRemoval === "stale_on_apply" && !this.removalChanged) {
            this.removalChanged = true;
            this.removalEpoch += 1;
            throw new ConnectError("The removal review is out of date because the computer changed. Review it again before removing.", Code.FailedPrecondition);
          }
          if (request.reviewSha256 !== this.removalDigest()) throw new ConnectError("The removal review is out of date. Review it again before removing.", Code.FailedPrecondition);
          this.installed = false;
          return { status: "removed", current: this.current() };
        }
        const source = request.source === MediaSource.LOCAL_ARCHIVE ? MediaSource.LOCAL_ARCHIVE : MediaSource.PINNED;
        const archivePath = source === MediaSource.LOCAL_ARCHIVE ? request.archivePath ?? "" : "";
        this.applies.push({ source, archivePath, reviewSha256: request.reviewSha256 ?? "", approve: Boolean(request.approve) });
        if (!request.approve) throw new ConnectError("Separate approval is required before installing the video tools.", Code.InvalidArgument);
        if (source === MediaSource.LOCAL_ARCHIVE && !archivePath) throw new ConnectError("Choose a zip file on this computer.", Code.InvalidArgument);
        if (this.options.portableMedia === "plan_blocked") throw new ConnectError("These video tools cannot be added on this computer.", Code.FailedPrecondition);
        if (this.options.portableMedia === "changed_on_apply" && !this.changed) {
          this.changed = true;
          this.epoch += 1;
          throw new ConnectError("The reviewed plan is out of date because the computer changed.", Code.FailedPrecondition);
        }
        if (request.reviewSha256 !== this.digest(source, archivePath)) throw new ConnectError("The reviewed plan is out of date. Review the video tools again before installing.", Code.FailedPrecondition);
        const already = this.installed;
        this.installed = true;
        return { status: already ? "already_installed" : "installed", current: this.current() };
      },
      planAccountTool: (request: { name?: string }) => {
        const name = (request.name ?? "").trim();
        if (!name) throw new ConnectError("A tool name is required.", Code.InvalidArgument);
        this.accountToolPlans.push({ name });
        if (this.options.accountTool === "plan_failed") throw new ConnectError("The tool could not be reviewed on this computer.", Code.Unavailable);
        return { plan: this.accountPlan() };
      },
      applyAccountTool: (request: { name?: string; reviewSha256?: string; approve?: boolean }) => {
        const name = (request.name ?? "").trim();
        const reviewSha256 = request.reviewSha256 ?? "";
        this.accountToolApplies.push({ name, reviewSha256, approve: Boolean(request.approve) });
        if (!request.approve) throw new ConnectError("Separate approval is required before adding the tool.", Code.InvalidArgument);
        if (!name) throw new ConnectError("A tool name is required.", Code.InvalidArgument);
        if (!this.options.accountTool) throw new ConnectError("That tool is not offered for your user account.", Code.NotFound);
        if (this.options.accountTool === "apply_failed") throw new ConnectError("The tool could not be added on this computer.", Code.FailedPrecondition);
        if (["stale", "changed_on_apply"].includes(this.options.accountTool) && !this.accountChanged) {
          this.accountChanged = true;
          this.accountEpoch += 1;
          throw new ConnectError("The reviewed plan is out of date because the computer changed.", Code.FailedPrecondition);
        }
        if (reviewSha256 !== this.accountDigest()) throw new ConnectError("The reviewed plan is out of date. Review the tool again before adding.", Code.FailedPrecondition);
        this.accountInstalled = true;
        const fresh = this.accountPlan();
        return { current: { ...fresh, action: "keep", downloadBytes: 0n } };
      },
      recheckPortableMedia: () => {
        this.rechecks += 1;
        return { current: this.current() };
      },
    };
  }
}
