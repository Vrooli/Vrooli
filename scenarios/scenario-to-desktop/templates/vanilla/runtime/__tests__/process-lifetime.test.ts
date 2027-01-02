import { tmpdir } from "node:os";
import { join } from "node:path";
import { completeBundledRuntimeStartup } from "../bundled-startup";
import type { IRuntimeControlClient } from "../types";
import fs from "node:fs";
import vm from "node:vm";
import ts from "typescript";
import { describe, expect, it, vi } from "vitest";
import { bundledRuntimeSpawnOptions, signalBundledRuntimeGroup } from "../process-lifetime";

describe("bundled runtime process lifetime", () => {
    it("accepts a link delivered by the OS without taking over its registered handler", () => {
        const source = fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8");
        // Registration belongs to the owning package. Even a smoke launch
        // used to replace both the shared and scenario handlers on Windows.
        expect(source.match(/\b(?:setAsDefaultProtocolClient|removeAsDefaultProtocolClient)\s*\(/g)).toBeNull();
        const activateProtocol = vi.fn();
        const receive = vm.runInNewContext(mainCallback("app.on", "open-url"), { activateProtocol });
        const event = { preventDefault: vi.fn() };
        receive(event, "example-app://report/1");
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(activateProtocol).toHaveBeenCalledWith("example-app://report/1");
    });

    it("gives POSIX bundled runtime a dedicated process group", () => {
        expect(bundledRuntimeSpawnOptions("linux")).toEqual({ detached: true });
        expect(bundledRuntimeSpawnOptions("darwin")).toEqual({ detached: true });
    });

    it("keeps the Windows supervisor attached without opening a console over the app", () => {
        expect(bundledRuntimeSpawnOptions("win32")).toEqual({ detached: false, windowsHide: true });
    });

    it("signals the owned process group rather than a host launch scope", () => {
        const signalProcess = vi.fn();
        const child = { pid: 4321, kill: vi.fn() };
        signalBundledRuntimeGroup(child, "SIGTERM", "linux", signalProcess as typeof process.kill);
        expect(signalProcess).toHaveBeenCalledWith(-4321, "SIGTERM");
        expect(child.kill).not.toHaveBeenCalled();
    });

    it("terminates the Windows supervisor process tree instead of only the parent", () => {
        const child = { pid: 4321, kill: vi.fn() };
        const killWindowsTree = vi.fn(() => true);
        signalBundledRuntimeGroup(child, "SIGTERM", "win32", vi.fn() as typeof process.kill, killWindowsTree);
        expect(killWindowsTree).toHaveBeenCalledWith(4321);
        expect(child.kill).not.toHaveBeenCalled();
    });

    it("falls back to the direct Windows child if tree termination fails", () => {
        const child = { pid: 4321, kill: vi.fn() };
        const killWindowsTree = vi.fn(() => false);
        signalBundledRuntimeGroup(child, "SIGKILL", "win32", vi.fn() as typeof process.kill, killWindowsTree);
        expect(killWindowsTree).toHaveBeenCalledWith(4321);
        expect(child.kill).toHaveBeenCalledWith("SIGKILL");
    });

    it("falls back to the direct child if the owned process group is already gone", () => {
        const signalProcess = vi.fn(() => {
            throw new Error("process group no longer exists");
        });
        const child = { pid: 4321, kill: vi.fn() };

        signalBundledRuntimeGroup(child, "SIGKILL", "linux", signalProcess as typeof process.kill);

        expect(signalProcess).toHaveBeenCalledWith(-4321, "SIGKILL");
        expect(child.kill).toHaveBeenCalledWith("SIGKILL");
    });
});

// Execute the actual registered main-process callback without booting Electron.
// This checks event/cleanup ordering, including a second quit while cleanup waits.
it("keeps normal application quit pending until runtime cleanup finishes", async () => {
    const script = mainCallback("app.on", "before-quit");
    let finish!: () => void;
    const cleanup = new Promise<void>(resolve => { finish = resolve; });
    const quit = vi.fn();
    const context: Record<string, unknown> & { runtimeProcess: object | null } = {
        isSmokeTest: false, isSmokeTestDemo: false, demoRecordingEnded: false, presentationController: null,
        singleInstanceRefused: false, runtimeProcess: {}, runtimeQuitPending: false, serverProcess: null,
        app: { quit }, packagedLaunch: { complete: vi.fn() },
        shutdownRuntime: vi.fn(() => { context.runtimeProcess = null; return cleanup; }),
        shutdownLocalVrooli: vi.fn(), telemetryRecorder: { recordSessionOutcome: vi.fn() }, recordTelemetry: vi.fn(),
        ipcRegistration: null, authManager: null, desktopUpdater: { beforeQuit: () => false },
        runLoopbackAuthorization: { cancel: vi.fn() },
    };
    const beforeQuit = vm.runInNewContext(script, context) as (event: { preventDefault(): void }) => void;
    const first = { preventDefault: vi.fn() };
    beforeQuit(first);
    expect(first.preventDefault).toHaveBeenCalledOnce();
    expect(quit).not.toHaveBeenCalled();
    const second = { preventDefault: vi.fn() };
    beforeQuit(second);
    expect(second.preventDefault).toHaveBeenCalledOnce();
    expect(context.shutdownRuntime).toHaveBeenCalledOnce();
    finish();
    await cleanup;
    await Promise.resolve();
    expect(quit).toHaveBeenCalledOnce();
    const completed = { preventDefault: vi.fn() };
    beforeQuit(completed);
    expect(completed.preventDefault).not.toHaveBeenCalled();
});

function mainCallback(owner: string, event: string): string {
    const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
    let callback: ts.Expression | undefined;
    const visit = (node: ts.Node): void => {
        if (ts.isCallExpression(node) && node.expression.getText(source) === owner) {
            const [name, listener] = node.arguments;
            if (name && ts.isStringLiteral(name) && name.text === event) callback = listener;
        }
        ts.forEachChild(node, visit);
    };
    visit(source);
    if (!callback) throw new Error(`Missing ${owner} ${event} callback`);
    return ts.transpileModule(`(${callback.getText(source)})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
}

it.each([
    ["linux", true, false, true],
    ["linux", true, true, false],
    ["win32", false, true, true],
    ["darwin", false, false, false],
] as const)("handles last window close on %s with configured=%s and actual tray=%s", (platform, configured, tray, quit) => {
    const app = { quit: vi.fn() };
    const close = vm.runInNewContext(mainCallback("app.on", "window-all-closed"), {
        app, process: { platform }, APP_CONFIG: { ENABLE_SYSTEM_TRAY: configured }, systemTrayAvailable: tray,
    }) as () => void;
    close();
    expect(app.quit).toHaveBeenCalledTimes(quit ? 1 : 0);
});

it("routes a dock activation through the same window owner as the tray", () => {
    const activateMainWindow = vi.fn();
    const activate = vm.runInNewContext(mainCallback("app.on", "activate"), { activateMainWindow }) as () => void;
    activate();
    expect(activateMainWindow).toHaveBeenCalledOnce();
});

it.each([true, false])("loads a complete replacement window with bundled=%s and no startup trace", async (bundled) => {
    const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
    const loader = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "loadAndShowMainWindow");
    if (!loader) throw new Error("Missing renderer loader");
    const script = ts.transpileModule('(' + loader.getText(source) + ')', { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
    const events: string[] = [];
    const window = {
        loadURL: async (url: string) => { events.push("URL " + url); },
        loadFile: async (file: string) => { events.push("file " + file); },
        isDestroyed: () => false, show: () => events.push("show"),
        maximize: () => events.push("maximize"), focus: () => events.push("focus"),
    };
    const load = vm.runInNewContext(script, {
        APP_CONFIG: { SERVER_TYPE: "static", SERVER_PATH: "index.html" },
        telemetryRecorder: { session: { readyAt: "ready" } }, isBundledMode: bundled, ownedRendererURL: "http://127.0.0.1:43210/",
        app: { getAppPath: () => "/app" }, path: { resolve: (a: string, b: string) => a + "/" + b },
        process: { platform: "linux" }, windowStateManager: { wasMaximized: () => true }, delay: async () => {},
    }) as (target: typeof window) => Promise<void>;
    await load(window);
    expect(events).toEqual([bundled ? "URL http://127.0.0.1:43210/" : "file /app/index.html", "show", "maximize", "focus"]);
});

it("propagates a first-window timeout without blocking on navigation stop", async () => {
    const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
    const loader = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "loadAndShowMainWindow");
    if (!loader) throw new Error("Missing renderer loader");
    const script = ts.transpileModule('(' + loader.getText(source) + ')', { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
    const failure = new Error("renderer timeout");
    const stop = vi.fn();
    const window = {
        loadURL: vi.fn(() => new Promise<void>(() => {})),
        webContents: { stop }, isDestroyed: () => false,
    };
    const load = vm.runInNewContext(script, {
        APP_CONFIG: { SERVER_TYPE: "static", SERVER_PATH: "index.html" },
        telemetryRecorder: { session: { readyAt: null } }, isBundledMode: true, ownedRendererURL: "http://127.0.0.1:43210/",
        serverCheckTimeoutMs: 30000, graphicsStoppedDuringStartup: true,
        app: { commandLine: { hasSwitch: () => false } },
        startupCheckpoint: vi.fn(),
        rendererDeadlineDetails: {
            "deadline-armed": "armed", "deadline-fired": "fired", "deadline-cleared": "cleared",
            "loader-invoked": "invoked", "loader-returned": "returned", "loader-settled": "settled",
        },
        waitForRenderer: vi.fn(async () => { throw failure; }),
        packagedLaunch: { emit: vi.fn() },
    }) as (target: typeof window) => Promise<void>;
    await expect(load(window)).rejects.toBe(failure);
    expect(window.loadURL).not.toHaveBeenCalled();
    expect(stop).not.toHaveBeenCalled();
});

it("finishes runtime shutdown before exiting on SIGTERM", async () => {
    let finish!: () => void;
    const cleanup = new Promise<void>(resolve => { finish = resolve; });
    const exit = vi.fn();
    const shutdownRuntime = vi.fn(() => cleanup);
    const handler = vm.runInNewContext(mainCallback("process.on", "SIGTERM"), {
        console: { log: vi.fn(), error: vi.fn() },
        process: { exit }, recordTelemetry: vi.fn(async () => {}), shutdownRuntime,
        smokeTestUploadURL: "", telemetryRecorder: null, telemetryUploader: null,
    }) as () => Promise<void>;
    const pending = handler();
    await new Promise<void>(resolve => setImmediate(resolve));
    expect(shutdownRuntime).toHaveBeenCalledOnce();
    expect(exit).not.toHaveBeenCalled();
    finish();
    await pending;
    expect(exit).toHaveBeenCalledWith(1);
});

it.each([false, true])("reports a terminal exit through the same runtime startup boundary, critical_only=%s", async criticalOnly => {
    const appData = fs.mkdtempSync(join(tmpdir(), "desktop-start-"));
    try {
        const tokenPath = join(appData, "token");
        const portPath = join(appData, "port");
        fs.writeFileSync(tokenPath, "fixture");
        fs.writeFileSync(portPath, "47710");
        const client = {
            waitForHealth: vi.fn(async () => undefined),
            waitForReady: vi.fn(async () => ({ ready: false, startup_failure: 85 })),
            request: vi.fn(),
        };
        const emit = vi.fn(async () => {});
        await expect(completeBundledRuntimeStartup({
            tokenPath, portPath, timeout: 180000, criticalOnly,
            endpoints: { appData, uiPortName: "http", uiService: "ui", targetPath: "" },
            launch: { emit }, progress: vi.fn(), ensureRunning: vi.fn(),
            connect: async () => client as unknown as IRuntimeControlClient,
            prepare: async () => {},
        })).rejects.toMatchObject({ reason: "space" });
        expect(client.waitForReady).toHaveBeenCalledOnce();
        expect(client.waitForReady).toHaveBeenCalledWith(120000, criticalOnly);
        expect(client.request).not.toHaveBeenCalled();
        expect(emit).toHaveBeenLastCalledWith("runtime_ready", "bundled-runtime", "bundled_runtime",
            { available: "false", reason: "space" }, "error");
    } finally {
        fs.rmSync(appData, { recursive: true, force: true });
    }
});

it.each(["2026-10-22T18:00:10.000Z", null])("records only the current application session's runtime waterfall (%s)", async startedAt => {
 const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
 const declaration = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "recordPackagedRuntimeWaterfallMarks")!;
 const script = ts.transpileModule(`(${declaration.getText(source)})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
 const emit = vi.fn(async (_event: string, _service: string, _role: string, _details: { mark_name: string }) => {});
 const oldProbe = { ts: "2026-10-22T18:00:01.000Z", event: "service_health_probe", service_id: "api", details: { success: true, attempt: 2 } };
 const current = { ts: "2026-10-22T18:00:11.000Z", event: "service_start", service_id: "api" };
 const currentProbe = { ...current, event: "service_health_probe", details: { success: true, attempt: 1 } };
 const contents = [oldProbe, current, currentProbe, { ...currentProbe, ts: "invalid" }].map(value => JSON.stringify(value)).concat("malformed JSON").join("\n");
 const record = vm.runInNewContext(script, {
  isSmokeTestDemo: true, telemetryRecorder: { session: { startedAt } },
  runtimeControlClient: { request: vi.fn(async () => ({ path: "owned-runtime.jsonl" })) },
  fs: { promises: { readFile: vi.fn(async () => contents) } },
  packagedLaunch: { emit }, recordTelemetry: vi.fn(async () => {}),
 }) as () => Promise<void>;
 await record();
 expect(emit.mock.calls.map(call => call[3].mark_name)).toEqual(startedAt ? ["service_spawned:api", "service_health_success:api:attempt-1"] : []);
});
