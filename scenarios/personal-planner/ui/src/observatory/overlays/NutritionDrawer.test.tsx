import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError, type Client } from "@connectrpc/connect";
import {
  CalendarEventSchema, CalendarService, CreateEventResponseSchema, GetEventCommandStatusResponseSchema,
  NutritionOriginSchema, SetEventCanceledResponseSchema, UpdateEventResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/calendar/calendar_pb";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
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

const rpc = vi.hoisted(() => ({
  listCalendarSources: vi.fn(), listWorkItems: vi.fn(), getCurrentSession: vi.fn(),
  getEventCommandStatus: vi.fn<Client<typeof CalendarService>["getEventCommandStatus"]>(),
  createEvent: vi.fn<Client<typeof CalendarService>["createEvent"]>(),
  updateEvent: vi.fn<Client<typeof CalendarService>["updateEvent"]>(),
  setEventCanceled: vi.fn<Client<typeof CalendarService>["setEventCanceled"]>(),
}));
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

const notFound = () => new ConnectError("no event", Code.NotFound);
const timestamp = () => timestampFromDate(new Date("2026-12-18T00:00:00Z"));

/** A stored event as the generated Connect wire returns it. */
const stored = (over: MessageInitShape<typeof CalendarEventSchema> = {}) => create(CalendarEventSchema, {
  id: "e1", title: "Dinner · tofu bowl", subject: "", notes: "", eventKind: "meal", availability: "busy", timezone: "America/New_York", allDay: false,
  startDate: "", endDateExclusive: "", startAt: "2026-12-21T23:00:00Z", endAt: "2026-12-21T23:45:00Z", provider: "native", providerCalendarId: "",
  providerEventId: "", occurrenceId: "", revision: 1n, canceled: false, createdAt: timestamp(), updatedAt: timestamp(),
  nutritionOrigin: create(NutritionOriginSchema, {
    contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
    planRevision: "12", recipeId: "tofu", recipeRevision: "4",
  }),
  ...over,
});

const storedFromRequest = (event: MessageInitShape<typeof CalendarEventSchema> = {}, over: MessageInitShape<typeof CalendarEventSchema> = {}) => create(CalendarEventSchema, {
  ...event,
  id: "e1", revision: 1n, canceled: false, provider: "native", providerCalendarId: "", providerEventId: "", occurrenceId: "",
  createdAt: timestamp(), updatedAt: timestamp(), ...over,
} as MessageInitShape<typeof CalendarEventSchema>);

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
  rpc.getEventCommandStatus.mockRejectedValue(notFound());
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("event link (plan?view=month&nutrition_…)", () => {
  it("lands on Calendar on its day with the proposal open, creates nothing until confirmed, then reviews the accepted event", async () => {
    rpc.createEvent.mockImplementation((input) => Promise.resolve(create(CreateEventResponseSchema, {
      event: storedFromRequest(input.event),
    })));
    const seen = land(EVENT_LINK);
    const dialog = await screen.findByRole("dialog", { name: "Dinner · tofu bowl" });
    expect(seen.where).toMatch(/^\/calendar\?day=2026-12-21&/);
    expect(new URLSearchParams(seen.where.split("?")[1]).get("nutrition_source_event_id")).toBe("meal:2026-12-21:dinner");
    expect(within(dialog).getByText(tx(n.source))).toBeInTheDocument();
    expect(await within(dialog).findByRole("textbox", { name: tx(n.fields.title) })).toHaveValue("Dinner · tofu bowl");
    expect(within(dialog).getByLabelText(tx(n.fields.starts))).toHaveValue("18:00");
    expect(within(dialog).getByLabelText(tx(n.fields.length))).toHaveValue(45);
    await waitFor(() => expect(rpc.getEventCommandStatus).toHaveBeenCalledWith({ idempotencyKey: MEAL_KEY }));
    expect(rpc.createEvent).not.toHaveBeenCalled();
    // The proposed time previews on the grid.
    expect(seen.overlays?.ghost?.blocks).toEqual([{ date: "2026-12-21", start: 1080, minutes: 45 }]);

    fireEvent.click(within(dialog).getByRole("button", { name: tx(n.add) }));
    await waitFor(() => expect(rpc.createEvent).toHaveBeenCalledTimes(1));
    expect(rpc.createEvent.mock.calls[0]?.[0]).toMatchObject({
      idempotencyKey: MEAL_KEY,
      event: {
        title: "Dinner · tofu bowl", subject: "", notes: "Owner review required", location: "", eventKind: "meal",
        availability: "busy", timezone: "America/New_York", allDay: false, startDate: "", endDateExclusive: "",
        startAt: "2026-12-21T18:00:00-05:00", endAt: "2026-12-21T18:45:00-05:00",
        nutritionOrigin: {
          contractVersion: 1, workspaceId: "home", sourceEventId: "meal:2026-12-21:dinner", eventKind: "meal",
          planRevision: "12", recipeId: "tofu", recipeRevision: "4",
        },
      },
    });
    expect(await screen.findByText(tx(n.addedToast, { title: "Dinner · tofu bowl", day: dayLong("2026-12-21"), time: "18:00" }))).toBeInTheDocument();
    await waitFor(() => expect(seen.where).toBe("/calendar?day=2026-12-21"));
    expect(seen.overlays?.drawer).toEqual({ kind: "event", id: "event:e1" });
  });

  it("reopening an accepted source shows the event for review and edits it at its revision", async () => {
    let event = stored({ revision: 3n });
    rpc.getEventCommandStatus.mockImplementation(() => Promise.resolve(create(GetEventCommandStatusResponseSchema, { event })));
    rpc.updateEvent.mockImplementation((input) => {
      event = storedFromRequest(input.event, { id: "e1", revision: 4n, createdAt: event.createdAt, updatedAt: event.updatedAt });
      return Promise.resolve(create(UpdateEventResponseSchema, { event }));
    });
    land(EVENT_LINK);
    expect(await screen.findByText(tx(n.acceptedHead))).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: tx(n.add) })).toBeNull();
    fireEvent.change(screen.getByRole("textbox", { name: tx(n.fields.title) }), { target: { value: "Dinner · tofu bowl (late)" } });
    fireEvent.click(screen.getByRole("button", { name: tx(n.saveChanges) }));
    await waitFor(() => expect(rpc.updateEvent).toHaveBeenCalledTimes(1));
    expect(rpc.updateEvent.mock.calls[0]?.[0]).toMatchObject({
      expectedRevision: 3n,
      event: { id: "e1", title: "Dinner · tofu bowl (late)", eventKind: "meal" },
    });
    expect(rpc.createEvent).not.toHaveBeenCalled();
  });

  it("an edit that lost a race says so and reloads the current revision on Check again", async () => {
    let revision = 3n;
    rpc.getEventCommandStatus.mockImplementation(() => Promise.resolve(create(GetEventCommandStatusResponseSchema, { event: stored({ revision }) })));
    rpc.updateEvent.mockRejectedValueOnce(new ConnectError("stale", Code.Aborted));
    land(EVENT_LINK);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.saveChanges) }));
    expect(await screen.findByText(tx(n.failure.conflict))).toBeInTheDocument();
    revision = 5n;
    fireEvent.click(screen.getByRole("button", { name: tx(n.checkAgain) }));
    expect(await screen.findByText(tx(n.revision, { day: dayLong("2026-12-21"), revision: 5 }))).toBeInTheDocument();
  });

  it("a save whose reply was lost stays locked until Check again finds it, with no second create", async () => {
    let accepted: ReturnType<typeof stored> | null = null;
    rpc.getEventCommandStatus.mockImplementation(() => accepted
      ? Promise.resolve(create(GetEventCommandStatusResponseSchema, { event: accepted }))
      : Promise.reject(notFound()));
    rpc.createEvent.mockImplementation(() => {
      accepted = stored();
      return Promise.reject(new ConnectError("gateway", Code.Unavailable));
    });
    land(EVENT_LINK);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.add) }));
    expect(await screen.findByText(tx(n.failure.uncertain))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: tx(n.add) })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: tx(n.checkAgain) }));
    expect(await screen.findByText(tx(n.acceptedHead))).toBeInTheDocument();
    expect(rpc.createEvent).toHaveBeenCalledTimes(1);
  });

  it("an unreadable link says why and adds nothing", async () => {
    land(EVENT_LINK.replace("nutrition_event_kind=meal", "nutrition_event_kind=personal"));
    expect(await screen.findByText(tx(n.unreadable), { selector: ".dt" })).toBeInTheDocument();
    expect(screen.getByText(new RegExp(tx(n.errors.kind)))).toBeInTheDocument();
    expect(rpc.getEventCommandStatus).not.toHaveBeenCalled();
    expect(rpc.createEvent).not.toHaveBeenCalled();
  });

  it("an accepted-event review link opens that event", async () => {
    const seen = land("/plan?view=month&event=e9&date=2026-12-21");
    await waitFor(() => expect(seen.overlays?.drawer).toEqual({ kind: "event", id: "event:e9" }));
    expect(seen.where).toBe("/calendar?day=2026-12-21");
  });
});

