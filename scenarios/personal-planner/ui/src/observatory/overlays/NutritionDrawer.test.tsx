import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { setLocale } from "../../i18n";
import { dayLong } from "../model/format";
import { nutritionKey } from "../model/nutritionHandoff";
import { OpenDrawer, renderCalendar, SOURCES, tx, Where } from "../pages/calendar/calendarTestKit";
import { PlanRedirect, useHandoffDrawer } from "../pages/calendar/handoff";
import type { OverlayState } from "../state/overlays";
import { DrawerLayer } from "./layers";

const rpc = vi.hoisted(() => ({ listCalendarSources: vi.fn(), listWorkItems: vi.fn(), getCurrentSession: vi.fn() }));
vi.mock("@connectrpc/connect", async (importOriginal) => ({
  ...await importOriginal<typeof import("@connectrpc/connect")>(),
  createClient: () => rpc,
}));

const n = strings.observatory.calendar.nutrition;

/** Nutrition Planner's links exactly as mealCalendar.ts builds them. */
const EVENT_LINK = "/plan?" + new URLSearchParams({
  view: "month", nutrition_event_kind: "meal", nutrition_title: "Dinner · tofu bowl", nutrition_notes: "Owner review required",
  nutrition_start_at: "2026-12-21T18:00:00-05:00", nutrition_end_at: "2026-12-21T18:45:00-05:00", nutrition_timezone: "America/New_York",
  nutrition_workspace_id: "home", nutrition_source_event_id: "meal:2026-12-21:dinner", nutrition_plan_revision: "12",
  nutrition_recipe_id: "tofu", nutrition_recipe_revision: "4",
}).toString();
const BLOCK_HASH = "#" + new URLSearchParams({
  contract: "nutrition.v1", workspace: "home", date: "2026-12-21", slot: "dinner", kind: "cook", title: "Cook tofu", revision: "7",
  recipe: "tofu", recipeRevision: "4", timezone: "America/New_York", sourceEvent: "cook:2026-12-21:dinner", minutes: "45",
}).toString();
const MEAL_KEY = nutritionKey("home", "meal:2026-12-21:dinner");
const COOK_KEY = nutritionKey("home", "cook:2026-12-21:dinner");

/** A stored event as the REST API returns it. */
const stored = (over: Record<string, unknown> = {}) => ({
  id: "e1", title: "Dinner · tofu bowl", subject: "", notes: "", event_kind: "meal", availability: "busy", timezone: "America/New_York", all_day: false,
  start_date: "", end_date_exclusive: "", start_at: "2026-12-21T23:00:00Z", end_at: "2026-12-21T23:45:00Z", provider: "", provider_calendar_id: "",
  provider_event_id: "", occurrence_id: "", revision: 1, canceled: false, created_at: "2026-12-18T00:00:00Z", updated_at: "2026-12-18T00:00:00Z",
  nutrition_origin: { contract_version: 1, workspace_id: "home", source_event_id: "meal:2026-12-21:dinner", event_kind: "meal", plan_revision: "12", recipe_id: "tofu", recipe_revision: "4" },
  ...over,
});

type Call = { method: string; path: string; body: Record<string, unknown> | null };
/** The calendar event REST surface: `lookup` answers the command-key read, `write` the POST/PUT/cancel. */
function stubEvents({ lookup = () => null, write = (c) => stored({ ...c.body }) }: { lookup?: () => unknown; write?: (c: Call) => unknown } = {}) {
  const calls: Call[] = [];
  vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit) => {
    const path = new URL(url, "http://x").pathname;
    const call: Call = { method: init?.method ?? "GET", path, body: typeof init?.body === "string" ? JSON.parse(init.body) as Record<string, unknown> : null };
    calls.push(call);
    const reply = path.includes("/event-commands/") ? lookup() : write(call);
    if (reply instanceof Response) return Promise.resolve(reply);
    return Promise.resolve(reply === null ? Response.json({ code: "not_found", message: "no event" }, { status: 404 }) : Response.json(reply));
  }));
  return calls;
}

function Calendar() {
  useHandoffDrawer();
  return <DrawerLayer />;
}

function land(path: string) {
  const seen: { where: string; overlays?: OverlayState } = { where: "" };
  renderCalendar(
    <>
      <Routes>
        <Route path="/plan" element={<PlanRedirect path="plan" />} />
        <Route path="/plan/meal-block" element={<PlanRedirect path="meal-block" />} />
        <Route path="/calendar" element={<Calendar />} />
      </Routes>
      <Where onChange={(w) => { seen.where = w; }} />
      <OpenDrawer onState={(s) => { seen.overlays = s; }} />
    </>,
    { path },
  );
  return seen;
}

