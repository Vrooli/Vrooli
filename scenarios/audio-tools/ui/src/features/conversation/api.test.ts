// @vitest-environment-options {"url":"https://audio.test/proxy/conversation"}
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getConversationAvailability, parseBudgetMicros } from "./api";

const target = vi.hoisted(() => ({ base: "/proxy" }));
vi.mock("../../api/base", () => ({ get API_BASE() { return target.base; } }));

const route = {
  provider_id: "openai-gpt-live",
  model: "gpt-live-1.1",
  min_budget_micros: 4167,
  max_budget_micros: 10000,
};

describe("conversation readiness", () => {
  const fetchReadiness = vi.fn<typeof fetch>();

  beforeEach(() => {
    target.base = "/proxy";
    fetchReadiness.mockReset();
    vi.stubGlobal("fetch", fetchReadiness);
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: vi.fn() } });
    vi.stubGlobal("AudioContext", vi.fn());
  });

  afterEach(() => vi.unstubAllGlobals());

  it("uses the same-origin deployment prefix and secure socket with the trusted bound", async () => {
    const signal = new AbortController().signal;
    fetchReadiness.mockResolvedValue(Response.json(route));
    await expect(getConversationAvailability(signal)).resolves.toEqual({
      status: "available",
      provider: route.provider_id,
      model: route.model,
      minBudgetMicros: route.min_budget_micros,
      maxBudgetMicros: route.max_budget_micros,
      socketUrl: "wss://audio.test/proxy/api/v1/duplex/sessions",
    });
    expect(fetchReadiness).toHaveBeenCalledExactlyOnceWith(
      "https://audio.test/proxy/api/v1/duplex/readiness",
      { signal, cache: "no-store", redirect: "error", headers: { Accept: "application/json" } },
    );
  });

  it.each([
    [401, "sign-in"],
    [404, "unavailable"],
    [503, "unavailable"],
  ])("interprets status %i as %s", async (status, state) => {
    fetchReadiness.mockResolvedValue(new Response(null, { status }));
    await expect(getConversationAvailability(new AbortController().signal)).resolves.toEqual({ status: state });
  });

  it("surfaces infrastructure errors without declaring the deployment unsupported", async () => {
    fetchReadiness.mockResolvedValue(new Response(null, { status: 500 }));
    await expect(getConversationAvailability(new AbortController().signal)).rejects.toThrow("readiness check failed");
  });

  it.each([
    null,
    { ...route, provider_id: "" },
    { ...route, model: 7 },
    { ...route, model: "" },
    { ...route, min_budget_micros: "4167" },
    { ...route, min_budget_micros: 4167.5 },
    { ...route, min_budget_micros: 0 },
    { ...route, max_budget_micros: undefined },
    { ...route, max_budget_micros: Number.MAX_SAFE_INTEGER + 1 },
    { ...route, max_budget_micros: route.min_budget_micros - 1 },
  ])("refuses an invalid readiness descriptor %#", async (data) => {
    fetchReadiness.mockResolvedValue(Response.json(data));
    await expect(getConversationAvailability(new AbortController().signal)).rejects.toThrow("Invalid Conversation readiness");
  });

  it.each([
    ["isSecureContext", false],
    ["navigator", {}],
    ["navigator", { mediaDevices: {} }],
    ["AudioContext", undefined],
    ["WebSocket", undefined],
  ])("avoids readiness network work if %s cannot support duplex", async (name, value) => {
    vi.stubGlobal(name, value);
    await expect(getConversationAvailability(new AbortController().signal)).resolves.toEqual({ status: "unsupported-browser" });
    expect(fetchReadiness).not.toHaveBeenCalled();
  });

  it("keeps alternate API origins out of the authenticated browser path", async () => {
    target.base = "https://another-origin.test/proxy";
    await expect(getConversationAvailability(new AbortController().signal)).rejects.toThrow("same-origin");
    expect(fetchReadiness).not.toHaveBeenCalled();
  });
});

describe("session budget conversion", () => {
  it.each([
    [".005123", 5123],
    ["12.34", 12340000],
    ["1", 1000000],
    ["0.000001", 1],
    ["", 0],
    ["-0.000001", 0],
    ["0.0000001", 0],
    ["5e-3", 0],
    ["0,005123", 0],
    ["9007199254.740992", 0],
    ["1000000000000000000000", 0],
  ])("converts %s to %i whole USD micros or rejects it", (input, expected) => {
    expect(parseBudgetMicros(input)).toBe(expected);
  });
});

describe("mounted conversation routes", () => {
  const local = {
    id: "local", provider_id: "local-duplex", model_id: "local-chain-v1", configured: true,
    kind: "local",
  };
  const hosted = {
    id: "remote", provider_id: "remote", model_id: "remote-model", configured: true,
    kind: "hosted", min_budget_micros: 1000, max_budget_micros: 100000,
  };
  function read(routes: unknown, defaultRoute = "local") {
    target.base = "/proxy";
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { mediaDevices: { getUserMedia: vi.fn() } });
    vi.stubGlobal("AudioContext", vi.fn());
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ default_route: defaultRoute, routes, ...route })));
    return getConversationAvailability(new AbortController().signal);
  }

  afterEach(() => vi.unstubAllGlobals());

  it("prefers the declared local route and hides unavailable providers", async () => {
    const result = await read([hosted, local, { ...hosted, id: "unused", configured: false }]);
    expect(result).toMatchObject({ status: "available", provider: "local-duplex", minBudgetMicros: 0, maxBudgetMicros: 0 });
    if (result.status !== "available") throw new Error("missing local route");
    expect(result.routes?.map((item) => item.id)).toEqual(["remote", "local"]);
  });

  it("never redirects an unavailable local default to a hosted route", async () => {
    await expect(read([hosted, { ...local, configured: false }])).resolves.toEqual({ status: "unavailable" });
  });

  it("rejects a hosted default even when the hosted provider is configured", async () => {
    await expect(read([hosted, local], hosted.id)).rejects.toThrow("Invalid Conversation readiness");
  });

  it.each([
    { routes: {} },
    { routes: [{ ...local, id: " " }] },
    { routes: [{ ...local, kind: "unknown" }] },
    { routes: [{ ...local, model_id: undefined }] },
    { routes: [local, { ...hosted, min_budget_micros: undefined }] },
  ])("rejects an incomplete or ambiguous mounted route (case %#)", async ({ routes }) => {
    await expect(read(routes)).rejects.toThrow("Invalid Conversation readiness");
  });

  it("rejects a hosted zero cap, duplicate IDs and unexpected local charges", async () => {
    for (const routes of [[local, { ...hosted, min_budget_micros: 0 }], [local, local], [{ ...local, max_budget_micros: 10 }]]) {
      await expect(read(routes)).rejects.toThrow("Invalid Conversation readiness");
    }
  });
});
