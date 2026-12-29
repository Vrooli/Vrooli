import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { type HostRequirementSchema, HostService, SafeguardDisposition as Is } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { type App, type Computer, Mode, type SiteStatusSchema, type PlanChangeResponse, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { type HelperSchema, type Rule, RuleSchema, SetupService, SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { wish } from "../api/wishes";

const hours = (count: number): Timestamp => timestampFromDate(new Date(Date.now() - count * 3_600_000));

export interface FakeRulesOptions {
  apps?: number;
  /** Copies that keep the house safe: none, one nobody tried, or one that worked. The app for it may be missing. */
  copies?: "none" | "untried" | "proven" | "failedAfterSuccess" | "unknown";
  /** The coding agents that were found. */
  agents?: MessageInitShape<typeof HelperSchema>[];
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
  /** Every setting of a guard somebody saved. */
  readonly saved: { name: string; key: string; value: unknown }[] = [];
  practising = false;
  /** The words of every recovery sheet that was asked for. */
  readonly sheetWords: string[] = [];

  constructor(private readonly options: FakeRulesOptions, private readonly house: House) {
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
        goes: [{ label: "Starting with this computer", detail: "2 startup entries" }, { label: "The programs of Vrooli", detail: "14 programs" }],
        stays: [{ label: "What you made with your apps", detail: "It stays in your home folder" }],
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
      }),
      planLeaving: ({ scope, keepData }) => {
        const useScope = scope || "all";
        const apply = `vrooli uninstall --apply plan-1 --scope ${useScope}${keepData ? " --keep-data" : ""} --confirm-target studio-pc --break-glass-token-stdin`;
        return {
          computer: computer(), planId: "plan-1", planHash: "hash-1", reviewVersion: "review-1", hostname: "studio-pc",
          scope: useScope, keepData: Boolean(keepData),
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
    });
  };
}
