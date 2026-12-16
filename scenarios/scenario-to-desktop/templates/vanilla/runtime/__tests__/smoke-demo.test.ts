import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, it, vi } from "vitest";
import { applySmokeStartupDelay, createSmokeDemo } from "../smoke-probe";

it("releases the demo on the recorder marker and finalizes once", async () => {
    const directory = await mkdtemp(path.join(tmpdir(), "desktop-demo-"));
    try {
        const releaseFile = path.join(directory, "released");
        const observed: string[] = [];
        const demo = createSmokeDemo({
            enabled: true, holdMs: 30_000, releaseFile,
            recordEnd: async () => { observed.push("recording ended"); },
            collectWaterfall: async () => { observed.push("waterfall collected"); },
            completeTrace: async () => { observed.push("trace complete"); },
            stopProfiler: async () => { observed.push("profiler stopped"); },
            shutdownRuntime: async () => { observed.push("runtime stopped"); },
            exit: () => { observed.push("exit"); },
        });
        const waiting = demo.waitForRelease();
        await writeFile(releaseFile, "");
        await waiting;
        await Promise.all([demo.finalize(), demo.finalize()]);
        expect(demo.ending).toBe(true);
        expect(observed).toEqual([
            "recording ended", "waterfall collected", "trace complete",
            "profiler stopped", "runtime stopped", "exit",
        ]);
    } finally {
        await rm(directory, { recursive: true, force: true });
    }
});

it("caps startup delays and applies them only to smoke runs", async () => {
    vi.useFakeTimers();
    vi.stubEnv("S2D_TEST_DELAY_SERVER_READY", "60000");
    try {
        const record = vi.fn(async () => {});
        await applySmokeStartupDelay(false, "server_ready", record);
        expect(record).not.toHaveBeenCalled();
        const waiting = applySmokeStartupDelay(true, "server_ready", record);
        await vi.advanceTimersByTimeAsync(30_000);
        await waiting;
        expect(record).toHaveBeenCalledWith("launch_fixture_delay", { phase: "server_ready", duration_ms: 30_000 });
    } finally {
        vi.unstubAllEnvs();
        vi.useRealTimers();
    }
});
