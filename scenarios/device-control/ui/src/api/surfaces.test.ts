import { afterEach, describe, expect, it, vi } from "vitest";
import {
  displayOrigin,
  fetchFrame,
  shareTurn,
  listSurfaces,
  getSurface,
  sendInput,
  openBrowser,
  RecordingInterrupted,
} from "./surfaces";

describe("surface transport boundaries", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("keeps lease tokens, queries and sign-in paths out of inventory and detail state", async () => {
    const item = {
      id: "x",
      name: "Browser",
      kind: "browser",
      lease_id: "private",
      url: "https://user:pass@example.test/magic-link/secret?token=x#details",
    };
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ surfaces: [item] }))
      .mockResolvedValueOnce(Response.json(item));
    vi.stubGlobal("fetch", fetchMock);
    const devices = await listSurfaces();
    const detail = await getSurface("x");
    expect(detail).toEqual({ id: "x", name: "Browser", kind: "browser", url: "https://example.test" });
    expect(devices.surfaces).toEqual([detail]);
    expect(displayOrigin("about:blank")).toBeUndefined();
    expect(displayOrigin("malformed")).toBeUndefined();
  });
  it("ties only the desktop stream and explicit handoff to this tab", async () => {
    vi.stubGlobal("isSecureContext", true);
    const calls: Headers[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init: RequestInit) => {
        calls.push(new Headers(init.headers));
        return Promise.resolve(Response.json({}));
      }),
    );
    const { signal } = new AbortController();
    await fetchFrame("host-desktop", "frame-stream", signal);
    await shareTurn("host-desktop", "operator", "request", "epoch");
    await fetchFrame("host-desktop", "frame", signal);
    await fetchFrame("guest", "frame-stream", signal);
    await shareTurn("guest", "operator", "request", "epoch");
    const tab = calls[0]?.get("X-Surface-Viewer");
    expect(tab).toHaveLength(36);
    expect(calls[0]?.get("X-Surface-Lease")).toBeNull();
    expect(calls[1]?.get("X-Surface-Viewer")).toBe(tab);
    expect(calls[1]?.get("X-Surface-Lease")).toBe("operator");
    expect(calls.slice(2).every((headers) => !headers.has("X-Surface-Viewer"))).toBe(true);
  });

  it("sends unique IDs, scopes lease headers and reports interrupted recording", async () => {
    const calls: RequestInit[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((_url: string, init: RequestInit) => {
        calls.push(init);
        return Promise.resolve(
          calls.length === 4
            ? new Response(null, { status: 204, headers: { "X-Surface-Recording-Error": "interrupted" } })
            : Response.json({}),
        );
      }),
    );
    await sendInput("x", "operator", { type: "keyboard", text: "a" });
    await sendInput("x", "operator", { type: "keyboard", text: "a" });
    await openBrowser("New", "request-id", "managed");
    await expect(sendInput("phone", "turn", { type: "text", text: "a" })).rejects.toBeInstanceOf(
      RecordingInterrupted,
    );
    const bodies = calls.map(({ body }) => {
      if (typeof body !== "string") throw new Error("Expected a JSON command");
      return JSON.parse(body) as Record<string, unknown>;
    });
    expect(bodies[0]?.input_id).toEqual(expect.any(String));
    expect(bodies[0]?.input_id).not.toEqual(bodies[1]?.input_id);
    expect(new Headers(calls[0]?.headers).get("X-Surface-Lease")).toBe("operator");
    expect(new Headers(calls[2]?.headers).get("X-Surface-Lease")).toBeNull();
    expect(new Headers(calls[2]?.headers).get("Idempotency-Key")).toBe("request-id");
    expect(bodies[3]).toEqual({ type: "text", text: "a" });
  });
});
