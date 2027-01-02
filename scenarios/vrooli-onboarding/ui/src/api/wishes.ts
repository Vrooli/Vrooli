import { create, fromJson, type JsonValue, toJson } from "@bufbuild/protobuf";
import { type Change, ChangeKind, type Lift, LiftKind, type Mode, type Wish, WishSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { isJson } from "../lib/values";

/** The things a person can ask for. */
export const wish = {
  mode: (appId: string, mode: Mode): Wish => create(WishSchema, { wish: { case: "setMode", value: { appId, mode } } }),
  add: (appId: string): Wish => create(WishSchema, { wish: { case: "addApp", value: { appId } } }),
  /** Add an app from a verified local package or HTTPS link. The location stays private. */
  addFrom: (appId: string, source: string): Wish => create(WishSchema, { wish: { case: "addApp", value: { appId, source } } }),
  remove: (appId: string): Wish => create(WishSchema, { wish: { case: "removeApp", value: { appId } } }),
  /** Start one app fresh. A copy of its data is kept first unless deleteData is set. */
  reset: (appId: string, deleteData = false): Wish => create(WishSchema, { wish: { case: "resetApp", value: { appId, deleteData } } }),
  part: (partId: string, on: boolean): Wish => create(WishSchema, { wish: { case: "setPart", value: { partId, on } } }),
  /** An app that was changed here is only replaced when the changed copy is set aside. */
  update: (appId: string, setMineAside = false): Wish => create(WishSchema, { wish: { case: "updateApp", value: { appId, setMineAside } } }),
  /** Update an installed app from an explicit signed source. */
  updateFrom: (appId: string, source: string): Wish => create(WishSchema, { wish: { case: "updateApp", value: { appId, source } } }),
  /** This version is not offered again. A later one is. */
  keepMine: (appId: string, version: string): Wish => create(WishSchema, { wish: { case: "keepMine", value: { appId, version } } }),
  goBack: (appId: string, dataCopy = ""): Wish => create(WishSchema, { wish: { case: "goBack", value: { appId, dataCopy } } }),
  /** One kept copy of what was made with an app, and nothing else of it. */
  deleteCopy: (appId: string, deleteCopy: string): Wish => create(WishSchema, { wish: { case: "removeApp", value: { appId, deleteCopy } } }),
  restart: (appId: string): Wish => create(WishSchema, { wish: { case: "restartApp", value: { appId } } }),
  room: (appId: string, kind: string): Wish => create(WishSchema, { wish: { case: "setRoom", value: { appId, kind } } }),
  rule: (ruleId: string, value: string): Wish => create(WishSchema, { wish: { case: "setRule", value: { ruleId, value } } }),
  tidy: (): Wish => create(WishSchema, { wish: { case: "tidyHouse", value: {} } }),
  removePart: (partId: string): Wish => create(WishSchema, { wish: { case: "removePart", value: { partId } } }),
};

/** The app, part or rule a wish is about. Tidying is about the whole house. */
export function subjectOf({ wish: { case: kind, value } }: Wish): string {
  switch (kind) {
    case undefined:
    case "tidyHouse": return "";
    case "setPart":
    case "removePart": return value.partId;
    case "setRule": return value.ruleId;
    default: return value.appId;
  }
}

/** The wish that would try one failed change again, when the change itself says enough. */
export function wishAgain({ kind, subjectId }: Change): Wish | undefined {
  switch (kind) {
    case ChangeKind.ADD_APP: return wish.add(subjectId);
    case ChangeKind.START_APP:
    case ChangeKind.RESTART_APP: return wish.restart(subjectId);
    case ChangeKind.UPDATE_APP: return wish.update(subjectId);
    case ChangeKind.GO_BACK: return wish.goBack(subjectId);
    case ChangeKind.REMOVE_APP: return wish.remove(subjectId);
    case ChangeKind.INSTALL_PART:
    case ChangeKind.START_PART: return wish.part(subjectId, true);
    case ChangeKind.STOP_PART: return wish.part(subjectId, false);
    case ChangeKind.REMOVE_PART: return wish.removePart(subjectId);
    case ChangeKind.TIDY_HOUSE: return wish.tidy();
    default: return undefined;
  }
}

/** The same wish, with what a person allowed for this app. Other wishes stay as they are. */
export function lifted(one: Wish, { appId, kind }: Pick<Lift, "appId" | "kind">): Wish {
  const { wish: asked } = one;
  if (subjectOf(one) !== appId) return one;
  if (kind === LiftKind.SET_MINE_ASIDE && asked.case === "updateApp") return { ...one, wish: { case: asked.case, value: { ...asked.value, setMineAside: true } } };
  if (kind === LiftKind.TRY_AGAIN) return tryAgain(one, true);
  return kind === LiftKind.WITHOUT_COPY ? withoutCopy(one, true) : one;
}

function tryAgain(one: Wish, yes: boolean): Wish {
  const { wish: asked } = one;
  switch (asked.case) {
    case "addApp": return { ...one, wish: { case: asked.case, value: { ...asked.value, tryAgain: yes } } };
    case "updateApp": return { ...one, wish: { case: asked.case, value: { ...asked.value, tryAgain: yes } } };
    default: return one;
  }
}

function withoutCopy(one: Wish, yes: boolean): Wish {
  const { wish: asked } = one;
  switch (asked.case) {
    case "addApp": return { ...one, wish: { case: asked.case, value: { ...asked.value, withoutCopy: yes } } };
    case "updateApp": return { ...one, wish: { case: asked.case, value: { ...asked.value, withoutCopy: yes } } };
    case "goBack": return { ...one, wish: { case: asked.case, value: { ...asked.value, withoutCopy: yes } } };
    default: return one;
  }
}

/** Wishes survive a reload inside the history entry, as plain JSON. */
export const packWishes = (wishes: Wish[]): JsonValue[] => wishes.map((one) => toJson(WishSchema, one));

export function unpackWishes(packed: unknown): Wish[] {
  if (!Array.isArray(packed)) return [];
  try {
    if (!packed.every(isJson)) return [];
    const wishes = packed.map((one) => fromJson(WishSchema, one));
    // Half of what was asked is something else than what was asked.
    return wishes.every(({ wish: { case: kind } }) => kind) ? wishes : [];
  } catch {
    return [];
  }
}

/** Longer than any address that a browser and a proxy both carry. */
const LONGEST_ADDRESS = 30_000;

/** What a person has to allow here, on this page. Whoever sent the link cannot. */
function withoutLifts(one: Wish): Wish {
  const plain = tryAgain(withoutCopy(one, false), false);
  return plain.wish.case === "updateApp" ? { ...plain, wish: { case: "updateApp", value: { ...plain.wish.value, setMineAside: false } } } : plain;
}

/** Wishes in an address, as the library writes them for an app or an agent: JSON in base64url. */
export function wishesIn(address: string): Wish[] {
  if (address.length > LONGEST_ADDRESS) return [];
  try {
    const bytes = Uint8Array.from(atob(address.replace(/-/g, "+").replace(/_/g, "/")), (one) => one.charCodeAt(0));
    return unpackWishes(JSON.parse(new TextDecoder().decode(bytes))).map(withoutLifts);
  } catch {
    return [];
  }
}
