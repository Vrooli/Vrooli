import { transferableAbortController } from "node:util";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { AppRouter } from "../app/routes";
import { setOperatorScope } from "../app/operator";
import { selectors } from "../consts/selectors";
import { isRosterWatch, missingRosterWatch, requestPath } from "../test-utils/mocks/roster";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";

interface Call {
  method: string;
  path: string;
  body?: string;
  headers: Headers;
}

type Route = (call: Call) => Response | Promise<Response> | undefined;

function onlyInventory(calls: Call[]) {
  const allowed = new Set(["/surfaces", "/surfaces/desktop/computers", "/surfaces/browserbase"]);
  expect(calls.some(({ path }) => path === "/surfaces")).toBe(true);
  expect(
    calls.filter(
      ({ method, path }) =>
        !(method === "HEAD" && path === "/surfaces") && (method !== "GET" || !allowed.has(path)),
    ),
  ).toEqual([]);
}

function visit(route: Route, url = "/devices") {
  const calls: Call[] = [];
  let audience: string | null = null;
  vi.stubGlobal(
    "fetch",
    vi.fn((target: string, init: RequestInit = {}) => {
      const path = requestPath(target);
      const method = init.method ?? "GET";
      if (isRosterWatch(target, method)) return missingRosterWatch();
      const call = {
        method,
        path,
        body: typeof init.body === "string" ? init.body : undefined,
        headers: new Headers(init.headers),
      };
      calls.push(call);
      const result = route(call);
      if (path === "/surfaces" && result instanceof Response)
        audience = result.headers.get("X-Surface-Scope");
      if (result) return Promise.resolve(result);
      const headers = new Headers();
      if (audience) headers.set("X-Surface-Scope", audience);
      if (path === "/surfaces/desktop/computers")
        return Promise.resolve(
          Response.json({ computers: [], origin: "http://localhost:31007" }, { headers }),
        );
      if (path === "/surfaces")
        return Promise.resolve(
          Response.json({
            surfaces: [],
            browser_providers: ["managed", "browserbase"],
            browserbase: {
              ready: true,
              approval_id: "current",
              connection_id: "cloud-work",
              max_seconds: 120,
            },
          }),
        );
      if (path === "/devices") return Promise.resolve(Response.json({ devices: [] }));
      if (path === "/evidence/audit") return Promise.resolve(Response.json({ records: [] }));
      throw new Error("Unexpected route " + path);
    }),
  );
  const view = renderWithProviders(<AppRouter initialEntries={[url]} />, { withoutRouter: true });
  return { ...view, user: userEvent.setup(), calls };
}

function button(name: string | RegExp) {
  return screen.findByRole("button", { name });
}

