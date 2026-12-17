import { afterEach, describe, expect, it, vi } from "vitest";

import { operatorGeneration, operatorScope, setOperatorScope } from "../app/operator";
import { getSurface, sendInput } from "./surfaces";
import { DeviceControlApiError } from "./client";
import {
  auditRecords,
  connectDevice,
  completePairing,
  killSession,
  listDevices,
  listSessions,
  listStrategies,
  readDeviceState,
  reconnectDevice,
  startPairing,
  watchDeviceEvents,
} from "./deviceControl";
import { getAuthProfile, listAuthProfiles } from "./authentication";

// The request modules are intentionally thin, but their shared error contract
// is important: operator surfaces must receive server messages/codes rather
// than a generic fetch failure.
describe("device-control API request adapters", () => {
  afterEach(() => {
    setOperatorScope(null);
    vi.unstubAllGlobals();
  });

  it("rejects delayed responses from the previous operator without restoring their audience", async () => {
    let finish!: (response: Response) => void;
    const delayed = new Promise<Response>((resolve) => {
      finish = resolve;
    });
    vi.stubGlobal(
      "fetch",
      vi.fn(() => delayed),
    );
    setOperatorScope("first");
    const pending = getSurface("tv");
    setOperatorScope("second");
    finish(Response.json({ id: "first" }, { headers: { "X-Surface-Scope": "first" } }));
    await expect(pending).rejects.toMatchObject({ name: "AbortError" });
    expect(operatorScope()).toBe("second");
  });

  it("clears proof on unrelated denials and remembers the established audience until another is verified", async () => {
    setOperatorScope("first");
    const generation = operatorGeneration();
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(Response.json({ code: "denied" }, { status: 403 }))),
    );
    await expect(listAuthProfiles()).rejects.toMatchObject({ status: 403 });
    expect(operatorScope()).toBe("");
    expect(operatorGeneration()).toBe(generation);
    setOperatorScope("second");
    expect(operatorGeneration()).toBe(generation + 1);
  });

  it("covers all read and mutation adapters on successful responses", async () => {
    const fetchMock = vi.fn((_url: string, _init: RequestInit) =>
      Promise.resolve(Response.json({ ok: true })),
    );
    vi.stubGlobal("fetch", fetchMock);

    await listAuthProfiles();
    await getAuthProfile("profile/1");
    await listDevices();
    await listStrategies();
    await listSessions();
    await killSession("session/1");
    await connectDevice("google-tv");
    await auditRecords();

    expect(fetchMock).toHaveBeenCalledTimes(8);
    expect(fetchMock.mock.calls[1]?.[0]).toContain("profile%2F1");
  });

  it("preserves Device Control error codes and HTTP status", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ message: "denied" }), { status: 403 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ code: "not_ready" }), { status: 409 }))
      .mockResolvedValueOnce(new Response("not-json", { status: 500 }))
      .mockResolvedValueOnce(new Response(JSON.stringify("denied"), { status: 403 }))
      .mockResolvedValueOnce(new Response(JSON.stringify("denied"), { status: 403 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(listAuthProfiles()).rejects.toThrow("denied");
    await expect(listDevices()).rejects.toMatchObject({
      code: "not_ready",
      status: 409,
      message: "not_ready: Device Control request failed (HTTP 409)",
    });
    await expect(listStrategies()).rejects.toMatchObject({
      code: "request_failed",
      status: 500,
      message: "request_failed: Device Control request failed (HTTP 500)",
    });
    await expect(listAuthProfiles()).rejects.toThrow(
      "request_failed: Device Control request failed (HTTP 403)",
    );
    await expect(listDevices()).rejects.toMatchObject({
      code: "request_failed",
      status: 403,
      message: "request_failed: Device Control request failed (HTTP 403)",
    });
  });

  it("shows a sanitized UI-proxy error for failed device commands", async () => {
    const fetchMock = vi.fn(
      () =>
        new Response(
          JSON.stringify({
            error: "API server unavailable",
            details: "connect ECONNREFUSED 127.0.0.1:16465",
            target: "http://127.0.0.1:16465/api/v1/surfaces/id/input?token=private",
          }),
          {
            status: 502,
            headers: { "X-Vrooli-Error-Hop": "ui-proxy" },
          },
        ),
    );
    vi.stubGlobal("fetch", fetchMock);

    const error = await sendInput("device/1", "session", { type: "key", key: "Enter" }).catch(
      (cause: unknown) => cause,
    );

    expect(error).toBeInstanceOf(DeviceControlApiError);
    expect(error).toMatchObject({
      code: "api_unreachable_or_timeout",
      status: 502,
      message:
        "api_unreachable_or_timeout: Could not reach the API server or the request timed out (HTTP 502)",
    });
    expect((error as Error).message).not.toContain("127.0.0.1");
    expect((error as Error).message).not.toContain("private");
  });

  it("keeps structured flow error code, message, and status without exposing metadata", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Response(
            JSON.stringify({
              code: "run_failed",
              message: "Observe step failed",
              details: "private internal diagnostic",
              target: "http://private-host/",
            }),
            { status: 409 },
          ),
      ),
    );

    const error = await sendInput("device/1", "session", { type: "key", key: "Enter" }).catch(
      (cause: unknown) => cause,
    );

    expect(error).toBeInstanceOf(DeviceControlApiError);
    expect(error).toMatchObject({
      code: "run_failed",
      status: 409,
      message: "run_failed: Observe step failed (HTTP 409)",
    });
    expect((error as Error).message).not.toContain("private internal diagnostic");
    expect((error as Error).message).not.toContain("private-host");
  });

  it("keeps device identity and pairing data scoped to their requests", async () => {
    const fetchMock = vi.fn((_url: string, _init: RequestInit) =>
      Promise.resolve(Response.json({ ok: true })),
    );
    vi.stubGlobal("fetch", fetchMock);
    await getSurface("phone/one");
    await readDeviceState("phone/one");
    await reconnectDevice("phone/one");
    await startPairing("phone/one");
    await completePairing("phone/one", "pair-1", "123456");
    const calls = fetchMock.mock.calls;
    expect(calls.every(([url]) => url.includes("phone%2Fone"))).toBe(true);
    const pairingCall = calls.at(4);
    expect(pairingCall).toBeDefined();
    const body = pairingCall?.[1].body;
    if (typeof body !== "string") throw new Error("Expected a JSON pairing request");
    expect(JSON.parse(body)).toEqual({ pairing_id: "pair-1", pin: "123456" });
    expect(pairingCall?.[0]).not.toContain("123456");
  });

  it("ignores malformed device events and closes the stream on unsubscribe", () => {
    const close = vi.fn();
    const source: { onmessage?: (event: { data: string }) => void; close: () => void } = { close };
    vi.stubGlobal(
      "EventSource",
      vi.fn(() => source),
    );
    const onEvent = vi.fn();
    const unsubscribe = watchDeviceEvents("phone/one", onEvent);
    const change = { device_id: "phone/one", attribute: "screen", new_value: "on", causation_id: "" };
    for (const invalid of [
      null,
      "string",
      {},
      { ...change, device_id: "other" },
      { ...change, attribute: 3 },
      { ...change, new_value: undefined },
      { ...change, attribute: "  " },
      { ...change, causation_id: [] },
    ]) {
      source.onmessage?.({ data: JSON.stringify(invalid) });
    }
    source.onmessage?.({ data: "not json" });
    source.onmessage?.({
      data: JSON.stringify({
        device_id: "phone/one",
        attribute: "screen",
        new_value: "on",
        causation_id: "request-1",
      }),
    });
    expect(onEvent).toHaveBeenCalledTimes(1);
    expect(onEvent).toHaveBeenCalledWith(
      expect.objectContaining({ device_id: "phone/one", new_value: "on" }),
    );
    unsubscribe();
    expect(close).toHaveBeenCalledOnce();
  });
});