describe("meal-block link (plan/meal-block#contract=nutrition.v1…)", () => {
  it("lands on the planned day, asks for a start, and adds the cook block with its typed source", async () => {
    rpc.createEvent.mockImplementation((input) => Promise.resolve(create(CreateEventResponseSchema, {
      event: storedFromRequest(input.event),
    })));
    const seen = land(`/plan/meal-block${BLOCK_HASH}`);
    const dialog = await screen.findByRole("dialog", { name: "Cook tofu" });
    expect(seen.where).toBe("/calendar?day=2026-12-21&handoff=meal-block");
    expect(within(dialog).getByText(tx(n.kinds.cook))).toBeInTheDocument();
    fireEvent.click(await within(dialog).findByRole("button", { name: tx(n.add) }));
    expect(await within(dialog).findByText(tx(n.problems.time))).toBeInTheDocument();
    expect(rpc.createEvent).not.toHaveBeenCalled();

    fireEvent.change(within(dialog).getByLabelText(tx(n.fields.starts)), { target: { value: "17:30" } });
    fireEvent.click(within(dialog).getByRole("button", { name: tx(n.add) }));
    await waitFor(() => expect(rpc.createEvent).toHaveBeenCalledTimes(1));
    expect(rpc.createEvent.mock.calls[0]?.[0]).toMatchObject({
      idempotencyKey: COOK_KEY,
      event: {
        title: "Cook tofu", subject: "Nooch", notes: "Nooch planned date 2026-12-21, plan revision 7", location: "", eventKind: "cook",
        availability: "busy", timezone: "America/New_York", allDay: false, startDate: "", endDateExclusive: "",
        startAt: "2026-12-21T22:30:00.000Z", endAt: "2026-12-21T23:15:00.000Z",
        nutritionOrigin: {
          contractVersion: 1, workspaceId: "home", sourceEventId: "cook:2026-12-21:dinner", eventKind: "cook",
          planRevision: "7", recipeId: "tofu", recipeRevision: "4",
        },
      },
    });
    // Reconcile reads always run before the create.
    expect(rpc.getEventCommandStatus.mock.calls.length).toBeGreaterThanOrEqual(2);
    expect(rpc.getEventCommandStatus.mock.calls.slice(0, 2).every(([input]) => input.idempotencyKey === COOK_KEY)).toBe(true);
    expect(rpc.getEventCommandStatus.mock.invocationCallOrder[1]!).toBeLessThan(rpc.createEvent.mock.invocationCallOrder[0]!);
  });

  it("cancels and restores the accepted block through typed Connect while keeping its source", async () => {
    let event = stored({
      id: "e2", title: "Cook tofu", eventKind: "cook", revision: 2n,
      nutritionOrigin: create(NutritionOriginSchema, {
        contractVersion: 1, workspaceId: "home", sourceEventId: "cook:2026-12-21:dinner", eventKind: "cook",
        planRevision: "7", recipeId: "tofu", recipeRevision: "4",
      }),
    });
    rpc.getEventCommandStatus.mockImplementation(() => Promise.resolve(create(GetEventCommandStatusResponseSchema, { event })));
    rpc.setEventCanceled.mockImplementation((input) => {
      event = create(CalendarEventSchema, { ...event, canceled: input.canceled === true, revision: (input.expectedRevision ?? 0n) + 1n });
      return Promise.resolve(create(SetEventCanceledResponseSchema, { event }));
    });
    land(`/plan/meal-block${BLOCK_HASH}`);
    fireEvent.click(await screen.findByRole("button", { name: tx(n.cancelEvent) }));
    expect(await screen.findByText(tx(n.canceledHead))).toBeInTheDocument();
    expect(rpc.setEventCanceled).toHaveBeenLastCalledWith({ eventId: "e2", expectedRevision: 2n, canceled: true });
    expect(rpc.createEvent).not.toHaveBeenCalled();
    act(() => { fireEvent.click(screen.getByRole("button", { name: tx(n.restore) })); });
    await waitFor(() => expect(rpc.setEventCanceled).toHaveBeenLastCalledWith({ eventId: "e2", expectedRevision: 3n, canceled: false }));
  });
});
