import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AppRouter } from "../app/routes";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";

function deferred() {
  let resolve!: (response: Response) => void;
  const pending = new Promise<Response>((done) => {
    resolve = done;
  });
  return { pending, resolve };
}

const namedButton = (name: string) => screen.findByRole("button", { name });

const withScope = (response: Response) => {
  response.headers.set("X-Surface-Scope", "fixture");
  return response;
};

function session({ waitForClaim = false, lifetime = 60_000, portal = false, browser = false } = {}) {
  let active = false;
  let claims = 0;
  const releases: string[] = [];
  const claim = deferred();
  const recording = deferred();
  const surface = () => ({
    id: "screen",
    kind: portal ? "desktop" : browser ? "browser" : "tv",
    desktop_portal: portal,
    name: "Test screen",
    availability: "ready",
    capabilities: browser ? ["input", "navigate"] : ["input", "key", "record", ...(portal ? ["frame-stream"] : [])],
    driver: active ? "human" : "idle",
    control_id: active ? "active" : undefined,
  });
  const receipt = () =>
    Response.json({
      ...surface(),
      lease_id: "turn",
      lease_expires_at: new Date(Date.now() + lifetime).toISOString(),
    });
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit = {}) => {
      const path = new URL(url, window.location.origin).pathname;
      calls.push(path);
      if (path.endsWith("/frame-stream")) {
        return Promise.resolve(withScope(Response.json({ code: "desktop_sharing_declined" }, { status: 409 })));
      }
      if (path.endsWith("/claim")) {
        active = true;
        if (waitForClaim || ++claims > 1) return claim.pending;
        return Promise.resolve(withScope(receipt()));
      }
      if (path.endsWith("/navigation-history")) {
        return Promise.resolve(withScope(Response.json({
          currentIndex: 1, entries: [{ id: "7", title: "Earlier", url: "about:blank" }, { id: "8", title: "Here" }],
        })));
      }
      if (path.endsWith("/release")) {
        releases.push(new Headers(init.headers).get("X-Surface-Lease") ?? "missing");
        active = false;
        return Promise.resolve(withScope(new Response(null, { status: 204 })));
      }
      if (path.endsWith("/recording/start")) return recording.pending;
      return Promise.resolve(withScope(Response.json(surface())));
    }),
  );
  const view = renderWithProviders(<AppRouter initialEntries={["/devices/screen"]} />, { withoutRouter: true });
  return {
    ...view,
    user: userEvent.setup(),
    calls,
    releases,
    claim,
    recording,
    completeClaim: () => claim.resolve(receipt()),
  };
}

describe("local control lifetime", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("can claim before the prompt, waits for explicit sharing and blocks input on refusal", async () => {
    const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext")
      .mockReturnValue({ clearRect: vi.fn() } as unknown as CanvasRenderingContext2D);
    try {
      const { user, calls, unmount } = session({ portal: true });
      const attempts = () => calls.filter((path) => path.endsWith("/frame-stream"));
      await namedButton(i18n.t(strings.live.requestScreen));
      await user.click(await namedButton(i18n.t(strings.live.control)));
      await namedButton(i18n.t(strings.live.release));
      expect(attempts()).toHaveLength(0);
      await user.click(await namedButton(i18n.t(strings.live.requestScreen)));
      await screen.findByText(i18n.t(strings.live.portalDeclined));
      await user.keyboard("x");
      expect(calls.some((path) => path.endsWith("/input"))).toBe(false);
      expect(attempts()).toHaveLength(1);
      await user.click(await namedButton(i18n.t(strings.live.release)));
      await namedButton(i18n.t(strings.live.requestScreen));
      expect(attempts()).toHaveLength(1);
      unmount();
    } finally {
      canvas.mockRestore();
    }
  });

  it("releases a late claim exactly once when the operator already left", async () => {
    const { user, unmount, completeClaim, releases } = session({ waitForClaim: true });
    await user.click(await namedButton("Take control"));
    unmount();
    act(() => {
      completeClaim();
    });
    await waitFor(() => expect(releases).toEqual(["turn"]));
  });

  it("allows release during a pending recording and ignores its late result", async () => {
    const { user, releases, recording, calls } = session();
    await user.click(await namedButton("Take control"));
    await user.click(await namedButton("Record"));
    await user.click(await namedButton("Start recording"));
    await waitFor(() => expect(calls.some((path) => path.endsWith("/recording/start"))).toBe(true));
    const release = await namedButton("Release control");
    expect(release).toBeEnabled();
    await user.click(release);
    expect(releases).toEqual(["turn"]);
    act(() => {
      recording.resolve(Response.json({ id: "late", state: "recording", events: [] }));
    });
    await namedButton("Take control");
    expect(screen.queryByRole("button", { name: "Stop recording" })).not.toBeInTheDocument();
  });

  it.each(["click", "contextMenu"])("claims an idle browser before %s and uses the same lease to navigate", async gesture => {
    const { user, calls } = session({ browser: true });
    const back = await namedButton("Back");
    if (gesture === "click") await user.click(back);
    else {
      fireEvent.contextMenu(back);
      await user.click(await screen.findByRole("menuitem", { name: "Earlier" }));
    }
    await waitFor(() => expect(calls.some(path => path.endsWith("/navigate"))).toBe(true));
    expect(calls.filter(path => path.endsWith("/claim"))).toHaveLength(1);
    const requests = vi.mocked(fetch).mock.calls.filter(([url]) => /\/(navigation-history|navigate)$/.test(String(url)));
    expect(requests).toHaveLength(gesture === "click" ? 1 : 2);
    for (const [, init] of requests) expect(new Headers(init?.headers).get("X-Surface-Lease")).toBe("turn");
    expect(JSON.parse(String(requests.at(-1)?.[1]?.body))).toEqual(
      gesture === "click" ? { operation: "go-back" } : { operation: "traverse", entryId: "7" },
    );
  });

  it("claims control automatically when a remote button is pressed while idle", async () => {
    const { user, calls, releases } = session();
    const select = await namedButton("Select");
    expect(select).toBeEnabled();
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(0);
    await user.click(select);
    await namedButton("Release control");
    await waitFor(() => expect(calls.some((path) => path.endsWith("/input"))).toBe(true));
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(1);
    expect(releases).toEqual([]);
  });

  it("releases on connectivity loss and reclaims only after a new operator input", async () => {
    const { user, releases, calls } = session();
    await user.click(await namedButton("Take control"));
    await namedButton("Release control");
    act(() => {
      window.dispatchEvent(new Event("offline"));
    });
    await waitFor(() => expect(releases).toEqual(["turn"]));
    act(() => {
      window.dispatchEvent(new Event("online"));
    });
    const select = await namedButton("Select");
    await waitFor(() => expect(select).toBeEnabled());
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(1);
    await user.click(select);
    await waitFor(() => expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(2));
  });

  it("expires the controller locally even when no input is sent and takes over on the next input", async () => {
    const { user, releases, calls } = session({ lifetime: 360 });
    await user.click(await namedButton("Take control"));
    await namedButton("Release control");
    await waitFor(() => expect(releases).toEqual(["turn"]), { timeout: 1600 });
    const select = await namedButton("Select");
    expect(select).toBeEnabled();
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(1);
  });
});
