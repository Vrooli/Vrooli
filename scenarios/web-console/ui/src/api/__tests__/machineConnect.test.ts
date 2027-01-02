import { afterEach, describe, expect, it, vi } from "vitest";
import { MACHINE_CONNECT_ENDPOINT, MachineConnectError, machineConnect, parseMachineConnectView } from "../machineConnect";

const id = "A".repeat(43);
const pending = {
  status: "pending", scope: "account:connect", reference: id.slice(0, 8), poll_after_seconds: 5,
  approval_url: `https://vrooli.example/auth/hosted#${id}`, expires_at: new Date(Date.now() + 240_000).toISOString(),
};

function reply(status: number, body: unknown) {
  return vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));
}

afterEach(() => { vi.restoreAllMocks(); });

describe("machine connect contract", () => {
  it("sends the connect scope same-origin without a subscription bearer", async () => {
    const fetch = reply(200, pending);
    const view = await machineConnect("workspace-1", "begin");
    expect(view).toMatchObject({ status: "pending", reference: "AAAAAAAA", approvalUrl: pending.approval_url, pollAfterMs: 5000 });
    const [path, init] = fetch.mock.calls[0]!;
    expect(path).toBe(MACHINE_CONNECT_ENDPOINT);
    expect(JSON.parse(String(init?.body))).toEqual({ workspace: "workspace-1", action: "begin", scope: "account:connect" });
    expect(new Headers(init?.headers).has("Authorization")).toBe(false);
    expect(init).toMatchObject({ method: "POST", credentials: "same-origin", redirect: "error" });
  });

  it.each([
    [{ status: "connected", scope: "account:connect", reference: "AAAAAAAA" }, { status: "connected", reference: "AAAAAAAA" }],
    [{ status: "connected", scope: "account:connect" }, { status: "connected" }],
    [{ status: "disconnected", scope: "account:connect" }, { status: "disconnected" }],
    [{ status: "denied", scope: "account:connect" }, { status: "denied" }],
    [{ status: "unavailable", reason: "installation_not_registered" }, { status: "unregistered" }],
  ])("projects %j", (body, want) => {
    expect(parseMachineConnectView(body)).toEqual(want);
  });

  it.each([
    { ...pending, scope: "account:read" },
    { ...pending, approval_url: `https://vrooli.example/auth/login#${id}` },
    { ...pending, approval_url: `http://vrooli.example/auth/hosted#${id}` },
    { ...pending, reference: "BBBBBBBB" },
    { ...pending, expires_at: "2020-01-01T00:00:00Z" },
    { status: "connected", scope: "account:connect", summary: {}, refresh_token: undefined, extra: 1, reference: "../../x" },
  ])("refuses an untrusted view %#", (body) => {
    if (body.status === "connected") expect(parseMachineConnectView(body)).toEqual({ status: "connected" });
    else expect(() => parseMachineConnectView(body)).toThrow(MachineConnectError);
  });

  it.each([[403, "not_owner"], [409, "rejected"], [500, "unavailable"]])("maps HTTP %i to %s", async (status, reason) => {
    reply(status, {});
    await expect(machineConnect("w", "resume")).rejects.toMatchObject({ reason });
  });

  it("reports an unregistered installation instead of failing", async () => {
    reply(503, { status: "unavailable", reason: "installation_not_registered" });
    await expect(machineConnect("w", "resume")).resolves.toEqual({ status: "unregistered" });
  });
});