beforeEach(async () => {
  await setLocale("en");
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  for (const fn of Object.values(rpc)) fn.mockReset();
  rpc.listCalendarSources.mockResolvedValue({ sources: SOURCES, colorTokens: [] });
  rpc.listWorkItems.mockResolvedValue({ workItems: [] });
  rpc.getCurrentSession.mockResolvedValue({});
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("event link (plan?view=month&nutrition_…)", () => {
  it("lands on Calendar on its day with the proposal open, creates nothing until confirmed, then reviews the accepted event", async () => {
    const calls = stubEvents();
    const seen = land(EVENT_LINK);
    const dialog = await screen.findByRole("dialog", { name: "Dinner · tofu bowl" });
    expect(seen.where).toMatch(/^\/calendar\?day=2026-12-21&/);
    expect(new URLSearchParams(seen.where.split("?")[1]).get("nutrition_source_event_id")).toBe("meal:2026-12-21:dinner");
    expect(within(dialog).getByText(tx(n.source))).toBeInTheDocument();
    expect(await within(dialog).findByRole("textbox", { name: tx(n.fields.title) })).toHaveValue("Dinner · tofu bowl");
    expect(within(dialog).getByLabelText(tx(n.fields.starts))).toHaveValue("18:00");
    expect(within(dialog).getByLabelText(tx(n.fields.length))).toHaveValue(45);
    await waitFor(() => expect(calls).toEqual([{ method: "GET", path: `/api/v1/calendar/event-commands/${MEAL_KEY}`, body: null }]));
    // The proposed time previews on the grid.
    expect(seen.overlays?.ghost?.blocks).toEqual([{ date: "2026-12-21", start: 1080, minutes: 45 }]);

    fireEvent.click(within(dialog).getByRole("button", { name: tx(n.add) }));
    await waitFor(() => expect(calls.find((c) => c.method === "POST")).toBeTruthy());
    const post = calls.find((c) => c.method === "POST");
    expect(post?.path).toBe("/api/v1/calendar/events");
    expect(post?.body).toMatchObject({
      idempotency_key: MEAL_KEY, title: "Dinner · tofu bowl", notes: "Owner review required", event_kind: "meal", timezone: "America/New_York",
      start_at: "2026-12-21T18:00:00-05:00", end_at: "2026-12-21T18:45:00-05:00",
      nutrition_origin: { contract_version: 1, workspace_id: "home", source_event_id: "meal:2026-12-21:dinner", event_kind: "meal", plan_revision: "12", recipe_id: "tofu", recipe_revision: "4" },
    });
    expect(await screen.findByText(tx(n.addedToast, { title: "Dinner · tofu bowl", day: dayLong("2026-12-21"), time: "18:00" }))).toBeInTheDocument();
    await waitFor(() => expect(seen.where).toBe("/calendar?day=2026-12-21"));
    expect(seen.overlays?.drawer).toEqual({ kind: "event", id: "event:e1" });
  });

  it("reopening an accepted source shows the event for review and edits it at its revision", async () => {
    let event = stored({ revision: 3 });
    const calls = stubEvents({ lookup: () => event, write: (c) => (event = stored({ ...c.body, revision: 4 })) });
    land(EVENT_LINK);
    expect(await screen.findByText(tx(n.acceptedHead))).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: tx(n.add) })).toBeNull();
    fireEvent.change(screen.getByRole("textbox", { name: tx(n.fields.title) }), { target: { value: "Dinner · tofu bowl (late)" } });
    fireEvent.click(screen.getByRole("button", { name: tx(n.saveChanges) }));
    await waitFor(() => expect(calls.find((c) => c.method === "PUT")?.body).toMatchObject({ title: "Dinner · tofu bowl (late)", expected_revision: 3 }));
    expect(calls.find((c) => c.method === "PUT")?.path).toBe("/api/v1/calendar/events/e1");
    expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/calendar/events")).toBe(false);
  });

  it("an edit that lost a race says so and reloads the current revision on Check again", async () => {
    let revision = 3;
    stubEvents({ lookup: () => stored({ revision }), write: () => Response.json({ code: "conflict", message: "stale" }, { status: 409 }) });
    land(EVENT_LINK);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.saveChanges) }));
    expect(await screen.findByText(tx(n.failure.conflict))).toBeInTheDocument();
    revision = 5;
    fireEvent.click(screen.getByRole("button", { name: tx(n.checkAgain) }));
    expect(await screen.findByText(tx(n.revision, { day: dayLong("2026-12-21"), revision: 5 }))).toBeInTheDocument();
  });

  it("a save whose reply was lost stays locked until Check again finds it, with no second create", async () => {
    let accepted: unknown = null;
    const calls = stubEvents({ lookup: () => accepted, write: () => { accepted = stored(); return Response.json({ message: "gateway" }, { status: 502 }); } });
    land(EVENT_LINK);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.add) }));
    expect(await screen.findByText(tx(n.failure.uncertain))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: tx(n.add) })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: tx(n.checkAgain) }));
    expect(await screen.findByText(tx(n.acceptedHead))).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("an unreadable link says why and adds nothing", async () => {
    const calls = stubEvents();
    land(EVENT_LINK.replace("nutrition_event_kind=meal", "nutrition_event_kind=personal"));
    expect(await screen.findByText(tx(n.unreadable), { selector: ".dt" })).toBeInTheDocument();
    expect(screen.getByText(new RegExp(tx(n.errors.kind)))).toBeInTheDocument();
    expect(calls).toEqual([]);
  });

  it("an accepted-event review link opens that event", async () => {
    stubEvents();
    const seen = land("/plan?view=month&event=e9&date=2026-12-21");
    await waitFor(() => expect(seen.overlays?.drawer).toEqual({ kind: "event", id: "event:e9" }));
    expect(seen.where).toBe("/calendar?day=2026-12-21");
  });
});

