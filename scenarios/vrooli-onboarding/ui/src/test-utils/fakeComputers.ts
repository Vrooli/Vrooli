import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import {
  AskState, type ComputerCard, ComputerCardSchema, ComputersService, MovingService, type JoinInvitation, type JoinUse, JoinInvitationSchema, JoinState, type Knock, KnockSchema, Level, Presence, type RentalSchema, type Waiting, WaitingSchema,
  BringState, type CreateInviteResponseSchema,
} from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { Light, type WorldSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { ChangeKind, StepState, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

const at = (hours: number): Timestamp => timestampFromDate(new Date(Date.now() + hours * 3_600_000));

/** Another computer, as a test or a picture wants it. */
export interface OtherComputer {
  id: string;
  name: string;
  os?: string;
  /** What we may do there. Anything, unless told otherwise. */
  level?: Level;
  /** Hours since it fell asleep. */
  asleep?: number;
  apps?: number;
  /** The limit was set at that computer itself. */
  limitedThere?: boolean;
  rental?: Omit<MessageInitShape<typeof RentalSchema>, "$typeName">;
  group?: string;
  noHouse?: boolean;
  world?: MessageInitShape<typeof WorldSchema>;
  /** What its own library holds, where that differs from ours. */
  fake?: object;
}

export interface FakeComputersOptions {
  others?: OtherComputer[];
  /** Garage PC stands at the door. */
  knocks?: boolean;
  words?: string[];
  /** How many hours from now the knock expires. Negative is already expired. */
  knockExpires?: number;
  /** How many hours from now an ask to join expires. */
  askExpires?: number;
  /** Computers this one could join. */
  nearby?: string[];
  /** What somebody there answers. Nobody does, unless told otherwise. */
  answers?: "yes" | "no" | "late";
  /** Phones that get alerts, and how many hours ago each was last used, when somebody can say. */
  phones?: { name: string; used?: number }[];
  unavailable?: string;
  /** Explicit responses include old servers that omit the setup details. */
  oneLine?: MessageInitShape<typeof CreateInviteResponseSchema>;
  costsUnknown?: string;
  /** The app does not work there. */
  moveFails?: boolean;
  /** How many apps the old computer has that can come. */
  bringApps?: number;
  /** The old computer cannot lock its keys. */
  noKeys?: boolean;
  /** The provider never says that the computer is gone. */
  billRuns?: boolean;
  /** Why typed invitation join is not ready on this computer. */
  joinUnavailable?: string;
  /** The join is not ready until the managed bundle is installed at the invitation release. */
  joinRequiresManaged?: boolean;
  /** What the owner on the other computer answers. Waiting unless told. */
  joinAnswer?: "approved" | "refused" | "expired" | "failed" | "cancelled";
  /** The answer detail, for example the safe next step after a restart. */
  joinDetail?: string;
  /** The attempt was lost, as if Onboarding restarted without its record. */
  joinLost?: boolean;
  /** This computer already joined the same controller. */
  joinAlready?: boolean;
  joinWords?: string[];
  /** Holds or records each invitation review answer in tests. */
  beforeJoinReview?: (invitation: JoinInvitation | undefined, call: number) => void | Promise<void>;
  /** Holds the next ListComputers answer open. */
  beforeList?: () => void | Promise<void>;
}

const ANSWERS = { yes: AskState.YES, no: AskState.NO, late: AskState.EXPIRED };
const WORDS = ["lamp", "river", "seven"];
const MOVE_STEPS = ["The app rests", "A whole copy is made", "The copy goes over", "It starts there", "It answers there", "It stops here. What it keeps here stays"];

export interface Done {
  what: "bring" | "answer" | "ask" | "ask for more" | "limit" | "restart" | "forget" | "give back" | "move" | "start join";
  target: string;
  name?: string;
  level?: Level;
  use?: JoinUse;
}

/** All computers of a person. Like the real thing it is asked at home, and it refuses in plain sentences. */
export class FakeComputers {
  cards: ComputerCard[];
  knocks: Knock[];
  waiting: Waiting[] = [];
  /** Everything somebody said yes to, in order. */
  readonly done: Done[] = [];
  /** Number of ListComputers calls. */
  listCalls = 0;
  /** When set, ListComputers refuses with this. */
  listFailure?: ConnectError;
  /** Told when a limit is set or lifted, so that the other computer answers accordingly. */
  onLevel: (target: string, level: Level) => void = () => undefined;
  /** Waiting invitation joins stopped here. */
  private readonly stoppedJoins = new Set<string>();
  private joinReviews = 0;
  /** The managed runtime state this fixture shares with its library. */
  managed?: { state: string; currentVersion: string };
  /** The house that comes, once somebody said yes. */
  house?: { from: string; fromName: string; stopped: boolean; apps: { appId: string; name: string; state: BringState; why: string }[] };
  packed?: { target: string; keys: string[]; words: string };
  keysSent?: { file: string; words: string };
  private readonly given = new Map<string, string>();

  constructor(private readonly options: FakeComputersOptions, here: { name: string; apps: () => number; say: (wishes: Wish[]) => string }) {
    this.say = here.say;
    this.count = here.apps;
    const others = (options.others ?? []).map(({ id, name, os = "", level = Level.ANYTHING, limitedThere, asleep, apps, rental, group = "", noHouse = false, world = { house: "town", place: "hills", light: Light.NIGHT } }) => create(ComputerCardSchema, {
      target: id, name, os, level, limitedThere, vrooli: noHouse ? "" : "Up to date", rental, group, world, presence: asleep === undefined ? Presence.ONLINE : Presence.ASLEEP, lastHeardAt: at(-(asleep ?? 0)), hasHouse: !noHouse, appCount: noHouse ? undefined : apps ?? 6,
      canRestart: asleep === undefined && level === Level.ANYTHING,
    }));
    this.cards = [create(ComputerCardSchema, { target: "local", name: here.name, os: "Windows 11", vrooli: "Up to date", presence: Presence.HERE, level: Level.ANYTHING, hasHouse: true }), ...others];
    this.knocks = options.knocks ? [create(KnockSchema, { id: "knock-1", name: "Garage PC", os: "Windows", words: options.words ?? WORDS, keyFingerprint: "2b4c10a7", expiresAt: at(options.knockExpires ?? 0.2) })] : [];
  }

  private readonly say: (wishes: Wish[]) => string;
  private readonly count: () => number;

  private find(target: string, name?: string): ComputerCard {
    const card = this.cards.find((one) => one.target === target);
    if (!card) throw new ConnectError("There is no such computer.", Code.NotFound);
    if (name !== undefined && name !== card.name) throw new ConnectError("That is not the name of this computer.", Code.FailedPrecondition);
    return card;
  }

  private leave = (target: string): void => { this.cards = this.cards.filter((card) => card.target !== target); };

  private theirApps() {
    const comes = Array.from({ length: this.options.bringApps ?? 2 }, (_, i) => ({ appId: `old-${i}`, name: `Old app ${i + 1}`, state: BringState.WAITING, why: "", keptBytes: 2_000_000n }));
    return [...comes, { appId: "ledger", name: "Ledger", state: BringState.STAYS, why: "It keeps its things in a database, which cannot move yet." }];
  }

  /** So many apps arrive, and the next one sets off unless somebody stopped. */
  arrive(count: number): void {
    const house = this.house;
    if (!house) return;
    for (let left = count; left > 0; left--) {
      const next = house.apps.find((app) => app.state === BringState.COMING);
      if (next) next.state = BringState.ARRIVED;
      this.arrive(0);
    }
    const waiting = house.apps.find((app) => app.state === BringState.WAITING);
    if (waiting && !house.stopped && !house.apps.some((app) => app.state === BringState.COMING)) waiting.state = BringState.COMING;
  }

  routes = (router: ConnectRouter): void => {
    const { options } = this;
    router.service(MovingService, {
      packKeys: ({ target, keys, words }) => {
        if (this.options.noKeys) throw new ConnectError("Bringing keys comes with the next Vrooli update on that computer", Code.FailedPrecondition);
        this.packed = { target, keys, words };
        return { file: new TextEncoder().encode("locked") };
      },
    });
    router.service(ComputersService, {
      listComputers: async () => {
        this.listCalls += 1;
        await options.beforeList?.();
        if (this.listFailure) throw this.listFailure;
        return {
          canDiscover: options.nearby !== undefined && !options.unavailable,
          computers: this.cards.map((card) => create(ComputerCardSchema, { ...card, appCount: card.target === "local" ? this.count() : card.appCount, waitingCount: this.waiting.filter((one) => one.target === card.target).length })),
          phones: options.phones?.map(({ name, used }) => ({ name, lastUsedAt: used === undefined ? undefined : at(-used) })), unavailable: options.unavailable, costsUnknown: options.costsUnknown,
        };
      },
      createInvite: ({ target }) => options.oneLine ?? ({
        releaseVersion: "v1.2.3", controlPlaneUrl: "https://studio.example.test", installBaseUrl: "https://releases.example.test/v1.2.3/install", profile: "minimal", limit: "look-only",
        command: "bridge-node.sh --profile 'minimal' --limit 'look-only'", windowsCommand: "bridge-node.ps1 -Profile 'minimal' -Version 'v1.2.3' -Limit 'look-only'",
        invitation: create(JoinInvitationSchema, {
          controlPlaneUrl: "https://studio.example.test", controllerPublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
          releaseVersion: "v1.2.3", installBaseUrl: "https://releases.example.test/v1.2.3/install", profile: "minimal", limit: "look-only",
          scopes: ["vrooli:read", "vrooli-bridge:read"], components: ["vrooli-cli", "vrooli-bridge-cli", "vrooli-bridge-agent"],
          target: target === "windows" ? "windows" : "unix",
        }),
      }),
      reviewJoin: async ({ invitation }) => {
        this.joinReviews += 1;
        await options.beforeJoinReview?.(invitation, this.joinReviews);
        const release = invitation?.releaseVersion ?? "";
        const unavailable = (reason: string) => ({
          ready: false, reason, target: invitation?.target ?? "", releaseVersion: release,
          components: [], controllerFingerprint: "a1b2c3d4", controllerMatches: true, expiresAt: invitation?.expiresAt,
        });
        if (options.joinUnavailable) return unavailable(options.joinUnavailable);
        if (options.joinRequiresManaged) {
          const managed = this.managed;
          if (!managed || managed.state === "unsupported") return unavailable("The managed connection is for Windows x64. Apps that work offline keep working without it.");
          if (managed.state === "external") return unavailable("This account already has a different installation. The managed connection keeps it separate and does not replace it.");
          if (managed.state === "damaged") return unavailable("This computer is not running the signed release named in the invitation. Install that release first.");
          if (managed.state !== "installed") return unavailable("The Bridge agent is not installed on this computer. Install the matching release first.");
          if (managed.currentVersion !== release) return unavailable(`This invitation is for Vrooli ${release}, but this computer has ${managed.currentVersion}.`);
        }
        return {
          ready: true, reason: "", target: invitation?.target ?? "", releaseVersion: release, alreadyConnected: options.joinAlready ?? false,
          controllerMatches: true, components: invitation?.components ?? [], controllerFingerprint: "a1b2c3d4", expiresAt: invitation?.expiresAt,
        };
      },
      startJoin: ({ invitation }) => {
        this.done.push({ what: "start join", target: invitation?.controlPlaneUrl ?? "" });
        return { joinId: "join-1", requestId: "req-1", words: options.joinWords ?? WORDS, keyFingerprint: "a1b2c3d4", expiresAt: at(0.2), controllerPublicKey: invitation?.controllerPublicKey ?? "", state: JoinState.WAITING };
      },
      getJoin: ({ joinId }) => {
        if (options.joinLost) throw new ConnectError("There is no such join.", Code.NotFound);
        const states = { approved: JoinState.APPROVED, refused: JoinState.REFUSED, expired: JoinState.EXPIRED, failed: JoinState.FAILED, cancelled: JoinState.CANCELLED };
        const state = this.stoppedJoins.has(joinId) ? JoinState.CANCELLED : options.joinAnswer ? states[options.joinAnswer] : JoinState.WAITING;
        const fallback = state === JoinState.REFUSED ? "The owner on the other computer said no." : state === JoinState.EXPIRED ? "The request expired. Start again with the invitation." : state === JoinState.FAILED ? "The join could not finish. Check the invitation and try again." : "";
        return {
          joinId, state, connected: state === JoinState.APPROVED, nodeId: state === JoinState.APPROVED ? "node-9" : "",
          detail: options.joinDetail ?? fallback, words: options.joinWords ?? WORDS, keyFingerprint: "a1b2c3d4",
        };
      },
      cancelJoin: ({ joinId }) => { this.stoppedJoins.add(joinId); return {}; },
      listKnocks: () => ({ knocks: this.knocks }),
      answerKnock: ({ id, yes, level }) => {
        const knock = this.knocks.find((one) => one.id === id);
        if (!knock) throw new ConnectError("Nobody is waiting any more.", Code.NotFound);
        if (yes && !level) throw new ConnectError("Choose what may be done there first.", Code.FailedPrecondition);
        this.knocks = this.knocks.filter((one) => one !== knock);
        this.done.push({ what: "answer", target: id, level: yes ? level : undefined });
        if (yes) this.cards.push(create(ComputerCardSchema, { target: "garage", name: knock.name, os: knock.os, level, presence: Presence.ONLINE, hasHouse: false }));
        return { target: yes ? "garage" : "" };
      },
      listWaiting: ({ target }) => ({ waiting: this.waiting.filter((one) => !target || one.target === target) }),
      queueChange: ({ target, wishes }) => {
        const card = this.find(target);
        if (card.level !== Level.ANYTHING) throw new ConnectError(`${card.name} does not let you change anything from here.`, Code.FailedPrecondition);
        const one = create(WaitingSchema, { id: `waiting-${this.waiting.length + 1}`, target, sentence: this.say(wishes), queuedAt: at(0), droppedAt: at(24 * 7) });
        this.waiting.push(one);
        return { waiting: one };
      },
      cancelWaiting: ({ id }) => { this.waiting = this.waiting.filter((one) => one.id !== id); return {}; },
      planMove: ({ to }) => ({ planId: "move", planDigest: to, goesAlong: ["What it knows", "Its rules"], missingThere: ["Speech"], keysAlong: ["Gmail"] }),
      startMove: ({ planDigest }) => { this.done.push({ what: "move", target: planDigest }); return { moveId: "move-1" }; },
      getMove: ({ moveId }) => {
        const broken = MOVE_STEPS.length - 2;
        const { moveFails = false } = options;
        return {
          finished: true, oldCopyKept: true, wentBack: moveFails, sentence: moveFails ? "It did not answer there. It runs here, as before." : "The old copy stays here until you delete it.",
          steps: MOVE_STEPS.map((sentence, i) => ({ change: { id: `${moveId}-${i}`, kind: ChangeKind.CHANGE_COMPUTER, subjectId: "it", subjectName: "It", sentence }, state: !moveFails || i < broken ? StepState.DONE : i === broken ? StepState.FAILED : StepState.BLOCKED })),
        };
      },
      planBring: ({ from }) => {
        const name = this.find(from).name;
        return { planId: "bring", planDigest: from, fromName: name, apps: this.theirApps(), ...(this.options.bringApps === 0 ? {} : { keyAddresses: ["vrooli/gmail:key"], keysAlong: ["Gmail"], keysHere: ["GitHub"], missingKeys: ["Weather"] }), blockers: [] };
      },
      startBring: ({ planDigest, keysFile, words }) => {
        this.keysSent = { file: new TextDecoder().decode(keysFile), words };
        this.done.push({ what: "bring", target: planDigest });
        this.house = { from: planDigest, fromName: this.find(planDigest).name, stopped: false, apps: this.theirApps() };
        this.arrive(0);
        return { bringId: "bring-1" };
      },
      getBring: () => {
        const house = this.house;
        if (!house) return {};
        const finished = house.apps.every((app) => app.state === BringState.ARRIVED || app.state === BringState.STAYS);
        return { bringId: "bring-1", ...house, finished, keysAlong: ["Gmail"], keysHere: ["GitHub"], missingKeys: ["Weather"] };
      },
      stopBring: () => { if (this.house) this.house.stopped = true; return {}; },
      continueBring: () => { if (this.house) this.house.stopped = false; this.arrive(0); return {}; },
      giveBack: ({ target, confirmName }) => {
        if (!this.given.has(target)) {
          const card = this.find(target, confirmName);
          if (!card.rental) throw new ConnectError("This computer is not rented, so there is nothing to give back.", Code.NotFound);
          this.given.set(target, card.rental.costSoFar);
          this.done.push({ what: "give back", target, name: confirmName });
          this.leave(target);
        }
        const cost = this.given.get(target);
        const files = "They are in your folder Results";
        return options.billRuns ? { cost, files, status: "The provider has not confirmed yet that it is gone. The bill may still run." } : { cost, files, providerConfirmed: true, status: "It is gone.", goneAt: at(0) };
      },
      listNearby: () => ({ nearby: (options.nearby ?? []).map((name, i) => ({ id: `near-${i}`, name })) }),
      askToJoin: ({ nearbyId, use }) => { this.done.push({ what: "ask", target: nearbyId, use }); return { askId: "ask-1", words: WORDS, expiresAt: at(options.askExpires ?? 0.2) }; },
      getAsk: () => ({ state: options.answers ? ANSWERS[options.answers] : AskState.WAITING, level: options.answers === "yes" ? Level.ANYTHING : Level.UNSPECIFIED }),
      askForMore: ({ target, level }) => { this.find(target); this.done.push({ what: "ask for more", target, level }); return { askId: "ask-2" }; },
      setLevel: ({ target, level }) => {
        const card = this.find(target);
        if (card.limitedThere) throw new ConnectError(`Somebody at ${card.name} set this limit, so it is lifted there.`, Code.FailedPrecondition);
        card.level = level;
        card.canRestart = level === Level.ANYTHING;
        this.done.push({ what: "limit", target, level });
        this.onLevel(target, level);
        return {};
      },
      restartComputer: ({ target, confirmName }) => { this.find(target, confirmName); this.done.push({ what: "restart", target, name: confirmName }); return {}; },
      forgetComputer: ({ target, confirmName }) => { this.find(target, confirmName); this.done.push({ what: "forget", target, name: confirmName }); this.leave(target); return {}; },
    });
  };
}
