import { afterEach, describe, expect, it, vi } from "vitest";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createPackagedLaunchRecorder } from "../packaged-launch";

afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
});

describe("packaged launch recorder", () => {
    it("counts wrapper time without substituting visibility for splash paint", async () => {
        const outer = Date.now() - 3000;
        vi.stubEnv("S2D_PROCESS_STARTED_AT", new Date(outer).toISOString());
        vi.stubEnv("S2D_PROCESS_MONOTONIC_NS", (process.hrtime.bigint() - 3_000_000_000n).toString());
        const recorder = createPackagedLaunchRecorder({ runKind: "demo", electronCreatedAt: outer + 2600 });
        await recorder.emit("demo_spawn", "launcher", "shell_main");
        await recorder.emit("splash_shown", "splash", "shell_main");
        expect(recorder.snapshot().marks.some(m => m.name === "splash_first_paint")).toBe(false);
        await recorder.emit("splash_first_paint", "splash", "shell_main", { observed_at: new Date(outer + 2850).toISOString() });
        const sample = await recorder.complete();
        expect(sample.captured_at).toBe(new Date(outer).toISOString());
        expect(sample.marks.find(m => m.name === "process_spawn")?.availability.state).toBe("available");
        expect(sample.marks.find(m => m.name === "electron_process_start")?.elapsed_ns).toBe(2_600_000_000);
        expect(sample.marks.find(m => m.name === "splash_first_paint")?.elapsed_ns).toBe(2_850_000_000);
        expect(sample.marks.find(m => m.name === "first_window")?.elapsed_ns).toBeGreaterThanOrEqual(3_000_000_000);
    });

    it("rejects inconsistent clocks, disabled splash, and out-of-launch reports", async () => {
        vi.stubEnv("S2D_PROCESS_STARTED_AT", new Date(Date.now() - 9000).toISOString());
        vi.stubEnv("S2D_PROCESS_MONOTONIC_NS", process.hrtime.bigint().toString());
        const recorder = createPackagedLaunchRecorder({ runKind: "demo" });
        await recorder.emit("demo_spawn", "launcher", "shell_main");
        await recorder.emit("splash_first_paint", "splash", "shell_main", { availability: "unavailable" });
        await recorder.emit("runtime_ready", "runtime", "backend", { available: "false" }, "error");
        await recorder.emit("first_contentful_paint", "main", "renderer", { observed_at: "2001-01-01T00:00:00Z" });
        await recorder.emit("app_interactive", "main", "renderer", { observed_at: new Date(Date.now() + 90_000).toISOString() });
        await recorder.emit("main_window_shown", "main", "renderer");
        const sample = await recorder.complete();
        for (const name of ["process_spawn", "splash_first_paint", "runtime_ready", "backend_ready", "first_contentful_paint", "app_interactive"]) {
            expect(sample.marks.find(m => m.name === name)?.availability.state, name).toBe("unavailable");
        }
        expect(sample.marks.find(m => m.name === "main_window_shown")?.availability.state).toBe("available");
        expect(sample.app_interactive_source).toBe("");
    });

    it("does not mix wall-clock observations after a clock adjustment with monotonic phases", async () => {
        const outer = Date.now() - 900;
        vi.stubEnv("S2D_PROCESS_STARTED_AT", new Date(outer).toISOString());
        const recorder = createPackagedLaunchRecorder({ runKind: "demo" });
        vi.spyOn(Date, "now").mockReturnValue(outer + 5000);
        await recorder.emit("splash_first_paint", "splash", "shell_main", { observed_at: new Date(outer + 550).toISOString() });
        await recorder.emit("app_ready", "main", "renderer");
        const sample = await recorder.complete();
        expect(sample.marks.find(m => m.name === "splash_first_paint")?.availability.state).toBe("unavailable");
        expect(sample.marks.find(m => m.name === "app_ready")?.availability.state).toBe("available");
    });

    it("maps observed shell events and declares unobserved marks unavailable", async () => {
        const recorder = createPackagedLaunchRecorder({ runId: "run-1", runKind: "demo", condition: "cold" });
        await recorder.emit("demo_spawn", "launcher", "shell_main");
        await recorder.emit("electron_ready", "shell", "shell_main");
        await recorder.emit("runtime_ready", "backend", "backend");
        await recorder.emit("app_interactive", "renderer", "webview_renderer");
        const sample = await recorder.complete();
        expect(sample.schema_version).toBe("packaged-launch.v1");
        expect(sample.condition).toBe("cold");
        expect(sample.marks.find((mark) => mark.name === "process_spawn")?.availability.state).toBe("unavailable");
        expect(sample.marks.find((mark) => mark.name === "backend_ready")?.availability.state).toBe("available");
        expect(sample.marks.find((mark) => mark.name === "first_contentful_paint")?.availability.state).toBe("unavailable");
        expect(sample.marks.find((mark) => mark.name === "main_window_shown")?.availability.state).toBe("unavailable");
        expect(sample.marks.find((mark) => mark.name === "app_ready")?.availability.state).toBe("unavailable");
        expect(sample.metrics.find((metric) => metric.name === "tree_pss_mb")?.availability.state).toBe("unavailable");
    });

    it("keeps the first visible window and exposes runtime waterfall marks", async () => {
        const recorder = createPackagedLaunchRecorder({ runId: "run-window", runKind: "demo" });
        await recorder.emit("splash_shown", "splash", "shell_main", { elapsed_ns: "100000000" });
        await recorder.emit("main_window_shown", "window", "shell_main", { elapsed_ns: "600000000" });
        await recorder.emit("app_ready", "window", "shell_main", { elapsed_ns: "650000000" });
        await recorder.emit("runtime_token_available", "runtime", "backend", { elapsed_ns: "700000000" });
        await recorder.emit("runtime_ipc_port_published", "runtime", "backend", { elapsed_ns: "800000000" });
        await recorder.emit("runtime_health_ready", "runtime", "backend", { elapsed_ns: "900000000" });
        await recorder.emit("runtime_ready", "runtime", "backend", { elapsed_ns: "1000000000" });
        await recorder.emit("runtime_service_event", "api", "backend", { mark_name: "service_spawned:api", observed_at: new Date().toISOString() });
        await recorder.emit("runtime_service_event", "api", "backend", { mark_name: "service_health_success:api:attempt-2", observed_at: new Date().toISOString() });
        const sample = await recorder.complete();
        expect(sample.marks.find((mark) => mark.name === "first_window")?.elapsed_ns).toBe(100000000);
        expect(sample.marks.find((mark) => mark.name === "main_window_shown")?.elapsed_ns).toBe(600000000);
        expect(sample.marks.find((mark) => mark.name === "app_ready")?.elapsed_ns).toBe(650000000);
        expect(sample.marks.find((mark) => mark.name === "runtime_token_available")?.availability.state).toBe("available");
        expect(sample.marks.find((mark) => mark.name === "runtime_ipc_port_published")?.availability.state).toBe("available");
        expect(sample.marks.find((mark) => mark.name === "runtime_health_ready")?.availability.state).toBe("available");
        expect(sample.marks.find((mark) => mark.name === "backend_ready")?.elapsed_ns).toBe(1000000000);
        expect(sample.marks.find((mark) => mark.name === "service_spawned:api")?.availability.state).toBe("available");
        expect(sample.marks.find((mark) => mark.name === "service_health_success:api:attempt-2")?.availability.state).toBe("available");
    });

    it("rejects credential-shaped event details", async () => {
        const recorder = createPackagedLaunchRecorder({ runKind: "demo" });
        await expect(recorder.emit("demo_spawn", "shell", "shell_main", { token: "redacted" })).rejects.toThrow("credential-shaped");
    });

    it("persists packaged-launch.v1 snapshots atomically", async () => {
        const directory = await mkdtemp(join(tmpdir(), "scenario-to-desktop-packaged-launch-"));
        const tracePath = join(directory, "sample.json");
        try {
            const recorder = createPackagedLaunchRecorder({ runKind: "demo", tracePath });
            await recorder.emit("demo_spawn", "shell", "shell_main");
            const persisted = JSON.parse(await readFile(tracePath, "utf8")) as { schema_version: string; marks: unknown[] };
            expect(persisted.schema_version).toBe("packaged-launch.v1");
            expect(persisted.marks).toHaveLength(1);
            const [, , , final] = await Promise.all([
                recorder.emit("splash_shown", "splash", "shell_main"),
                recorder.emit("main_window_shown", "main", "shell_main"),
                recorder.emit("app_ready", "main", "shell_main"),
                recorder.complete(),
            ]);
            expect(JSON.parse(await readFile(tracePath, "utf8"))).toEqual(final);
            expect(final.metrics).toHaveLength(7);
        } finally { await rm(directory, { recursive: true, force: true }); }
    });
});
