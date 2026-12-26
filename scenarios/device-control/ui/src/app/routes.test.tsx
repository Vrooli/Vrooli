import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { AppRouter } from "./routes";
import { setOperatorScope } from "./operator";

vi.mock("../workbench/Workbench", () => ({ default: ({ page }: { page: string }) => <h1>{page}</h1> }));

function open(path: string) {
  return renderWithProviders(<AppRouter initialEntries={[path]} />, { withoutRouter: true });
}

describe("studio routes", () => {
  beforeEach(() =>
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init: RequestInit) => {
        const headers = { "X-Surface-Scope": "fixture" };
        return Promise.resolve(init.method === "HEAD"
          ? new Response(null, { headers })
          : Response.json({ surfaces: [] }, { headers }));
      }),
    ),
  );
  afterEach(() => {
    cleanupTestProviders();
    setOperatorScope(null);
    vi.unstubAllGlobals();
  });

  it.each([
    ["/", strings.welcome.title],
    ["/devices", strings.welcome.title],
    ["/live", strings.inventory.live],
    ["/settings", strings.pages.settings.title],
    ["/unknown", strings.common.missing],
  ])("renders %s", async (path, title) => {
    open(path);
    expect(await screen.findByRole("heading", { name: title, level: 1 })).toBeInTheDocument();
  });

  it("offers a first connection when Live opens without any saved device", async () => {
    open("/live");
    expect(await screen.findByRole("button", { name: strings.welcome.browser })).toBeEnabled();
    expect(screen.getByRole("button", { name: strings.welcome.connect })).toBeEnabled();
    expect(screen.queryByText(strings.inventory.none)).toBeNull();
  });

  it.each(["/", "/live"])("offers only device setup when the host has no browser service on %s", async path => {
    vi.mocked(fetch).mockImplementation(() =>
      Promise.resolve(Response.json({ surfaces: [], browser_available: false })),
    );
    open(path);
    expect(await screen.findByRole("button", { name: strings.welcome.connect })).toBeEnabled();
    expect(screen.getByText(strings.welcome.subtitle)).toBeVisible();
    expect(screen.queryByRole("button", { name: strings.welcome.browser })).toBeNull();
  });

  it("links back to saved devices when Live has only offline sessions", async () => {
    vi.mocked(fetch).mockImplementation(() => Promise.resolve(Response.json({
      surfaces: [{
        id: "retained", name: "Saved", kind: "browser", driver: "idle",
        capabilities: ["open"], availability: "offline",
      }],
    })));
    open("/live");
    expect(await screen.findByText(strings.inventory.allOffline)).toBeVisible();
    expect(screen.getByRole("link", { name: strings.detail.viewAll })).toHaveAttribute("href", "/");
    expect(screen.queryByText(strings.inventory.none)).toBeNull();
  });

  it.each(["library", "runs", "schedules"] as const)("opens the %s workspace directly", async (page) => {
    open("/" + page);
    expect(await screen.findByRole("heading", { name: page })).toBeInTheDocument();
    expect(screen.getByTestId(selectors.layout.link({ key: page }))).toHaveAttribute("aria-current", "page");
  });
});