describe("operator connections", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    act(() => setOperatorScope(null));
    vi.unstubAllGlobals();
  });

  it("keeps a refused page separate from an empty inventory without a sign-in or terminal step", async () => {
    let authorized = false;
    const { user, calls } = visit(() =>
      authorized ? undefined : Response.json({ code: "owner_required" }, { status: 403 }),
    );
    const refused = await screen.findByTestId(selectors.pages.ownerAccess);
    expect(refused).not.toHaveTextContent("device-control studio");
    expect(refused).not.toHaveTextContent(/terminal|sign in/i);
    expect(screen.queryByTestId(selectors.pages.connect)).not.toBeInTheDocument();
    await user.click(await button(i18n.t(strings.access.check)));
    expect(await screen.findByText(i18n.t(strings.access.unavailable))).toBeInTheDocument();
    authorized = true;
    await user.click(await button(i18n.t(strings.access.check)));
    await screen.findByTestId(selectors.pages.welcome);
    await user.click(await button("Connect a device"));
    expect(await screen.findByTestId(selectors.pages.chooseBrowser)).toBeVisible();
    onlyInventory(calls);
  });

  it("never asks for a terminal launch on a refused direct Live link", async () => {
    const { calls } = visit(
      () => Response.json({ code: "owner_required" }, { status: 403 }),
      "/devices/screen",
    );
    expect(await screen.findByTestId(selectors.pages.ownerAccess)).not.toHaveTextContent(
      "device-control studio",
    );
    expect(calls.every((call) => call.path === "/surfaces/screen")).toBe(true);
  });

  it("keeps the public example isolated before and after a refresh", async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    const { user, calls } = visit(
      () => Response.json({ code: "owner_required" }, { status: 403 }),
      "/library",
    );
    const example = await screen.findByTestId(selectors.pages.explore);
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
    await user.click(example);
    await screen.findByTestId(selectors.pages.example);
    await user.click(await button("Next scene"));
    await user.click(await button("Add favorite"));
    expect(await button("Remove favorite")).toBeEnabled();
    await user.click(await button("Replay actions"));
    expect(await button("Next scene")).toBeDisabled();
    await user.click(await button("Pause"));
    await user.click(await button("Continue"));
    expect(await screen.findByText(i18n.t(strings.example.done), {}, { timeout: 4000 })).toBeInTheDocument();
    expect(await button("Remove favorite")).toBeEnabled();
    await user.click(await button("Reset"));
    expect(await button("Replay actions")).toBeDisabled();
    onlyInventory(calls);
  });

  it("opens /example directly without consulting a workspace or a device", async () => {
    const { calls } = visit(() => undefined, "/example");
    expect(await screen.findByTestId(selectors.pages.example)).toBeVisible();
    expect(calls).toHaveLength(0);
    expect(screen.queryByTestId(selectors.layout.nav)).not.toBeInTheDocument();
  });

  it("explains encrypted storage recovery for a new browser without showing provider details", async () => {
    const { user } = visit(({ path }) =>
      path === "/surfaces/browser"
        ? Response.json(
            { code: "credential_store_unavailable", message: "private-provider-detail" },
            { status: 503 },
          )
        : undefined,
    );
    await user.click(await button(i18n.t(strings.welcome.browser)));
    await user.click(await button(i18n.t(strings.connect.virtual)));
    await user.click(await button(i18n.t(strings.connect.default)));
    expect(await screen.findByText(i18n.t(strings.errors.credentialStore))).toBeVisible();
    expect(screen.getByRole("dialog")).not.toHaveTextContent("private-provider-detail");
  });

  it("identifies a locked saved profile while keeping other connections usable", async () => {
    const { user, calls } = visit(({ path }) =>
      path === "/surfaces"
        ? Response.json({
            surfaces: [],
            browser_available: false,
            browser_issue: "credential_store_unavailable",
          })
        : undefined,
    );
    await user.click(await button(i18n.t(strings.welcome.connect)));
    await user.click(await screen.findByTestId(selectors.pages.chooseBrowser));
    await user.click(await button(i18n.t(strings.connect.virtual)));
    expect(await screen.findByText(i18n.t(strings.errors.credentialStore))).toBeVisible();
    onlyInventory(calls);
  });

  it("closes a dedicated Chrome tab from its device row", async () => {
    const surface = {
      id: "chrome-tab-1",
      name: "Google Chrome",
      kind: "browser",
      provider: "chrome",
      availability: "ready",
      driver: "agent",
      url: "https://example.test/",
      dedicated_tab: true,
      capabilities: ["frame", "frame-stream", "input", "close"],
    };
    const { user, calls } = visit(({ path, method }) => {
      if (path === "/surfaces")
        return studioResponse({ surfaces: [surface], browser_providers: ["managed"] });
      if (path === "/surfaces/chrome-tab-1/close" && method === "POST")
        return new Response(null, { status: 204 });
      return undefined;
    });
    const close = await screen.findByRole("button", {
      name: i18n.t(strings.inventory.closeTabAria, { name: "Google Chrome" }),
    });
    await user.click(close);
    await waitFor(() =>
      expect(calls.some((call) => call.method === "POST" && call.path === "/surfaces/chrome-tab-1/close")).toBe(true),
    );
  });

  it("keeps device setup available without promoting an unavailable browser", async () => {
    const { user, calls } = visit(({ path }) =>
      path === "/surfaces" ? Response.json({ surfaces: [], browser_available: false }) : undefined,
    );
    await screen.findByTestId(selectors.pages.welcome);
    expect(screen.queryByRole("button", { name: i18n.t(strings.welcome.browser) })).toBeNull();
    await user.click(await button(i18n.t(strings.welcome.connect)));
    expect(await screen.findByTestId(selectors.pages.chooseBrowser)).toBeVisible();
    onlyInventory(calls);
  });

  it("offers Browser as one option and opens the Chrome connection view from inside it", async () => {
    const { user } = visit(({ path }) =>
      path === "/surfaces/chrome" ? Response.json({ available: true, folder: "/workspace/extension" }) : undefined,
    );
    await user.click(await button(i18n.t(strings.welcome.connect)));
    expect(screen.queryByRole("button", { name: /^Google Chrome/ })).toBeNull();
    await user.click(await screen.findByTestId(selectors.pages.chooseBrowser));
    expect(await button(i18n.t(strings.connect.virtual))).toBeVisible();
    const chrome = await screen.findByRole("button", { name: /^Google Chrome/ });
    expect(chrome).toBeVisible();
    await user.click(chrome);
    expect(await screen.findByText(i18n.t(strings.chrome.install))).toBeVisible();
  });

  function studioResponse(body: unknown, options: ResponseInit = {}) {
    return Response.json(body, { ...options, headers: { "X-Surface-Scope": "fixture-operator" } });
  }

  it("tests a project from Settings, confirms exactly one hosted session and disconnects", async () => {
    const project = {
      connection_id: "cloud-work",
      project_id: "00000000-0000-4000-8000-aabbccdd0077",
      max_seconds: 120,
    };
    const enabled = { ...project, ready: true, approval_id: "review-one" };
    let connected = false;
    const { user, calls } = visit(({ path }) => {
      const view = connected ? enabled : { ready: false };
      if (path === "/surfaces")
        return studioResponse({
          surfaces: [],
          browserbase: view,
          browser_providers: connected ? ["managed", "browserbase"] : ["managed"],
        });
      if (path === "/surfaces/browserbase")
        return studioResponse({
          ...view,
          integrations_url: "http://localhost:23456/settings/integrations?setup=browserbase",
        });
      if (path === "/surfaces/browserbase/test") {
        connected = true;
        return studioResponse(enabled);
      }
      if (path === "/surfaces/browserbase/disconnect") {
        connected = false;
        return studioResponse({ ready: false });
      }
      if (path === "/surfaces/browser") return studioResponse({ code: "unavailable" }, { status: 503 });
    }, "/settings?section=connections");
    const link = await screen.findByRole("link", { name: i18n.t(strings.settings.hostedWebConsole) });
    expect(link).toHaveAttribute("href", "http://localhost:23456/settings/integrations?setup=browserbase");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(screen.queryByLabelText(/API key/i)).toBeNull();
    await user.type(screen.getByLabelText(i18n.t(strings.settings.hostedConnection)), project.connection_id);
    await user.type(screen.getByLabelText(i18n.t(strings.settings.hostedProject)), project.project_id);
    const limit = screen.getByLabelText(/Maximum seconds/);
    await user.clear(limit);
    await user.type(limit, "120");
    await user.click(await button(i18n.t(strings.settings.hostedTestSave)));
    expect(await screen.findByText(i18n.t(strings.settings.hostedChecked))).toBeVisible();
    const posts = () => calls.filter((c) => c.method === "POST");
    expect(posts().map((c) => c.path)).toEqual(["/surfaces/browserbase/test"]);
    expect(JSON.parse(posts()[0]?.body ?? "")).toEqual(project);
    await user.click(await button(i18n.t(strings.settings.hostedReview)));
    const approve = await screen.findByRole("checkbox", { name: /I approve/ });
    expect(approve).not.toBeChecked();
    expect(screen.getAllByText(/cloud-work · up to 120 seconds/).length).toBeGreaterThan(0);
    await user.type(await screen.findByLabelText(i18n.t(strings.connect.browserName)), "Work");
    await user.click(approve);
    await user.click(await button("Start paid session"));
    await screen.findByRole("alert");
    expect(approve).not.toBeChecked();
    expect(JSON.parse(posts()[1]?.body ?? "")).toEqual({
      name: "Work",
      provider: "browserbase",
      consent: { approved: true, approval_id: "review-one", max_seconds: 120 },
    });
    expect(posts()[1]?.headers.get("Idempotency-Key")).toBeTruthy();
    await user.click(await button("Close"));
    await user.click(await button(i18n.t(strings.settings.hostedDisconnect)));
    expect(posts()).toHaveLength(2);
    await user.click(await button(i18n.t(strings.settings.hostedEnd)));
    expect(await screen.findByText(i18n.t(strings.settings.hostedStopped))).toBeVisible();
    expect(posts()[2]?.path).toBe("/surfaces/browserbase/disconnect");
    expect(JSON.parse(posts()[2]?.body ?? "")).toEqual({ approval_id: "review-one" });
    expect(screen.queryByRole("button", { name: i18n.t(strings.settings.hostedReview) })).toBeNull();
  });

  it("rejects an untrusted integration link and cannot launch with an absent project limit", async () => {
    const { calls } = visit(({ path }) => {
      if (path === "/surfaces")
        return studioResponse({
          surfaces: [],
          browserbase: { ready: true },
          browser_providers: ["managed", "browserbase"],
        });
      if (path === "/surfaces/browserbase")
        return studioResponse({
          ready: true,
          integrations_url: "http://localhost:23456/settings/integrations?credential=untrusted",
        });
    }, "/settings?section=connections");
    await screen.findByLabelText(i18n.t(strings.settings.hostedConnection));
    await waitFor(() => expect(calls.some((c) => c.path === "/surfaces/browserbase")).toBe(true));
    expect(screen.queryByRole("link", { name: i18n.t(strings.settings.hostedWebConsole) })).toBeNull();
    expect(screen.queryByRole("button", { name: i18n.t(strings.settings.hostedReview) })).toBeNull();
    expect(calls.some((c) => c.method === "POST")).toBe(false);
  });

  it("asks for separate cloud consent and never provisions when review is canceled", async () => {
    const { user, calls } = visit(() => undefined);
    await user.click(await button(/^Open a browser/));
    await user.click(await button(i18n.t(strings.connect.cloud)));
    expect(screen.queryByRole("combobox", { name: "Browser provider" })).toBeNull();
    const launch = await button("Start paid session");
    const approve = await screen.findByRole("checkbox", { name: /I approve/ });
    expect(approve).not.toBeChecked();
    expect(launch).toBeDisabled();
    await user.type(await screen.findByLabelText(i18n.t(strings.connect.browserName)), "Controlled fixture");
    expect(launch).toBeDisabled();
    await user.click(approve);
    expect(launch).toBeEnabled();
    await user.type(await screen.findByLabelText(i18n.t(strings.connect.browserName)), " B");
    expect(approve).not.toBeChecked();
    expect(launch).toBeDisabled();
    await user.click(await button("Close"));
    onlyInventory(calls);
  });

  it("reuses a named creation key after a lost response and rotates it for a different profile", async () => {
    const { user, calls } = visit(({ path }) =>
      path === "/surfaces/browser" ? Response.json({ code: "unavailable" }, { status: 503 }) : undefined,
    );
    await user.click(await button(/^Open a browser/));
    await user.click(await button(i18n.t(strings.connect.virtual)));
    const field = await screen.findByLabelText(i18n.t(strings.connect.browserName));
    await user.type(field, "Fixture");
    const launch = await button("Create browser");
    for (const attempt of [1, 2, 3]) {
      if (attempt === 3) await user.type(field, " B");
      await user.click(launch);
      await screen.findByRole("alert");
      await waitFor(() => expect(launch).toBeEnabled());
    }
    const posts = calls.filter((call) => call.path === "/surfaces/browser");
    expect(posts.map((entry) => JSON.parse(entry.body ?? "{}"))).toEqual([
      { name: "Fixture" },
      { name: "Fixture" },
      { name: "Fixture B" },
    ]);
    const keys = posts.map((post) => post.headers.get("Idempotency-Key"));
    expect(keys[0]).toBeTruthy();
    expect(keys[1]).toBe(keys[0]);
    expect(keys[2]).not.toBe(keys[0]);
  });

  it.each(["managed", "browserbase"])(
    "reviews offline %s recordings without connecting or acting",
    async (provider) => {
      const saved = {
        id: "run",
        surface_id: "retained",
        state: "stopped",
        started_at: "2026-12-17T09:00:00Z",
        stopped_at: "2026-12-17T09:00:02Z",
      };
      const { user, calls } = visit(({ path }) => {
        if (path === "/surfaces/retained")
          return Response.json({
            id: "retained",
            name: "Past browser",
            kind: "browser",
            driver: "idle",
            availability: "offline",
            capabilities: ["open", "history"],
            provider,
          });
        if (path.endsWith("/recordings")) return Response.json({ recordings: [saved] });
        if (path.endsWith("/recording"))
          return Response.json({
            ...saved,
            events: [
              {
                seq: 1,
                action: "type",
                redacted: true,
                at: "2026-12-17T09:00:01Z",
              },
            ],
          });
      }, "/devices/retained");
      const open = await button(i18n.t(strings.detail.history));
      expect(screen.queryByTestId(selectors.pages.acquire)).toBeNull();
      const reconnect = screen.queryByRole("button", { name: i18n.t(strings.common.reconnect) });
      expect(!!reconnect).toBe(provider === "managed");
      await user.click(open);
      await user.click(await screen.findByText(i18n.t(strings.live.recorded)));
      await user.click(await button(i18n.t(strings.replay.play)));
      await button(i18n.t(strings.replay.pause));
      expect(
        calls.every(
          ({ path, body }) =>
            body === undefined &&
            ["/surfaces/retained", "/surfaces/retained/recordings", "/surfaces/retained/recording"].includes(
              path,
            ),
        ),
      ).toBe(true);
    },
  );

  it("previews a personal tab request and leaves it selectable when clipboard access is unavailable", async () => {
    const target = {
      id: "private-target",
      name: "Browser",
      kind: "browser",
      availability: "ready",
      driver: "idle",
      url: "https://example.invalid/private?token=unused",
      capabilities: [],
    };
    const { user, calls } = visit(
      ({ path }) => (path === "/surfaces/private-target" ? Response.json(target) : undefined),
      "/devices/private-target",
    );
    const copy = vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("Unavailable"));
    try {
      await user.click(await button(i18n.t(strings.detail.permissions)));
      await user.click(await screen.findByText(i18n.t(strings.settings.oneTab)));
      expect(await screen.findByText(i18n.t(strings.settings.approveTab))).toBeVisible();
      expect(await screen.findByText(i18n.t(strings.settings.chooseTab))).toBeVisible();
      await user.click(await button(i18n.t(strings.settings.prompt)));
      const prompt = await screen.findByLabelText(i18n.t(strings.settings.selectPrompt));
      expect(prompt).toHaveValue(i18n.t(strings.settings.guide));
      expect(copy).toHaveBeenCalledWith(i18n.t(strings.settings.guide));
      expect(copy.mock.calls[0]?.[0]).not.toMatch(/(private-target|example\.invalid|unused)/);
      expect(calls.every(({ path }) => path === "/surfaces/private-target")).toBe(true);
    } finally {
      copy.mockRestore();
    }
  });

  it("limits desktop invitations to a local reviewer and never approves from an observer", async () => {
    const id = "host-desktop";
    const run = "run-desktop";
    let local = false;
    const { user, calls, queryClient } = visit(({ path }) => {
      if (path === "/surfaces/" + id)
        return Response.json({
          id,
          kind: "desktop",
          name: "Local desktop",
          availability: "ready",
          capabilities: local ? ["input", "request-turn"] : ["input"],
          driver: "idle",
          pending_agent: {
            request_id: "request",
            run_id: run,
            expires_at: new Date(Date.now() + 60_000),
          },
        });
    }, "/devices/" + id);
    await button(i18n.t(strings.live.control));
    expect(screen.queryByRole("button", { name: i18n.t(strings.guest.review) })).toBeNull();
    local = true;
    await act(() => queryClient.invalidateQueries({ queryKey: ["surface", id] }));
    await user.click(await button(i18n.t(strings.guest.review)));
    expect(await screen.findByText(i18n.t(strings.live.desktopAccess))).toBeVisible();
    expect(screen.getByText(run)).toBeVisible();
    expect(screen.queryByTestId(selectors.pages.approveGuest)).toBeNull();
    expect(calls.every((call) => call.method === "GET")).toBe(true);
  });

  it("finds a paired computer before it offers a display and opens the exact linked desktop", async () => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    const [mine, other] = ["Minimouse", "Shared PC"];
    const { user, calls } = visit(
      ({ path }) =>
        path === "/surfaces/desktop/computers"
          ? Response.json({
              computers: [
                { id: "office-mac", os: "macos", online: true, name: mine },
                { id: "living-room", os: "windows", online: true, name: other },
              ],
              origin: "http://localhost:31007",
            })
          : undefined,
      "/devices?kind=desktop&q=mini",
    );
    const mac = await screen.findByRole("link", { name: mine });
    expect(screen.queryByText(other)).toBeNull();
    expect(screen.getByText(i18n.t(strings.inventory.connected, { count: 1 }))).toBeVisible();
    expect(screen.queryByRole("dialog")).toBeNull();
    await user.click(mac);
    const frame = await screen.findByTitle<HTMLIFrameElement>(new RegExp(mine));
    expect(frame.src).toBe("http://localhost:31007/desktops#node=office-mac");
    expect(frame).toHaveAttribute("hidden");
    onlyInventory(calls);
  });

  it("opens the trusted desktop panel only after the exact Web Console answers", async () => {
    const copy = strings.connect.desktopSetup;
    const setup = "/surfaces/desktop/setup";
    const { user, calls } = visit(() => undefined);
    await user.click(await button(i18n.t(strings.welcome.connect)));
    await user.click(await button(new RegExp(i18n.t(strings.connect.desktop))));
    expect(calls.some((c) => c.path === setup)).toBe(false);
    await user.click(await button(i18n.t(strings.computers.manage)));
    const frame = await screen.findByTitle<HTMLIFrameElement>(i18n.t(copy.remote));
    expect(new URL(frame.src).pathname).toBe("/desktops");
    const ready = (origin: string) =>
      window.dispatchEvent(
        new MessageEvent("message", { origin, source: frame.contentWindow, data: "vrooli.desktop.ready" }),
      );
    act(() => {
      ready("http://localhost:31008");
    });
    expect(frame).toHaveAttribute("hidden");
    act(() => {
      ready(new URL(frame.src).origin);
    });
    expect(frame).not.toHaveAttribute("hidden");
    expect(calls.some((c) => c.path === setup)).toBe(false);
    onlyInventory(calls);
  });
  it("separates checking, confirming and viewing a local desktop", async () => {
    const copy = strings.connect.desktopSetup;
    const setup = "/surfaces/desktop/setup";
    let cancelled = false;
    const { user, calls } = visit(({ path, method }) => {
      if (path !== setup) return;
      if (method === "GET") return Response.json({ state: "eligible", desktop: "gnome" });
      if (!cancelled) {
        cancelled = true;
        return Response.json({ state: "unavailable", reason: "declined" });
      }
      return Response.json({ state: "ready", surface_id: "local" });
    });
    await user.click(await button(i18n.t(strings.welcome.connect)));
    await user.click(await button(new RegExp(i18n.t(strings.connect.desktop))));
    expect(calls.filter((c) => c.path === setup)).toHaveLength(0);
    await user.click(await button(new RegExp(i18n.t(strings.computers.here))));
    expect(await screen.findByText(i18n.t(copy.gnome))).toBeVisible();
    expect(screen.getByText(i18n.t(copy.waylandView))).toBeVisible();
    await user.click(await button(i18n.t(copy.connect)));
    expect(await screen.findByText(i18n.t(copy.reasons.declined))).toBeVisible();
    expect(screen.queryByRole("button", { name: i18n.t(copy.open) })).toBeNull();
    await user.click(await button(i18n.t(copy.check)));
    await user.click(await button(i18n.t(copy.connect)));
    expect(await button(i18n.t(copy.open))).toBeVisible();
    const confirmation = { method: "POST", body: JSON.stringify({ confirmed: true }) };
    expect(calls.filter((c) => c.path === setup)).toMatchObject([
      { method: "GET" },
      confirmation,
      { method: "GET" },
      confirmation,
    ]);
    expect(calls.find((c) => c.path === setup)?.headers.get("X-Surface-Client")).toBe("studio");
    expect(
      calls.filter((c) => c.path.startsWith("/surfaces/local") || c.path === "/devices/discover"),
    ).toHaveLength(0);
  });

  it("keeps desktop setup local and cancels an unanswered prompt on dismissal", async () => {
    const copy = strings.connect.desktopSetup;
    let remote = true;
    const { user, calls } = visit(({ path, method }) => {
      if (path !== "/surfaces/desktop/setup") return;
      if (remote) return Response.json({ state: "unavailable", reason: "local" });
      if (method === "GET") return Response.json({ state: "configured", desktop: "x11" });
      return new Promise<Response>(() => {});
    });
    await user.click(await button(i18n.t(strings.welcome.connect)));
    await user.click(await button(new RegExp(i18n.t(strings.connect.desktop))));
    await user.click(await button(new RegExp(i18n.t(strings.computers.here))));
    expect(await screen.findByText(i18n.t(copy.reasons.local))).toBeVisible();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
    remote = false;
    await user.click(await button(i18n.t(copy.check)));
    expect(await screen.findByText(i18n.t(copy.x11View))).toBeVisible();
    await user.click(await button(i18n.t(copy.resume)));
    expect(await screen.findByText(i18n.t(copy.waiting))).toBeVisible();
    const signal = vi.mocked(fetch).mock.calls.find(
      ([target, init]) => init?.method === "POST" && !isRosterWatch(target, init.method),
    )?.[1]?.signal;
    expect(signal?.aborted).toBe(false);
    await user.click(await button(i18n.t(strings.common.close)));
    await waitFor(() => expect(signal?.aborted).toBe(true));
  });

  it("presents the Android ladder as a status card and preserves the host's observations", async () => {
    const evidence = "Host evidence";
    const { user, calls } = visit(({ path }) => {
      if (path === "/devices/connect")
        return Response.json({
          kind: "android",
          rungs: [
            { id: "usb-debugging", status: "available", next_action: "Host accepted" },
            {
              id: "unattended-unlock",
              status: "unavailable",
              optional: true,
              next_action: evidence,
            },
            { id: "future-check", status: "unknown", next_action: "Contact the operator" },
          ],
        });
    });
    await user.click(await button("Connect a device"));
    await user.click(await screen.findByTestId(selectors.pages.chooseAndroid));
    await user.click(await button("Check connection"));
    // The ladder becomes a plain-language, illustrated status card, open
    // because the person just asked to check.
    expect(await screen.findByText(i18n.t(strings.status.wirelessOff.title))).toBeVisible();
    expect(await screen.findByText(i18n.t(strings.status.wirelessOff.step1))).toBeVisible();
    // Host observations stay available, verbatim, behind the technical disclosure.
    expect(await screen.findByText(evidence)).not.toBeVisible();
    await user.click(await screen.findByText(i18n.t(strings.status.technical)));
    expect(await screen.findByText(evidence)).toBeVisible();
    expect(await screen.findByText(/usb-debugging/)).toBeVisible();
    expect(calls.filter((call) => call.path === "/devices/connect").map((call) => call.body)).toEqual([
      JSON.stringify({ kind: "android" }),
    ]);
  });

  it("browses only on request, hides addresses, and enrolls only the selected service", async () => {
    const uid = "31345678-abcd-1111-2222-ffbbaa998877";
    const id = "google-cast:" + uid;
    const { user, calls } = visit(({ path, body }) => {
      if (path !== "/devices/discover") return;
      if (body === JSON.stringify({ scope: "google-tv", device_id: id }))
        return Response.json({ devices: [{ id }] });
      return Response.json({
        report: { kind: "google-tv", rungs: [{ id: "lan-multicast", status: "available" }] },
        services: [
          {
            id,
            name: uid,
            model: "Nest Mini",
            endpoint: "192.0.2.5:8009",
            strategy_id: "google-cast",
            transport: "cast",
            transport_kind: "cast",
            identity_kind: "cast-id",
          },
        ],
      });
    });
    await user.click(await button("Connect a device"));
    await user.click(await button(/^TV or media player/));
    onlyInventory(calls);
    await user.click(await button("Search local network"));
    expect(await screen.findByTestId(selectors.pages.discoveryList)).toHaveTextContent("Nest Mini");
    expect(await screen.findByText(i18n.t(strings.connect.castHint))).toBeVisible();
    expect(screen.queryByRole("button", { name: i18n.t(strings.connect.pairTV) })).not.toBeInTheDocument();
    expect(document.body.textContent).not.toContain(uid);
    expect(document.body.textContent).not.toContain("192.0.2.5");
    expect(screen.queryByTestId(selectors.pages.reprobe)).not.toBeInTheDocument();
    await user.click(await screen.findByText(i18n.t(strings.connect.checked)));
    expect(await screen.findByTestId(selectors.pages.onboardingReport)).toBeVisible();
    await user.click(await button(i18n.t(strings.connect.addDevice)));
    expect(calls.filter((c) => c.path === "/devices/discover")).toMatchObject([
      { method: "POST", body: JSON.stringify({ scope: "nearby" }) },
      { method: "POST", body: JSON.stringify({ scope: "google-tv", device_id: id }) },
    ]);
  });

  it.each(["speaker", "tv"])("rechecks only the selected saved Cast route on a %s", async (kind) => {
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    const receiver = "google-cast:sound";
    const id = kind === "speaker" ? receiver : "android-tv:display";
    const device = {
      id,
      name: "Kitchen",
      strategy_id: "google-cast",
      transport_kind: "cast",
      identity_key: "sound",
      kind: "physical",
      status: "available",
      transports: [{ name: "cast", strategy_id: "google-cast", transport_kind: "cast", health: "available" }],
    };
    const surface = {
      id,
      device: {
        ...device,
        claims: [{ kind: "cast-id", value: "sound", strategy_id: "google-cast", evidence: "observed" }],
        strategy_id: kind === "speaker" ? "google-cast" : "android-tv-remote",
        transport_kind: kind === "speaker" ? "cast" : "tv-remote",
        identity_key: kind === "speaker" ? "sound" : "display",
        transports: [
          { ...device.transports[0], health: "unavailable" },
          ...(kind === "tv" ? [{ name: "mdns", strategy_id: "android-tv-remote", transport_kind: "tv-remote", health: "available" }] : []),
        ],
      },
      name: device.name,
      kind,
      driver: "idle",
      availability: kind === "tv" ? "ready" : "offline",
      capabilities: [],
    };
    const { user, calls } = visit(({ path, body }) => {
      if (path === "/surfaces") return Response.json({ surfaces: [surface] });
      if (path === "/devices/discover") {
        if (body === JSON.stringify({ scope: "nearby" }))
          return Response.json({
            services: [{ ...device, id: receiver, transport: "cast", transport_kind: "cast", pairing_available: true }],
          });
        return Response.json({ devices: [device] });
      }
      if (path === "/surfaces/" + encodeURIComponent(id)) return Response.json(surface);
    });
    await user.click(await screen.findByTestId(selectors.pages.connect));
    await user.click(await button(/^TV or media player/));
    await user.click(await button("Search local network"));
    expect(await screen.findByText(i18n.t(strings.connect.castHint))).toBeVisible();
    expect(screen.queryByRole("button", { name: i18n.t(strings.connect.pairTV) })).not.toBeInTheDocument();
    await user.click(await button(i18n.t(strings.common.reconnect)));
    await waitFor(() =>
      expect(calls.some((c) => c.path === "/surfaces/" + encodeURIComponent(id))).toBe(true),
    );
    expect(calls.filter((c) => c.path === "/devices/discover").map((c) => c.body)).toEqual([
      JSON.stringify({ scope: "nearby" }),
      JSON.stringify({ scope: "google-tv", device_id: receiver }),
    ]);
    expect(calls.some((c) => c.path.includes("/pair") || c.path.includes("/input"))).toBe(false);
  });

  it("limits a recurring search to the current visible chooser and operator", async () => {
    let owner = "first";
    const { user, calls } = visit(({ path }) => {
      if (path === "/surfaces")
        return Response.json({ surfaces: [] }, { headers: { "X-Surface-Scope": owner } });
      if (path === "/devices/discover") return Response.json({ services: [] });
    });
    const choice = () => screen.findByRole("checkbox", { name: i18n.t(strings.connect.repeatSearch) });
    const searches = () => calls.filter((c) => c.path === "/devices/discover").length;
    await user.click(await button("Connect a device"));
    await user.click(await button(/^TV or media player/));
    expect(await choice()).not.toBeChecked();
    expect(searches()).toBe(0);
    await user.click(await choice());
    await waitFor(() => expect(searches()).toBe(1));
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    try {
      act(() => {
        document.dispatchEvent(new Event("visibilitychange"));
      });
      expect(await choice()).not.toBeChecked();
    } finally {
      hidden.mockRestore();
    }
    await user.click(await choice());
    await waitFor(() => expect(searches()).toBe(2));
    for (owner of ["second", "first"]) {
      act(() => setOperatorScope(owner));
      expect(screen.queryByTestId(selectors.pages.discovery)).not.toBeInTheDocument();
      await user.click(await button("Connect a device"));
      await user.click(await button(/^TV or media player/));
      expect(await choice()).not.toBeChecked();
    }
    await user.click(await choice());
    await waitFor(() => expect(searches()).toBe(3));
    await user.click(await button(i18n.t(strings.common.back)));
    await user.click(await button(/^TV or media player/));
    expect(await choice()).not.toBeChecked();
    expect(searches()).toBe(3);
  });

  it("submits a six-character code only to the selected TV and drops it after pairing", async () => {
    let paired = false;
    const { user, calls } = visit(({ path, body }) => {
      if (path === "/surfaces")
        return Response.json({ surfaces: [] }, { headers: { "X-Surface-Scope": "first" } });
      if (path === "/devices/discover" && body?.includes("google-tv")) return Response.json({ devices: [] });
      if (path === "/devices/discover")
        return Response.json({
          services: [
            {
              id: "android-tv:screen",
              name: "Fixture TV",
              endpoint: "screen.local",
              strategy_id: "android-tv-remote",
              transport: "Wi-Fi",
              transport_kind: "tv-remote",
              pairing_available: true,
              paired,
            },
          ],
        });
      if (path === "/devices/android-tv%3Ascreen/pair/start")
        return Response.json({ pairing_id: "attempt", pairing_started: true });
      if (path === "/devices/android-tv%3Ascreen/pair/complete") {
        paired = true;
        return Response.json({ paired });
      }
    });
    await user.click(await button("Connect a device"));
    await user.click(await button(/^TV or media player/));
    const repeat = await screen.findByRole("checkbox", {
      name: i18n.t(strings.connect.repeatSearch),
    });
    await user.click(repeat);
    await user.click(await button("Pair TV"));
    const pin = await screen.findByLabelText(i18n.t(strings.connect.code));
    expect(repeat).not.toBeChecked();
    expect(repeat).toBeDisabled();
    expect(await button("Search local network")).toBeDisabled();
    expect(pin).toHaveAttribute("type", "password");
    await user.type(pin, "a123b");
    expect(await button("Pair")).toBeDisabled();
    await user.type(pin, "c");
    await user.click(await button("Pair"));
    await waitFor(() =>
      expect(screen.queryByLabelText(i18n.t(strings.connect.code))).not.toBeInTheDocument(),
    );
    expect(calls.filter((call) => call.body?.includes("A123BC"))).toMatchObject([
      {
        path: "/devices/android-tv%3Ascreen/pair/complete",
        body: JSON.stringify({ pairing_id: "attempt", pin: "A123BC" }),
      },
    ]);
    expect(JSON.stringify(localStorage)).not.toContain("A123BC");
    expect(JSON.stringify(sessionStorage)).not.toContain("A123BC");
  });

  it("confirms the session identity and keeps the stop action available after a failed response", async () => {
    let attempts = 0;
    const { user, calls } = visit(({ path }) => {
      if (path === "/sessions")
        return Response.json({
          sessions:
            attempts > 1
              ? []
              : [
                  {
                    id: "turn/a",
                    device_id: "fixture-tv",
                    actor: "Operator A",
                    expires_at: "2030-01-01T00:00:00Z",
                  },
                ],
        });
      if (path === "/sessions/turn%2Fa/kill") {
        attempts++;
        return attempts === 1
          ? Response.json({ code: "unavailable" }, { status: 503 })
          : new Response(null, { status: 204 });
      }
    });
    await user.click(await button("Activity"));
    await user.click(await button("Stop control"));
    expect(await screen.findByText(/Stop Operator A on fixture-tv/)).toBeVisible();
    await user.click(await button("Cancel"));
    expect(attempts).toBe(0);
    await user.click(await button("Stop control"));
    await user.click(await screen.findByTestId(selectors.pages.confirmStop));
    await screen.findByRole("alert");
    expect(await screen.findByText(/^Operator A$/)).toBeVisible();
    await user.click(await screen.findByTestId(selectors.pages.confirmStop));
    expect(await screen.findByText(i18n.t(strings.detail.stopped))).toBeVisible();
    expect(await screen.findByText(i18n.t(strings.detail.noSessions))).toBeVisible();
    expect(calls.filter((call) => call.path.endsWith("/kill"))).toHaveLength(2);
  });
});

