import { transferableAbortController } from "node:util";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { BrowserbaseSettings } from "../pages/BrowserbaseSettings";
import type { Inventory, LinkedComputer } from "../api/surfaces";
import { scenarioOrigin } from "../api/scenarioOrigin";
import { AppRouter } from "../app/routes";
import { setOperatorScope } from "../app/operator";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { CapacityOffers } from "./Capacity";
import { Compute } from "./Compute";

function fixture({ manager = "http://localhost:22991", computers = [] as LinkedComputer[], screen: surface = "" } = {}) {
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, init?: RequestInit) => {
      const { pathname } = new URL(address, location.origin);
      if (init?.method && !["GET", "HEAD"].includes(init.method)) throw new Error("Unexpected write");
      calls.push(pathname);
      const json = (data: unknown) =>
        Promise.resolve(Response.json(data, { headers: { "X-Surface-Scope": "fixture" } }));
      if (pathname.endsWith("/surfaces/compute")) return json(manager ? { manager_url: manager } : {});
      if (pathname.endsWith("/desktop/local")) return json({ node_id: "home", surface_id: surface });
      if (pathname.endsWith("/surfaces/host-screen"))
        return json({ id: "host-screen", name: "Local desktop", kind: "desktop", availability: "offline", driver: "idle", capabilities: [] });
      if (pathname.endsWith("/desktop/computers"))
        return json({ computers, origin: "http://localhost:31007" });
      return json({ surfaces: [], browserbase: { ready: false } });
    }),
  );
  return calls;
}

beforeEach(async () => {
  vi.stubGlobal("AbortController", transferableAbortController().constructor);
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  act(() => setOperatorScope(null));
  vi.unstubAllGlobals();
});

it("sends a person to Compute Manager for rented computers", async () => {
  fixture();
  renderWithProviders(<Compute />);
  const link = await screen.findByRole("link", { name: i18n.t(strings.capacity.manager) });
  expect(link).toHaveAttribute("href", "http://localhost:22991/");
});

it("says so instead of offering a dead link when Compute Manager isn't there", async () => {
  fixture({ manager: "" });
  renderWithProviders(<Compute />);
  expect(await screen.findByText(i18n.t(strings.capacity.offline))).toBeVisible();
  expect(screen.queryByRole("link")).toBeNull();
});

it("offers the cloud browser only where a browser is wanted", async () => {
  const calls = fixture();
  const view = renderWithProviders(<CapacityOffers kind="tv" />);
  expect(calls).toHaveLength(0);
  view.rerender(<CapacityOffers kind="browser" />);
  expect(await screen.findByRole("link", { name: /Cloud browser/ })).toHaveAttribute(
    "href",
    "/settings?section=connections",
  );
});

it("opens the computer named by its Bridge machine id", async () => {
  fixture({ computers: [{ id: "office-mac", name: "Minimouse", os: "macos", online: true }] });
  renderWithProviders(<AppRouter initialEntries={["/devices/by-node/office-mac"]} />, { withoutRouter: true });
  const frame = await screen.findByTitle<HTMLIFrameElement>(i18n.t(strings.connect.desktopSetup.remote));
  expect(frame.src).toBe("http://localhost:31007/desktops#node=office-mac");
});

it("lands an unknown machine id on the device list with a plain message", async () => {
  fixture({ computers: [{ id: "office-mac", name: "Minimouse", os: "macos", online: true }] });
  renderWithProviders(<AppRouter initialEntries={["/devices/by-node/gone"]} />, { withoutRouter: true });
  expect(await screen.findByText(i18n.t(strings.computers.unknown_id))).toBeVisible();
  expect(await screen.findByRole("link", { name: "Minimouse" })).toBeVisible();
});

it("opens this computer's own screen page by its Bridge machine id", async () => {
  const calls = fixture({ screen: "host-screen" });
  renderWithProviders(<AppRouter initialEntries={["/devices/by-node/home"]} />, { withoutRouter: true });
  await waitFor(() => expect(calls).toContain("/api/v1/surfaces/host-screen"));
});

it("says this computer has no screen set up instead of calling it unknown", async () => {
  fixture();
  renderWithProviders(<AppRouter initialEntries={["/devices/by-node/home"]} />, { withoutRouter: true });
  expect(await screen.findByText(i18n.t(strings.computers.no_screen))).toBeVisible();
});

it("rejects unrelated origins and credentials before linking to a sibling", () => {
  for (const origin of [
    "https://example.com",
    "http://localhost:23910?key=private",
    "http://other@localhost:23910",
    "http://localhost:23910/setup",
    location.origin,
  ])
    expect(scenarioOrigin(origin, "compute-manager")).toBeUndefined();
});

it("requires a fresh confirmation to release just one hosted browser", async () => {
  const user = userEvent.setup();
  const close = vi
    .fn()
    .mockResolvedValue(new Response(null, { status: 204, headers: { "X-Surface-Scope": "fixture" } }));
  vi.stubGlobal("fetch", close);
  function panel(control: string) {
    const data: Inventory = {
      browser_providers: ["browserbase"],
      browserbase: { ready: true, deployment: true, approval_id: "approved-account", max_seconds: 120 },
      surfaces: [
        {
          id: "first",
          kind: "browser",
          provider: "browserbase",
          name: "Work",
          availability: "ready",
          driver: "idle",
          capabilities: ["close"],
          control_id: control,
          expires_at: new Date(Date.now() + 120000).toISOString(),
        },
      ],
    };
    return <BrowserbaseSettings inventory={data} connect={() => undefined} />;
  }
  const view = renderWithProviders(panel("old-turn"));
  const end = () => screen.getByRole("button", { name: i18n.t(strings.capacity.endSession) });
  const warning = i18n.t(strings.capacity.endOne, { name: "Work" });
  await user.click(end());
  expect(screen.getByText(warning)).toBeVisible();
  view.rerender(panel("new-turn"));
  expect(screen.queryByText(warning)).toBeNull();
  await user.click(end());
  await user.click(screen.getByRole("button", { name: i18n.t(strings.common.cancel) }));
  expect(close).not.toHaveBeenCalled();
  await user.click(end());
  await user.click(end());
  expect(await screen.findByText(i18n.t(strings.capacity.releaseRequested))).toBeVisible();
  expect(close).toHaveBeenCalledTimes(1);
  expect(close).toHaveBeenCalledWith(
    expect.stringMatching(/\/surfaces\/first\/close$/),
    expect.objectContaining({
      method: "POST",
      body: JSON.stringify({ approval_id: "approved-account", control_id: "new-turn" }),
    }),
  );
});
