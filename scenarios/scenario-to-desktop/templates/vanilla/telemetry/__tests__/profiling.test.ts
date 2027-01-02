import { expect, it, vi } from "vitest";
import { reportLaunchProfiler, type ProfileArtifact } from "../profiling";

it("reports a rejected profiler start once and still collects partial artifacts", async () => {
    const artifact: ProfileArtifact = {
        kind: "chromium_trace", path: "/fixture/trace.json", checksum: "fixture", sizeBytes: 12, available: true,
    };
    const record = vi.fn(async () => {});
    const profiler = reportLaunchProfiler({
        start: async () => { throw new Error("fixture profiler failure"); },
        stop: async () => [artifact],
    }, "all", record);

    await profiler.start();
    await expect(profiler.stop()).resolves.toEqual([artifact]);
    expect(record.mock.calls).toEqual([
        ["profiling_unavailable", { mode: "all", reason: "Error: fixture profiler failure" }, "warn"],
        ["profiling_completed", { mode: "all", artifacts: [{
            kind: "chromium_trace", path: "/fixture/trace.json", checksum: "fixture", size_bytes: 12, available: true, reason: undefined,
        }] }],
    ]);
});
