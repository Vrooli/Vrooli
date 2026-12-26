import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { expect, it, vi } from "vitest";

const { startScenarioServer } = vi.hoisted(() => ({ startScenarioServer: vi.fn() }));
vi.mock("@vrooli/api-base/server", () => ({ startScenarioServer, proxyToApi: vi.fn() }));

it("uses one local proof for conversation creation and browser approval without trusting renderer headers", async () => {
  const config = mkdtempSync(join(tmpdir(), "wc-proxy-"));
  const key = "x-web-console-local-workspace";
  const sessions = "/vrooli.web_console.v1.sessions.SessionsService/";
  try {
    vi.stubEnv("UI_PORT", "4100");
    vi.stubEnv("API_PORT", "4101");
    vi.stubEnv("XDG_CONFIG_HOME", config);
    const root = join(config, "vrooli", "web-console");
    mkdirSync(root, { recursive: true });
    writeFileSync(join(root, "proxy-4100.key"), "fixture-proof");
    await import("../../server.js");
    const { proxyHeaders } = startScenarioServer.mock.calls[0][0];
    const prove = (originalUrl, remoteAddress = "127.0.0.1", host = "localhost:4100") => {
      const request = {
        url: "/", originalUrl, method: "POST", socket: { remoteAddress },
        headers: { host, "sec-fetch-site": "same-origin", [key]: "forged" },
      };
      const headers = proxyHeaders(request);
      expect(request.headers).not.toHaveProperty(key);
      return headers[key];
    };
    for (const path of [sessions + "Create", sessions + "List", "/api/v1/browser/hosts/access"]) {
      expect(prove(path)).toBe("fixture-proof");
      expect(prove(path, "192.0.2.5")).toBeUndefined();
      expect(prove(path, "127.0.0.1", "localhost:4101")).toBeUndefined();
    }
    for (const method of ["Delete", "CreateOther", "ListArchived", "SetNativeGoal"]) {
      expect(prove(sessions + method)).toBeUndefined();
    }
  } finally {
    vi.unstubAllEnvs();
    rmSync(config, { recursive: true, force: true });
  }
});
