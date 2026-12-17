import { act, cleanup, screen, waitFor } from "@testing-library/react";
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

function session({ waitForClaim = false, lifetime = 60_000, portal = false } = {}) {
  let active = false;
  let claims = 0;
  const releases: string[] = [];
  const claim = deferred();
  const recording = deferred();
  const surface = () => ({
    id: "screen",
    kind: portal ? "desktop" : "tv",
    desktop_portal: portal,
    name: "Test screen",
    availability: "ready",
    capabilities: ["input", "key", "record", ...(portal ? ["frame-stream"] : [])],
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
        return Promise.resolve(Response.json({ code: "desktop_sharing_declined" }, { status: 409 }));
      }
      if (path.endsWith("/claim")) {
        active = true;
        if (waitForClaim || ++claims > 1) return claim.pending;
        return Promise.resolve(receipt());
      }
      if (path.endsWith("/release")) {
        releases.push(new Headers(init.headers).get("X-Surface-Lease") ?? "missing");
        active = false;
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      if (path.endsWith("/recording/start")) return recording.pending;
      return Promise.resolve(Response.json(surface()));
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

  it("disables the remote when connectivity is lost and does not reclaim automatically", async () => {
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
    expect(await namedButton("Select")).toBeDisabled();
    expect(calls.filter((path) => path.endsWith("/claim"))).toHaveLength(1);
  });

  it("expires the controller locally even when no input is sent", async () => {
    const { user, releases } = session({ lifetime: 360 });
    await user.click(await namedButton("Take control"));
    await namedButton("Release control");
    await waitFor(() => expect(releases).toEqual(["turn"]), { timeout: 1600 });
    expect(await namedButton("Select")).toBeDisabled();
  });
});
