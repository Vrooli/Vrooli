import { afterEach, beforeEach, it, expect, vi } from "vitest";
import * as api from "./passwordManagerApi";

const pending = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();
function ok(value: unknown = {}) {
  return Promise.resolve(new Response(JSON.stringify(value)));
}
function last() {
  const args = pending.mock.lastCall;
  if (!args) throw new Error("No request");
  const [url, init] = args;
  return {
    path: new URL(url, window.location.origin).pathname,
    body: init.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : undefined,
    auth: new Headers(init.headers).get("Authorization"),
  };
}
beforeEach(() => {
  pending.mockReset().mockImplementation(() => ok());
  vi.stubGlobal("fetch", pending);
});
afterEach(() => {
  api.setOwnerToken("");
  vi.unstubAllGlobals();
});

it("uses the selected agent ID, never a principal-wide or unescaped path", async () => {
  await api.listAgents();
  expect(last().path).toMatch(/\/agents$/);
  await api.nameAgent("a/b", "Echo");
  expect(last()).toMatchObject({ body: { name: "Echo" } });
  expect(last().path).toMatch(/agents\/a%2Fb\/name$/);
  await api.stopAgent("a/b");
  expect(last().path).toMatch(/agents\/a%2Fb\/stop$/);
  await api.getGrant("g/b");
  expect(last().path).toMatch(/grants\/g%2Fb$/);
  await api.getAccessRequest("r/b");
  expect(last().path).toMatch(/access-requests\/r%2Fb$/);
  await api.waitForAccessRequest("r/b", 15);
  expect(last().body).toEqual({ timeout_seconds: 15 });
  await api.approveAccessRequest("r/b", "digest", "bound", "once", {
    vault_id: "personal",
    login_password: "invented",
  });
  expect(last().body).toEqual({
    duration: "once",
    request_digest: "digest",
    assurance_token: "bound",
    vault_id: "personal",
    login_password: "invented",
  });
});
it("changes access only on an explicit write and can end all sessions while locked", async () => {
  await api.getAuthorizationSettings();
  expect(last().body).toBeUndefined();
  await api.setAuthorizationMode("open");
  expect(last().body).toEqual({ mode: "open" });
  await api.setAuthorizationMode("strict");
  expect(last().body).toEqual({ mode: "strict" });
  await api.setItemWho("i", "only_me");
  expect(last().body).toEqual({ who: "only_me" });
  await api.getAccessSummary();
  expect(last().path).toMatch(/access\/summary$/);
  await api.exitEveryoneOut();
  expect(last().path).toMatch(/access\/exit-all$/);
});
it("checks a version before changing a password or restoring an older one", async () => {
  await api.getCheckup();
  expect(last().path).toMatch(/personal\/checkup$/);
  await api.restoreVersion("i", 3, 7);
  expect(last()).toMatchObject({ body: { revision: 7 } });
  expect(last().path).toMatch(/i\/history\/3\/restore$/);
  await api.rotatePassword("i");
  expect(last().body).toBeUndefined();
  await api.rotatePassword("i", { revision: 7, action: "verify", passphrase: "test", code: "123456" });
  expect(last().body).toMatchObject({ action: "verify", revision: 7, code: "123456" });
  await api.importEnv("TEST=example");
  expect(last().body).toEqual({ source: "TEST=example" });
  await api.importEnv("TEST=example", "proof");
  expect(last().body).toMatchObject({ commit: true, passphrase: "proof" });
  pending.mockImplementationOnce(() => ok({ assurance_token: "bound" }));
  await api.getTotpCode("i", "personal", "proof");
  expect(last().body).toMatchObject({ assurance_token: "bound", request_digest: "totp:i:totp" });
});
it("refreshes an expired login once and discards a refused session", async () => {
  pending.mockImplementationOnce(() => ok({ access_token: "short", refresh_token: "renew" }));
  await api.loginWithAuthenticator("owner@example.test", "example");
  pending
    .mockResolvedValueOnce(new Response("{}", { status: 401 }))
    .mockImplementationOnce(() => ok({ access_token: "fresh", refresh_token: "renewed" }));
  await api.getVaultStatus();
  expect(last().auth).toBe("Bearer fresh");
  pending
    .mockResolvedValueOnce(new Response("{}", { status: 401 }))
    .mockResolvedValueOnce(new Response("{}", { status: 403 }));
  await expect(api.getVaultStatus()).rejects.toThrow();
  await api.getVaultStatus();
  expect(last().auth).toBeNull();
});
it("reduces a job by ordered position and binds rules to one identity and one item", async () => {
  await api.listAgentRules();
  expect(last().path).toMatch(/agent-rules$/);
  await api.changeAgentRule("a/b", "i/j", "always", "proof");
  expect(last().path).toMatch(/agents\/a%2Fb\/rules\/i%2Fj$/);
  expect(last().body).toEqual({ mode: "always", passphrase: "proof" });
  await api.resumeAgent("a/b", "proof");
  expect(last().path).toMatch(/agents\/a%2Fb\/resume$/);
  await api.narrowRequest({ id: "a/b", request_digest: "exact" } as api.AccessRequest, [0, 2]);
  expect(last().path).toMatch(/access-requests\/a%2Fb\/narrow$/);
  expect(last().body).toEqual({ request_digest: "exact", positions: [0, 2] });
});
it("gives control back to the request the owner reviewed", async () => {
  await api.giveBack("a/b", "bound", "proof");
  expect(last().path).toMatch(/a%2Fb\/give-back$/);
  expect(last().body).toEqual({ request_digest: "bound", passphrase: "proof" });
});
