import { create } from "@bufbuild/protobuf";
import { Availability, Mode } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { ApplicationSchema, ApplicationState, ListApplicationsResponseSchema, } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { createElement } from "react";
import { Route, Routes, useParams } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { AppsPage } from "./AppsPage";

const api = vi.hoisted(() => ({ listApplications: vi.fn(), getPlan: vi.fn() }));
vi.mock("../api/applications", async (importOriginal) => ({ ...(await importOriginal<typeof import("../api/applications")>()), ...api }));

const NAME = "Name of awake";
const LINE = "Line of awake";
const PAGE = "http://localhost:4400/plan?wishes=abc";
const opened = (scenario: string) => `opened ${scenario}`;

const app = (scenario: string, state: ApplicationState, needsYou = "") =>
  create(ApplicationSchema, { scenario, label: `Name of ${scenario}`, description: `Line of ${scenario}`, state, needsYou });
const answers = (...applications: ReturnType<typeof app>[]) => api.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { applications }));

function Opened() {
  return createElement("p", null, opened(useParams().scenario ?? ""));
}

function show(path = "/apps") {
  renderWithProviders(createElement(Routes, null,
    createElement(Route, { path: "/apps", element: createElement(AppsPage) }),
    createElement(Route, { path: "/apps/:scenario", element: createElement(Opened) }),
  ), { initialEntries: [path] });
}

const card = async (scenario: string) => within(await screen.findByTestId(selectors.apps.card({ scenario })));

