import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { authedFetch, decodeApiError } = vi.hoisted(() => ({ authedFetch: vi.fn(), decodeApiError: vi.fn() }));

vi.mock("./client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("./client")>();
  return { ...actual, authedFetch, decodeApiError };
});

import { fetchBridgeJoinCommands, fetchBridgeReadiness, performBridgeFirewallAction } from "./readiness";

describe("bridge readiness API", () => {
  beforeEach(() => { decodeApiError.mockResolvedValue(new Error("readiness failed")); });
  afterEach(() => { vi.clearAllMocks(); });

  it("reads the non-cacheable readiness projection", async () => {
    authedFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve({ status: "ready" }) });
    await expect(fetchBridgeReadiness()).resolves.toMatchObject({ status: "ready" });
    expect(authedFetch).toHaveBeenCalledWith(expect.stringMatching(/\/readiness$/), { cache: "no-store" });
  });

  it("posts an explicit firewall action and maps failed responses", async () => {
    authedFetch.mockResolvedValueOnce({ ok: false }).mockResolvedValueOnce({ ok: true, json: () => Promise.resolve({ status: "allowed", changed: true }) });
    await expect(fetchBridgeReadiness()).rejects.toThrow("readiness failed");
    await expect(performBridgeFirewallAction("allow", "192.0.2.5", true)).resolves.toMatchObject({ status: "allowed", changed: true });
    expect(authedFetch).toHaveBeenLastCalledWith(expect.stringMatching(/\/readiness\/firewall$/), expect.objectContaining({ method: "POST", body: JSON.stringify({ action: "allow", candidate_ip: "192.0.2.5", confirm: true }) }));
  });

  it("scopes machine-initiated join firewall actions with candidate_origin while preserving the legacy payload", async () => {
    authedFetch.mockResolvedValue({ ok: true, json: () => Promise.resolve({ status: "verified" }) });
    await expect(performBridgeFirewallAction("verify", "192.168.1.50", false, "machine")).resolves.toMatchObject({ status: "verified" });
    expect(authedFetch).toHaveBeenLastCalledWith(expect.stringMatching(/\/readiness\/firewall$/), expect.objectContaining({
      method: "POST",
      body: JSON.stringify({ action: "verify", candidate_ip: "192.168.1.50", confirm: false, candidate_origin: "machine" }),
    }));
    await performBridgeFirewallAction("verify", "192.168.1.50");
    expect(authedFetch).toHaveBeenLastCalledWith(expect.stringMatching(/\/readiness\/firewall$/), expect.objectContaining({
      body: JSON.stringify({ action: "verify", candidate_ip: "192.168.1.50", confirm: false }),
    }));
  });

  it("rejects a failed firewall action response", async () => {
    authedFetch.mockResolvedValue({ ok: false });
    await expect(performBridgeFirewallAction("inspect", "192.0.2.10")).rejects.toThrow("readiness failed");
  });

  it("requests canonical join commands from the control plane", async () => {
    authedFetch.mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ version: "v1", profile: "minimal", commands: { unix: "unix-cmd", windows: "windows-cmd" } }),
    });
    await expect(
      fetchBridgeJoinCommands({ os: "windows", name: "win box", profile: "minimal", endpoint: "http://cp:18767", installBase: undefined, pairingCode: "AB12" }),
    ).resolves.toMatchObject({ profile: "minimal", commands: { unix: "unix-cmd", windows: "windows-cmd" } });
    expect(authedFetch).toHaveBeenLastCalledWith(
      expect.stringMatching(/\/readiness\/join-command$/),
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({
          os: "windows",
          name: "win box",
          profile: "minimal",
          endpoint: "http://cp:18767",
          install_base: "",
          pairing_code: "AB12",
        }),
      }),
    );
  });

  it("rejects a failed join-command response", async () => {
    authedFetch.mockResolvedValue({ ok: false });
    await expect(fetchBridgeJoinCommands({})).rejects.toThrow("readiness failed");
  });
});
