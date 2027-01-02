import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { kinds as KINDS } from "@vrooli/house-world";
import { HouseService, Light, type World, WorldSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import {
  type App, AppSchema, AppState, type Attention, AttentionSchema, type Change, ChangeKind, ChangeSchema, ComputerSchema, KeptDataSchema, LibraryService, type Link, LiftKind, type LiftSchema, LinkSchema,
  type Memory, MemorySchema, Mode, Origin, type Part, PartSchema, PartState, PackageProvenanceSchema, PackageSourceOfferSchema, type PlanChangeResponse, PlanChangeResponseSchema, Shelf, type SiteStatusSchema, type Step, StepSchema, StepState, UpdateState, type Wish, WishSchema,
} from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { Level } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { lifted, subjectOf } from "../api/wishes";
import { FakeComputers, type FakeComputersOptions, type OtherComputer } from "./fakeComputers";
import { FakeJobs, type FakeJobsOptions } from "./fakeJobs";
import { FakeGitSource, type FakeGitSourceOptions } from "./fakeGitSource";
import { FakeKeys } from "./fakeKeys";
import { FakeLiveChanges, type LiveChangesMode } from "./fakeLiveChanges";
import { FakeManaged, type FakeManagedOptions } from "./fakeManaged";
import { FakeFullSetup, type FakeFullSetupOptions } from "./fakeFullSetup";
import { FakeQuestions, type FakeQuestionsOptions } from "./fakeQuestions";
import { FakeReleaseDiscovery, type FakeReleaseDiscoveryOptions } from "./fakeReleaseDiscovery";
import { FakeRules, type FakeRulesOptions } from "./fakeRules";
import { FakeSupport, type FakeSupportOptions } from "./fakeSupport";

const MB = 1024n * 1024n;
const GB = 1024n * MB;
const HERE = [Shelf.YOURS, Shelf.HELPER, Shelf.PUT_AWAY, Shelf.CORE];

const ago = (days: number, hours = 0): Timestamp => timestampFromDate(new Date(Date.now() - (days * 24 + hours) * 3_600_000));

type AppInit = Exclude<MessageInitShape<typeof AppSchema>, App>;

/** The house of the design's pictures: six apps, a full attic, three that keep it standing. Every name and number here is made up. */
const FEW: AppInit[] = [
  { id: "aquila", name: "Aquila", line: "All your agents, one window", mode: Mode.ALWAYS_ON, state: AppState.ON, memoryBytes: 305n * MB, lastOpenedAt: ago(0), room: { kind: "workbench", alternatives: ["crew", "engine", "watch"] } },
  { id: "pan", name: "Pan", line: "Type and listen by voice", mode: Mode.WHEN_NEEDED, state: AppState.ASLEEP, lastOpenedAt: ago(1), room: { kind: "sound", alternatives: ["press", "gadget"] } },
  { id: "day-plan", name: "Day Plan", line: "A day you can keep to", mode: Mode.ALWAYS_ON, state: AppState.ON, memoryBytes: 90n * MB, lastOpenedAt: ago(0), room: { kind: "plan", alternatives: ["books"] }, update: UpdateState.CHANGED_HERE },
  { id: "letterbox", name: "Letterbox", line: "Sorts email, drafts replies", mode: Mode.ALWAYS_ON, state: AppState.ON, memoryBytes: 140n * MB, lastOpenedAt: ago(1), room: { kind: "post", alternatives: ["press"] }, update: UpdateState.AVAILABLE },
  { id: "nooch", name: "Nooch", line: "Plans meals and shopping", mode: Mode.WHEN_NEEDED, state: AppState.ASLEEP, lastOpenedAt: ago(3), room: { kind: "cook", alternatives: ["plan"] }, update: UpdateState.WITHDRAWN },
  { id: "vega", name: "Vega", line: "Which machine has room?", mode: Mode.ALWAYS_ON, state: AppState.ON, memoryBytes: 160n * MB, lastOpenedAt: ago(9), room: { kind: "watch", alternatives: ["lab"] }, update: UpdateState.AVAILABLE },
];
const AROUND: AppInit[] = [
  { id: "book-room", name: "Book Room", line: "Check a book before it prints", shelf: Shelf.PUT_AWAY, mode: Mode.PUT_AWAY, state: AppState.ASLEEP, room: { kind: "press" } },
  { id: "record-shelf", name: "Record Shelf", line: "Plays what you will like", shelf: Shelf.PUT_AWAY, mode: Mode.PUT_AWAY, state: AppState.ASLEEP, room: { kind: "sound" } },
  { id: "tunnel", name: "Tunnel", line: "The way in from outside", shelf: Shelf.HELPER, mode: Mode.WHEN_NEEDED, state: AppState.ASLEEP, cameWith: ["Letterbox", "Pan"], room: { kind: "wires" } },
  { id: "front-door", name: "Front Door", line: "The house itself", shelf: Shelf.CORE, mode: Mode.ALWAYS_ON, state: AppState.ON, lock: { reason: "You are looking at it" }, hasScreen: false },
  { id: "key-cabinet", name: "Key Cabinet", line: "Keeps your keys", shelf: Shelf.CORE, mode: Mode.ALWAYS_ON, state: AppState.ON, lock: { reason: "Without it, no app can sign in" }, room: { kind: "vault" } },
  { id: "night-watch", name: "Night Watch", line: "Starts what stops", shelf: Shelf.CORE, mode: Mode.ALWAYS_ON, state: AppState.ON, lock: { reason: "It starts what stops" }, hasScreen: false },
];
const OFFERS: AppInit[] = [
  { id: "paint-box", name: "Paint Box", line: "Make and fix pictures", origin: Origin.SITE, downloadBytes: 40n * MB, room: { kind: "paint" } },
  { id: "film-room", name: "Film Room", line: "Keep, review and make videos", origin: Origin.SITE, downloadBytes: 60n * MB, room: { kind: "film" } },
  { id: "worlds", name: "Worlds", line: "See who needs you", origin: Origin.BUNDLED, room: { kind: "crew" } },
  { id: "rigel", name: "Rigel", line: "See and undo code changes", origin: Origin.SITE, downloadBytes: 40n * MB, room: { kind: "workbench" } },
  { id: "chimesail", name: "Chimesail", line: "Alerts on the right device", origin: Origin.SITE, downloadBytes: 40n * MB, room: { kind: "watch" } },
  { id: "song-room", name: "Song Room", line: "Make songs on this computer", origin: Origin.SITE, downloadBytes: 80n * MB, room: { kind: "sound" } },
  { id: "paper-tray", name: "Paper Tray", line: "Read and search your papers", origin: Origin.BUNDLED, room: { kind: "store" } },
  { id: "mushroom-log", name: "Mushroom Log", line: "Find and log wild mushrooms from photos", origin: Origin.OWN, room: { kind: "garden" } },
];
const RAW: AppInit[] = [
  { id: "half-built", name: "Half Built", line: "Does one thing, sometimes", shelf: Shelf.UNFINISHED, origin: Origin.BUNDLED, room: { kind: "lab" } },
  { id: "old-idea", name: "Old Idea", line: "An experiment from last year", shelf: Shelf.UNFINISHED, origin: Origin.BUNDLED, room: { kind: "study" } },
];

interface PartInit extends Omit<Exclude<MessageInitShape<typeof PartSchema>, Part>, "neededBy" | "id"> {
  id: string;
  needs?: string[];
  likes?: string[];
}
const PARTS: PartInit[] = [
  { id: "records", name: "Records", product: "PostgreSQL", job: "store", state: PartState.AWAKE, memoryBytes: 40n * MB, memoryLimitBytes: 1n * GB, needs: ["letterbox"] },
  { id: "local-ai", name: "Local AI", product: "Ollama", job: "think", state: PartState.AWAKE, memoryBytes: 510n * MB, memoryLimitBytes: 8n * GB, likes: ["aquila", "pan", "vega"] },
  { id: "speech", name: "Speech", product: "Whisper", job: "speech", state: PartState.AWAKE, memoryBytes: 650n * MB, memoryLimitBytes: 2n * GB, needs: ["pan"] },
  { id: "vault", name: "Vault", product: "Vault", job: "store", state: PartState.AWAKE, memoryBytes: 60n * MB, memoryLimitBytes: 512n * MB, needs: ["key-cabinet"] },
  { id: "old-search", name: "Old search", product: "Solr", job: "read", state: PartState.ASLEEP, memoryLimitBytes: 1n * GB },
  { id: "song-maker", name: "Song models", product: "ACE-Step", job: "make", state: PartState.NOT_INSTALLED, memoryLimitBytes: 128n * GB, needs: ["song-room"] },
];
const TOOLS = Array.from({ length: 30 }, (_, i) => ({ id: `tool-${i}`, name: `Tool ${i + 1}`, line: i ? "Does one small thing" : "Cuts films into pieces", installed: i !== 3, neededBy: i ? [] : [{ id: "film-room", name: "Film Room", required: true }] }));
const MORE_PARTS = ["store", "think", "speech", "make", "read", "link", "whole"];

export interface FakeOptions extends FakeRulesOptions, FakeJobsOptions, FakeComputersOptions, FakeSupportOptions, FakeQuestionsOptions, FakeManagedOptions, FakeFullSetupOptions, FakeGitSourceOptions, FakeReleaseDiscoveryOptions {
  /** How many apps a person has. 0, 6, 100 and 500 are the sizes that matter. */
  apps?: number;
  /** Records stops, and everything that cannot work without it. */
  trouble?: boolean;
  /** The key store does not answer. */
  locked?: boolean;
  /** The site does not answer. */
  offline?: boolean;
  /** Apps whose step does not work out. */
  stuck?: string[];
  /** Steps finished at each question. Everything at once unless told otherwise. */
  stepsPerLook?: number;
  target?: string;
  name?: string;
  /** The caller may look here, and nothing else. */
  lookOnly?: boolean;
  viaTunnel?: boolean;
  /** Somebody closed the window while apps were moving in. */
  interrupted?: boolean;
  /** What was made with each app, and the copies of it that are kept. */
  made?: Record<string, Pick<MessageInitShape<typeof ChangeSchema>, "data" | "keptReleases">>;
  /** Apps whose new version was used here and then failed. */
  failedBefore?: string[];
  /** Apps that were removed, with the copies that are still here. */
  left?: { id: string; name: string; retainedBytes?: bigint; copies: MessageInitShape<typeof KeptDataSchema>[] }[];
  /** Hours since this computer fell asleep. It only says what it said then. */
  asleep?: number;
  world?: MessageInitShape<typeof WorldSchema>;
  /** A look that stayed for the last night. */
  night?: MessageInitShape<typeof WorldSchema>;
  /** The verified package a link or local file offers. */
  sourceOffer?: MessageInitShape<typeof PackageSourceOfferSchema>;
  /** Where an installed package came from. */
  sourceProvenance?: MessageInitShape<typeof PackageProvenanceSchema>;
  /** Inspecting any source is refused with this sentence. */
  sourceRefusal?: string;
  /** The caller-and-target hint that this app's published shared workspace may be opened. Never a grant. */
  canOpenSharedDataset?: boolean;
  /** What a connected computer answers when a shared workspace is requested. */
  shared?: { url?: string; state?: AppState; desktopWindow?: boolean; refusal?: string; code?: Code };
  /** Whether the change feed is available. Defaults to an older server without it. */
  liveChanges?: LiveChangesMode;
}

/** The library of another computer, as seen from here. It can be changed only when both computers allow it. */
const optionsThere = (options: FakeOptions, { id, name, apps, asleep, level = Level.ANYTHING, world, fake }: OtherComputer): FakeOptions => ({ ...options, others: undefined, apps, asleep, world, target: id, name, lookOnly: options.lookOnly || level !== Level.ANYTHING, trouble: false, question: undefined, ...fake });

/** One library for each other computer. A limit that is lifted or set here is felt there. */
export function librariesThere(here: FakeLibrary): Record<string, FakeLibrary> {
  const there = Object.fromEntries((here.options.others ?? []).map((other) => [other.id, new FakeLibrary(optionsThere(here.options, other))]));
  here.computers.onLevel = (target, level) => { const library = there[target]; if (library) library.options.lookOnly = here.options.lookOnly || level !== Level.ANYTHING; };
  return there;
}

interface Run {
  steps: Step[];
  wishes: Wish[];
  undo: Wish[];
  startedAt: Timestamp;
}

const isFinished = (run: Run): boolean => run.steps.every((step) => step.state !== StepState.WAITING && step.state !== StepState.WORKING);

const NOUNS = ["Lamp", "Kettle", "Harbour", "Ladder", "Orchard", "Compass", "Lantern", "Bridge", "Garden", "Anvil", "Parcel", "Meadow", "Beacon", "Loom", "Quarry", "Ferry", "Attic", "Pantry", "Signal", "Tower"];
const WHAT = ["Small", "Quiet", "Bright", "Slow", "Old", "Blue", "Round", "Plain", "Early", "Open", "Tall", "Warm", "Quick", "Far", "Deep", "Soft", "Clear", "Late", "Wide", "Kind", "Fair", "Bold", "Calm", "Neat", "Young", "Light"];

/** Many apps, always the same ones. */
function crowd(count: number): AppInit[] {
  return Array.from({ length: count }, (_, i) => {
    const on = i % 7 === 0;
    return {
      id: `made-up-${i}`,
      name: `${WHAT[i % WHAT.length] ?? ""} ${NOUNS[Math.floor(i / WHAT.length) % NOUNS.length] ?? ""}`,
      line: "One of many",
      mode: on ? Mode.ALWAYS_ON : Mode.WHEN_NEEDED,
      state: on ? AppState.ON : AppState.ASLEEP,
      memoryBytes: on ? 30n * MB : undefined,
      lastOpenedAt: ago((i * 13) % 100),
      room: { kind: KINDS[(i * i + i) % KINDS.length]?.id ?? "study" },
    };
  });
}

const wishOf = (wish: MessageInitShape<typeof WishSchema>["wish"]): Wish => create(WishSchema, { wish });

/** A whole library in memory. It keeps the promises of the contract, so the screens can be tried against it. */
export class FakeLibrary {
  readonly apps = new Map<string, App>();
  readonly parts = new Map<string, Part>();
  readonly runs = new Map<string, Run>();
  /** Every wish somebody said yes to, in order. */
  readonly granted: Wish[] = [];
  /** Every open request this computer received, ordinary or shared. */
  readonly openRequests: { appId: string; sharedDataset: boolean }[] = [];
  readonly target: string;
  readonly keys: FakeKeys;
  readonly rules: FakeRules;
  readonly jobs: FakeJobs;
  readonly questions: FakeQuestions;
  readonly computers: FakeComputers;
  readonly liveChanges: FakeLiveChanges;
  readonly support: FakeSupport;
  readonly managed: FakeManaged;
  readonly fullSetup: FakeFullSetup;
  readonly release: FakeReleaseDiscovery;
  readonly gitSource: FakeGitSource;
  trying?: World;
  wentHome?: World;
  world: World;
  private worldMayBeSaved: Promise<void> | undefined;
  options: FakeOptions;
  /** Says no to the next yes, with this. */
  refuse?: ConnectError;
  beforeOverviewReply?: () => Promise<void>;
  /** Holds a plan request open so a person can act while a plan is refreshed. */
  beforePlanReply?: () => Promise<void>;
  private revision = 1;
  private readonly plans = new Map<string, Wish[]>();

  constructor(options: FakeOptions = {}) {
    this.options = options;
    this.target = options.target ?? "local";
    this.keys = new FakeKeys(options, this.computer);
    this.jobs = new FakeJobs(options);
    this.questions = new FakeQuestions(options, this.computer);
    this.support = new FakeSupport(options, this.computer);
    this.managed = new FakeManaged(options, this.computer);
    this.fullSetup = new FakeFullSetup(options, this.computer);
    this.release = new FakeReleaseDiscovery(this.computer, options);
    this.gitSource = new FakeGitSource(options, (planId) => {
      this.plans.set(planId, [wishOf({ case: "addApp", value: { appId: "paint-box" } })]);
    });
    this.computers = new FakeComputers(options, {
      name: options.name ?? "Studio PC", apps: () => this.here().filter(this.hasRoom).length, say: (wishes) => this.plan(wishes).changes.map((change) => change.sentence).join(". "),
    });
    this.computers.managed = this.managed;
    this.liveChanges = new FakeLiveChanges(options.liveChanges);
    this.rules = new FakeRules(options, {
      computer: this.computer, site: () => this.site(), appIds: () => this.here().filter(this.hasRoom).map((app) => app.id), app: (id) => this.apps.get(id),
      interrupted: () => [...this.runs.values()].some((run) => !isFinished(run)), plan: this.answerPlan,
    });
    this.wentHome = options.night && create(WorldSchema, options.night);
    this.world = create(WorldSchema, { house: "town", place: "hills", light: Light.NIGHT, ...options.world });
    const count = options.apps ?? 6;
    const yours = [...FEW, ...crowd(Math.max(0, count - FEW.length))].slice(0, count);
    const lists: [AppInit[], AppInit][] = [
      [yours, { shelf: Shelf.YOURS, origin: Origin.PACKAGE, hasScreen: true }],
      [count ? AROUND : AROUND.filter((app) => app.shelf === Shelf.CORE), { origin: Origin.BUNDLED, hasScreen: true }],
      [FEW.slice(count).map(({ id, name, line, room }) => ({ id, name, line, room })), { shelf: Shelf.AVAILABLE, origin: Origin.BUNDLED, hasScreen: true }],
      [OFFERS, { shelf: Shelf.AVAILABLE, hasScreen: true }],
      [count > FEW.length ? [...RAW, ...crowd(40).map((app) => ({ ...app, id: `raw-${app.id ?? ""}`, shelf: Shelf.UNFINISHED, state: AppState.UNSPECIFIED, mode: Mode.UNSPECIFIED, memoryBytes: undefined, lastOpenedAt: undefined }))] : RAW, { hasScreen: true }],
    ];
    for (const [list, common] of lists) for (const app of list) this.apps.set(app.id ?? "", create(AppSchema, { update: UpdateState.CURRENT, ...common, ...app }));
    this.settle();
    const extra = count > 24 ? Array.from({ length: 16 }, (_, i): PartInit => ({
      id: `part-${i}`, name: `Engine ${i + 1}`, product: `Product ${i + 1}`, job: MORE_PARTS[i % MORE_PARTS.length], state: i % 3 ? PartState.ASLEEP : PartState.AWAKE, memoryLimitBytes: 2n * GB,
      likes: i < 13 ? [`made-up-${i}`, `made-up-${i + 20}`] : [],
    })) : [];
    for (const { needs = [], likes = [], ...part } of [...PARTS, ...extra]) {
      this.parts.set(part.id, create(PartSchema, { ...part, observedAt: ago(0), neededBy: [...this.links(needs, true), ...this.links(likes, false)] }));
    }
    if (count > 24) this.parts.get("records")?.neededBy.push(...this.links(Array.from({ length: 28 }, (_, i) => `made-up-${i}`), true));
    if (options.trouble) this.breakRecords();
    if (options.interrupted) this.start([wishOf({ case: "setMode", value: { appId: "pan", mode: Mode.ALWAYS_ON } })]);
  }

  private links(ids: string[], required: boolean): Link[] {
    return ids.flatMap((id) => {
      const app = this.apps.get(id);
      return app && HERE.includes(app.shelf) ? [create(LinkSchema, { id, name: app.name, required })] : [];
    });
  }

  /** The first free place, kept for good. */
  private settle(): void {
    let i = 0;
    for (const app of this.apps.values()) {
      if (!app.room || !this.hasRoom(app) || app.room.column !== undefined) continue;
      const columns = this.columns();
      app.room.column = (i * 2) % columns;
      app.room.floor = 1 + Math.floor((i * 2) / columns);
      i += 1;
    }
  }

  private hasRoom = (app: App): boolean => app.shelf === Shelf.YOURS;
  private columns = (): number => ((this.options.apps ?? 6) > 24 ? 24 : 8);
  computer = () => create(ComputerSchema, { target: this.target, id: this.target === "local" ? "" : this.target, name: this.options.name ?? "Studio PC", os: "Windows 11", canChange: !this.options.lookOnly, viaTunnel: this.options.viaTunnel ?? false });
  here = (): App[] => [...this.apps.values()].filter((app) => HERE.includes(app.shelf));

  /** As when something moved between the plan and the yes. */
  forgetPlans(): void { this.plans.clear(); }

  touch(): void { this.revision += 1; }

  private breakRecords(): void {
    const part = this.parts.get("records");
    if (!part) return;
    part.state = PartState.TROUBLE;
    part.trouble = "It ran out of room for visitors";
    for (const { id, required } of part.neededBy) {
      const app = this.apps.get(id);
      if (!app || !required) continue;
      app.state = AppState.STOPPED;
      app.trouble = "It waits for Records.";
      app.causePart = "records";
    }
  }

  private attention(): Attention[] {
    const questions = this.questions.open.map((open) => create(AttentionSchema, {
      id: "questions", title: "Vrooli has a question for you", detail: open.title,
      actions: [{ label: "Answer it", recommended: true, act: { case: "href", value: "/computer" } }],
    }));
    return [...questions, ...this.partsInTrouble()];
  }

  private partsInTrouble(): Attention[] {
    const part = this.parts.get("records");
    if (part?.state !== PartState.TROUBLE) return [];
    const appIds = part.neededBy.filter((link) => link.required).map((link) => link.id);
    return [create(AttentionSchema, {
      id: "part:records", partId: "records", appIds, since: ago(0, 1), title: "Records stopped",
      detail: `${appIds.length} ${appIds.length === 1 ? "app waits" : "apps wait"} for it. ${part.trouble}.`,
      actions: [{ label: "Start it again", detail: "Nothing is lost", recommended: true, act: { case: "wish", value: wishOf({ case: "setPart", value: { partId: "records", on: true } }) } }],
    })];
  }

  private memory(): Memory {
    const sum = (list: { memoryBytes?: bigint }[]): bigint => list.reduce((all, one) => all + (one.memoryBytes ?? 0n), 0n);
    const partsBytes = sum([...this.parts.values()]);
    const appsBytes = sum(this.here());
    return create(MemorySchema, { totalBytes: 64n * GB, yoursBytes: 16n * GB, partsBytes, appsBytes, freeBytes: 48n * GB - partsBytes - appsBytes });
  }

  site = (): MessageInitShape<typeof SiteStatusSchema> => ({ reachable: !this.options.offline, listedAt: ago(0, 6), fresh: true, canRefresh: true, desktop: false, refusedReason: "" });
  refreshes = 0;
  listings = 0;

  /** What each wish would do, what it would cost, and what is in its way. */
  plan(wishes: Wish[]): { changes: Change[]; warnings: string[]; blockers: string[]; lifts: MessageInitShape<typeof LiftSchema>[] } {
    const changes: Change[] = [];
    const warnings: string[] = [];
    const blockers: string[] = [];
    const lifts: MessageInitShape<typeof LiftSchema>[] = [];
    const lift = (appId: string, kind: LiftKind, blocker: string, sentence: string): void => {
      blockers.push(blocker);
      lifts.push({ appId, kind, sentence });
    };
    const needsCopy = (id: string, name: string, allowed: boolean): void => {
      if (this.options.made?.[id]?.data?.copyFirst !== false) return;
      if (!allowed) lift(id, LiftKind.WITHOUT_COPY, `There is not enough room to copy what you made with ${name} first.`, "If it goes wrong, what you made may be changed and cannot be put back");
      else warnings.push(`There is not enough room to copy what you made with ${name} first.`);
    };
    const failedBefore = (id: string, name: string, allowed: boolean): void => {
      if (this.options.failedBefore?.includes(id) && !allowed) lift(id, LiftKind.TRY_AGAIN, `This version of ${name} was used here and then failed.`, "It is tried once more. If it fails again, what was made with it then is kept too. What was kept so far takes 12 MB.");
    };
    const add = (kind: ChangeKind, id: string, name: string, sentence: string, more: MessageInitShape<typeof ChangeSchema> = {}): void => {
      changes.push(create(ChangeSchema, { id: `${changes.length}`, kind, subjectId: id, subjectName: name, sentence, ...more }));
    };
    const losers = (links: Link[], name: string): void => {
      const needs = links.filter((link) => link.required);
      if (needs.length) blockers.push(`${needs.map((link) => link.name).join(", ")} cannot work without ${name}. Put away what you do not need first.`);
      const likes = links.filter((link) => !link.required);
      if (likes.length) warnings.push(`${likes.map((link) => link.name).join(", ")} can do less without ${name}.`);
    };
    const away = new Set(wishes.map(({ wish }) => (wish.case === "setMode" && wish.value.mode === Mode.PUT_AWAY ? wish.value.appId : "")));
    for (const one of wishes) {
      const { wish } = one;
      const id = subjectOf(one);
      const name = wish.case === "tidyHouse" ? "The house" : this.apps.get(id)?.name ?? this.parts.get(id)?.name ?? this.options.left?.find((left) => left.id === id)?.name ?? this.rules.name(id);
      if (!wish.case) throw new ConnectError("There is nothing by that name", Code.NotFound);
      if (!name) {
        blockers.push(`There is no app called "${id}" here.`);
        continue;
      }
      switch (wish.case) {
        case "setMode":
          if (this.apps.get(id)?.shelf !== Shelf.AVAILABLE) add(ChangeKind.SET_MODE, id, name, `${name} changes when it runs`);
          else add(ChangeKind.ADD_APP, id, name, `${name} moves in`, { downloadBytes: this.apps.get(id)?.origin === Origin.SITE ? this.apps.get(id)?.downloadBytes : 0n });
          break;
        case "addApp":
          if (id === "chimesail") add(ChangeKind.ADD_APP, "sign-in", "Sign-in", "Sign-in moves in", { broughtAlong: true, downloadBytes: 0n });
          if (id === "song-room") blockers.push("Song models needs 128 GB of memory. This computer has 64 GB.");
          add(ChangeKind.ADD_APP, id, name, `${name} moves in`, { downloadBytes: this.apps.get(id)?.origin === Origin.SITE ? this.apps.get(id)?.downloadBytes : 0n });
          add(ChangeKind.START_APP, id, name, `${name} is tried out`);
          failedBefore(id, name, wish.value.tryAgain);
          break;
        case "removeApp":
          if (wish.value.deleteCopy) add(ChangeKind.REMOVE_APP, id, name, `The copy of what you made with ${name} until 24 December 2026, 14:10 is deleted (10.5 MB). This cannot be undone. What you use now stays as it is.`, { lasting: true });
          else add(ChangeKind.REMOVE_APP, id, name, `${name} leaves this computer. Its data stays`, this.options.made?.[id]);
          break;
        case "resetApp":
          add(ChangeKind.RESET_APP, id, name, wish.value.deleteData
            ? `Everything you made with ${name} is deleted. This cannot be undone.`
            : `${name} starts again with no saved data. What you made with it is kept as an older copy until you delete it.`, { lasting: true });
          if (wish.value.deleteData) warnings.push(`Everything you made with ${name} is deleted. This cannot be undone.`);
          break;
        case "setPart":
          add(wish.value.on ? ChangeKind.START_PART : ChangeKind.STOP_PART, id, name, `${name} ${wish.value.on ? "starts" : "stops"}`);
          if (!wish.value.on) losers((this.parts.get(id)?.neededBy ?? []).filter((link) => !away.has(link.id)), name);
          break;
        case "updateApp":
          add(ChangeKind.UPDATE_APP, id, name, `${name} gets the new version${wish.value.setMineAside ? ". Your copy is kept, and you can go back to it" : ""}`, { downloadBytes: 2n * MB, ...this.options.made?.[id] });
          if (this.apps.get(id)?.update === UpdateState.CHANGED_HERE && !wish.value.setMineAside) lift(id, LiftKind.SET_MINE_ASIDE, `You changed ${name}, so it is not replaced.`, "Your changed files are kept beside the new ones");
          needsCopy(id, name, wish.value.withoutCopy);
          failedBefore(id, name, wish.value.tryAgain);
          break;
        case "keepMine": add(ChangeKind.KEEP_MINE, id, name, `${name} stays as you made it`); break;
        case "goBack": add(ChangeKind.GO_BACK, id, name, `${name} goes back a version`, this.options.made?.[id]);
          needsCopy(id, name, wish.value.withoutCopy);
          break;
        case "restartApp": add(ChangeKind.RESTART_APP, id, name, `${name} starts again`); break;
        case "setRoom": add(ChangeKind.SET_ROOM, id, name, `${name} gets another room`); break;
        case "tidyHouse": add(ChangeKind.TIDY_HOUSE, "", name, "Apps of a kind stand next to each other"); break;
        case "setRule": add(ChangeKind.SET_RULE, id, name, "Your house rules change"); break;
        case "removePart": add(ChangeKind.REMOVE_PART, id, name, `${name} leaves this computer. Its data stays`); break;
      }
    }
    return { changes, warnings, blockers, lifts };
  }

  /** The way back, worked out before anything changes. */
  private undoOf(one: Wish): Wish[] {
    const { wish } = one;
    const app = this.apps.get(subjectOf(one));
    if (wish.case === "setMode" && app?.shelf === Shelf.AVAILABLE) return [wishOf({ case: "removeApp", value: { appId: app.id } })];
    if (wish.case === "setMode" && app) return [wishOf({ case: "setMode", value: { appId: app.id, mode: app.mode } })];
    if (wish.case === "addApp" && app) return [wishOf({ case: "removeApp", value: { appId: app.id } })];
    if (wish.case === "setPart") return [wishOf({ case: "setPart", value: { partId: wish.value.partId, on: !wish.value.on } })];
    if (wish.case === "setRule") return [wishOf({ case: "setRule", value: { ruleId: wish.value.ruleId, value: this.rules.value(wish.value.ruleId) } })];
    if (wish.case === "setRoom" && app) return [wishOf({ case: "setRoom", value: { appId: app.id, kind: app.room?.kind ?? "" } })];
    return [];
  }

  private grant(one: Wish): void {
    const { wish } = one;
    const app = this.apps.get(subjectOf(one));
    const part = this.parts.get(subjectOf(one));
    if (wish.case === "setPart" && part) {
      part.state = wish.value.on ? PartState.AWAKE : PartState.OFF;
      part.trouble = "";
      for (const link of part.neededBy) {
        const user = this.apps.get(link.id);
        if (!user || user.causePart !== part.id) continue;
        user.state = user.mode === Mode.ALWAYS_ON ? AppState.ON : AppState.ASLEEP;
        user.trouble = user.causePart = "";
      }
    }
    if (wish.case === "setRule") this.rules.set(wish.value.ruleId, wish.value.value);
    if (wish.case === "removePart" && part) part.state = PartState.NOT_INSTALLED;
    if (wish.case === "removeApp" && wish.value.deleteCopy) this.deleted.add(wish.value.deleteCopy);
    if (!app) return;
    const run = (mode: Mode): void => {
      app.mode = mode;
      app.shelf = mode === Mode.PUT_AWAY ? Shelf.PUT_AWAY : Shelf.YOURS;
      app.state = mode === Mode.ALWAYS_ON ? AppState.ON : AppState.ASLEEP;
    };
    if (wish.case === "setMode") run(wish.value.mode);
    if (wish.case === "addApp") run(Mode.WHEN_NEEDED);
    if (wish.case === "removeApp" && !wish.value.deleteCopy) app.shelf = Shelf.AVAILABLE;
    if (wish.case === "resetApp") app.state = app.mode === Mode.ALWAYS_ON ? AppState.ON : AppState.ASLEEP;
    if (wish.case === "keepMine" || wish.case === "updateApp") app.update = UpdateState.CURRENT;
    if (wish.case === "restartApp") app.state = AppState.ON;
    if (wish.case === "setRoom" && app.room) {
      app.room.chosenHere = wish.value.kind !== "";
      app.room.kind = wish.value.kind || app.room.kind;
    }
    this.settle();
  }

  private advance(run: Run): void {
    let most = this.options.stepsPerLook ?? Infinity;
    for (const step of run.steps) {
      if (most <= 0 || step.state === StepState.DONE || step.state === StepState.FAILED || step.state === StepState.BLOCKED) continue;
      const id = step.change?.subjectId ?? "";
      if (step.state === StepState.WAITING && Number.isFinite(most)) {
        step.state = StepState.WORKING;
        return;
      }
      most -= 1;
      if (this.options.stuck?.includes(id)) {
        step.state = StepState.FAILED;
        step.error = "The disk is full";
        step.nextAction = "Make some room, then try again";
        for (const later of run.steps) if (later !== step && later.change?.subjectId === id) later.state = StepState.BLOCKED;
        continue;
      }
      step.state = StepState.DONE;
      const wish = run.wishes.find((one) => subjectOf(one) === id);
      if (wish && !run.steps.some((other) => other.change?.subjectId === id && other.state !== StepState.DONE)) {
        this.grant(wish);
        this.touch();
      }
    }
  }

  private readonly deleted = new Set<string>();
  private copiesOf = (id: string) => (this.options.left?.find((one) => one.id === id)?.copies ?? this.options.made?.[id]?.data?.copies ?? []).filter((one) => !this.deleted.has(one.id ?? "")).map((one) => create(KeptDataSchema, one));
  private keptApps = () => (this.options.left ?? []).map(({ id, name, retainedBytes }) => ({ id, name, retainedBytes, copies: this.copiesOf(id).length, bytes: this.copiesOf(id).reduce((sum, one) => sum + one.bytes, 0n) })).filter((one) => one.copies || one.retainedBytes !== undefined);

  private find(appId: string): App {
    const left = this.options.left?.find((one) => one.id === appId);
    const app = left && (left.retainedBytes !== undefined || this.copiesOf(appId).length) ? create(AppSchema, { id: left.id, name: left.name }) : this.apps.get(appId);
    if (!app) throw new ConnectError("There is no app by that name", Code.NotFound);
    return app;
  }

  /** All but the overview needs it awake. */
  private awake = (): void => { if (this.options.asleep !== undefined) throw new ConnectError("This computer does not answer now", Code.Unavailable); };

  private head = () => ({ computer: this.computer(), revision: String(this.revision) });

  private answerPlan = (wishes: Wish[], planId = `plan-${this.plans.size + 1}`): PlanChangeResponse => {
    this.awake();
    if (!this.plans.has(planId)) this.plans.set(planId, wishes);
    return create(PlanChangeResponseSchema, {
      ...this.head(), planId, planDigest: planId, desktop: this.site().desktop, ...this.plan(wishes),
    });
  };

  private start(wishes: Wish[]): string {
    const changeId = `change-${this.runs.size + 1}`;
    this.runs.set(changeId, {
      wishes, startedAt: ago(0), undo: wishes.flatMap((one) => this.undoOf(one)),
      steps: this.plan(wishes).changes.map((change) => create(StepSchema, { change, state: StepState.WAITING })),
    });
    return changeId;
  }

  /** Answers the same calls as the real thing. */
  /** The next look is saved only when the answer is called. */
  waitWithWorld(): () => void {
    let go = (): void => undefined;
    this.worldMayBeSaved = new Promise((done) => { go = done; });
    return go;
  }

  routes = (router: ConnectRouter): void => {
    this.keys.routes(router);
    this.questions.routes(router);
    this.rules.routes(router);
    this.jobs.routes(router);
    this.computers.routes(router);
    this.liveChanges.routes(router);
    this.support.routes(router);
    this.managed.routes(router);
    this.fullSetup.routes(router);
    this.release.routes(router);
    this.gitSource.routes(router);
    const { head } = this;
    router.service(LibraryService, {
      getOverview: async () => {
        const rooms = this.here().filter(this.hasRoom);
        const recent = [...rooms].sort((a, b) => Number((b.lastOpenedAt?.seconds ?? 0n) - (a.lastOpenedAt?.seconds ?? 0n))).slice(0, 12);
        const onCount = rooms.filter((app) => app.state === AppState.ON).length;
        const reply = {
          ...head(), seenAt: this.options.asleep === undefined ? undefined : ago(0, this.options.asleep), rooms, recent, attention: this.attention(), memory: this.memory(), onCount, asleepCount: rooms.filter((app) => app.state === AppState.ASLEEP).length,
          parts: [...this.parts.values()].filter((part) => part.state !== PartState.NOT_INSTALLED),
        };
        await this.beforeOverviewReply?.();
        return reply;
      },
      listApps: ({ shelves, kind, query, pageSize, pageToken, refresh }) => {
        this.listings++;
        if (refresh) this.refreshes++;
        this.awake();
        const needle = query.toLowerCase();
        const found = [...this.apps.values()].filter((app) => (!shelves.length || shelves.includes(app.shelf)) && `${app.name} ${app.line}`.toLowerCase().includes(needle));
        const kinds = KINDS.map(({ id, name }) => ({ id, label: name, count: found.filter((app) => app.room?.kind === id).length })).filter((one) => one.count);
        const wanted = kind ? found.filter((app) => app.room?.kind === kind) : found;
        const start = Number(pageToken || 0);
        const end = start + (pageSize || 50);
        return { ...head(), apps: wanted.slice(start, end), kinds, total: wanted.length, nextPageToken: end < wanted.length ? String(end) : "", site: this.site(), keptApps: this.keptApps() };
      },
      getApp: ({ appId }) => {
        this.awake();
        const app = this.find(appId);
        const uses = [...this.parts.values()].flatMap((part) => part.neededBy.filter((link) => link.id === appId).map(({ required }) => ({ id: part.id, name: part.name, required })));
        const giant = appId === "song-room" ? [{ id: "song-maker", name: "Song models", required: true }] : [];
        return { ...head(), detail: { app, retainedBytes: this.options.left?.find(({ id }) => id === appId)?.retainedBytes, usesParts: [...uses, ...giant], changedFiles: app.update === UpdateState.CHANGED_HERE ? ["ui/week.tsx", "ui/colours.css"] : [], changedFileCount: app.update === UpdateState.CHANGED_HERE ? 2 : 0, newVersion: app.update === UpdateState.CURRENT ? "" : "1.5.0", publisher: app.origin === Origin.OWN ? "" : "Vrooli", version: "1.4.0", platforms: ["Windows", "macOS", "Linux"], description: app.line, keys: [], keptData: this.copiesOf(appId).map((one) => (this.options.lookOnly ? { ...one, folder: "" } : one)), logsUrl: app.shelf === Shelf.YOURS ? "https://logs.example/" : "", canOpenSharedDataset: this.options.canOpenSharedDataset === true } };
      },
      listParts: () => ({
        ...head(), parts: [...this.parts.values()], toolboxCount: TOOLS.length, toolbox: TOOLS, memory: this.memory(),
        jobs: [["store", "Storing things"], ["think", "Thinking"], ["speech", "Hearing and speaking"], ["make", "Music and film"], ["read", "Reading and finding"], ["link", "Connecting"], ["whole", "Whole programs"]].map(([id, label]) => ({ id, label })),
      }),
      awaitChange: async ({ revision, waitSeconds }, { signal }) => {
        const end = Date.now() + waitSeconds * 1000;
        while (String(this.revision) === revision && Date.now() < end && !signal.aborted) await new Promise((done) => { setTimeout(done, 20); });
        return { ...head(), changed: String(this.revision) !== revision };
      },
      openApp: ({ appId, sharedDataset }) => {
        this.openRequests.push({ appId, sharedDataset });
        const app = this.find(appId);
        if (sharedDataset) {
          const shared = this.options.shared;
          if (shared?.refusal) throw new ConnectError(shared.refusal, shared.code ?? Code.FailedPrecondition);
          const state = shared?.state ?? AppState.ON;
          app.state = state;
          this.touch();
          return { computer: this.computer(), state, url: shared?.url ?? `https://${appId}.shared.example.test/`, desktopWindow: shared?.desktopWindow ?? false };
        }
        app.state = AppState.ON;
        this.touch();
        return { computer: this.computer(), state: AppState.ON, url: `http://localhost:9/${appId}` };
      },
      planChange: async ({ wishes, reviewHandle, lifts }) => {
        if (this.beforePlanReply) await this.beforePlanReply();
        if (reviewHandle) {
          const kept = this.plans.get(reviewHandle);
          if (!kept) throw new ConnectError("This list of changes is not one we made. Ask for it again", Code.InvalidArgument);
          for (const lift of lifts) {
            const index = kept.findIndex((one) => subjectOf(one) === lift.appId);
            const current = kept[index];
            if (index < 0 || current === undefined) throw new ConnectError("That is not something this plan can allow.", Code.FailedPrecondition);
            const next = lifted(current, lift);
            if (next === current) throw new ConnectError("That is not something this plan can allow.", Code.FailedPrecondition);
            kept[index] = next;
          }
          return this.answerPlan(kept, reviewHandle);
        }
        return this.answerPlan(wishes);
      },
      applyChange: ({ planId }) => {
        if (this.refuse) throw this.refuse;
        const wishes = this.plans.get(planId);
        if (!wishes) throw new ConnectError("That plan is too old", Code.FailedPrecondition);
        this.plans.delete(planId);
        this.granted.push(...wishes);
        return { computer: this.computer(), changeId: this.start(wishes) };
      },
      getChange: ({ changeId }) => {
        const run = this.runs.get(changeId);
        if (!run) throw new ConnectError("There is no such change", Code.NotFound);
        this.advance(run);
        const finished = isFinished(run);
        return { computer: this.computer(), changeId, finished, steps: run.steps, startedAt: run.startedAt, undo: finished ? run.undo : [] };
      },
      inspectPackageSource: ({ appId, location }) => {
        this.awake();
        if (this.options.sourceRefusal) throw new ConnectError(this.options.sourceRefusal, Code.FailedPrecondition);
        if (!location) throw new ConnectError("Choose a local package or an HTTPS link.", Code.InvalidArgument);
        const offer = this.options.sourceOffer ?? { appId: "paint-box", name: "Paint Box", publisher: "Vrooli", version: "1.4.0", kind: 2, fingerprint: "a".repeat(64), compatible: true, proof: true };
        if (appId && appId !== offer.appId) throw new ConnectError("That package is for another app.", Code.FailedPrecondition);
        return { ...head(), offer };
      },
      getPackageProvenance: ({ appId }) => {
        this.awake();
        if (appId === "missing") throw new ConnectError("There is no app by that name", Code.NotFound);
        return { ...head(), provenance: this.options.sourceProvenance ?? { kind: 2, fingerprint: "b".repeat(64), publisher: "Vrooli", version: "1.4.0", releaseId: "release-1", installed: true } };
      },
      listChanges: ({ pageSize, pageToken }) => {
        const mine = [...this.runs].reverse().map(([changeId, run]) => ({
          changeId, sentence: run.steps[0]?.change?.sentence ?? "", at: run.startedAt, finished: isFinished(run),
          failedCount: run.steps.filter((step) => step.state === StepState.FAILED).length, canUndo: run.undo.length > 0,
        }));
        const older = Array.from({ length: this.options.apps ?? 6 }, (_, i) => ({ changeId: `old-${i}`, sentence: `Vega ${i % 2 ? "was put away" : "runs when needed"}`, at: ago(i + 1), finished: true, failedCount: i === 2 ? 1 : 0 }));
        const start = Number(pageToken || 0);
        const all = [...mine, ...older];
        return { computer: this.computer(), changes: all.slice(start, start + pageSize), nextPageToken: start + pageSize < all.length ? String(start + pageSize) : "" };
      },
    });
    router.service(HouseService, {
      getHouse: () => ({ target: this.target, computer: this.computer(), world: this.world, trying: this.trying, wentHome: this.wentHome, productName: "Cepheus", columns: this.columns(), floors: Math.max(3, Math.ceil((this.here().filter(this.hasRoom).length * 2) / this.columns()) + 1) }),
      setWorld: async ({ world, onlyTry }) => {
        await this.worldMayBeSaved;
        this.wentHome = undefined;
        this.trying = onlyTry ? world : undefined;
        if (!onlyTry && world) this.world = world;
        return { target: this.target, computer: this.computer(), world: this.world, trying: this.trying };
      },
    });
  };
}
