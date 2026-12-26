/**
 * The route table: five destinations plus Settings inside the Shell, the
 * public shared view outside it, and every old address redirected to its new
 * home with the fields an app's handoff carries. Pages and the Shell are
 * stand-ins here; their behaviour is tested beside them.
 */
import { cleanup, render, screen } from "@testing-library/react";
import { Outlet, RouterProvider, createMemoryRouter, useLocation } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";

const page = (name: string) => ({ default: () => <p data-testid="page">{name}</p> });
vi.mock("../observatory/shell/Shell", () => ({
  Shell: () => {
    const { pathname, search, hash } = useLocation();
    return <main data-address={`${pathname}${search}${hash}`}><Outlet /></main>;
  },
}));
vi.mock("../observatory/pages/today/TodayPage", () => page("today"));
vi.mock("../observatory/pages/inbox/InboxPage", () => page("inbox"));
vi.mock("../observatory/pages/calendar/CalendarPage", () => page("calendar"));
vi.mock("../observatory/pages/goals/GoalsPage", () => page("goals"));
vi.mock("../observatory/pages/review/ReviewPage", () => page("review"));
vi.mock("../observatory/pages/settings/SettingsPage", () => page("settings"));
vi.mock("../features/sharing/SharedViewerPage", () => ({ SharedViewerPage: () => <p data-testid="page">shared</p> }));

import { routes } from "../observatory/routes";
import { AppRouter } from "./routes";

afterEach(cleanup);

/** Opens an address and resolves with the page shown and the address the Shell ended up on. */
async function open(address: string) {
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [address] })} />);
  const shown = await screen.findByTestId("page");
  return { page: shown.textContent, address: document.querySelector("main")?.getAttribute("data-address") ?? null };
}

describe("routes", () => {
  it.each([
    ["/", "today"], ["/inbox", "inbox"], ["/calendar", "calendar"], ["/goals", "goals"], ["/goals/g-1", "goals"],
    ["/review", "review"], ["/settings", "settings"], ["/settings/hours", "settings"],
  ])("shows %s inside the Shell", async (address, expected) => {
    expect(await open(address)).toEqual({ page: expected, address });
  });

  it("serves the shared view outside the Shell", async () => {
    expect(await open("/shared#code.grant")).toEqual({ page: "shared", address: null });
  });

  it.each([
    ["/focus", "/"], ["/search?q=tax", "/"], ["/no-such-page", "/"], ["/plan/work", "/calendar"],
  ])("redirects the retired address %s to %s", async (from, to) => {
    expect(await open(from)).toMatchObject({ address: to });
  });

  it("sends a source deep link to the Inbox with its query and fragment", async () => {
    const from = "/plan/source-intents?source=nutrition-planner&intent=abc#prep";
    expect(await open(from)).toEqual({ page: "inbox", address: "/inbox?source=nutrition-planner&intent=abc#prep" });
  });

  it("sends Nutrition Planner's event link to Calendar on its day", async () => {
    expect(await open("/plan?date=2030-05-02&event=e-1")).toEqual({ page: "calendar", address: "/calendar?day=2030-05-02&event=e-1" });
  });

  it("sends a meal-block link to Calendar with the block fragment kept", async () => {
    const { page: shown, address } = await open("/plan/meal-block#workspace=w&date=2030-05-02&slot=dinner");
    expect(shown).toBe("calendar");
    expect(address).toMatch(/^\/calendar\?(day=2030-05-02&)?handoff=meal-block#workspace=w&date=2030-05-02&slot=dinner$/);
  });

  it("keeps the production router inside the Portal gateway's base path", async () => {
    const base = "/apps/personal-planner/proxy";
    const proxyWindow = Object.assign(window, { __VROOLI_PROXY_INFO__: { generatedAt: "test", primary: { path: base } } });
    window.history.replaceState(null, "", `${base}/inbox`);
    try {
      render(<AppRouter />);
      expect(await screen.findByTestId("page")).toHaveTextContent("inbox");
    } finally {
      Reflect.deleteProperty(proxyWindow, "__VROOLI_PROXY_INFO__");
      window.history.replaceState(null, "", "/");
    }
  });
});
