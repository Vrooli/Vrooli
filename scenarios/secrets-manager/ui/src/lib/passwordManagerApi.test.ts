import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@vrooli/api-base", () => ({
  resolveApiBase: () => "/api",
  buildApiUrl: (path: string, options: { baseUrl: string }) => `${options.baseUrl}${path}`
}));

import {
  approveAccessRequest,
  bindVaultItem,
  commitVaultImport,
  completeEnrollment,
  createAccessRequest,
  createGrant,
  createSource,
  createVaultExport,
  createVaultItem,
  denyAccessRequest,
  getGrantEffectiveAccess,
  generatePassword,
  getAudit,
  getSharedItems,
  getEnrollmentStatus,
  getRecoveryStatus,
  issueAssurance,
  getSourceHealth,
  getVaultStatus,
  listAccessRequests,
  listGrants,
  listSources,
  listVaultItemHistory,
  listVaultItems,
  loginWithAuthenticator,
  lockVault,
  previewVaultImport,
  redeemVaultExport,
  restoreVaultItem,
  revokeGrant,
  revealVaultItem,
  setConfiguredOwnerToken,
  setOwnerToken,
  startPersonalVault,
  trashVaultItem,
  unlockVault,
  updateVaultItem
} from "./passwordManagerApi";

const fetchMock = vi.fn();

function response(body: unknown = {}) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" }
  });
}

describe("password manager API client", () => {
  afterEach(() => {
    fetchMock.mockReset();
    setOwnerToken("");
    Object.defineProperty(window, "__SECRETS_MANAGER_CONFIG__", {
      configurable: true,
      value: undefined
    });
  });

  it("discovers shared items without sending identity or returning restricted entries", async () => {
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });
    setOwnerToken("owner");
    const item = {id:"shared", name:"Calendar", type:"login", who:"every_agent"};
    fetchMock.mockResolvedValueOnce(response({items:[item, {...item, who:"some_agents"}]}));
    expect(await getSharedItems()).toEqual([item]);
    expect(fetchMock).toHaveBeenCalledWith("/api/shared/items", {credentials:"omit", cache:"no-store"});
  });

  it("uses the personal session in memory and keeps skipped entry password-free", async () => {
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });
    fetchMock.mockResolvedValueOnce(response({status:"unlocked",owner_token:"temporary"}))
      .mockResolvedValueOnce(response({status:"unlocked",owner_token:"replacement"}));
    await startPersonalVault({action:"skip"});
    expect(fetchMock.mock.calls[0]?.[0]).toBe("/api/enrollment/start");
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({action:"skip"});
    const input = {action:"create" as const,passphrase:"fixture password"};
    expect(await startPersonalVault(input)).toEqual({status:"unlocked"});
    expect(fetchMock.mock.calls[1]?.[1].headers.get("Authorization")).toBe("Bearer temporary");
    expect(JSON.parse(fetchMock.mock.calls[1]?.[1].body)).toEqual(input);
    expect(JSON.stringify(localStorage)).not.toContain("replacement");
    fetchMock.mockResolvedValueOnce(response({status:"locked"})).mockResolvedValueOnce(response({status:"locked"}));
    await lockVault();
    await getVaultStatus();
    expect(fetchMock.mock.calls[3]?.[1].headers.has("Authorization")).toBe(false);
  });

  it("uses the private origin and discards the session at lock", async () => {
    const marker = document.createElement("meta");
    marker.name = "private-vault";
    document.head.append(marker);
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });
    fetchMock.mockResolvedValueOnce(response({ status: "unlocked", owner_token: "synthetic-session" }))
      .mockResolvedValueOnce(response({ status: "locked" }))
      .mockResolvedValueOnce(response({ status: "locked" }));
    try {
      expect(await unlockVault("personal", "invented-passphrase")).toEqual({ status: "unlocked" });
      await lockVault();
      await getVaultStatus();
      expect(fetchMock.mock.calls[0]?.[0]).toBe(window.location.origin + "/api/v1/vaults/personal/unlock");
      expect(((fetchMock.mock.calls[1]?.[1] as RequestInit).headers as Headers).get("Authorization")).toBe("Bearer synthetic-session");
      expect(((fetchMock.mock.calls[2]?.[1] as RequestInit).headers as Headers).has("Authorization")).toBe(false);
    } finally {
      marker.remove();
    }
  });

  it("covers the vault, policy, source, and recovery operations", async () => {
    fetchMock.mockImplementation((url: string) => {
      if (url.endsWith("/assurance")) return Promise.resolve(response({ assurance_token: "assurance" }));
      if (url.includes("/reveal")) return Promise.resolve(response({ fields: { password: "value" } }));
      return Promise.resolve(response());
    });
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });

    await getVaultStatus("vault/one");
    await getEnrollmentStatus();
    await completeEnrollment("bootstrap");
    await unlockVault("vault/one");
    await lockVault("vault/one");
    await listVaultItems("site", true, "vault/one");
    await createVaultItem({ name: "site", password: "value" }, "vault/one");
    await updateVaultItem("item/one", 3, { name: "renamed" }, "vault/one");
    await trashVaultItem("item/one", "vault/one");
    await restoreVaultItem("item/one", "vault/one");
    await listVaultItemHistory("item/one", "vault/one");
    await getRecoveryStatus();
    await previewVaultImport("bundle", "vault/one");
    await commitVaultImport("bundle", "rename", "vault/one");
    await revealVaultItem("item/one", ["password", "username"], "vault/one");
    await generatePassword(32);
    await createGrant({ item_id: "item/one" });
    await listGrants();
    await getGrantEffectiveAccess("grant/one", "item/one", "use");
    await revokeGrant("grant/one");
    await createAccessRequest({ grant_id: "grant/one" });
    await listAccessRequests();
    await getAudit();
    await approveAccessRequest("request/one", "digest");
    await issueAssurance("access-request:request/one:approve", "digest");
    await denyAccessRequest("request/one", "digest");
    await createVaultExport("native", "vault/one", ["item/one"]);
    await createVaultExport("plaintext", "vault/one", ["item/one"]);
    await redeemVaultExport({
      download_handle: "handle/one",
      download_token: "download-token",
      expires_at: "2026-09-06T00:00:00Z",
      format: "native",
      secret_bearing: false
    });
    await listSources();
    await createSource({ kind: "native", label: "Local" });
    await getSourceHealth("source/one");
    await bindVaultItem("item/one", "source/one", "external/one", "vault/one");

    expect(fetchMock).toHaveBeenCalledTimes(35);
  });

  it("uses configured authentication and reports failed requests", async () => {
    Object.defineProperty(window, "__SECRETS_MANAGER_CONFIG__", {
      configurable: true,
      value: { apiBaseUrl: "https://configured.test/api", ownerToken: "configured-token" }
    });
    fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ message: "denied" }), { status: 403 }));
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });

    await expect(getVaultStatus()).rejects.toMatchObject({ message: "denied", status: 403 });
    const failedRequest = fetchMock.mock.calls[0]?.[1] as RequestInit;
    expect(failedRequest.cache).toBe("no-store");
    expect((failedRequest.headers as Headers).get("Authorization")).toBe("Bearer configured-token");

    setConfiguredOwnerToken("explicit-token");
    fetchMock.mockResolvedValueOnce(response({ status: "unlocked" }));
    await getVaultStatus();
    const explicitRequest = fetchMock.mock.calls[1]?.[1] as RequestInit;
    expect((explicitRequest.headers as Headers).get("Authorization")).toBe("Bearer explicit-token");
  });

  it("uses the same-origin relying-party login endpoint", async () => {
    fetchMock.mockResolvedValueOnce(response({ access_token: "session-token" }));
    Object.defineProperty(globalThis, "fetch", { configurable: true, value: fetchMock, writable: true });

    await expect(loginWithAuthenticator("owner@example.com", "password-for-test")).resolves.toEqual({ access_token: "session-token" });
    expect(fetchMock).toHaveBeenCalledWith("/api/auth/login", expect.objectContaining({ method: "POST" }));
    expect(JSON.parse((fetchMock.mock.calls[0]?.[1] as RequestInit).body as string)).toEqual({ email: "owner@example.com", password: "password-for-test" });
  });
});

