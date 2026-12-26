import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PortalLauncherStatus, Surface } from "../api/surfaces";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { PortalLauncherControl } from "./PortalLauncher";

const tv: Surface = {
  id: "tv-1",
  name: "Living room TV",
  kind: "tv",
  availability: "ready",
  driver: "idle",
  capabilities: ["input", "key"],
  device: {
    id: "tv-1",
    name: "Living room TV",
    kind: "physical",
    strategy_id: "android-adb",
    status: "available",
    capabilities: [{ name: "app-lifecycle", status: "available" }],
  },
};

function parseAction(body: RequestInit["body"]): string {
  if (typeof body !== "string") return "";
  const parsed = JSON.parse(body) as { action?: unknown };
  return typeof parsed.action === "string" ? parsed.action : "";
}

const status = (over: Partial<PortalLauncherStatus> = {}): PortalLauncherStatus => ({
  device_id: "tv-1",
  detected: true,
  installed: true,
  package: "com.vrooli.portal.tv.home",
  version: "0.4.71",
  version_code: 89,
  home_component: "com.google.android.apps.tv.launcherx/.home.HomeActivity",
  current_home_package: "com.google.android.apps.tv.launcherx",
  selected: false,
  override: { requested: false, allowed: false, connected: false, foreground: false },
  health: "fallback",
  message: "Google TV is the current Home app. Portal TV launcher is ready to set up.",
  next_action: "Make Portal TV the Home app.",
  can_enable: true,
  can_disable: false,
  can_repair: false,
  observed_at: new Date().toISOString(),
  ...over,
});

