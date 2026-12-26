import { beforeEach, describe, expect, it, vi } from "vitest";
import { fetchHealth } from "../health";
import { uploadFile } from "../uploads";
import { getTTSHookStatus, recordTTSHookAck, recordTTSPlaybackEvent, updateTTSHookConfig } from "../ttsHook";
import { extractAPIError } from "../../lib/errors";

vi.mock("../../lib/auth", () => ({ getAccessToken: async () => null }));

describe("REST exception wrappers", () => {
  beforeEach(() => vi.restoreAllMocks());

  it("reads and updates TTS hook state", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue({ ok: true, json: async () => ({ config: { autoEnabled: true, backend: "auto", startMuted: true } }) } as Response);
    await expect(getTTSHookStatus()).resolves.toMatchObject({ config: { autoEnabled: true } });
    await expect(updateTTSHookConfig({ autoEnabled: false })).resolves.toMatchObject({ config: { autoEnabled: true } });
    await recordTTSHookAck({ eventId: "e", source: "ui", sessionId: "s", stage: "start" });
    await recordTTSPlaybackEvent({ source: "ui", stage: "stop" });
    expect(fetchMock).toHaveBeenCalledTimes(4);
    fetchMock.mockResolvedValue(new Response("no", { status: 500 }));
    await expect(getTTSHookStatus()).rejects.toMatchObject({ code: "http_error", status: 500 });
    await expect(recordTTSHookAck({ eventId: "e", source: "ui", sessionId: "s", stage: "error" })).rejects.toMatchObject({ code: "http_error", status: 500 });
  });

  it("fetches health and uploads a file", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockResolvedValue({ ok: true, json: async () => ({ status: "ok", version: "1" }) } as Response);
    await expect(fetchHealth()).resolves.toBeTruthy();
    fetchMock.mockResolvedValue({ ok: true, json: async () => ({ path: "/tmp/a.png" }) } as Response);
    await expect(uploadFile("s1", new Blob(["x"], { type: "text/plain" }), "a.txt")).resolves.toBe("/tmp/a.png");
    fetchMock.mockResolvedValue({ ok: false, status: 413, statusText: "large", text: async () => JSON.stringify({ error: "too large" }) } as Response);
    await expect(uploadFile("s1", new Blob(["x"]))).rejects.toBeTruthy();
  });

  it("preserves structured API errors and supplies a safe fallback envelope", async () => {
    await expect(extractAPIError({ status: 409, headers: new Headers({ "X-Request-ID": "request-1" }), json: async () => ({ code: "conflict", message: "already exists" }) } as Response, "unexpected response")).resolves.toMatchObject({ code: "conflict", status: 409, requestId: "request-1" });
    await expect(extractAPIError({ status: 502, headers: new Headers(), json: async () => { throw new Error("invalid json"); } } as unknown as Response, "unexpected response")).resolves.toMatchObject({ code: "http_error", category: "internal", status: 502 });
  });
});
