import { isRosterWatch, missingRosterWatch, requestPath } from "../test-utils/mocks/roster";
import { transferableAbortController } from "node:util";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";

import { AppRouter } from "../app/routes";
import { AppShell } from "../layout/AppShell";
import { Devices } from "./Devices";
import { setOperatorScope } from "../app/operator";
import { selectors } from "../consts/selectors";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";

interface Call {
  method: string;
  path: string;
  headers: Headers;
}

type Route = (call: Call) => Response | Promise<Response> | undefined;

const laptop = { id: "windows-laptop", name: "Windows Laptop", os: "windows", online: true };
const screenState = (state: string, available = state === "ready") => ({ available, state });
const host = (overrides: Record<string, unknown> = {}) => ({
  ...laptop,
  readiness: "ready",
  screen: screenState("ready"),
  can_view: true,
  can_control: true,
  ...overrides,
});
const managedHost = (overrides: Record<string, unknown> = {}) =>
  host({
    readiness: "setup_needed",
    screen: {
      available: false,
      state: "setup_needed",
      reason: "managed_inventory_only",
      recovery: "enable_desktop_companion_on_the_approved_agent",
    },
    can_view: false,
    can_control: false,
    reason: "managed_inventory_only",
    recovery: "enable_desktop_companion_on_the_approved_agent",
    ...overrides,
  });

function LocationProbe() {
  const location = useLocation();
  return (
    <output
      data-testid="location"
      data-search={location.search}
      data-hash={location.hash}
      data-state={JSON.stringify(location.state)}
    />
  );
}

function visit(route: Route, url = "/devices", queryClient?: QueryClient, probe = false) {
  const calls: Call[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((target: string, init: RequestInit = {}) => {
      const path = requestPath(target);
      if (isRosterWatch(target, init.method)) return missingRosterWatch();
      const call = { method: init.method ?? "GET", path, headers: new Headers(init.headers) };
      calls.push(call);
      const result = route(call);
      const headers = new Headers({ "X-Surface-Scope": "fixture" });
      if (result && result instanceof Response) {
        const responseHeaders = new Headers(result.headers);
        if (!responseHeaders.has("X-Surface-Scope")) responseHeaders.set("X-Surface-Scope", "fixture");
        return Promise.resolve(new Response(result.body, { status: result.status, headers: responseHeaders }));
      }
      if (path === "/surfaces/desktop/computers")
        return Promise.resolve(Response.json({ computers: [], origin: "http://localhost:31007" }, { headers }));
      if (path === "/surfaces") return Promise.resolve(Response.json({ surfaces: [] }, { headers }));
      throw new Error("Unexpected route " + path);
    }),
  );
  const view = probe
    ? renderWithProviders(
        <MemoryRouter
          initialEntries={[url]}
          future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
        >
          <Routes>
            <Route path="/devices" element={<AppShell />}>
              <Route index element={<Devices />} />
            </Route>
          </Routes>
          <LocationProbe />
        </MemoryRouter>,
        { withoutRouter: true, queryClient },
      )
    : renderWithProviders(<AppRouter initialEntries={[url]} />, { withoutRouter: true, queryClient });
  return { ...view, calls, user: userEvent.setup() };
}

function button(name: string | RegExp) {
  return screen.findByRole("button", { name });
}

