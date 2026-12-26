import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import ja from "../i18n/locales/ja.json";
import ar from "../i18n/locales/ar.json";
import { AppRouter } from "../app/routes";
import { setOperatorScope } from "../app/operator";

function renderShell(path = "/") {
  return renderWithProviders(<AppRouter initialEntries={[path]} />, { withoutRouter: true });
}

function pathnameOf(url: unknown) {
  return new URL(String(url), window.location.origin).pathname;
}

// The inventory route also resolves the host-computer and compute surfaces.
// Answer each declared path with its own shape and owner scope so the entry
// request is the only /api/v1/surfaces call counted by these shell tests.
function studioResponse(url: unknown) {
  const path = pathnameOf(url);
  const body = path.endsWith("/desktop/computers")
    ? { computers: [] }
    : path.endsWith("/surfaces/compute")
      ? { online: false, offers: [] }
      : { surfaces: [] };
  return Response.json(body, { headers: { "X-Surface-Scope": "owner" } });
}

const surfaceEntryCalls = (fetch: ReturnType<typeof vi.fn>) =>
  fetch.mock.calls.filter(([url]) => pathnameOf(url) === "/api/v1/surfaces");

async function settleInventory(fetch: ReturnType<typeof vi.fn>) {
  await waitFor(() => {
    const paths = fetch.mock.calls.map(([url]) => pathnameOf(url));
    expect(paths).toContain("/api/v1/surfaces/desktop/computers");
    expect(paths).toContain("/api/v1/surfaces/compute");
  });
  await act(async () => {
    await Promise.resolve();
  });
}

describe("Device Control shell", () => {
  beforeEach(async () => {
    await setLocale("en");
    vi.stubGlobal(
      "fetch",
      vi.fn((url: unknown) => Promise.resolve(studioResponse(url))),
    );
  });
  afterEach(() => {
    cleanupTestProviders();
    setOperatorScope(null);
    vi.unstubAllGlobals();
  });

  it("declares a working inventory only after contentful paint", async () => {
    const clock = performance;
    const mark = vi.fn();
    vi.stubGlobal("performance", { now: () => clock.now(), getEntriesByName: () => [], mark });
    const observers = new Set<(name: string) => void>();
    class Observer {
      static supportedEntryTypes = ["paint"];
      private readonly receive: (name: string) => void;
      constructor(callback: (list: { getEntriesByName: (name: string) => object[] }) => void) {
        this.receive = (name) =>
          callback({ getEntriesByName: (expected) => (expected === name ? [{}] : []) });
      }
      observe() {
        observers.add(this.receive);
      }
      disconnect() {
        observers.delete(this.receive);
      }
    }
    vi.stubGlobal("PerformanceObserver", Observer);
    renderShell("/");
    await screen.findByRole("button", { name: en.welcome.browser });
    expect(observers.size).toBe(1);
    observers.forEach((notify) => notify("first-paint"));
    expect(mark).not.toHaveBeenCalled();
    observers.forEach((notify) => notify("first-contentful-paint"));
    await new Promise((resolve) => requestAnimationFrame(resolve));
    expect(mark).toHaveBeenCalledOnce();
    expect(mark).toHaveBeenCalledWith("app-interactive");
    expect(observers.size).toBe(0);
  });

  it.each([401, 403, 502, 503])(
    "settles a bare %i without remounting the destination and recovers on request",
    async (status) => {
      const denied = status === 401 || status === 403;
      const fetch = vi
        .fn()
        .mockResolvedValueOnce(new Response(null, { status }))
        .mockImplementation((url: unknown) => Promise.resolve(studioResponse(url)));
      vi.stubGlobal("fetch", fetch);
      renderShell("/");
      const retry = await screen.findByRole("button", { name: denied ? en.access.check : en.common.retry });
      expect(screen.queryByRole("navigation")).toBeNull();
      expect(surfaceEntryCalls(fetch)).toHaveLength(1);
      await userEvent.setup().click(retry);
      await screen.findByRole("navigation");
      expect(surfaceEntryCalls(fetch)).toHaveLength(2);
      await settleInventory(fetch);
    },
  );

  it.each(["/library?new=browser", "/runs", "/schedules", "/settings"])(
    "checks the operator at %s without requiring the device inventory",
    async (path) => {
      const access = vi.fn((_url: string, init: RequestInit) =>
        Promise.resolve(
          new Response(null, {
            status: init.method === "HEAD" ? 200 : 503,
            headers: { "X-Surface-Scope": "owner" },
          }),
        ),
      );
      vi.stubGlobal("fetch", access);
      renderShell(path);
      await screen.findByRole("navigation");
      const inventory = access.mock.calls.filter(([url]) => url.endsWith("/surfaces"));
      expect(inventory).toEqual([[expect.anything(), expect.objectContaining({ method: "HEAD" })]]);
    },
  );

  it.each([200, 403, 503])(
    "stops before mounting private saved work when access returns %i without a scope",
    async (status) => {
      const access = vi.fn(() => Promise.resolve(new Response(null, { status })));
      vi.stubGlobal("fetch", access);
      renderShell("/library?new=browser");
      await screen.findByRole("button", { name: status === 403 ? en.access.check : en.common.retry });
      expect(screen.queryByRole("navigation")).toBeNull();
      expect(access).toHaveBeenCalledTimes(1);
      expect(access).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ method: "HEAD" }));
    },
  );

  it("drops expired operator state once before settling a denied reentry", async () => {
    setOperatorScope("previous");
    const access = vi.fn(() => Promise.resolve(new Response(null, { status: 403 })));
    vi.stubGlobal("fetch", access);
    renderShell("/runs");
    await screen.findByRole("button", { name: en.access.check });
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(access).toHaveBeenCalledTimes(2);
  });

  it("shares one navigation and a working skip link across screen sizes", async () => {
    renderShell();
    const user = userEvent.setup();
    const nav = await screen.findByRole("navigation");
    expect(
      within(nav)
        .getAllByRole("link")
        .map((item) => item.textContent),
    ).toEqual(["Devices", "Live", "Library", "Runs", "Schedules", "Benchmarks", "Sessions"]);
    expect(within(nav).getByRole("link", { name: "Devices" })).toHaveAttribute("aria-current", "page");
    await user.click(screen.getByText(en.layout.skip));
    expect(screen.getByRole("main")).toHaveFocus();
    expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  });

  it.each(["/devices", "/devices/"])("keeps the inventory selected at %s", async (path) => {
    renderShell(path);
    const nav = await screen.findByRole("navigation");
    expect(within(nav).getByRole("link", { name: en.layout.nav.devices })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(within(nav).getByRole("link", { name: en.layout.nav.live })).not.toHaveAttribute("aria-current");
  });

  it.each([
    ["ja", "ltr", ja],
    ["ar", "rtl", ar],
  ] as const)("switches the whole shell to %s in Settings", async (code, dir, messages) => {
    renderShell("/settings");
    const select = await screen.findByRole("combobox", { name: en.pages.settings.localeHeading });
    await userEvent.setup().selectOptions(select, code);
    expect(await screen.findByRole("link", { name: messages.layout.nav.devices })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe(code);
    expect(document.documentElement.dir).toBe(dir);
  });
});
