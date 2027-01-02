import { assert } from "vitest";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { AppSchema, AppState, Availability, ChangeKind, ChangeSchema, Mode, PlanChangeResponseSchema, StepSchema, StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { unpackWishes, wish, wishAgain } from "../api/wishes";
import { canOpen, modesFor, statusOf } from "./apps";
import { chosenWorld, droppedApp, hasDarkSky, roomKind, worldChoice } from "./house";
import { bySubject, contentOf, costsOf, goesStraight, ordinaryAddition } from "./plan";
import { jobFromHistory } from "./jobs";
import { addressOf, go, match } from "./router";
import { and, atMoment, capital, counted, dateOf, dayOf, few, momentOf, plainMomentOf, sentence, size } from "./words";

describe("words", () => {
  const now = new Date(2026, 11, 24, 12, 0);
  const at = (...when: [number, number, number, number?, number?]) => timestampFromDate(new Date(...when));

  it("says sizes as a person would", () => {
    const mb = 1024 ** 2;
    const said = [40_000, mb, 3_000_000, 9.7 * mb, 12 * mb, 306 * mb, 1023 * mb, 1024 * mb, 1.2 * 1024 * mb, 9.96 * 1024 * mb, 46.4 * 1024 * mb].map(size);
    expect(said).toEqual(["less than 1 MB", "1 MB", "3 MB", "10 MB", "10 MB", "305 MB", "1 GB", "1 GB", "1.2 GB", "10 GB", "46 GB"]);
    expect(size(305n * 1024n ** 2n)).toBe("305 MB");
    expect(size(0n)).toBe("0 MB");
  });

  it("says days by the calendar, not by hours", () => {
    expect(dayOf(at(2026, 11, 24, 0, 5), now)).toBe("today");
    expect(dayOf(at(2026, 11, 23, 23, 50), now)).toBe("yesterday");
    expect(dayOf(at(2026, 11, 21), now)).toBe("on Monday");
    expect(dayOf(at(2026, 11, 14), now)).toBe("last week");
    expect(dayOf(at(2026, 9, 2), now)).toBe("in October");
    expect(dayOf(at(2025, 9, 2), now)).toBe("in October 2025");
  });

  it("gives a time only while a time still helps", () => {
    expect(momentOf(at(2026, 11, 24, 2, 14), now)).toBe("02:14");
    expect(momentOf(at(2026, 11, 23, 2, 14), now)).toBe("yesterday at 02:14");
    expect(momentOf(at(2026, 9, 2, 2, 14), now)).toBe("in October");
    expect(atMoment(at(2026, 11, 24, 2, 14), now)).toBe("at 02:14");
    expect(atMoment(at(2026, 11, 23, 2, 14), now)).toBe("yesterday at 02:14");
  });

  it("puts no second small word behind since, from or until", () => {
    const said = [at(2026, 11, 24, 2, 14), at(2026, 11, 23, 2, 14), at(2026, 11, 21, 9, 26), at(2026, 11, 14), at(2026, 9, 2), at(2027, 0, 3)].map((one) => plainMomentOf(one, now));
    expect(said).toEqual(["02:14", "yesterday at 02:14", "Monday at 09:26", "last week", "October", "3 January 2027"]);
    expect(plainMomentOf(at(2026, 11, 24, 2, 14), now, true)).toBe("today at 02:14");
  });

  it("says a whole date on paper", () => {
    expect(dateOf(at(2026, 11, 24, 2, 14))).toBe("24 December 2026");
  });

  it("says when something is still to come", () => {
    expect([dayOf(at(2026, 11, 25), now), dayOf(at(2026, 11, 28), now), dayOf(at(2027, 0, 3), now)]).toEqual(["tomorrow", "on Monday", "on 3 January 2027"]);
    expect([momentOf(at(2026, 11, 25, 9, 0), now), momentOf(at(2027, 0, 3, 9, 0), now)]).toEqual(["tomorrow at 09:00", "on 3 January 2027"]);
  });

  it("writes small numbers as words", () => {
    expect([counted(2), capital(counted(10)), counted(11)]).toEqual(["two", "Ten", "11"]);
  });

  it("joins names, and never hides a single one", () => {
    expect([and([]), and(["A"]), and(["A", "B", "C"])]).toEqual(["", "A", "A, B and C"]);
    expect(few(["A", "B", "C", "D"])).toBe("A, B, C and D");
    expect(few(["A", "B", "C", "D", "E"])).toBe("A, B, C and 2 more");
  });

  it("ends a sentence once", () => {
    expect([sentence("It stopped"), sentence("It stopped."), sentence("")]).toEqual(["It stopped.", "It stopped.", ""]);
  });
});

describe("an app in words", () => {
  it("leaves out what nobody measured", () => {
    expect(statusOf(create(AppSchema, { state: AppState.ON }))).toBe("On");
    expect(statusOf(create(AppSchema, { state: AppState.ASLEEP }))).toBe("Asleep");
    expect(statusOf(create(AppSchema, {}))).toBe("We cannot tell");
  });
});

describe("a plan", () => {
  const plan = (init: Parameters<typeof create<typeof PlanChangeResponseSchema>>[1]) => create(PlanChangeResponseSchema, init);

  it("goes straight through only when nothing is lost, in the way or large", () => {
    expect(goesStraight(plan({ changes: [{ kind: ChangeKind.SET_MODE }] }))).toBe(true);
    expect(goesStraight(plan({ warnings: ["You lose something"] }))).toBe(false);
    expect(goesStraight(plan({ blockers: ["No room"] }))).toBe(false);
    expect(goesStraight(plan({ changes: [{ kind: ChangeKind.SET_RULE, lasting: true }] }))).toBe(false);
    for (const kind of [ChangeKind.UPDATE_APP, ChangeKind.ADD_APP]) for (const [copyFirst, straight] of [[true, true], [false, false]] as const) expect(goesStraight(plan({ changes: [{ kind, downloadBytes: 0n, data: { bytes: 1n, copyFirst } }] }))).toBe(straight);
    expect(goesStraight(plan({ changes: [{ kind: ChangeKind.ADD_APP }] }))).toBe(false);
    expect(goesStraight(plan({ desktop: true, changes: [{ kind: ChangeKind.ADD_APP, downloadBytes: 0n }] }))).toBe(false);
    expect(goesStraight(plan({ changes: [{ kind: ChangeKind.ADD_APP, downloadBytes: 2n * 1024n ** 3n }] }))).toBe(false);
    for (const kind of [ChangeKind.CHANGE_COMPUTER, ChangeKind.REMOVE_APP, ChangeKind.INSTALL_PART, ChangeKind.STOP_PART, ChangeKind.GO_BACK]) expect(goesStraight(plan({ changes: [{ kind }] }))).toBe(false);
  });

  it("shows one row for each app, however many steps it takes", () => {
    const step = (subjectId: string, state: StepState, kind = ChangeKind.ADD_APP) => create(StepSchema, { state, change: { kind, subjectId, subjectName: subjectId } });
    const rows = bySubject([
      step("a", StepState.DONE), step("a", StepState.WAITING, ChangeKind.START_APP),
      step("b", StepState.DONE), step("b", StepState.FAILED, ChangeKind.START_APP),
      step("c", StepState.WAITING), step("d", StepState.DONE),
    ]);
    expect(rows.map((row) => [row.id, row.state])).toEqual([["a", StepState.WORKING], ["b", StepState.FAILED], ["c", StepState.WAITING], ["d", StepState.DONE]]);
    expect(rows[1]?.failed?.change?.kind).toBe(ChangeKind.START_APP);
  });

  it("knows how to try each change again, and when it cannot", () => {
    const again = (kind: ChangeKind) => wishAgain(create(ChangeSchema, { kind, subjectId: "x" }))?.wish.case;
    expect([ChangeKind.ADD_APP, ChangeKind.START_APP, ChangeKind.UPDATE_APP, ChangeKind.GO_BACK, ChangeKind.REMOVE_APP, ChangeKind.START_PART, ChangeKind.STOP_PART, ChangeKind.CHANGE_COMPUTER].map(again))
      .toEqual(["addApp", "restartApp", "updateApp", "goBack", "removeApp", "setPart", "setPart", undefined]);
  });

  it("does not trust what a history entry holds", () => {
    expect(unpackWishes("nonsense")).toEqual([]);
    expect(unpackWishes([{ addApp: { id: "one" } }, { setMode: { mode: 1n } }])).toEqual([]);
    expect(jobFromHistory({ appId: "one", jobId: "first", choices: { language: 2 } })).toBeUndefined();
    const job = { appId: "one", jobId: "first", choices: { language: "English" } };
    expect(jobFromHistory(job)).toEqual(job);
    expect(unpackWishes([{ setMode: { mode: "NOT_A_MODE" } }])).toEqual([]);
  });
});

describe("room drops", () => {
  it("accepts app references and ignores unrelated or malformed content", () => {
    expect(droppedApp('{"id":"paint","name":"Paint"}')).toEqual({ id: "paint", name: "Paint" });
    for (const raw of ["", "null", "{", "[]", '{"id":" ","name":"Paint"}', '{"id":"id","name":{}}']) {
      expect(droppedApp(raw)).toBeUndefined();
    }
  });
});

describe("addresses", () => {
  afterEach(() => { document.querySelector("base")?.remove(); window.history.replaceState(null, "", "/"); });

  it("reads the pieces of a path", () => {
    expect(match("/app/:id", "/app/a%2Fb")).toEqual({ id: "a/b" });
    expect(match("/app/:id", "/app/")).toBeUndefined();
    expect(match("/app/:id", "/app/%E0%A4%A")).toBeUndefined();
    expect(match("/apps", "/app")).toBeUndefined();
  });

  it("stays on the same computer, and under the path of whoever serves us", () => {
    const base = document.createElement("base");
    base.setAttribute("href", "/apps/house/proxy/");
    document.head.append(base);
    window.history.replaceState(null, "", "/apps/house/proxy/apps?target=mini");
    expect(addressOf("/rules")).toBe("/apps/house/proxy/rules?target=mini");
    expect(addressOf("/rules", "local")).toBe("/apps/house/proxy/rules");
    go("/keys");
    expect(window.location.pathname).toBe("/apps/house/proxy/keys");
  });
});

describe("the look of the house", () => {
  it("starts with something when nothing was chosen, and knows a dark sky", () => {
    expect(chosenWorld({ house: "town", place: "hills", light: "night" })).toEqual({ house: "town", place: "hills", light: "night" });
    expect(chosenWorld({ house: "newer", place: "hills", light: "night" })).toBeUndefined();
    expect(chosenWorld({ house: "town", place: "hills", light: "constructor" })).toBeUndefined();
    expect(roomKind("unknown")).toEqual("study");
    expect(roomKind("paint")).toEqual("paint");
    expect(worldChoice(undefined)).toEqual({ house: "town", place: "hills", light: "night" });
    expect(hasDarkSky({ house: "town", place: "hills", light: "day" })).toBe(false);
    expect(hasDarkSky({ house: "town", place: "moon", light: "day" })).toBe(true);
  });
});

describe("desktop offers and consent", () => {
  it("only exposes the actions this installed app can use", () => {
    const app = create(AppSchema, { hasScreen: true, eligibility: { state: Availability.READY, supportedModes: [Mode.WHEN_NEEDED, Mode.PUT_AWAY] } });
    expect(modesFor(app).map(({ mode }) => mode)).toEqual([Mode.WHEN_NEEDED, Mode.PUT_AWAY]);
    expect(canOpen(app)).toBe(true);
    assert(app.eligibility);
    app.eligibility.state = Availability.UNVERIFIED;
    expect(canOpen(app)).toBe(false);
    app.eligibility.supportedModes = [];
    expect(modesFor(app)).toEqual([]);
  });

  it("only combines the steps of a single on-demand addition", () => {
    const subjectId = "menu";
    const asked = [wish.add(subjectId)];
    const plan = create(PlanChangeResponseSchema, { desktop: true, changes: [
      { kind: ChangeKind.ADD_APP, subjectId, subjectName: "Menu", data: { copyFirst: true }, downloadBytes: 0n, space: [{ id: "d", peakBytes: 900n }] },
      { kind: ChangeKind.SET_MODE, subjectId }, { kind: ChangeKind.SET_ROOM, subjectId },
    ] });
    expect(ordinaryAddition(plan, asked)?.subjectName).toBe("Menu");
    expect(ordinaryAddition(plan, [wish.add("other")])).toBeUndefined();
    expect(ordinaryAddition(plan, [...asked, wish.add("other")])).toBeUndefined();
    expect(ordinaryAddition({ ...plan, warnings: ["Check your files"] }, asked)).toBeUndefined();
    const [added, mode] = plan.changes;
    assert(mode && added?.data);
    mode.kind = ChangeKind.START_APP;
    expect(ordinaryAddition(plan, asked)).toBeUndefined();
    mode.kind = ChangeKind.SET_MODE;
    added.data.bytes = 1n;
    expect(ordinaryAddition(plan, asked)).toBeUndefined();
    added.data.bytes = 0n;
    added.downloadBytes = undefined;
    expect(ordinaryAddition(plan, asked)).toBeUndefined();
  });

  it("groups volumes and asks again for risk or cost changes, excluding fresh readings", () => {
    const plan = create(PlanChangeResponseSchema, { desktop: true, changes: [
      { space: [{ id: "d", freeBytes: 800n, retainedBytes: 20n, peakBytes: 130n, reserveBytes: 50n }] },
      { space: [{ id: "d", freeBytes: 600n, retainedBytes: 60n, peakBytes: 150n, reserveBytes: 100n }, { id: "f", peakBytes: 7n }] },
    ] });
    expect(costsOf(plan)).toMatchObject([{ free: 600n, retained: 80n, peak: 280n, reserve: 100n }, { peak: 7n }]);
    const seen = contentOf(plan);
    const space = plan.changes[1]?.space[0];
    assert(space);
    space.freeBytes = 590n;
    expect(contentOf(plan)).toEqual(seen);
    space.retainedBytes++;
    expect(contentOf(plan)).not.toEqual(seen);
  });
});