describe("linked computer live roster", () => {
  beforeEach(async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    await setLocale("en");
  });
  afterEach(() => {
    vi.useRealTimers();
    cleanup();
    act(() => setOperatorScope(null));
    vi.unstubAllGlobals();
  });

  it("explains a local Windows sharing check and converges without opening a screen", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let machine = host({
      readiness: "setup_needed",
      screen: screenState("setup_needed", false),
      can_view: false,
      can_control: false,
      reason: "companion_probe_failed",
      recovery: "open_companion_in_windows_login",
    });
    const { calls } = visit(({ path }) =>
      path === "/surfaces/desktop/computers" ? Response.json({ computers: [machine] }) : undefined,
    );
    const hint = i18n.t(strings.computers.windowsSharingCheck, { name: laptop.name });
    expect(await screen.findByText(hint)).toBeVisible();
    machine = host({ readiness: "setup_needed", reason: "probe_pending", can_control: false, can_view: false });
    await act(async () => { await vi.advanceTimersByTimeAsync(16000); });
    machine = host();
    await act(async () => { await vi.advanceTimersByTimeAsync(1600); });
    expect(await screen.findByText(i18n.t(strings.computers.readyControl))).toBeVisible();
    expect(screen.queryByText(hint)).toBeNull();
    expect(document.querySelector("iframe")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
  });

  it("reads the single established roster transport with the real host shape and keeps setup inspectable", async () => {
    const setup = host({
      readiness: "setup_needed",
      screen: screenState("setup_needed", false),
      can_view: false,
      can_control: false,
      reason: "artifact_not_installed",
      recovery: "deliver_verified_companion_artifact",
      last_seen_at: "2026-12-29T12:00:00Z",
    });
    const { calls, user } = visit(({ path }) =>
      path === "/surfaces/desktop/computers"
        ? Response.json({ computers: [setup], origin: "http://localhost:31007", unavailable: false })
        : undefined,
      "/devices?kind=desktop",
    );
    const link = await screen.findByRole("link", { name: laptop.name });
    expect(link).toBeVisible();
    expect(screen.getByText(i18n.t(strings.computers.needsSetup))).toBeVisible();
    expect(link.closest("article")?.querySelector("small")).toHaveTextContent(
      `${i18n.t(strings.computers.remote)} · ${i18n.t(strings.computers.online)}`,
    );
    expect(screen.getByText(i18n.t(strings.inventory.connected, { count: 0 }))).toBeVisible();
    expect(calls.filter((call) => call.path === "/surfaces/desktop/computers")).toHaveLength(1);
    expect(calls.some((call) => call.path === "/fleet/nodes")).toBe(false);
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);

    await user.click(link);
    const frame = await screen.findByTitle<HTMLIFrameElement>(new RegExp(laptop.name));
    expect(frame.src).toBe("http://localhost:31007/desktops#node=windows-laptop");
    expect(screen.getByRole("dialog", { name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.needsSetup)) })).toBeVisible();
    expect(calls.some((call) => /claim|take-control|input|frame|session|desktop\/setup/.test(call.path))).toBe(false);
  });

  it("converges on a late-enrolled Windows node in an already-open empty workspace without a manual refresh", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let enrolled = false;
    const { calls } = visit(({ path }) =>
      path === "/surfaces/desktop/computers"
        ? Response.json({
            computers: enrolled ? [host()] : [],
            origin: "http://localhost:31007",
            unavailable: false,
          })
        : undefined,
    );
    expect(await screen.findByTestId(selectors.pages.welcome)).toBeVisible();
    const before = calls.filter((call) => call.path === "/surfaces/desktop/computers").length;
    expect(before).toBe(1);

    enrolled = true;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15000);
    });

    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    expect(calls.filter((call) => call.path === "/surfaces/desktop/computers").length).toBeGreaterThan(before);
    expect(calls.some((call) => call.path === "/fleet/nodes")).toBe(false);
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /claim|take-control|input|frame|session|dispatch|desktop\/setup/.test(call.path))).toBe(false);
  });

  it("polls only while visible and refreshes once on resume and explicit refresh", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0, staleTime: 0, refetchOnWindowFocus: true } },
    });
    let hidden = false;
    const visibility = vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
    try {
      const { calls, user } = visit(
        ({ path }) =>
          path === "/surfaces/desktop/computers"
            ? Response.json({ computers: [host()], origin: "http://localhost:31007" })
            : undefined,
        "/devices",
        client,
      );
      await screen.findByRole("link", { name: laptop.name });
      const roster = () => calls.filter((call) => call.path === "/surfaces/desktop/computers").length;
      const settled = roster();
      expect(settled).toBe(1);

      hidden = true;
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(45000);
      });
      expect(roster()).toBe(settled);

      hidden = false;
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      await waitFor(() => expect(roster()).toBe(settled + 1));
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      await act(async () => {
        await Promise.resolve();
      });
      expect(roster()).toBe(settled + 1);

      await user.click(await button(i18n.t(strings.inventory.refreshSaved)));
      await waitFor(() => expect(roster()).toBe(settled + 2));
      expect(calls.some((call) => call.path === "/fleet/nodes")).toBe(false);
    } finally {
      visibility.mockRestore();
    }
  });

  it("maps exact readiness/screen facts truthfully and never invents permission or control", async () => {
    const computers = [
      host({ id: "ready", name: "Ready PC" }),
      host({ id: "view", name: "View PC", can_control: false }),
      host({ id: "setup", name: "Setup PC", readiness: "setup_needed", screen: screenState("setup_needed", false), can_view: false, can_control: false }),
      host({ id: "offline", name: "Offline PC", online: false, readiness: "offline", screen: screenState("offline", false), can_view: false, can_control: false }),
      host({ id: "stale", name: "Stale PC", readiness: "stale", screen: screenState("stale", false), can_view: false, can_control: false }),
      host({ id: "alias", name: "Alias PC", readiness: "online" }),
      host({ id: "contradiction", name: "Contradiction PC", screen: screenState("setup_needed", false) }),
      { id: "legacy", name: "Legacy PC", os: "windows", online: true },
      host({ id: "no-view", name: "Unviewable PC", can_view: false }),
    ];
    const { calls } = visit(({ path }) =>
      path === "/surfaces/desktop/computers"
        ? Response.json({ computers, origin: "http://localhost:31007" })
        : undefined,
    );
    await screen.findByRole("link", { name: "Ready PC" });
    const label = (name: string, expected: string) => {
      const card = screen.getByText(name).closest("article");
      expect(card).not.toBeNull();
      expect(within(card!).getByText(expected)).toBeVisible();
    };
    label("Ready PC", i18n.t(strings.computers.readyControl));
    label("View PC", i18n.t(strings.computers.viewOnly));
    label("Legacy PC", i18n.t(strings.computers.online));
    label("Setup PC", i18n.t(strings.computers.needsSetup));
    label("Offline PC", i18n.t(strings.computers.offline));
    for (const name of ["Stale PC", "Offline PC", "Contradiction PC"]) {
      expect(screen.getByText(name).closest("article")?.querySelector("small")).not.toHaveTextContent(
        i18n.t(strings.computers.online),
      );
    }
    for (const name of ["Stale PC", "Alias PC", "Contradiction PC", "Unviewable PC"]) {
      label(name, i18n.t(strings.computers.unknown));
    }
    expect(screen.queryByText(/permission needed/i)).toBeNull();
    expect(screen.getByText(i18n.t(strings.inventory.connected, { count: 3 }))).toBeVisible();
    for (const name of ["View PC", "Setup PC", "Offline PC", "Stale PC", "Alias PC", "Contradiction PC", "Unviewable PC"]) {
      expect(screen.getByRole("link", { name })).toBeVisible();
    }
    expect(calls.some((call) => call.path === "/fleet/nodes")).toBe(false);
  });

  it("removes a revoked computer on refresh without offering a session", async () => {
    let present = true;
    const { calls, user } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({
              computers: present ? [host()] : [],
              origin: "http://localhost:31007",
            })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    expect(await screen.findByRole("dialog", { name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.readyControl)) })).toBeVisible();
    present = false;
    await user.click(await button(i18n.t(strings.inventory.refreshSaved)));
    await waitFor(() => expect(screen.queryByText(laptop.name)).toBeNull());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /claim|take-control|input|frame|session|desktop\/setup/.test(call.path))).toBe(false);
  });

  it("withdraws the last-known node when the roster rejects permission", async () => {
    let allowed = true;
    const refusal = () => Response.json({ code: "owner_required" }, { status: 403 });
    const { calls, user } = visit(({ path }) => {
      if (!allowed && (path === "/surfaces" || path === "/surfaces/desktop/computers")) return refusal();
      if (path !== "/surfaces/desktop/computers") return undefined;
      return Response.json({ computers: [host()], origin: "http://localhost:31007" });
    });
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    allowed = false;
    await user.click(await button(i18n.t(strings.inventory.refreshSaved)));
    await waitFor(() => expect(screen.queryByRole("link", { name: laptop.name })).toBeNull());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByText(laptop.name)).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
  });

  it("shows offline, stale, and revoked readiness as disconnected states while keeping setup inspectable", async () => {
    let computers = [
      host({ id: "offline", name: "Offline PC", online: false, readiness: "offline", screen: screenState("offline", false), can_view: false }),
      host({ id: "stale", name: "Stale PC", readiness: "stale", screen: screenState("stale", false), can_view: false }),
      host({ id: "revoked", name: "Revoked PC", readiness: "revoked", screen: screenState("unknown", false), can_view: false }),
    ];
    const { calls, queryClient } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers, origin: "http://localhost:31007" })
          : undefined,
    );
    await screen.findByRole("link", { name: "Offline PC" });
    expect(screen.getByText(i18n.t(strings.computers.offline))).toBeVisible();
    expect(screen.getAllByText(i18n.t(strings.computers.unknown))).toHaveLength(2);
    expect(screen.queryByText(/permission/i)).toBeNull();

    computers = computers.filter((computer) => computer.id !== "revoked");
    await act(() => queryClient.invalidateQueries({ queryKey: ["linked-computers"] }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "Revoked PC" })).toBeNull());
    expect(calls.some((call) => call.path === "/fleet/nodes")).toBe(false);
  });

  it("shows the same localized access state on the desktop selector as on the card", async () => {
    const computers = [
      host({ id: "ready", name: "Ready PC" }),
      host({ id: "view", name: "View PC", can_control: false }),
    ];
    const { user } = visit(({ path }) =>
      path === "/surfaces/desktop/computers"
        ? Response.json({ computers, origin: "http://localhost:31007" })
        : undefined,
    );
    await user.click(await button(i18n.t(strings.common.connect)));
    await user.click(await button(new RegExp(i18n.t(strings.connect.desktop))));
    const readyRow = await button(new RegExp("Ready PC"));
    const viewRow = await button(new RegExp("View PC"));
    expect(readyRow).toHaveTextContent(i18n.t(strings.computers.readyControl));
    expect(viewRow).toHaveTextContent(i18n.t(strings.computers.viewOnly));
  });

  it("updates the open viewer header when control becomes view-only", async () => {
    let canControl = true;
    const { calls, queryClient } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers: [host({ can_control: canControl })], origin: "http://localhost:31007" })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    const dialog = await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.readyControl)),
    });
    expect(within(dialog).getByText(laptop.name)).toBeVisible();
    expect(within(dialog).getByText(i18n.t(strings.computers.readyControl))).toBeVisible();

    canControl = false;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    const updated = await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.viewOnly)),
    });
    expect(updated).toBe(dialog);
    expect(within(updated).getByText(i18n.t(strings.computers.viewOnly))).toBeVisible();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
  });

  it("clears stale view access without transferring the selection after revocation", async () => {
    const other = { id: "other-pc", name: "Other PC" };
    let computers = [host()];
    const { calls, user, queryClient } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers, origin: "http://localhost:31007" })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    expect(await screen.findByRole("dialog", { name: new RegExp(laptop.name) })).toBeVisible();

    computers = [host({ can_view: false })];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByText(i18n.t(strings.computers.unknown))).toBeVisible();

    computers = [host({ ...other, can_view: true })];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    expect(await screen.findByRole("link", { name: other.name })).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();

    computers = [host()];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();

    computers = [host({ ...other, can_view: true })];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    await user.click(await screen.findByRole("link", { name: other.name }));
    expect(await screen.findByRole("dialog", { name: new RegExp(other.name) })).toBeVisible();
    computers = [host()];
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(await screen.findByRole("link", { name: laptop.name })).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
  });

  it("clears stale remote-view selection after denial and restored access without reopening or transferring", async () => {
    const other = { id: "other-pc", name: "Other PC", os: "windows", online: true };
    let mode: "ready" | "refused" | "restored" = "ready";
    const refusal = () => Response.json({ code: "owner_required" }, { status: 403 });
    const { calls, user, queryClient } = visit(({ path }) => {
      if (mode === "refused" && (path === "/surfaces" || path === "/surfaces/desktop/computers")) return refusal();
      if (path !== "/surfaces/desktop/computers") return undefined;
      return Response.json({
        computers: mode === "restored" ? [host(), host({ ...other, can_view: true })] : [host()],
        origin: "http://localhost:31007",
      });
    }, "/devices?kind=desktop#screen", undefined, true);
    const location = () => screen.getByTestId("location");
    const expectLocation = (search: string, hash: string) => {
      expect(location()).toHaveAttribute("data-search", search);
      expect(location()).toHaveAttribute("data-hash", hash);
    };

    await screen.findByRole("link", { name: laptop.name });
    await user.click(await screen.findByRole("link", { name: laptop.name }));
    expect(await screen.findByRole("dialog", { name: new RegExp(laptop.name) })).toBeVisible();
    expectLocation("?kind=desktop&computer=windows-laptop", "#screen");

    mode = "refused";
    await act(async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["surfaces"] }),
        queryClient.invalidateQueries({ queryKey: ["linked-computers"] }),
      ]);
    });
    await screen.findByTestId(selectors.pages.ownerAccess);
    expect(screen.queryByRole("dialog")).toBeNull();
    await waitFor(() => expectLocation("?kind=desktop", "#screen"));
    expect(location()).toHaveAttribute("data-state", "null");

    mode = "restored";
    await user.click(await button(i18n.t(strings.access.check)));
    expect(await screen.findByRole("link", { name: other.name })).toBeVisible();
    expect(screen.getByRole("link", { name: laptop.name })).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.querySelector("iframe")).toBeNull();
    expectLocation("?kind=desktop", "#screen");
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });

  it("keeps a legitimate fresh deep-linked computer through refusal and restored access", async () => {
    let mode: "refused" | "restored" = "refused";
    const refusal = () => Response.json({ code: "owner_required" }, { status: 403 });
    const { calls, user } = visit(({ path }) => {
      if (mode === "refused" && (path === "/surfaces" || path === "/surfaces/desktop/computers")) return refusal();
      if (path !== "/surfaces/desktop/computers") return undefined;
      return Response.json({ computers: [host()], origin: "http://localhost:31007" });
    }, "/devices?computer=windows-laptop#screen", undefined, true);
    const location = () => screen.getByTestId("location");

    await screen.findByTestId(selectors.pages.ownerAccess);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(location()).toHaveAttribute("data-search", "?computer=windows-laptop");
    expect(location()).toHaveAttribute("data-hash", "#screen");

    mode = "restored";
    await user.click(await button(i18n.t(strings.access.check)));
    const dialog = await screen.findByRole("dialog", { name: new RegExp(laptop.name) });
    expect(dialog).toBeVisible();
    expect(await screen.findByTitle<HTMLIFrameElement>(new RegExp(laptop.name))).toHaveAttribute(
      "src",
      "http://localhost:31007/desktops#node=windows-laptop",
    );
    expect(location()).toHaveAttribute("data-search", "?computer=windows-laptop");
    expect(location()).toHaveAttribute("data-hash", "#screen");
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });

  it("shows managed-inventory guidance with the computer name and accessible close instead of starting a viewer", async () => {
    const { calls, user } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers: [managedHost()], origin: "http://localhost:31007" })
          : undefined,
      "/devices?kind=desktop",
    );
    const link = await screen.findByRole("link", { name: laptop.name });
    expect(link.closest("article")?.querySelector("small")).toHaveTextContent(
      `${i18n.t(strings.computers.remote)} · ${i18n.t(strings.computers.online)}`,
    );
    expect(screen.getByText(i18n.t(strings.computers.needsSetup))).toBeVisible();
    expect(screen.getByText(i18n.t(strings.inventory.connected, { count: 0 }))).toBeVisible();

    await user.click(link);
    const dialog = await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.needsSetup)),
    });
    const expected = i18n.t(strings.computers.managedInventory.windows, { name: laptop.name });
    expect(within(dialog).getByText(expected)).toBeVisible();
    expect(within(dialog).getByText(expected)).toHaveTextContent("Desktop availability");
    expect(document.querySelector("iframe")).toBeNull();
    const close = within(dialog).getByRole("button", { name: i18n.t(strings.common.close) });
    expect(close).toHaveFocus();

    await user.click(close);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(link).toHaveFocus();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });

  it("limits desktop availability guidance to Windows hosts and opens guidance from a deep link", async () => {
    const mac = managedHost({ id: "office-mac", name: "Office Mac", os: "macos" });
    const { calls, user } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers: [mac], origin: "http://localhost:31007" })
          : undefined,
      "/devices?kind=desktop&computer=office-mac#screen",
      undefined,
      true,
    );
    const dialog = await screen.findByRole("dialog", {
      name: new RegExp("Office Mac.*" + i18n.t(strings.computers.needsSetup)),
    });
    const guidance = i18n.t(strings.computers.managedInventory.other, { name: "Office Mac" });
    expect(within(dialog).getByText(guidance)).toBeVisible();
    expect(within(dialog).getByText(guidance)).not.toHaveTextContent(/Desktop availability/);
    expect(document.querySelector("iframe")).toBeNull();
    const location = () => screen.getByTestId("location");
    expect(location()).toHaveAttribute("data-search", "?kind=desktop&computer=office-mac");
    expect(location()).toHaveAttribute("data-hash", "#screen");

    await user.click(within(dialog).getByRole("button", { name: i18n.t(strings.common.close) }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(location()).toHaveAttribute("data-search", "?kind=desktop");
    expect(location()).toHaveAttribute("data-hash", "#screen");
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });

  it("does not show managed-inventory guidance from a stale roster", async () => {
    const { calls } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({
              computers: [managedHost()],
              origin: "http://localhost:31007",
              unavailable: true,
            })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    await screen.findByText(laptop.name);
    expect(screen.getByText(i18n.t(strings.computers.unknown))).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByText(i18n.t(strings.computers.managedInventory.windows, { name: laptop.name }))).toBeNull();
    expect(document.querySelector("iframe")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
  });

  it("replaces an open viewer with managed-inventory guidance when authority reports the managed profile", async () => {
    let isManaged = false;
    const { calls, queryClient } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers: [isManaged ? managedHost() : host()], origin: "http://localhost:31007" })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    expect(await screen.findByRole("dialog", { name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.readyControl)) })).toBeVisible();
    expect(document.querySelector("iframe")).not.toBeNull();

    isManaged = true;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    const guidance = await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.needsSetup)),
    });
    expect(within(guidance).getByText(i18n.t(strings.computers.managedInventory.windows, { name: laptop.name }))).toBeVisible();
    expect(document.querySelector("iframe")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });

  it("closes managed-inventory guidance without auto-starting a viewer when authority becomes ready", async () => {
    let ready = false;
    const { calls, queryClient, user } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({ computers: [ready ? host() : managedHost()], origin: "http://localhost:31007" })
          : undefined,
      "/devices?computer=windows-laptop",
    );
    expect(await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.needsSetup)),
    })).toBeVisible();
    expect(document.querySelector("iframe")).toBeNull();

    ready = true;
    await act(async () => {
      await queryClient.invalidateQueries({ queryKey: ["linked-computers"] });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(document.querySelector("iframe")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);

    await user.click(await screen.findByRole("link", { name: laptop.name }));
    const dialog = await screen.findByRole("dialog", { name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.readyControl)) });
    expect(dialog).toBeVisible();
    expect(await screen.findByTitle<HTMLIFrameElement>(new RegExp(laptop.name))).toHaveAttribute(
      "src",
      "http://localhost:31007/desktops#node=windows-laptop",
    );
  });

  it("shows managed-inventory guidance from the desktop selector instead of starting a viewer", async () => {
    const { calls, user } = visit(({ path }) =>
      path === "/surfaces/desktop/computers"
        ? Response.json({ computers: [managedHost()], origin: "http://localhost:31007" })
        : undefined,
    );
    await user.click(await button(i18n.t(strings.common.connect)));
    await user.click(await button(new RegExp(i18n.t(strings.connect.desktop))));
    await user.click(await button(new RegExp(laptop.name)));
    const dialog = await screen.findByRole("dialog", {
      name: new RegExp(laptop.name + ".*" + i18n.t(strings.computers.needsSetup)),
    });
    expect(within(dialog).getByText(i18n.t(strings.computers.managedInventory.windows, { name: laptop.name }))).toBeVisible();
    expect(document.querySelector("iframe")).toBeNull();
    expect(calls.every((call) => call.method === "GET" || call.method === "HEAD")).toBe(true);
    expect(calls.some((call) => /desktop\/setup|claim|take-control|input|frame|session|record/.test(call.path))).toBe(false);
  });
});
