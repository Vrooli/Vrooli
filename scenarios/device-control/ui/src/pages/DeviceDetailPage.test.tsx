import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanupTestProviders } from "@vrooli/api-base/testing";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test-utils";
import { AppRouter } from "../app/routes";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { surfaceKey, type Surface } from "../api/surfaces";
import type { DeviceState } from "../api/deviceControl";

function television(overrides: Partial<Surface> = {}, state: DeviceState = {}) {
  const tv: Surface = {
    id: "tv",
    kind: "tv",
    name: "Living room",
    driver: "idle",
    availability: "ready",
    capabilities: ["input", "key", "media", "property", "record"],
    transports: { input: ["device-remote"], media: ["receiver"], property: ["receiver"] },
    device: {
      id: "tv",
      name: "Living room",
      kind: "physical",
      strategy_id: "android-tv-remote",
      status: "available",
      capabilities: [],
      transports: [
        {
          strategy_id: "android-tv-remote",
          name: "device-remote",
          operations: ["play"],
          health: "available",
          capabilities: { input: { name: "input", status: "available" } },
        },
        {
          strategy_id: "google-cast",
          name: "receiver",
          operations: ["play"],
          properties: [{ name: "night_mode", writable: true, value_type: "boolean" }],
          health: "available",
          capabilities: { media: { name: "media", status: "available" } },
        },
      ],
      properties: [{ name: "night_mode", writable: true, value_type: "boolean" }],
    },
    ...overrides,
  };
  const actions: unknown[] = [];
  const handoffs: unknown[] = [];
  const calls: string[] = [];
  function respond(url: string, init: RequestInit) {
    const path = new URL(url, window.location.origin).pathname;
    calls.push(path);
    if (path.endsWith("/return") || path.endsWith("/take-control")) {
      if (typeof init.body !== "string") throw new Error("Handoff must use JSON");
      handoffs.push(JSON.parse(init.body));
    }
    if (path.endsWith("/return")) {
      tv.driver = "agent";
      tv.agent_run_id = tv.return_to_run_id;
      tv.return_to_run_id = undefined;
      tv.control_id = "new-turn";
      tv.capabilities = ["input", "key", "take-control"];
      return Response.json(tv);
    }
    if (path.endsWith("/take-control")) {
      tv.return_to_run_id = tv.agent_run_id;
      tv.agent_run_id = undefined;
      tv.capabilities = ["input", "key", "return"];
    }
    if (path.endsWith("/claim") || path.endsWith("/take-control")) {
      tv.driver = "human";
      tv.control_id = "current";
      return Response.json({
        ...tv,
        lease_id: "own-turn",
        lease_expires_at: new Date(Date.now() + 60000).toISOString(),
      });
    }
    if (path.endsWith("/release")) {
      tv.driver = "idle";
      return new Response(null, { status: 204 });
    }
    if (path.endsWith("/input")) {
      if (new Headers(init.headers).get("X-Surface-Lease") !== "own-turn")
        return new Response(null, { status: 403 });
      if (typeof init.body !== "string") throw new Error("Input must use JSON");
      actions.push(JSON.parse(init.body));
      return new Response(null, { status: 204 });
    }
    if (path.endsWith("/state")) return Response.json(state);
    return Response.json(tv);
  }
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit) => Promise.resolve(respond(url, init))),
  );
  const result = renderWithProviders(<AppRouter initialEntries={["/devices/tv"]} />, { withoutRouter: true });
  return { ...result, actions, calls, handoffs, user: userEvent.setup() };
}

