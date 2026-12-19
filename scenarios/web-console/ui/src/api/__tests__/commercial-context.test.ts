import { distributionPolicy, policyFor } from "../../lib/distribution";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  deleteSubscriptionSession,
  getBusinessAccountUsage,
  getBusinessAccounts,
  getCommercialContext,
  getConnections,
  getMCPChecks,
  checkMCPServer,
  getGoogleClientProfile,
  putGoogleClientProfile,
  startGoogleAuthorization,
  listGoogleAuthorizationCandidates,
  selectGoogleAuthorizationCandidate,
  manageKey,
  checkProvider,
  getSubscriptionSession,
  getSubscriptionSummary,
  isCommercialContentVisible,
  provisionOpenRouterKey,
  provisionSubscriptionSession,
  removeOpenRouterKey,
  safeCommercialDestination,
  testOpenRouterKey,
} from "../monetization";

const auth = vi.hoisted(() => ({ getAccessToken: vi.fn() }));
vi.mock("../../lib/auth", () => ({ getAccessToken: auth.getAccessToken }));

const context = {
  account: { subscription_status: "active", plan_tier: "free", credit_balance: 4, entitlement_ids: [], evaluated_at: "now" },
  content: [{ content_id: "connect", placement: "integrations", title: "Connect", description: "Connect an account", priority: "contextual", eligible: true, cta_label: "Manage account", cta_destination: "/account", expires_at: "later", dismissible: true }],
  generated_at: "now",
  stale_after: "later",
  source: "landing-page-business-suite",
};

function signIn(token: string): void {
  auth.getAccessToken.mockResolvedValue(token);
}

describe("commercial context client", () => {
  beforeEach(() => {
    sessionStorage.clear();
    auth.getAccessToken.mockReset().mockResolvedValue(null);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("sends credentials only for the selected write and refuses redirects", async () => {
    signIn("token-a");
    const send = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(Response.json({ state: "accepted", checked_at: "2026-12-13T00:00:00Z" }));
    vi.stubGlobal("fetch", send);
    await manageKey("create", "firecrawl", "research", "fixture-key");
    await checkProvider("research", "firecrawl");
    const [write, verify] = send.mock.calls;
    expect(write?.[0]).toMatch(/\/api\/v1\/integrations\/keys$/);
    expect(write?.[1]).toMatchObject({ method: "POST", redirect: "error", cache: "no-store",
      body: JSON.stringify({ action: "create", connector: "firecrawl", id: "research", value: "fixture-key" }) });
    expect(verify?.[0]).toMatch(/\/api\/v1\/integrations\/provider-checks$/);
    expect(verify?.[1]?.body).toBe(JSON.stringify({ id: "research", connector: "firecrawl" }));
  });

  it("does not replay previous commercial terms on failure", async () => {
    signIn("token-a");
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify(context)))
      .mockRejectedValueOnce(new Error("offline"));
    vi.stubGlobal("fetch", fetchMock);
    expect((await getCommercialContext()).content[0]?.content_id).toBe("connect");
    await expect(getCommercialContext()).rejects.toThrow("offline");
  });

  it("does not reuse a cached response after identity changes", async () => {
    signIn("token-a");
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify(context), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(context), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await getCommercialContext();
    signIn("token-b");
    await getCommercialContext();
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("keeps simultaneous capability responses separate", async () => {
    signIn("token-a");
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ ...context, source: "capability-a" }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ...context, source: "capability-b" }), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    const [first, second] = await Promise.all([
      getCommercialContext("integrations", "capability-a"),
      getCommercialContext("integrations", "capability-b"),
    ]);

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(first.source).toBe("capability-a");
    expect(second.source).toBe("capability-b");
  });

  it("fails closed without an account", async () => {
    await expect(getCommercialContext()).rejects.toThrow("requires an account");
  });

  it("fails closed for expired, invalid, misplaced, or actively dismissed content", () => {
    const now = Date.parse("2026-01-01T00:00:00Z");
    const item = context.content[0];
    if (!item) throw new Error("Missing fixture");
    const valid = { ...item, expires_at: "2026-01-01T00:05:00Z" };
    expect(isCommercialContentVisible(valid, "integrations", now)).toBe(true);
    expect(isCommercialContentVisible({ ...valid, expires_at: "2025-12-31T23:59:00Z" }, "integrations", now)).toBe(false);
    expect(isCommercialContentVisible({ ...valid, expires_at: "not-a-date" }, "integrations", now)).toBe(false);
    expect(isCommercialContentVisible({ ...valid, placement: "account" }, "integrations", now)).toBe(false);
    expect(isCommercialContentVisible({ ...valid, dismissed_until: "2026-01-01T00:10:00Z" }, "integrations", now)).toBe(false);
  });

  it.each(["apple-store", "microsoft-store", "google-play", "unknown"])(
    "refuses web recommendations and stale destinations in %s", async channel => {
      const previous = { ...distributionPolicy };
      Object.assign(distributionPolicy, policyFor(channel));
      const fetchMock = vi.fn();
      vi.stubGlobal("fetch", fetchMock);
      try {
        signIn("signed-in");
        await expect(getCommercialContext()).rejects.toThrow("unavailable");
        expect(fetchMock).not.toHaveBeenCalled();
        expect(safeCommercialDestination("/pricing")).toBeNull();
        expect(safeCommercialDestination("https://vrooli.com/account")).toBeNull();
      } finally {
        Object.assign(distributionPolicy, previous);
      }
    },
  );

  it("accepts only same-origin or owned LPBS destinations", () => {
    expect(safeCommercialDestination("/account")).toBe(`${window.location.origin}/account`);
    expect(safeCommercialDestination("https://vrooli.com/account")).toBe("https://vrooli.com/account");
    expect(safeCommercialDestination("https://evil.example/phish")).toBeNull();
    expect(safeCommercialDestination("javascript:alert(1)")).toBeNull();
  });
});