it("loads beyond 100 logins and preserves a failed integrity check on a later page",async()=>{
 const batch=Array.from({length:100},(_,id)=>({id}));
 Object.defineProperty(globalThis,"fetch",{configurable:true,value:fetchMock,writable:true});
 fetchMock.mockReset().mockResolvedValueOnce(response({items:batch})).mockResolvedValueOnce(response({items:[{id:100}]})).mockResolvedValueOnce(response({events:[...batch,...batch],integrity:"verified"})).mockResolvedValueOnce(response({events:[{id:200}],integrity:"tampered"}));
 expect((await listVaultItems()).items).toHaveLength(101);
 expect(fetchMock.mock.calls[1]?.[0]).toContain("page=2");
 const audit=await getAudit();
 expect(audit.events).toHaveLength(201);
 expect(audit.integrity).toBe("tampered");
});

it("keeps the private-service owner session in memory and binds proofs to a single operation",async()=>{
 Object.defineProperty(globalThis,"fetch",{configurable:true,value:fetchMock,writable:true});
 fetchMock.mockReset().mockResolvedValueOnce(response({status:"unlocked",owner_token:"only-in-memory"})).mockResolvedValueOnce(response({assurance_token:"one"}));
 expect(await unlockVault("personal","unlock-once")).toEqual({status:"unlocked"});
 await issueAssurance("approve-access-request:id:once","digest","different-proof");
 const req=fetchMock.mock.calls[1]?.[1] as RequestInit;
 expect((req.headers as Headers).get("Authorization")).toBe("Bearer only-in-memory");
 expect(JSON.parse(String(req.body))).toEqual({operation:"approve-access-request:id:once",request_digest:"digest",passphrase:"different-proof"});
 setOwnerToken("");
});