const android = {
  id: "guest-a",
  kind: "emulator",
  name: "Temporary Android",
  isolated: true,
  availability: "ready",
  capabilities: ["input", "text", "close"],
  driver: "idle",
  expires_at: "2030-01-01T00:00:00Z",
};
const host = { available: true, max_duration_seconds: 1800, idle_timeout_seconds: 300 };

describe("temporary Android", () => {
  beforeEach(async () => {
    await setLocale("en");
    // Router navigation uses Node's Request, which requires a matching signal.
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
  });
  afterEach(() => {
    cleanup();
    act(() => setOperatorScope(null));
    vi.unstubAllGlobals();
  });

  it("offers a specific recovery path on unsupported hosts without listing personal profiles", async () => {
    const { user, calls } = visit(({ path }) =>
      path === "/surfaces"
        ? Response.json({
            surfaces: [],
            android_guest: { ...host, available: false, reason: "android_kvm_unavailable" },
          })
        : undefined,
    );
    await user.click(await button(/^Try an emulator/));
    expect(await screen.findByText(i18n.t(strings.guest.kvm))).toBeVisible();
    expect(screen.queryByTestId(selectors.pages.launchGuest)).toBeNull();
    onlyInventory(calls);
  });

  it("retries the same launch after losing a response and opens only the ready target", async () => {
    let count = 0;
    const { user, calls } = visit(({ path, body }) => {
      if (path === "/surfaces") return Response.json({ surfaces: [], android_guest: host });
      if (path === "/surfaces/emulators" && body === "{}") {
        count++;
        return count === 1
          ? Response.json({ code: "unavailable" }, { status: 503 })
          : Response.json({ id: "receipt", state: "starting" });
      }
      if (path === "/surfaces/emulators/receipt")
        return Response.json({ id: "receipt", state: "ready", target: android });
      if (path === "/surfaces/guest-a") return Response.json(android);
    });
    await user.click(await button(/^Try an emulator/));
    await user.click(await screen.findByTestId(selectors.pages.launchGuest));
    await screen.findByRole("alert");
    await user.click(await button("Close"));
    await user.click(await button(/^Try an emulator/));
    await user.click(await screen.findByTestId(selectors.pages.launchGuest));
    await user.click(await screen.findByTestId(selectors.pages.openGuest));
    await screen.findByTestId(selectors.pages.closeGuest);
    const keys = calls
      .filter((call) => call.path === "/surfaces/emulators")
      .map((call) => call.headers.get("Idempotency-Key"));
    expect(keys).toHaveLength(2);
    expect(keys[0]).toBeTruthy();
    expect(keys[0]).toBe(keys[1]);
    expect(calls.some((call) => call.path.endsWith("/claim") || call.path.endsWith("/boot"))).toBe(false);
  });

  it("requires a separate erase decision while idle and discards unsent text when released", async () => {
    let active = false;
    const current = () => (active ? { ...android, driver: "human", control_id: "turn-id" } : android);
    const { user, calls } = visit(({ path }) => {
      if (path === "/surfaces/guest-a") return Response.json(current());
      if (path.endsWith("/claim")) {
        active = true;
        return Response.json({
          ...current(),
          lease_id: "operator",
          lease_expires_at: new Date(Date.now() + 60_000),
        });
      }
      if (path.endsWith("/release")) active = false;
      if (path.endsWith("/close") || path.endsWith("/release")) return new Response(null, { status: 204 });
    }, "/devices/guest-a");
    await user.click(await button("Take control"));
    await button("Release control");
    expect(await screen.findByTestId(selectors.pages.closeGuest)).toBeDisabled();
    const label = i18n.t(strings.remote.text);
    await user.type(await screen.findByLabelText(label), "unsent");
    await user.click(await button("Release control"));
    await waitFor(() => expect(screen.getByTestId(selectors.pages.closeGuest)).toBeEnabled());
    expect(screen.getByLabelText(label)).toHaveValue("");
    await user.click(await screen.findByTestId(selectors.pages.closeGuest));
    await user.click(await button("Cancel"));
    expect(calls.some((call) => call.path.endsWith("/close"))).toBe(false);
    await user.click(await screen.findByTestId(selectors.pages.closeGuest));
    await user.click(await screen.findByTestId(selectors.pages.confirmCloseGuest));
    await screen.findByTestId(selectors.pages.welcome);
    expect(calls.filter((call) => call.path.endsWith("/close"))).toMatchObject([
      { path: "/surfaces/guest-a/close" },
    ]);
    expect(calls.some((call) => call.path.endsWith("/input"))).toBe(false);
  });

  it("allows a stalled guest to be checked or explicitly retired without host reconnect", async () => {
    const { user, calls } = visit(({ path }) => {
      if (path.endsWith("/guest-a"))
        return Response.json({ ...android, availability: "offline", capabilities: ["close"] });
      if (path.endsWith("/close")) return new Response(null, { status: 204 });
    }, "/devices/guest-a");
    expect(await screen.findByText(i18n.t(strings.guest.offline))).toBeVisible();
    expect(screen.queryByTestId(selectors.pages.acquire)).toBeNull();
    await user.click(await button(i18n.t(strings.guest.check)));
    await waitFor(() =>
      expect(calls.filter((call) => call.path === "/surfaces/guest-a").length).toBeGreaterThan(1),
    );
    expect(calls.every((call) => call.path === "/surfaces/guest-a" || call.path === "/surfaces")).toBe(true);
    await user.click(await screen.findByTestId(selectors.pages.closeGuest));
    expect(calls.some((call) => call.path.endsWith("/close"))).toBe(false);
    await user.click(await screen.findByTestId(selectors.pages.confirmCloseGuest));
    await screen.findByTestId(selectors.pages.welcome);
    expect(calls.filter((call) => call.path.endsWith("/close"))).toHaveLength(1);
  });

  it("never offers a guest erase action on a saved profile", async () => {
    const { calls } = visit(() => Response.json({ ...android, isolated: false }), "/devices/guest-a");
    await button("Take control");
    expect(screen.queryByTestId(selectors.pages.closeGuest)).toBeNull();
    expect(calls.some((call) => call.path.endsWith("/close"))).toBe(false);
  });

  it("closes confirmations and drops prior activity when the server changes owners", async () => {
    let owner = "first";
    const { user, calls, queryClient } = visit(({ path }) => {
      if (path === "/surfaces")
        return Response.json({ surfaces: [] }, { headers: { "X-Surface-Scope": owner } });
      if (path === "/sessions")
        return Response.json({
          sessions: [{ id: owner, actor: owner, device_id: "tv", expires_at: "" }],
        });
      if (path === "/evidence/audit")
        return Response.json({
          records: [{ id: owner, actor: owner, device_id: "tv", verb: owner + " action", created_at: "" }],
        });
    });
    await user.click(await screen.findByTestId(selectors.pages.openActivity));
    const first = owner + " action";
    expect(await screen.findByText(first)).toBeVisible();
    await user.click(await screen.findByTestId(selectors.pages.stopSession));
    await screen.findByTestId(selectors.pages.confirmStop);
    owner = "second";
    await act(() => queryClient.invalidateQueries({ queryKey: ["surfaces"] }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(queryClient.getQueryData(["activity"])).toBeUndefined();
    expect(queryClient.getQueryData(["sessions"])).toBeUndefined();
    await user.click(await screen.findByTestId(selectors.pages.openActivity));
    expect(await screen.findByText(owner + " action")).toBeVisible();
    expect(screen.queryByText(first)).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.pages.confirmStop)).not.toBeInTheDocument();
    expect(calls.filter((call) => call.path === "/evidence/audit")).toHaveLength(2);
    expect(calls.every((call) => call.body === undefined)).toBe(true);
  });

  it("discards the held turn and the unsent form when the authenticated operator changes", async () => {
    let scope = "owner-a";
    act(() => setOperatorScope(scope));
    const { user, calls, queryClient, unmount } = visit(({ path }) => {
      const headers = { "X-Surface-Scope": scope };
      if (path.endsWith("/claim"))
        return Response.json(
          {
            ...android,
            driver: "human",
            control_id: "owned",
            lease_id: "first-lease",
            lease_expires_at: new Date(Date.now() + 60_000),
          },
          { headers },
        );
      if (path.endsWith("/release")) return new Response(null, { status: 204, headers });
      if (path === "/surfaces/guest-a") return Response.json(android, { headers });
    }, "/devices/guest-a");
    await user.click(await button("Take control"));
    await button("Release control");
    await user.type(await screen.findByLabelText(i18n.t(strings.remote.text)), "pending");
    scope = "owner-b";
    await act(() => queryClient.invalidateQueries({ queryKey: ["surface", "guest-a"] }));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    await button("Take control");
    expect(screen.getByLabelText(i18n.t(strings.remote.text))).toHaveValue("");
    await waitFor(() => expect(calls.filter((call) => call.path.endsWith("/release"))).toHaveLength(1));
    unmount();
    expect(calls.filter((call) => call.path.endsWith("/claim"))).toHaveLength(1);
    expect(calls.some((call) => call.path.endsWith("/input"))).toBe(false);
  });

  it("explains an expired temporary device and offers a fresh choice without allocating it", async () => {
    let expired = false;
    const { queryClient, calls } = visit(({ path }) => {
      if (path === "/surfaces/guest-a")
        return expired ? Response.json({ code: "not_found" }, { status: 404 }) : Response.json(android);
    }, "/devices/guest-a");
    await button("Take control");
    expired = true;
    await act(() => queryClient.invalidateQueries({ queryKey: ["surface", "guest-a"] }));
    expect(await screen.findByText(i18n.t(strings.guest.ended))).toBeVisible();
    expect(await button("Try an emulator")).toBeEnabled();
    expect(calls.every((call) => call.path === "/surfaces/guest-a")).toBe(true);
  });

  it("copies only the guest identifier and instructions without claiming or approving access", async () => {
    const id = "emulator-avd-" + "c".repeat(32);
    const { user, calls } = visit(
      ({ path }) =>
        path === "/surfaces/" + id
          ? Response.json({ ...android, id, control_id: "private-control-receipt" })
          : undefined,
      "/devices/" + id,
    );
    const copy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    try {
      await user.click(await button("Access"));
      await user.click(await button("Copy agent instructions"));
      await waitFor(() => expect(copy).toHaveBeenCalledOnce());
      const text = copy.mock.calls[0]?.[0];
      expect(text).toContain("device-control agent attach " + id);
      expect(text).not.toContain("private-control-receipt");
      expect(calls.every(({ path }) => path === "/surfaces/" + id)).toBe(true);
    } finally {
      copy.mockRestore();
    }
  });

  it("never transfers a reviewed turn to a replacement request", async () => {
    let active = false;
    let request = "first";
    const current = () => ({
      ...android,
      capabilities: [...android.capabilities, ...(active ? ["share"] : [])],
      driver: active ? "human" : "idle",
      control_id: active ? "turn-id" : undefined,
      pending_agent: {
        request_id: request,
        run_id: "run-" + request,
        expires_at: new Date(Date.now() + 60_000),
      },
    });
    const { user, calls, queryClient } = visit(({ path }) => {
      if (path === "/surfaces/guest-a") return Response.json(current());
      if (path.endsWith("/claim")) {
        active = true;
        return Response.json({
          ...current(),
          lease_id: "operator",
          lease_expires_at: new Date(Date.now() + 60_000),
        });
      }
      if (path.endsWith("/share")) {
        active = false;
        return Response.json(current());
      }
    }, "/devices/guest-a");
    await user.click(await button("Review request"));
    expect(screen.queryByTestId(selectors.pages.approveGuest)).toBeNull();
    await user.click(await button("Cancel"));
    await user.click(await button("Take control"));
    await button("Release control");
    await user.click(await button("Review request"));
    await screen.findByTestId(selectors.pages.approveGuest);
    request = "replacement";
    await act(() => queryClient.invalidateQueries({ queryKey: ["surface", "guest-a"] }));
    await screen.findByText(i18n.t(strings.guest.expired));
    expect(screen.queryByTestId(selectors.pages.approveGuest)).toBeNull();
    expect(calls.some((call) => call.path.endsWith("/share"))).toBe(false);
    await user.click(await button("Cancel"));
    await user.click(await button("Review request"));
    await user.click(await screen.findByTestId(selectors.pages.approveGuest));
    await button("Take control");
    const sent = calls.filter((call) => call.path.endsWith("/share"));
    expect(sent).toHaveLength(1);
    expect(sent[0]?.headers.get("X-Surface-Lease")).toBe("operator");
    expect(JSON.parse(sent[0]?.body ?? "{}")).toEqual({
      request_id: "replacement",
      control_id: "turn-id",
    });
  });
});