const button = (name: string) => screen.findByRole("button", { name });
describe("live device detail", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanupTestProviders();
    vi.unstubAllGlobals();
  });

  it("uses exact per-command choices only during the current turn and blocks a vanished route", async () => {
    const { user, actions, queryClient } = television({
      transports: {
        input: ["device-remote", "debug-wire"],
        media: ["receiver", "device-remote"],
        property: ["receiver"],
      },
    });
    const input = () => screen.findByRole("combobox", { name: "Keys and text" });
    const media = () => screen.findByRole("combobox", { name: "Media commands" });
    expect(await input()).toBeDisabled();
    expect(screen.queryByRole("combobox", { name: "Device settings" })).toBeNull();
    await user.click(await button("Take control"));
    await button("Release control");
    await user.selectOptions(await input(), "debug-wire");
    await user.selectOptions(await media(), "receiver");
    await user.click(await button("Select"));
    await user.click(await button("Media"));
    await user.click(await button("Play"));
    await waitFor(() =>
      expect(actions).toEqual([
        { type: "key", key: "KEYCODE_DPAD_CENTER", transport: "debug-wire" },
        { type: "media", media: "play", transport: "receiver" },
      ]),
    );
    queryClient.setQueryData<Surface>(
      ["surface", "tv"],
      (old) =>
        old && {
          ...old,
          transports: { ...old.transports, media: ["device-remote"] },
        },
    );
    expect(await screen.findByRole("alert")).toHaveTextContent("selected connection is unavailable");
    expect(screen.queryByRole("button", { name: "Play" })).toBeNull();
    expect(actions).toHaveLength(2);
    await user.selectOptions(await media(), "");
    await user.click(await button("Play"));
    await waitFor(() => expect(actions[2]).toEqual({ type: "media", media: "play" }));
    await user.click(await button("Release control"));
    await button("Take control");
    expect(await input()).toHaveValue("");
    expect(await input()).toBeDisabled();
  });

  it("takes control automatically on the first remote input and releases it on exit", async () => {
    const { user, actions, calls, unmount } = television(
      {},
      { properties: { night_mode: { status: "available", value: false } } },
    );
    expect(await button("Up")).toBeEnabled();
    expect(calls.some((path) => path.endsWith("/claim") || path.endsWith("/state"))).toBe(false);
    await user.click(await button("Select"));
    await button("Release control");
    await user.click(await button("Media"));
    await user.click(await button("Play"));
    await user.click(screen.getByText(i18n.t(strings.common.details)));
    await user.click(await screen.findByRole("checkbox", { name: "night_mode" }));
    await waitFor(() =>
      expect(actions).toEqual([
        { type: "key", key: "KEYCODE_DPAD_CENTER" },
        { type: "media", media: "play" },
        { type: "property", property: "night_mode", value: true },
      ]),
    );
    expect(localStorage.getItem("device-control.settings.v1")).toBeNull();
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(1);
    unmount();
    expect(calls.filter((path) => path.endsWith("/release"))).toHaveLength(1);
  });

  it("keeps desktop control behind the explicit Take control step", async () => {
    const { calls } = television({ kind: "desktop", capabilities: ["tap", "key", "input"] });
    expect(await button("Take control")).toBeDisabled();
    expect(calls.some((path) => path.endsWith("/claim"))).toBe(false);
  });
  it("never borrows a listed human controller", async () => {
    const { calls } = television({ driver: "human", control_id: "another" });
    expect(await button("Up")).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Take control" })).not.toBeInTheDocument();
    expect(calls.every((path) => !path.endsWith("/claim"))).toBe(true);
  });
  const agent = {
    driver: "agent" as const,
    control_id: "agent-turn",
    agent_run_id: "original-run",
    capabilities: ["input", "key", "take-control"],
  };

  it("dismisses the native sheet while it can still restore focus", async () => {
    const { user, handoffs } = television(agent);
    await user.click(await button("Take control"));
    const dialog = await screen.findByRole<HTMLDialogElement>("dialog");
    // Native focus restoration only runs when close() sees a connected
    // dialog. jsdom cannot restore focus on its own.
    const close = dialog.close.bind(dialog);
    let attached = false;
    vi.spyOn(dialog, "close").mockImplementation(() => {
      attached = dialog.isConnected;
      close();
    });
    await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.common.close) }));
    expect(attached).toBe(true);
    expect(dialog).not.toBeInTheDocument();
    expect(handoffs).toHaveLength(0);
  });

  it("requires a reviewed handoff in both directions", async () => {
    const { user, handoffs } = television(agent);
    await user.click(await button("Take control"));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByText(agent.agent_run_id)).toBeVisible();
    expect(handoffs).toEqual([]);
    await user.click(dialog.getByRole("button", { name: "Take control" }));
    await button("Release control");
    expect(handoffs).toEqual([{ control_id: "agent-turn" }]);
    await user.click(await button(i18n.t(strings.detail.permissions)));
    const access = within(await screen.findByRole("dialog"));
    expect(access.getByText(agent.agent_run_id)).toBeVisible();
    await user.click(access.getByRole("button", { name: "Return to agent" }));
    await button("Take control");
    expect(handoffs[1]).toEqual({ control_id: "current", run_id: "original-run" });
  });

  it.each([{ control_id: "another-turn" }, { agent_run_id: "another-run" }])(
    "does not take over after a replacement %o while reviewing",
    async (replacement) => {
      const { user, queryClient, handoffs } = television(agent);
      await user.click(await button("Take control"));
      const dialog = within(await screen.findByRole("dialog"));
      const confirm = dialog.getByRole("button", { name: "Take control" });
      queryClient.setQueryData<Surface>(surfaceKey("tv"), (tv) => tv && { ...tv, ...replacement });
      expect(await dialog.findByRole("alert")).toHaveTextContent(i18n.t(strings.live.turnChanged));
      expect(confirm).toBeDisabled();
      expect(dialog.getByText(agent.agent_run_id)).toBeVisible();
      await user.click(confirm);
      expect(handoffs).toEqual([]);
    },
  );

  it("pins the return destination to the reviewed run", async () => {
    const { user, queryClient, handoffs, calls } = television(agent);
    await user.click(await button("Take control"));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Take control" }));
    await button("Release control");
    await user.click(await button(i18n.t(strings.detail.permissions)));
    const access = within(await screen.findByRole("dialog"));
    const resume = access.getByRole("button", { name: "Return to agent" });
    queryClient.setQueryData<Surface>(surfaceKey("tv"), (tv) => tv && { ...tv, return_to_run_id: "other-run" });
    expect(await access.findByRole("alert")).toHaveTextContent(i18n.t(strings.live.turnChanged));
    expect(resume).toBeDisabled();
    await user.click(resume);
    expect(handoffs).toHaveLength(1);
    expect(calls.some((path) => path.endsWith("/release"))).toBe(false);
  });

  it("never claims an agent target without an observable control ID", async () => {
    const { calls } = television({ ...agent, control_id: undefined });
    await button("Up");
    expect(screen.queryByRole("button", { name: "Take control" })).not.toBeInTheDocument();
    expect(calls.some((path) => path.endsWith("/claim"))).toBe(false);
  });

  it.each([
    [
      { wireless_debugging: { native_supported: false, legacy_tcp_enabled: true, legacy_tcp_port: 5555 } },
      "Unsupported on this Android version",
      "Enabled · Port 5555",
    ],
    [{ wireless_debugging: { native_supported: true } }, "Unknown", "Unknown"],
    [{ unavailable: { wireless_debugging: "probe unavailable" } }, "Unknown", "Unknown"],
    [{ wireless_debugging: { native_enabled: true, legacy_tcp_enabled: false } }, "Enabled", "Disabled"],
  ] as const)("distinguishes paired wireless debugging and legacy ADB for %j", async (state, paired, tcp) => {
    const { user } = television({}, state);
    await user.click(await screen.findByText(i18n.t(strings.common.details)));
    const summary = await screen.findByLabelText(i18n.t(strings.diagnostics.summary));
    expect(within(summary).getByText(i18n.t(strings.diagnostics.paired)).nextElementSibling).toHaveTextContent(
      paired,
    );
    expect(within(summary).getByText(i18n.t(strings.diagnostics.legacy)).nextElementSibling).toHaveTextContent(
      tcp,
    );
  });
});