describe("Portal TV launcher management", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("keeps a compact heading status pill and opens a polished launcher drawer", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(Response.json(status()))),
    );
    const user = userEvent.setup();
    renderWithProviders(<PortalLauncherControl surface={tv} />);
    const pill = await screen.findByRole("button", {
      name: i18n.t(strings.launcher.open, { status: i18n.t(strings.launcher.short.fallback) }),
    });
    expect(screen.getByText(i18n.t(strings.launcher.short.fallback))).toBeInTheDocument();
    await user.click(pill);
    expect(screen.getByRole("dialog", { name: i18n.t(strings.launcher.title) })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.launcher.states.fallback))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.launcher.homeGoogle))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.launcher.version))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.launcher.overrideStates.off))).toBeInTheDocument();
  });

  it("makes Portal the Home app from the drawer and reflects the working override result", async () => {
    const actions: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string, init: RequestInit = {}) => {
        const path = new URL(url, window.location.origin).pathname;
        if (!path.endsWith("/launcher")) return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
        if (init.method === "POST") {
          actions.push(parseAction(init.body));
          return Promise.resolve(
            Response.json(
              status({
                selected: false,
                override: { requested: true, allowed: true, connected: true, foreground: true },
                health: "override",
                message: "Portal TV is active through the Home override.",
                next_action: "",
                can_enable: false,
                can_disable: true,
              }),
            ),
          );
        }
        return Promise.resolve(Response.json(status()));
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<PortalLauncherControl surface={tv} />);
    await user.click(
      await screen.findByRole("button", {
        name: i18n.t(strings.launcher.open, { status: i18n.t(strings.launcher.short.fallback) }),
      }),
    );
    await user.click(screen.getByRole("button", { name: i18n.t(strings.launcher.enableAction) }));
    await waitFor(() => expect(actions).toEqual(["enable"]));
    expect(await screen.findByText(i18n.t(strings.launcher.states.override))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.launcher.disableAction) })).toBeInTheDocument();
  });

  it("offers repair for a disconnected override and clears a broken override", async () => {
    const actions: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string, init: RequestInit = {}) => {
        const path = new URL(url, window.location.origin).pathname;
        if (!path.endsWith("/launcher")) return Promise.resolve(Response.json({ code: "not_found" }, { status: 404 }));
        if (init.method === "POST") {
          actions.push(parseAction(init.body));
          return Promise.resolve(
            Response.json(
              status({
                override: { requested: true, allowed: true, connected: true, foreground: true },
                health: "override",
                message: "Portal TV is active through the Home override.",
                next_action: "",
                can_enable: false,
                can_disable: true,
                can_repair: false,
              }),
            ),
          );
        }
        return Promise.resolve(
          Response.json(
            status({
              override: { requested: true, allowed: true, connected: false, foreground: false },
              health: "disconnected",
              message: "Portal's Home override service is disconnected, so Google TV remains active.",
              next_action: "Repair the launcher to reconnect Portal's Home override.",
              can_enable: false,
              can_repair: true,
              can_disable: true,
            }),
          ),
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<PortalLauncherControl surface={tv} />);
    await user.click(
      await screen.findByRole("button", {
        name: i18n.t(strings.launcher.open, { status: i18n.t(strings.launcher.short.disconnected) }),
      }),
    );
    await screen.findByText(i18n.t(strings.launcher.states.disconnected));
    await user.click(screen.getByRole("button", { name: i18n.t(strings.launcher.repairAction) }));
    await waitFor(() => expect(actions).toEqual(["repair"]));
    expect(await screen.findByText(i18n.t(strings.launcher.states.override))).toBeInTheDocument();
  });

  it("explains a status read failure inside the drawer without spamming the heading", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(Response.json({ code: "unavailable", message: "down" }, { status: 503 }))),
    );
    const user = userEvent.setup();
    renderWithProviders(<PortalLauncherControl surface={tv} />);
    const pill = await screen.findByRole("button", {
      name: i18n.t(strings.launcher.open, { status: i18n.t(strings.launcher.short.unavailable) }),
    });
    expect(screen.queryByText(i18n.t(strings.launcher.statusUnavailable))).not.toBeInTheDocument();
    await user.click(pill);
    expect(await screen.findByText(i18n.t(strings.launcher.statusUnavailable))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.common.retry) })).toBeInTheDocument();
  });

  it("surfaces unarmed Home button protection as an early warning", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          Response.json(
            status({
              selected: true,
              home_component: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity",
              current_home_package: "com.vrooli.portal.tv.home",
              override: { requested: false, allowed: false, connected: false, foreground: false },
              health: "healthy",
              message: "Portal TV is the active Home launcher.",
              warning: "Home button protection is not armed. Press Repair launcher to keep the Home button on Portal TV.",
              next_action: "Repair the launcher to arm Home button protection.",
              can_enable: false,
              can_disable: true,
              can_repair: true,
              app_health: "healthy",
              app_alert: false,
              boot: { route_attempted_boot: 4, connected_boot: 4, broadcast_state: "observed" },
            }),
          ),
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<PortalLauncherControl surface={tv} />);
    const pill = await screen.findByRole("button", {
      name: i18n.t(strings.launcher.open, { status: i18n.t(strings.launcher.short.healthy) }),
    });
    expect(pill).toHaveAttribute("data-tone", "attention");
    await user.click(pill);
    expect(await screen.findByText(/Home button protection is not armed/)).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.launcher.bootStates.observed))).toBeInTheDocument();
    expect(screen.getByRole("button", { name: i18n.t(strings.launcher.repairAction) })).toBeInTheDocument();
  });

  it("stays out of the way on a TV transport that cannot manage app lifecycle", () => {
    const unsupported: Surface = {
      ...tv,
      device: {
        id: "tv-1",
        name: "Cast TV",
        kind: "physical",
        strategy_id: "android-tv-remote",
        status: "available",
        capabilities: [{ name: "input", status: "available" }],
        transports: [{ strategy_id: "android-tv-remote", name: "device-remote", capabilities: {} }],
      },
    };
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const { container } = renderWithProviders(<PortalLauncherControl surface={unsupported} />);
    expect(container.querySelector(".launcher-pill")).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
  });
});
