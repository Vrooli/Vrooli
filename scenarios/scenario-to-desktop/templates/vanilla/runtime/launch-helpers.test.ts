import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, it, vi } from "vitest";
import { createExitTracker, ensureRuntimeStarting, observeRuntimeProcess } from "./exit-tracker";
import { bundledRuntimeBinary, createDesktopScenarioServer, launchScenarioServer, pathExists, runVrooliCommand, stageRuntimeManifest, waitForFile, waitForRuntimeIpcPort } from "./launch-helpers";

it("forks a Node server with IPC and reports stderr from a failed smoke launch", async () => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-server-"));
    try {
        const entry = path.join(root, "server.cjs");
        await writeFile(entry, `
            process.stderr.write([typeof process.send, process.env.PORT, process.env.DESKTOP_MODE, process.env.API_ENDPOINT].join(" "));
            process.exitCode = 7;
        `);
        const reportError = vi.fn();
        const reportSmokeError = vi.fn();
        const child = launchScenarioServer("node", entry, 4567, "http://localhost:8765", reportError, reportSmokeError);
        expect(await once(child, "close")).toEqual([7, null]);
        expect(reportError).not.toHaveBeenCalled();
        expect(reportSmokeError.mock.calls).toEqual([["Server crashed (exit 7): function 4567 true http://localhost:8765"]]);
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

it.skipIf(process.platform === "win32")("owns and stops its non-bundled server", async () => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-owned-server-"));
    const ready = path.join(root, "ready");
    const stopped = path.join(root, "stopped");
    const launch = { emit: vi.fn(async () => {}) };
    const server = createDesktopScenarioServer({
        type: "node", appPath: () => root, serverPath: "server.cjs", port: 4567,
        apiEndpoint: "http://localhost:8765", launch,
        record: async () => {}, reportError: vi.fn(),
    });
    try {
        await writeFile(path.join(root, "server.cjs"), `
            const { writeFileSync } = require("node:fs");
            process.once("SIGTERM", () => {
                writeFileSync(${JSON.stringify(stopped)}, "stopped");
                process.exit(0);
            });
            setInterval(() => {}, 1000);
            writeFileSync(${JSON.stringify(ready)}, "ready");
        `);
        await server.start();
        await waitForFile(ready, 3000);
        server.stop();
        server.stop();
        await waitForFile(stopped, 3000);
        expect(launch.emit).toHaveBeenCalledWith("runtime_spawned", "scenario-service", "scenario_service", { mode: "node" });
    } finally {
        server.stop();
        await rm(root, { recursive: true, force: true });
    }
});

it.each([
    ["linux", "x64", "linux-x64", "runtime"],
    ["darwin", "arm64", "mac-arm64", "runtime"],
    ["win32", "x64", "win-x64", "runtime.exe"],
])("selects the packaged runtime path for %s/%s", (platform, arch, directory, executable) => {
    expect(bundledRuntimeBinary("bundle", { platform, arch })).toBe(path.join("bundle", "runtime", directory, executable));
});

it.each([[20319, 20319], [undefined, 0]])("stages IPC port %s without reusing an earlier publication", async (declared, expected) => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-stage-"));
    try {
        const source = path.join(root, "bundle.json");
        const appData = path.join(root, "app");
        const portFile = path.join(appData, "runtime", "ipc_port");
        const bundled = JSON.stringify({ ipc: { port: declared, host: "127.0.0.1" }, services: [] });
        await mkdir(path.dirname(portFile), { recursive: true });
        await writeFile(source, bundled);
        await writeFile(portFile, "21999");
        const progress: string[] = [];
        const staged = await stageRuntimeManifest(source, appData, {
            reading: () => { progress.push("reading"); },
            allocating: () => { progress.push("allocating"); },
        });
        expect(progress).toEqual(["reading", "allocating"]);
        expect(staged.portPath).toBe(portFile);
        expect(await pathExists(portFile)).toBe(false);
        expect(await readFile(source, "utf8")).toBe(bundled);
        expect(JSON.parse(await readFile(staged.stagedManifestPath, "utf8"))).toEqual({
            ipc: { port: expected, host: "127.0.0.1" },
            services: [],
        });
        await writeFile(portFile, "22000");
        await expect(waitForRuntimeIpcPort(staged.portPath, 1000)).resolves.toBe(22000);
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

it("uses the published control port and reports missing files through the caller", async () => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-launch-"));
    try {
        const portFile = path.join(root, "ipc_port");
        const onTimeout = vi.fn();
        expect(await pathExists(portFile)).toBe(false);
        await expect(waitForFile(portFile, 0, onTimeout)).rejects.toThrow("file not found within timeout");
        expect(onTimeout).toHaveBeenCalledWith(`Timed out waiting for file: ${portFile}`);
        await writeFile(portFile, "54321\n");
        await expect(waitForFile(portFile)).resolves.toBeUndefined();
        await expect(waitForRuntimeIpcPort(portFile, 1000)).resolves.toBe(54321);
        await writeFile(portFile, "65536");
        await expect(waitForRuntimeIpcPort(portFile, 25, onTimeout)).rejects.toThrow('last value: "65536"');
        expect(onTimeout).toHaveBeenCalledWith(`Timed out waiting for runtime IPC port at ${portFile}`);
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

it("stops waiting for startup publications when the runtime exits", async () => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-startup-exit-"));
    try {
        const tracker = createExitTracker();
        const child = spawn(process.execPath, ["-e", "process.exit(7)"]);
        observeRuntimeProcess(child, tracker, { onSpawn: vi.fn(), onExit: vi.fn(), onError: vi.fn() });
        const onTimeout = vi.fn();
        const ensureRunning = () => ensureRuntimeStarting(tracker);
        const outcomes = await Promise.allSettled([
            waitForFile(path.join(root, "token"), 15_000, onTimeout, ensureRunning),
            waitForRuntimeIpcPort(path.join(root, "port"), 15_000, onTimeout, ensureRunning),
        ]);
        for (const outcome of outcomes) {
            expect(outcome).toMatchObject({
                status: "rejected",
                reason: { message: "Bundled runtime stopped during startup (exit 7)." },
            });
        }
        expect(onTimeout).not.toHaveBeenCalled();
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

it("returns the local command exit status and output", async () => {
    const result = await runVrooliCommand(process.execPath, ["--version"], { timeoutMs: 5000 });
    expect(result).toMatchObject({ success: true, code: 0 });
    expect(result.stdout.trim()).toBe(process.version);
});

it("invalidates stale UI cache only for a replacement and preserves the last manifest on failure", async () => {
    const root = await mkdtemp(path.join(tmpdir(), "desktop-replace-"));
    try {
        const source = path.join(root, "bundle.json");
        const appData = path.join(root, "app");
        const replacing = vi.fn(async () => {});
        const hooks = { reading: vi.fn(), allocating: vi.fn(), replacing };
        await writeFile(source, JSON.stringify({ ipc: { port: 0 }, app: { version: "1" } }));
        const { stagedManifestPath } = await stageRuntimeManifest(source, appData, hooks);
        await stageRuntimeManifest(source, appData, hooks);
        expect(replacing).not.toHaveBeenCalled();
        const original = await readFile(stagedManifestPath);
        await writeFile(source, JSON.stringify({ ipc: { port: 0 }, app: { version: "2" } }));
        replacing.mockRejectedValueOnce(new Error("cache unavailable"));
        await expect(stageRuntimeManifest(source, appData, hooks)).rejects.toThrow("cache unavailable");
        expect(await readFile(stagedManifestPath)).toEqual(original);
        await stageRuntimeManifest(source, appData, hooks);
        expect(replacing).toHaveBeenCalledTimes(2);
        expect(JSON.parse(await readFile(stagedManifestPath, "utf8")).app.version).toBe("2");
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});