// [REQ:DVC-P0-036]
describe("locking a phone from its live page", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanupTestProviders();
    vi.unstubAllGlobals();
  });
  const phone = (extra: Partial<Surface>) =>
    television({
      kind: "device",
      device: { id: "tv", name: "Phone", kind: "physical", strategy_id: "android-adb", transport_kind: "adb", status: "available", capabilities: [] },
      ...extra,
    });
  const locks = () =>
    vi
      .mocked(fetch)
      .mock.calls.filter(([url]) => typeof url === "string" && url.endsWith("/lock"))
      .map(([, init]) => (init as RequestInit).body);

  it("offers Lock when the API allows it, ends the viewer's own turn first and then locks", async () => {
    const view = phone({ can_lock: true });
    await view.user.click(await button(i18n.t(strings.live.control)));
    await button(i18n.t(strings.live.release));
    await view.user.click(await button(i18n.t(strings.live.lock)));
    await waitFor(() => expect(locks()).toEqual(['{"restore":false}']));
    expect(view.calls.indexOf("/api/v1/surfaces/tv/release")).toBeGreaterThan(-1);
    expect(view.calls.indexOf("/api/v1/surfaces/tv/release")).toBeLessThan(view.calls.indexOf("/api/v1/surfaces/tv/lock"));
  });

  it("locks a phone that was found locked when the page is left, and leaves any other alone", async () => {
    const found = phone({ relock: true });
    await button(i18n.t(strings.live.unlockMethod));
    expect(screen.queryByRole("button", { name: i18n.t(strings.live.lock) })).toBeNull();
    found.unmount();
    expect(locks()).toEqual(['{"restore":true}']);
    cleanupTestProviders();
    vi.unstubAllGlobals();
    const open = phone({});
    await button(i18n.t(strings.live.unlockMethod));
    open.unmount();
    expect(locks()).toEqual([]);
  });
});
