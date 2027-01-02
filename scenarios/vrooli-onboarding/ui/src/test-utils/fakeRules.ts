import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { WorkBackupService } from "@vrooli/proto-types/vrooli-onboarding/v1/backup/backup_pb";
import { type HostRequirementSchema, HostService, SafeguardDisposition as Is } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { type App, type Computer, Mode, type SiteStatusSchema, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { type HelperSchema, LeavingExecutionOutcome, type Rule, RuleSchema, SetupService, SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { wish } from "../api/wishes";
import { FakeHostCatalog, type FakeHostCatalogOptions } from "./fakeHostCatalog";

const hours = (count: number): Timestamp => timestampFromDate(new Date(Date.now() - count * 3_600_000));

export interface FakeRulesOptions extends FakeHostCatalogOptions {
  apps?: number;
  /** Copies that keep the house safe: none, one nobody tried, or one that worked. The app for it may be missing. */
  copies?: "none" | "untried" | "proven" | "failedAfterSuccess" | "unknown";
  /** The coding agents that were found. */
  agents?: MessageInitShape<typeof HelperSchema>[];
  /** This is the packaged app, so platform removal cannot be planned here. */
  desktopOnly?: boolean;
  /** A started removal plan that stopped partway and can be resumed. */
  resume?: boolean;
  /** Managed execution outcome for UI tests. Defaults to removed. */
  executeOutcome?: "removed" | "partial" | "blocked";
  /** Both stays and retained carry the same work items, as on the managed desktop path. */
  duplicateRetained?: boolean;
  /** Saving app data now: ready, no place, blocked preflight, or a partial run. */
  workBackup?: "ready" | "none" | "blocked" | "partial";
  /** What Data Backup Manager says about checking the saved app-data copy. */
  workCheck?: "never" | "checking" | "verified" | "older" | "failed" | "interrupted" | "unsupported" | "stale" | "no_copy" | "unavailable" | "unknown" | "lost";
}

/** The paragraph as the server keeps it. {braces} name a rule. */
const PARAGRAPH = "Vrooli {stays-on}. My apps are updated {updates}. If an update breaks an app, the old one comes back by itself. {copy}. Jobs are done by {work}. {trust}.";
/** Somebody can change it, here or in another app. */
const changeable = ({ choices, href }: Rule): boolean => choices.length > 0 || href !== "";

/** What the rules need to know of the house they belong to. */
export interface House {
  computer: () => Computer;
  site: () => MessageInitShape<typeof SiteStatusSchema>;
  /** The apps somebody has. */
  appIds: () => string[];
  /** An app by its id, here or on offer. */
  app: (id: string) => App | undefined;
  /** Something was changing, and did not get to its end. */
  interrupted: () => boolean;
  plan: (wishes: Wish[]) => PlanChangeResponse;
}

/** What people want from a computer, and the app that does it. */
const WANTS = [
  { id: "code", sentence: "Fix my code while I sleep", appId: "aquila", needsToStayOn: true },
  { id: "talk", sentence: "Type by talking", appId: "pan" },
  { id: "day", sentence: "Plan my day for me", appId: "day-plan", needsToStayOn: true },
  { id: "email", sentence: "Draft my email replies", appId: "letterbox", needsToStayOn: true },
  { id: "dinner", sentence: "Plan dinners and the shopping", appId: "nooch" },
  { id: "pictures", sentence: "Make pictures offline", appId: "no-such-app" },
];

const FINDINGS = [
  { id: "system", label: "Windows 11", known: true },
  { id: "memory", label: "64 GB of memory", detail: "48 GB free now", known: true },
  { id: "graphics-1", label: "A graphics card", detail: "RTX 4080", known: true },
  { id: "watching", label: "Keeping apps on", detail: "We could not see whether Vrooli keeps apps on.", known: false },
  { id: "helper-one", label: "Claude Code", detail: "Signed in", known: true },
];

type GuardInit = MessageInitShape<typeof HostRequirementSchema> & { name: string };
const GUARDS = (): GuardInit[] => [
  { name: "clock", required: true, description: "Keeps the clock right, so that signing in works", risk: "medium", disposition: Is.READY, status: "required" },
  { name: "tcp_tuning", required: true, description: "Helps long downloads to finish", risk: "medium", disposition: Is.READY, status: "required" },
  { name: "agent_session_containment", required: true, description: "Keeps agents from taking all the memory", risk: "low", disposition: Is.READY, status: "required", config: { memory_max_percent: 60 },
    configSchema: { type: "object", properties: { memory_max_percent: { type: "integer", minimum: 1, maximum: 100, default: 60, description: "The most memory agents may take, in percent" }, models: { type: "object" } } } },
  { name: "host_hardening", required: false, reason: "For Vega", description: "Writes down why the computer stopped", risk: "high", disposition: Is.CONTENT_MISMATCH, status: "opted_in", detail: "one line is different", remediation: "Run the setup again", config: {},
    configSchema: { type: "object", properties: { oops_policy: { type: "string", enum: ["panic-and-dump", "log-and-continue"], default: "panic-and-dump", description: "What to do after a fault" }, keep_going: { type: "boolean", default: false, description: "Go on after a small fault" } } } },
  ...["nvidia_driver", "netconsole", "remote_desktop_access", "login_keyring_unlock", "pstore_ramoops"].map((name): GuardInit => ({ name, description: "Vrooli can do this when an app needs it", risk: "high", disposition: Is.NOT_APPLICABLE, status: "optional" })),
];

/** The house rules in memory: the paragraph, the changes to the computer, the copy and the way out. */
export class FakeRules {
  readonly rules: Rule[];
  readonly guards = GUARDS();
  readonly hostCatalog: FakeHostCatalog;
  /** Every setting of a guard somebody saved. */
  readonly saved: { name: string; key: string; value: unknown }[] = [];
  practising = false;
  /** The words of every recovery sheet that was asked for. */
  readonly sheetWords: string[] = [];
  /** Every app-data backup start, with its exact preview digest and key. */
  readonly workStarts: { destinationId: string; planDigest: string; idempotencyKey: string }[] = [];
  /** Every practice check start, with its exact preview digest and key. */
  readonly workChecks: { destinationId: string; planDigest: string; idempotencyKey: string }[] = [];
  private workCheckStarted = false;

  constructor(private readonly options: FakeRulesOptions, private readonly house: House) {
    this.hostCatalog = new FakeHostCatalog(options, () => this.house.computer(), () => this.guards);
    this.rules = [
      { id: "stays-on", question: "Does it stay on?", value: "running", label: "stays on, also when I close it", firstDay: true },
      { id: "updates", question: "When do updates come?", firstDay: true, value: "sundays", label: "on Sundays at 04:00", choices: [
        { value: "sundays", label: "on Sundays at 04:00", detail: "One app at a time.", available: true },
        { value: "nightly", label: "every night at 04:00", detail: "One app at a time.", available: true },
        { value: "ask", label: "when I say so", detail: "You see what is waiting.", available: true },
      ] },
      { id: "copy", question: "Where does the copy go?", value: "some", label: "A copy goes to the office shelf", href: "http://localhost:9/copies" },
      { id: "work", question: "Who does the work?", value: "one", label: "Claude Code", href: "http://localhost:9/profiles" },
      { id: "trust", question: "Who is Vrooli set up for?", value: "personal", label: "Vrooli is set up for personal use", firstDay: true },
    ].map((rule) => create(RuleSchema, rule));
  }

  name = (id: string): string | undefined => this.rules.find((rule) => rule.id === id)?.question;
  value = (id: string): string => this.rules.find((rule) => rule.id === id)?.value ?? "";
  set(id: string, value: string): void {
    const rule = this.rules.find((one) => one.id === id);
    const choice = rule?.choices.find((one) => one.value === value);
    if (rule && choice) [rule.value, rule.label] = [value, choice.label];
  }

  /** As the server writes it: a rule nobody can change becomes plain words. */
  private paragraph(): { piece: { case: "text" | "ruleId"; value: string } }[] {
    const plain = PARAGRAPH.replace(/\{([a-z-]+)\}/g, (mark, id: string) => { const rule = this.rules.find((one) => one.id === id); return !rule || changeable(rule) ? mark : rule.label; });
    return plain.split(/\{([a-z-]+)\}/).map((value, at) => ({ piece: { case: at % 2 ? "ruleId" : "text", value } }));
  }

  routes = (router: ConnectRouter): void => {
    const { computer, appIds, app, interrupted, plan } = this.house;
    const { apps = 6, copies = "untried" } = this.options;
    router.service(HostService, {
      ...this.hostCatalog.handlers(),
      listHostRequirements: () => ({ computer: computer(), safeguards: apps ? this.guards : [] }),
      patchHostSafeguardConfig: ({ safeguardName, configKey, value }) => {
        const guard = this.guards.find((one) => one.name === safeguardName);
        if (!guard) throw new ConnectError("There is no such change", Code.NotFound);
        const plain = value?.kind.value;
        if (typeof plain !== "string" && typeof plain !== "number" && typeof plain !== "boolean") throw new ConnectError("Expected a scalar setting", Code.InvalidArgument);
        this.saved.push({ name: safeguardName, key: configKey, value: plain });
        guard.config = { ...guard.config, [configKey]: plain };
        return { status: "saved" };
      },
    });
    router.service(WorkBackupService, {
      getWorkBackup: () => ({
        computer: computer(), available: true, hasWork: true,
        trouble: this.options.workBackup === "none" ? "No place for a copy is set up yet." : "",
        destinations: this.options.workBackup === "none" ? [] : [{ id: "usb", name: "USB disk" }],
        manageHref: "http://localhost:9/copies",
        restoreHref: "http://localhost:9/restores",
      }),
      getWorkBackupCheck: () => {
        const state = this.options.workCheck === "lost" ? "never" : (this.options.workCheck ?? "never");
        const base = {
          computer: computer(), available: true, saved: true, destinationId: "usb",
          destinationName: "USB disk", savedAt: hours(5), latestSnapshotId: "snap-2",
        };
        if (this.workCheckStarted) {
          return { ...base, status: "checking", checkId: "work-check", canCheck: false, reason: "A check is already running." };
        }
        switch (state) {
        case "verified": return { ...base, status: "verified", verifiedAt: hours(2), verifiedSnapshotId: "snap-2", current: true, canCheck: true };
        case "older": return { ...base, status: "verified", verifiedAt: hours(30), verifiedSnapshotId: "snap-1", current: false, canCheck: true };
        case "failed": return { ...base, status: "failed", message: "The drive disconnected.", nextAction: "Reconnect it.", verifiedAt: hours(30), verifiedSnapshotId: "snap-1", canCheck: true };
        case "interrupted": return { ...base, status: "interrupted", message: "The test was interrupted.", nextAction: "Try again.", canCheck: true };
        case "unsupported": return { computer: computer(), available: false, saved: false, status: "unsupported", message: "This backup app cannot check saved copies on this computer." };
        case "stale": return { computer: computer(), available: true, saved: false, status: "stale", message: "The app data backup item points somewhere else.", reason: "The app data backup item points somewhere else." };
        case "no_copy": return { computer: computer(), available: true, saved: false, status: "no_copy", reason: "Save your app data first, then check the saved copy." };
        case "unavailable": return { computer: computer(), available: false, saved: false, status: "unavailable", message: "The app that keeps copies does not answer, so we cannot check the saved copy." };
        case "unknown": return { ...base, status: "unknown", message: "The backup app reported a check state this version does not understand.", canCheck: false };
        case "checking": return { ...base, status: "checking", checkId: "work-check", canCheck: false, reason: "A check is already running." };
        default: return { ...base, status: "never", canCheck: true };
        }
      },
      startWorkBackupCheck: (request) => {
        this.workChecks.push({ destinationId: request.destinationId, planDigest: request.planDigest, idempotencyKey: request.idempotencyKey });
        if (this.options.workCheck === "lost" && this.workChecks.length === 1) {
          throw new ConnectError("The backup app did not answer.", Code.Unavailable);
        }
        this.workCheckStarted = true;
        return { computer: computer(), checkId: "work-check", reused: this.workChecks.length > 1 };
      },
      planWorkBackup: ({ destinationId }) => ({
        computer: computer(), destinationId: destinationId || "usb", destinationName: "USB disk", targetLabel: "Your app data",
        sentence: "Save your app data to USB disk. A manual-only backup for your app data is created for this place.",
        planDigest: "work-plan", createsPlan: true, blocked: this.options.workBackup === "blocked",
        reason: this.options.workBackup === "blocked" ? "The backup place is locked." : "",
        warnings: this.options.workBackup === "blocked" ? ["The backup place is locked."] : [],
      }),
      startWorkBackup: (request) => {
        this.workStarts.push({ destinationId: request.destinationId, planDigest: request.planDigest, idempotencyKey: request.idempotencyKey });
        return { computer: computer(), runId: "work-run", reused: this.workStarts.length > 1 };
      },
      getWorkBackupRun: () => ({
        computer: computer(), runId: "work-run", planId: "work-plan", status: this.options.workBackup === "partial" ? "partial" : "complete",
        finished: true, succeeded: this.options.workBackup !== "partial",
        message: this.options.workBackup === "partial" ? "Some of your app data could not be saved. The rest is saved." : "Your app data is saved.",
        outcomes: this.options.workBackup === "partial"
          ? [{ label: "Your app data", status: "saved" }, { label: "Your app data", status: "failed", reason: "The drive disconnected." }]
          : [{ label: "Your app data", status: "saved" }],
      }),
    });
    router.service(SetupService, {
      getSetup: () => ({
        computer: computer(), revision: "1", standing: interrupted() ? SetupStanding.INTERRUPTED : appIds().length ? SetupStanding.SET_UP : SetupStanding.NEW,
        site: this.house.site(), findings: FINDINGS,
        helpers: this.options.agents ?? [{ id: "one", name: "Claude Code", signedIn: true, cost: "Uses the plan you already pay for." }],
        paragraph: this.paragraph(),
        rules: this.rules.filter(changeable), moreRules: this.rules.filter((rule) => !changeable(rule)),
      }),
      exportSetup: () => ({ computer: computer(), setup: { apps: appIds().map((appId) => ({ appId })), rules: { updates: this.value("updates") } } }),
      listWants: () => ({ computer: computer(), site: this.house.site(), wants: WANTS.map((want) => {
        const found = app(want.appId);
        return { ...want, available: found !== undefined, eligibility: found?.eligibility, downloadBytes: found?.downloadBytes, appName: found?.name ?? "", room: found?.room, whyNot: found ? "" : "The app for this is not on this computer." };
      }) }),
      planSetup: ({ setup }) => plan([
        ...WANTS.filter((want) => setup?.wants.includes(want.id) && !appIds().includes(want.appId)).map(({ appId, needsToStayOn }) => wish.mode(appId, needsToStayOn ? Mode.ALWAYS_ON : Mode.WHEN_NEEDED)),
        ...Object.entries(setup?.rules ?? {}).map(([id, value]) => wish.rule(id, value)),
      ]),
      makeRecoverySheet: ({ words }) => {
        this.sheetWords.push(words);
        return { computer: computer(), file: new TextEncoder().encode("locked"), fileName: "vrooli-keys-2026-01-02.recovery", keyCount: 3, madeAt: hours(0) };
      },
      getRecovery: () => {
        const available = copies !== "unknown";
        const tested = copies === "proven" || copies === "failedAfterSuccess";
        const there = copies === "untried" || tested;
        return {
          computer: computer(), available, destination: there ? "The office shelf, locked" : "", lastCopyAt: there ? hours(5) : undefined, practicedAt: tested ? hours(30) : undefined,
          practiceRunning: this.practising, trouble: copies === "none" ? "No automatic backup is scheduled to a known destination." : copies === "failedAfterSuccess" ? "The last practice did not work." : "", manageHref: available ? "http://localhost:9/copies" : "",
        };
      },
      startPracticeRestore: () => {
        this.practising = true;
        return { started: true };
      },
      getLeaving: () => ({
        computer: computer(),
        desktopOnly: Boolean(this.options.desktopOnly),
        blocked: this.options.desktopOnly ? "Fallback desktop reason from the API." : "",
        goes: [{ label: "Starting with this computer", detail: "2 startup entries" }, { label: "The programs of Vrooli", detail: "14 programs" }],
        stays: this.options.duplicateRetained
          ? [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }]
          : [{ label: "What you made with your apps", detail: "It stays in your home folder" }],
        retained: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
        cannotUndo: apps ? [{ label: "tcp tuning", detail: "Helps long downloads to finish" }] : [],
        unsupported: [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
        recovery: [{ label: "Close Vrooli and every app", detail: "Close apps before running the line." }],
        reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
        command: "vrooli uninstall --plan --scope all --confirm-target studio-pc",
        hostname: "studio-pc",
        scope: "all",
        reclaimableBytes: BigInt(120000000),
        retainedBytes: BigInt(4096),
        resume: this.options.resume ? {
          planId: "plan-1", reviewVersion: "review-1", planHash: "hash-1", hostname: "studio-pc", scope: "all", keepData: true,
          partial: true, retryable: true,
          goes: [{ label: "File cache", detail: "/home/me/.vrooli/cache" }],
          removed: [{ label: "Vrooli program vrooli", detail: "/home/me/.vrooli/bin/vrooli" }],
          remaining: [{ label: "File cache", detail: "/home/me/.vrooli/cache" }],
          notChecked: [],
          retained: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
          recovery: [{ label: "Close Vrooli and every app", detail: "Close apps before running the line." }],
          reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
          reclaimableBytes: BigInt(120000000), retainedBytes: BigInt(4096),
          note: "A previous removal stopped before every frozen entry was observed gone.",
        } : undefined,
      }),
      planLeaving: ({ scope, keepData }) => {
        const useScope = scope || "all";
        const apply = `vrooli uninstall --apply plan-1 --scope ${useScope}${keepData ? " --keep-data" : ""} --confirm-target studio-pc --break-glass-token-stdin`;
        return {
          computer: computer(), planId: "plan-1", planHash: "hash-1", reviewVersion: "review-1", hostname: "studio-pc",
          scope: useScope, keepData,
          goes: [{ label: "Vrooli program vrooli", detail: "/home/me/.vrooli/bin/vrooli" }],
          putBack: [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
          stays: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
          cannotUndo: [{ label: "tcp tuning", detail: "Helps long downloads to finish" }],
          unsupported: [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
          recovery: [{ label: "Close Vrooli and every app", detail: "Close apps before running the line." }],
          reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
          reclaimableBytes: BigInt(120000000), retainedBytes: BigInt(4096),
          applyCommand: apply,
          verifyCommand: `vrooli uninstall --verify plan-1 --scope ${useScope} --confirm-target studio-pc`,
        };
      },
      confirmLeaving: ({ planId, reviewVersion, confirmName, keepData }) => {
        if (confirmName !== "studio-pc") throw new ConnectError("The name did not match the live hostname.", Code.FailedPrecondition);
        const useScope = "all";
        return {
          computer: computer(), planId, planHash: "hash-1", reviewVersion, recheck: "The plan, ownership record, disk state and options still match.",
          applyCommand: `vrooli uninstall --apply ${planId} --scope ${useScope}${keepData ? " --keep-data" : ""} --confirm-target studio-pc --break-glass-token-stdin`,
          verifyCommand: `vrooli uninstall --verify ${planId} --scope ${useScope} --confirm-target studio-pc`,
          goes: [{ label: "Vrooli program vrooli", detail: "/home/me/.vrooli/bin/vrooli" }],
          stays: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
          unsupported: [], recovery: [], reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
          reclaimableBytes: BigInt(120000000),
        };
      },
      executeLeaving: ({ planId, reviewVersion, confirmName, keepData, scope, approveIrreversible }) => {
        if (!approveIrreversible) throw new ConnectError("Separate approval of irreversible removal is required.", Code.InvalidArgument);
        if (confirmName !== "studio-pc") throw new ConnectError("The name did not match the live hostname.", Code.FailedPrecondition);
        const partial = this.options.executeOutcome === "partial";
        const blocked = this.options.executeOutcome === "blocked";
        if (blocked) {
          return {
            computer: computer(), planId, planHash: "hash-1", reviewVersion, hostname: "studio-pc", scope: scope || "all", keepData,
            complete: false, retryable: false, outcome: LeavingExecutionOutcome.BLOCKED,
            message: "This package cannot remove the platform from inside the app.",
            desktopOnly: true, blocked: "Use your computer’s settings to remove the Vrooli app.",
            retained: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
            reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
          };
        }
        return {
          computer: computer(), planId, planHash: "hash-1", reviewVersion, hostname: "studio-pc", scope: scope || "all", keepData,
          complete: !partial, retryable: partial,
          outcome: partial ? LeavingExecutionOutcome.PARTIAL : LeavingExecutionOutcome.REMOVED,
          message: partial ? "Removal stopped before every frozen entry was observed gone. Review what remains, then try the same plan again." : "Removal finished. Every frozen entry was observed gone and your kept items remain.",
          removed: [{ label: "Vrooli program vrooli", detail: "/home/me/.vrooli/bin/vrooli" }],
          remaining: partial ? [{ label: "File cache", detail: "/home/me/.vrooli/cache" }] : [],
          notChecked: [],
          retained: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
          stays: this.options.duplicateRetained
            ? [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }]
            : [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
          unsupported: [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
          recovery: [{ label: "Close Vrooli and every app", detail: "Close apps before running the line." }],
          reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
          reclaimableBytes: BigInt(120000000), retainedBytes: BigInt(4096),
          applyCommand: partial ? `vrooli uninstall --apply ${planId} --scope ${scope || "all"} --keep-data --confirm-target studio-pc --break-glass-token-stdin` : "",
          verifyCommand: partial ? `vrooli uninstall --verify ${planId} --scope ${scope || "all"} --confirm-target studio-pc` : "",
        };
      },
      verifyLeaving: ({ planId, reviewVersion, keepData, scope }) => ({
        computer: computer(), planId, planHash: "hash-1", reviewVersion, hostname: "studio-pc", scope: scope || "all", keepData,
        complete: true, retryable: false, message: "Every frozen entry was observed gone.",
        removed: [{ label: "Vrooli program vrooli", detail: "/home/me/.vrooli/bin/vrooli" }],
        remaining: [], notChecked: [],
        retained: [{ label: "Your work apps", detail: "Kept in your home folder", bytes: BigInt(4096) }],
        unsupported: [{ label: "Left in place curl", detail: "Was here before Vrooli" }],
        recovery: [{ label: "Close Vrooli and every app", detail: "Close apps before running the line." }],
        reinstall: [{ label: "Install Vrooli again", detail: "Download it again from vrooli.com." }],
        reclaimableBytes: BigInt(120000000), retainedBytes: BigInt(4096),
      }),
    });
  };
}