describe("the app library", () => {
  beforeEach(() => vi.resetAllMocks());
  afterEach(cleanup);

  it("says each app's name, line, state and what needs a person", async () => {
    answers(app("awake", ApplicationState.ON, "It needs a key"), app("sleeper", ApplicationState.ASLEEP), app("shelved", ApplicationState.PUT_AWAY), app("absent", ApplicationState.NOT_HERE));
    show();
    const awake = await card("awake");
    expect(awake.getByText(NAME)).toBeTruthy();
    expect(awake.getByText(LINE)).toBeTruthy();
    expect(awake.getByText(strings.applications.stateOn)).toBeTruthy();
    expect(awake.getByText(strings.applications.needsYou)).toBeTruthy();
    expect((await card("sleeper")).getByText(strings.applications.stateAsleep)).toBeTruthy();
    expect((await card("shelved")).getByText(strings.applications.statePutAway)).toBeTruthy();
    expect((await card("absent")).getByText(strings.applications.stateNotHere)).toBeTruthy();
    expect(screen.queryByTestId(selectors.apps.get({ scenario: "sleeper" }))).toBeNull();
    expect(screen.queryByTestId(selectors.apps.open({ scenario: "absent" }))).toBeNull();
  });

  it("opens a sleeping app with one press", async () => {
    answers(app("sleeper", ApplicationState.ASLEEP));
    show();
    fireEvent.click(await screen.findByTestId(selectors.apps.open({ scenario: "sleeper" })));
    expect(await screen.findByText(opened("sleeper"))).toBeTruthy();
  });

  it("adds nothing itself: one press goes to the ready plan", async () => {
    const assign = vi.fn();
    vi.stubGlobal("location", { origin: window.location.origin, href: window.location.href, assign });
    answers(app("absent", ApplicationState.NOT_HERE));
    api.getPlan.mockResolvedValue({ url: PAGE });
    show();
    fireEvent.click(await screen.findByTestId(selectors.apps.get({ scenario: "absent" })));
    await waitFor(() => expect(assign).toHaveBeenCalledWith(PAGE));
    vi.unstubAllGlobals();
  });

  it("shows the app asked for by a link or a spoken request, and says when Onboarding is closed", async () => {
    answers(app("shelved", ApplicationState.PUT_AWAY), app("awake", ApplicationState.ON));
    api.getPlan.mockRejectedValue(new Error("closed"));
    show("/apps?get=shelved");
    await waitFor(() => expect(screen.getByTestId(selectors.apps.list).children).toHaveLength(1));
    expect(api.getPlan).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId(selectors.apps.get({ scenario: "shelved" })));
    expect(await screen.findByText(strings.applications.getNoPage)).toBeTruthy();
  });

  it("says what stands in the way, and goes nowhere", async () => {
    const assign = vi.fn();
    vi.stubGlobal("location", { origin: window.location.origin, href: window.location.href, assign });
    answers(app("absent", ApplicationState.NOT_HERE));
    const blocker = "There is not enough room.";
    api.getPlan.mockResolvedValue({ blocker });
    show();
    fireEvent.click(await screen.findByTestId(selectors.apps.get({ scenario: "absent" })));
    expect(await screen.findByText(blocker)).toBeTruthy();
    expect(assign).not.toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it("shows the measured memory of an app that is on, and where a new one comes from", async () => {
    answers(
      create(ApplicationSchema, { scenario: "awake", state: ApplicationState.ON, memoryBytes: 305n * 1_048_576n }),
      create(ApplicationSchema, { scenario: "offered", state: ApplicationState.NOT_HERE, fromSite: true }),
    );
    show();
    expect((await card("awake")).getByText(strings.applications.stateMemory)).toBeTruthy();
    expect((await card("offered")).getByText(strings.applications.stateFromSite)).toBeTruthy();
  });

  it("carries the library decision, last checked mode and desktop window requirement", async () => {
    const reason = "No verified version is available.";
    answers(
      create(ApplicationSchema, { scenario: "unsigned", state: ApplicationState.NOT_HERE, eligibility: { state: Availability.UNVERIFIED, reason, included: true } }),
      create(ApplicationSchema, { scenario: "desktop", state: ApplicationState.ASLEEP, mode: Mode.WHEN_NEEDED, eligibility: { state: Availability.READY, requiresDesktopWindow: true } }),
      create(ApplicationSchema, { scenario: "offered", state: ApplicationState.NOT_HERE, eligibility: { state: Availability.NEEDS_APPROVAL, included: true } }),
      create(ApplicationSchema, { scenario: "check", state: ApplicationState.NOT_HERE, eligibility: { state: Availability.NEEDS_CHECK } }),
    );
    show();
    const unsigned = await card("unsigned");
    expect(unsigned.getByText(reason)).toBeTruthy();
    expect(unsigned.queryByRole("button")).toBeNull();
    const desktop = await card("desktop");
    expect(desktop.getByText(strings.applications.desktopOnly)).toBeTruthy();
    expect(desktop.getByText([strings.applications.stateAsleep, strings.applications.whenNeeded].join(" · "))).toBeTruthy();
    expect(desktop.queryByRole("button")).toBeNull();
    const available = await card("offered");
    expect(available.getByText(strings.applications.included)).toBeTruthy();
    expect(available.getByRole("button", { name: strings.applications.get })).toBeTruthy();
    expect((await card("check")).getByRole("button", { name: strings.applications.check })).toBeTruthy();
    expect(api.getPlan).not.toHaveBeenCalled();
  });

  it("shows a failed list without also calling it empty", async () => {
    const refusedReason = "The list could not be verified.";
    api.listApplications.mockResolvedValue(create(ListApplicationsResponseSchema, { site: { refusedReason } }));
    show();
    expect(await screen.findByText(refusedReason)).toBeTruthy();
    expect(screen.queryByText(strings.applications.empty)).toBeNull();
  });

  it("shows the new state when the person comes back, and keeps the old list when it cannot load", async () => {
    answers(app("absent", ApplicationState.NOT_HERE));
    show();
    await card("absent");
    answers(app("absent", ApplicationState.ON));
    fireEvent(window, new Event("visibilitychange"));
    expect(await screen.findByTestId(selectors.apps.open({ scenario: "absent" }))).toBeTruthy();
    api.listApplications.mockRejectedValue(new Error("gone"));
    fireEvent(window, new Event("visibilitychange"));
    expect(await screen.findByText(strings.applications.staleList)).toBeTruthy();
    expect(screen.getByTestId(selectors.apps.open({ scenario: "absent" })).hasAttribute("disabled")).toBe(true);
  });

  it("offers to try again when the first list cannot load", async () => {
    api.listApplications.mockRejectedValue(new Error("starting"));
    show();
    expect(await screen.findByText(strings.applications.loadFailed)).toBeTruthy();
    answers(app("awake", ApplicationState.ON));
    fireEvent.click(screen.getByTestId(selectors.apps.retry));
    expect(await card("awake")).toBeTruthy();
    expect(screen.queryByText(strings.applications.loadFailed)).toBeNull();
  });

  it("puts the best fit first in a search, here or not", async () => {
    const named = (scenario: string, label: string, state: ApplicationState, description = "") => create(ApplicationSchema, { scenario, label, state, description });
    answers(
      named("mail", "Mail", ApplicationState.ON, "Plan your day"),
      named("deploy", "Aeroplane", ApplicationState.ON),
      named("planner", "Planner", ApplicationState.NOT_HERE),
      named("day", "Day planner", ApplicationState.ASLEEP),
    );
    show();
    await card("mail");
    fireEvent.change(screen.getByTestId(selectors.apps.search), { target: { value: "plan" } });
    const order = () => Array.from(screen.getByTestId(selectors.apps.list).children, (item) => item.querySelector("h2")?.textContent);
    expect(order()).toEqual(["Planner", "Day planner", "Aeroplane", "Mail"]);
  });

  it("lists five hundred apps and finds one", async () => {
    answers(...Array.from({ length: 500 }, (_, index) => app(`app-${index}`, ApplicationState.ASLEEP)));
    show();
    await waitFor(() => expect(screen.getByTestId(selectors.apps.list).children).toHaveLength(500), { timeout: 30_000 });
    fireEvent.change(screen.getByTestId(selectors.apps.search), { target: { value: "app-499" } });
    await waitFor(() => expect(screen.getByTestId(selectors.apps.list).children).toHaveLength(1), { timeout: 30_000 });
  }, 60_000);
});