describe("subscription and credential REST wrappers", () => {
  beforeEach(() => {
    sessionStorage.clear();
    auth.getAccessToken.mockReset().mockResolvedValue(null);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  function stubFetch(responder: (path: string, init?: RequestInit) => Response) {
    const mock = vi.fn((path: string, init?: RequestInit) => Promise.resolve(responder(path, init)));
    vi.stubGlobal("fetch", (path: string, init?: RequestInit) => {
      const url = new URL(path, window.location.origin);
      expect(url.origin).toBe(window.location.origin);
      return mock(url.pathname + url.search, init);
    });
    return mock;
  }

  it("uses the operator capability from the session response", async () => {
    stubFetch(() => new Response(JSON.stringify({ configured: false }), {
      headers: { "X-Web-Console-Machine-Import": "allowed" },
    }));
    expect((await getSubscriptionSession()).canImportMachineToken).toBe(true);
  });

  it("keeps account checks metadata-only and takes import authority solely from the server header", async () => {
    stubFetch(() => Response.json({ configured: true, canImportMachineToken: true, value: "sensitive", provider_state: {} }));
    await expect(getSubscriptionSession()).resolves.toEqual({ configured: true, canImportMachineToken: false });
    stubFetch(() => Response.json({ configured: "yes" }));
    await expect(getSubscriptionSession()).rejects.toThrow("Invalid subscription session metadata");
  });

  it("fetches subscription session status with an auth header when signed in", async () => {
    auth.getAccessToken.mockResolvedValue("tok");
    const mock = stubFetch(() => new Response(JSON.stringify({ configured: true, provider_state: "ok" }), { status: 200 }));
    await expect(getSubscriptionSession()).resolves.toEqual({ configured: true, provider_state: "ok", canImportMachineToken: false });
    expect(mock).toHaveBeenCalledWith("/api/v1/auth/subscription/session", expect.anything());
    const headers = new Headers(mock.mock.calls[0]?.[1]?.headers);
    expect(headers.get("Authorization")).toBe("Bearer tok");
    expect(headers.has("Content-Type")).toBe(false);
  });

  it("normalizes a 401 summary into a truthful signed-out shape", async () => {
    stubFetch(() => new Response("unauthorized", { status: 401 }));
    await expect(getSubscriptionSummary()).resolves.toEqual({
      configured: false,
      status: "signed_out",
      plan_tier: "free",
    });
  });

  it("returns the server summary when authorized", async () => {
    stubFetch(() => new Response(JSON.stringify({ configured: true, status: "active", plan_tier: "pro" }), { status: 200 }));
    await expect(getSubscriptionSummary()).resolves.toMatchObject({ status: "active", plan_tier: "pro" });
  });

  it("surfaces non-401 summary failures to the caller", async () => {
    stubFetch(() => new Response("boom", { status: 500 }));
    await expect(getSubscriptionSummary()).rejects.toMatchObject({ status: 500 });
  });

  it("provisions and deletes the subscription session with correct verbs and body", async () => {
    const mock = stubFetch(() => new Response(null, { status: 204 }));
    await expect(provisionSubscriptionSession("refresh-1")).resolves.toEqual({});
    expect(mock).toHaveBeenLastCalledWith(
      "/api/v1/auth/subscription/session",
      expect.objectContaining({ method: "POST", body: JSON.stringify({ refresh_token: "refresh-1" }) }),
    );
    await expect(deleteSubscriptionSession()).resolves.toEqual({});
    expect(mock).toHaveBeenLastCalledWith(
      "/api/v1/auth/subscription/session",
      expect.objectContaining({ method: "DELETE" }),
    );
  });

  it("provisions, removes, and tests the OpenRouter key", async () => {
    const mock = stubFetch((path) =>
      path === "/api/v1/credentials/test"
        ? new Response(JSON.stringify({ valid: true, source: "live", checked_at: "now" }), { status: 200 })
        : new Response(null, { status: 204 }),
    );
    await provisionOpenRouterKey("sk-abc");
    expect(mock).toHaveBeenLastCalledWith(
      "/api/v1/credentials/provision",
      expect.objectContaining({ method: "POST", body: JSON.stringify({ identity: "vrooli/openrouter", field: "api-key", value: "sk-abc" }) }),
    );
    await removeOpenRouterKey();
    expect(mock).toHaveBeenLastCalledWith(
      "/api/v1/credentials/provision",
      expect.objectContaining({ method: "DELETE", body: JSON.stringify({ identity: "vrooli/openrouter", field: "api-key" }) }),
    );
    await expect(testOpenRouterKey()).resolves.toEqual({ valid: true, source: "live", checked_at: "now" });
  });

  it("keeps Google setup on the console origin and omits authority references from writes", async () => {
    const mock = stubFetch(() => Response.json({}));
    const profile = { id: "work+research", kind: "web" as const, client_id: "fixture", redirect_uri: "https://hub.test/google/oauth/callback" };
    const options = { profile_id: profile.id, request_send_access: false, request_modify_access: false, reauthorize: false };
    await getGoogleClientProfile(profile.id);
    await putGoogleClientProfile({ ...profile, credential_ref: "private-ref", credential_field: "private-field" });
    await startGoogleAuthorization(options);
    await listGoogleAuthorizationCandidates("cursor&1");
    await selectGoogleAuthorizationCandidate("selected");
    expect(mock.mock.calls.map(([path, init]) => [path, init?.method ?? "GET", init?.body])).toEqual([
      ["/api/v1/integrations/google/client-profile?id=work%2Bresearch", "GET", undefined],
      ["/api/v1/integrations/google/client-profile", "PUT", JSON.stringify(profile)],
      ["/api/v1/integrations/google/oauth/start", "POST", JSON.stringify(options)],
      ["/api/v1/integrations/google/oauth/candidates?limit=50&after=cursor%261", "GET", undefined],
      ["/api/v1/integrations/google/oauth/candidate", "POST", JSON.stringify({ candidate_id: "selected" })],
    ]);
  });

  it("keeps malformed or ambiguous connections out of account controls", async () => {
    const row = { id: "c1", provider: "Exa", connection_name: "Research", status: "connected" };
    for (const connections of [null, [null], [row, row], [{ ...row, status: "ready" }], [{ ...row, supported_actions: "delete" }]]) {
      stubFetch(() => Response.json({ connections }));
      await expect(getConnections()).rejects.toThrow("Invalid connection metadata");
    }
  });

  it("requires unambiguous MCP observations and sends only the selected ID", async () => {
    const row = { id: "exa", endpoint: "https://example.org", tools: ["example"], state: "protocol_ok", checked_at: "2026-12-13T00:00:00Z" };
    const validRows = [row];
    for (const response of [
      { schema_version: 1, total: 0, rows: [] },
      { schema_version: 1, total: 2, rows: [row] },
      { schema_version: 1, total: 2, rows: [row, row] },
      { schema_version: 1, total: 1, rows: [{ ...row, checked_at: undefined }] },
      { schema_version: 1, total: 1, rows: [{ ...row, state: "ready" }] },
      { schema_version: 2, total: 1, rows: validRows },
      [row],
    ]) {
      stubFetch(() => Response.json(response));
      await expect(getMCPChecks()).rejects.toThrow("Invalid MCP check snapshot");
    }
    const send = stubFetch(() => Response.json(validRows));
    await expect(checkMCPServer("exa")).resolves.toEqual(validRows);
    expect(send.mock.calls[0]?.[1]).toMatchObject({ method: "POST", redirect: "error", body: JSON.stringify({ id: "exa" }) });
    for (const response of [
      [row, row],
      [{ ...row, state: "ready" }],
      [{ ...row, endpoint: "" }],
      [{ ...row, checked_at: "not-a-time" }],
      [{ ...row, id: "firecrawl" }],
    ]) {
      stubFetch(() => Response.json(response));
      await expect(checkMCPServer("exa")).rejects.toThrow("Invalid MCP check result");
    }
  });

  it("lists managed integration connections", async () => {
    stubFetch(() => new Response(JSON.stringify({ connections: [{ id: "c1", provider: "google", connection_name: "Gmail", status: "connected" }] }), { status: 200 }));
    await expect(getConnections()).resolves.toMatchObject({ connections: [{ id: "c1", status: "connected" }] });
  });

  it("loads member accounts and usage for the explicitly selected account", async () => {
    signIn("account-session-token");
    const mock = stubFetch((path) => path.startsWith("/api/v1/business-account-usage?")
      ? new Response(JSON.stringify({ business_account_id: "acct:one", tier: "pro", usage: { ai_credits: 20 }, reserved: { ai_credits: 10 } }), { status: 200 })
      : new Response(JSON.stringify({ accounts: [{ id: "acct:one", display_name: "Studio", role: "owner", created_at: "now" }] }), { status: 200 }));

    await expect(getBusinessAccounts()).resolves.toMatchObject({ accounts: [{ id: "acct:one", display_name: "Studio" }] });
    await expect(getBusinessAccountUsage("acct:one")).resolves.toMatchObject({ business_account_id: "acct:one", reserved: { ai_credits: 10 } });
    expect(mock).toHaveBeenLastCalledWith("/api/v1/business-account-usage?business_account_id=acct%3Aone", expect.anything());
    const headers = new Headers(mock.mock.calls[1]?.[1]?.headers);
    expect(headers.get("Authorization")).toBe("Bearer account-session-token");
  });
});
