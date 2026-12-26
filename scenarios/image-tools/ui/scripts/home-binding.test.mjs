import { once } from "node:events";
import http from "node:http";
import { expect, it, vi } from "vitest";

// A regression that drops listenHost in server.js can pass api-base's own tests.
it("serves the home relay only over loopback and forwards the owner's API calls", async () => {
  const upstream = http.createServer((req, res) => {
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify({ path: req.url }));
  });
  upstream.listen(0, "127.0.0.1");
  await once(upstream, "listening");
  const listen = http.Server.prototype.listen;
  const calls = vi.spyOn(http.Agent.prototype, "addRequest");
  const signals = ["SIGINT", "SIGTERM"];
  const listeners = signals.map((signal) => process.listeners(signal));
  let relay;
  const spy = vi.spyOn(http.Server.prototype, "listen").mockImplementation(function (_port, ...args) {
    expect(args[0], "Home relay must stay on loopback").toBe("127.0.0.1");
    relay = this;
    // Keep the configured address and request an ephemeral port.
    return listen.call(this, 0, ...args);
  });
  try {
    vi.stubEnv("API_PORT", String(upstream.address().port));
    vi.stubEnv("UI_PORT", "20005");
    vi.stubEnv("VROOLI_AUTH_MODE", "");
    await import("../server.js");
    if (!relay.listening) await once(relay, "listening");
    expect(relay.address().address).toBe("127.0.0.1");
    const jobs = "/vrooli.image_tools.v1.jobs.JobsService/";
    for (const path of ["/api/v1/access", jobs + "ListJobs", jobs + "WatchJob"]) {
      const response = await fetch(`http://127.0.0.1:${relay.address().port}${path}`, {
        headers: { "content-type": path.endsWith("/WatchJob") ? "application/connect+json" : "application/json" },
      });
      expect(response.status).toBe(200);
      expect(await response.json()).toEqual({ path });
      if (path.startsWith(jobs)) {
        const call = calls.mock.calls.find(([, opts]) => opts.path === path);
        expect(call).toBeDefined();
        if (path === jobs + "ListJobs") expect(call[1].timeout).toBeGreaterThan(0);
        else expect(call[1].timeout).toBe(0);
      }
    }
  } finally {
    spy.mockRestore();
    calls.mockRestore();
    vi.unstubAllEnvs();
    signals.forEach((signal, index) => {
      for (const listener of process.listeners(signal)) {
        if (!listeners[index].includes(listener)) process.removeListener(signal, listener);
      }
    });
    for (const server of [relay, upstream]) {
      if (server?.listening) {
        server.closeAllConnections();
        await new Promise((resolve) => server.close(resolve));
      }
    }
  }
});
