import { createServer } from "node:http";
import { once } from "node:events";
import { promises as fs } from "node:fs";
import { expect, it, vi } from "vitest";
import { createFetchRuntimeHttpClient, createNodeRuntimeFileSystem, createRealTimer, createRuntimeControlClient, waitForRuntimeStartup } from "../control-client";

function readinessClock(clock = { now: 0 }) {
    return {
        clock,
        timer: {
            now: () => clock.now,
            sleep: async (ms: number) => { clock.now += ms; },
        },
    };
}

it.each([false, true])("uses the canonical readiness wait with critical_only=%s", async criticalOnly => {
    const wait = vi.fn(async () => ({ ready: true }));
    const { timer } = readinessClock();
    expect(await waitForRuntimeStartup({ waitForReady: wait }, 1000, criticalOnly, timer)).toBe(true);
    expect(wait).toHaveBeenCalledWith(1000, criticalOnly);
});

it("preserves a startup window longer than the server's bounded wait", async () => {
    const clock = { now: 0 };
    const wait = vi.fn(async (remaining: number): Promise<{ ready: boolean }> => {
        if (wait.mock.calls.length === 1) { clock.now += Math.min(120000, remaining); return { ready: false }; }
        return { ready: true };
    });
    const { timer } = readinessClock(clock);
    expect(await waitForRuntimeStartup({ waitForReady: wait }, 180000, true, timer)).toBe(true);
    expect(wait).toHaveBeenCalledTimes(2);
    expect(wait.mock.calls[1]?.[0]).toBeGreaterThan(0);
    expect(wait.mock.calls[1]?.[0]).toBeLessThanOrEqual(60000);
    expect(clock.now).toBeLessThan(180000);
});

it("retries a transient readiness request within the original deadline", async () => {
    const wait = vi.fn(async (): Promise<{ ready: boolean }> => { if (wait.mock.calls.length === 1) throw new Error("transient connection loss"); return { ready: true }; });
    const { timer, clock } = readinessClock();
    expect(await waitForRuntimeStartup({ waitForReady: wait }, 1000, true, timer)).toBe(true);
    expect(wait).toHaveBeenCalledTimes(2);
    expect(clock.now).toBeLessThan(1000);
});

it("stops readiness waits at the configured startup deadline", async () => {
    const clock = { now: 0 };
    const wait = vi.fn(async (remaining: number) => { clock.now += remaining; return { ready: false }; });
    const { timer } = readinessClock(clock);
    expect(await waitForRuntimeStartup({ waitForReady: wait }, 1000, false, timer)).toBe(false);
    expect(wait).toHaveBeenCalledOnce();
    expect(clock.now).toBe(1000);
});

it("cancels a real HTTP readiness response that stalls after its headers", async () => {
    const accepted = vi.fn();
    const server = createServer((request, response) => {
        accepted(request.url);
        response.writeHead(200, { "Content-Type": "application/json" });
        response.flushHeaders();
    });
    const listening = once(server, "listening");
    server.listen(0, "127.0.0.1");
    try {
        await listening;
        const address = server.address();
        if (!address || typeof address === "string") throw new Error("Missing fixture address");
        const client = createRuntimeControlClient(
            createFetchRuntimeHttpClient(),
            createNodeRuntimeFileSystem(fs),
            createRealTimer(),
            { enabled: true, host: "127.0.0.1", port: address.port, tokenPath: "", telemetryUploadUrl: "", logLines: 10 },
        );
        expect(await waitForRuntimeStartup(client, 500, false)).toBe(false);
        expect(accepted).toHaveBeenCalledWith("/readyz/wait?timeout_ms=500");
    } finally {
        const closed = once(server, "close");
        server.close();
        server.closeAllConnections();
        await closed;
    }
});