describe("meal-block link (plan/meal-block#contract=nutrition.v1…)", () => {
  it("lands on the planned day, asks for a start, and adds the cook block with its typed source", async () => {
    const calls = stubEvents();
    const seen = land(`/plan/meal-block${BLOCK_HASH}`);
    const dialog = await screen.findByRole("dialog", { name: "Cook tofu" });
    expect(seen.where).toBe("/calendar?day=2026-12-21&handoff=meal-block");
    expect(within(dialog).getByText(tx(n.kinds.cook))).toBeInTheDocument();
    fireEvent.click(await within(dialog).findByRole("button", { name: tx(n.add) }));
    expect(await within(dialog).findByText(tx(n.problems.time))).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST")).toBe(false);

    fireEvent.change(within(dialog).getByLabelText(tx(n.fields.starts)), { target: { value: "17:30" } });
    fireEvent.click(within(dialog).getByRole("button", { name: tx(n.add) }));
    await waitFor(() => expect(calls.find((c) => c.method === "POST")?.body).toMatchObject({
      idempotency_key: COOK_KEY, title: "Cook tofu", subject: "Nooch", notes: "Nooch planned date 2026-12-21, plan revision 7", event_kind: "cook",
      start_at: "2026-12-21T22:30:00.000Z", end_at: "2026-12-21T23:15:00.000Z",
      nutrition_origin: { contract_version: 1, workspace_id: "home", source_event_id: "cook:2026-12-21:dinner", event_kind: "cook", plan_revision: "7", recipe_id: "tofu", recipe_revision: "4" },
    }));
    // A reconcile read always runs before the create.
    expect(calls.slice(0, 3).map((c) => c.method)).toEqual(["GET", "GET", "POST"]);
  });

  it("cancels and restores the accepted block, keeping its source", async () => {
    let event = stored({ id: "e2", title: "Cook tofu", event_kind: "cook", revision: 2, nutrition_origin: { contract_version: 1, workspace_id: "home", source_event_id: "cook:2026-12-21:dinner", event_kind: "cook", plan_revision: "7", recipe_id: "tofu", recipe_revision: "4" } });
    const calls = stubEvents({ lookup: () => event, write: (c) => (event = { ...event, canceled: c.body?.canceled === true, revision: event.revision + 1 }) });
    land(`/plan/meal-block${BLOCK_HASH}`);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.cancelEvent) }));
    expect(await screen.findByText(tx(n.canceledHead))).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/cancel"))).toEqual({ method: "POST", path: "/api/v1/calendar/events/e2/cancel", body: { expected_revision: 2, canceled: true } });
    act(() => { fireEvent.click(screen.getByRole("button", { name: tx(n.restore) })); });
    await waitFor(() => expect(calls.filter((c) => c.path.endsWith("/cancel")).at(-1)?.body).toEqual({ expected_revision: 3, canceled: false }));
  });
});
