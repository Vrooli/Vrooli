import fs from "node:fs";
import vm from "node:vm";
import ts from "typescript";
import { describe, expect, it, vi } from "vitest";
import { acquireSingleInstance, createStartupTerminalGate, formatStartupCheckpoint, relaunchArguments, releaseStartupWindow, shouldUseImmediateFailedStartupExit } from "../startup-recovery";

describe("startup recovery ownership", () => {
    it("claims a terminal startup transition exactly once", () => {
        const gate = createStartupTerminalGate();
        expect(gate.claimed()).toBe(false);
        expect(gate.claim()).toBe(true);
        expect(gate.claimed()).toBe(true);
        expect(gate.claim()).toBe(false);
        expect(gate.claim()).toBe(false);
    });

    it("adds basic graphics once without dropping other launch arguments", () => {
        expect(relaunchArguments([], true)).toEqual(["--disable-gpu"]);
        expect(relaunchArguments(["--disable-gpu", "--remote-debugging-port=1"], true))
            .toEqual(["--disable-gpu", "--remote-debugging-port=1"]);
        expect(relaunchArguments(["--remote-debugging-port=1"], true))
            .toEqual(["--disable-gpu", "--remote-debugging-port=1"]);
        expect(relaunchArguments(["--remote-debugging-port=1"], false))
            .toEqual(["--remote-debugging-port=1"]);
    });
});

describe("startup checkpoints", () => {
    it("accepts both sides of terminal cleanup in the generated launcher", () => {
        for (const detail of ["terminal-begin", "terminal-complete"] as const) {
            expect(formatStartupCheckpoint("cleanup", detail, 1)).toBe(
                `[Desktop App] Startup checkpoint stage=cleanup detail=${detail} elapsed_ms=1`,
            );
        }
    });

    it("formats bounded static stages without paths or user data", () => {
        expect(formatStartupCheckpoint("prompt", "shown", 123.9)).toBe(
            "[Desktop App] Startup checkpoint stage=prompt detail=shown elapsed_ms=123",
        );
        expect(formatStartupCheckpoint("release", "begin", -5)).toBe(
            "[Desktop App] Startup checkpoint stage=release detail=begin elapsed_ms=0",
        );
        expect(formatStartupCheckpoint("cleanup", undefined, 999_999_999))
            .toBe("[Desktop App] Startup checkpoint stage=cleanup elapsed_ms=86400000");
        expect(formatStartupCheckpoint("handling", "other", Number.NaN))
            .toBe("[Desktop App] Startup checkpoint stage=handling detail=other elapsed_ms=0");
    });
});

describe("failed startup immediate exit admission", () => {
    it("allows immediate exit only for a failed startup with no live children", () => {
        expect(shouldUseImmediateFailedStartupExit({
            ready: false, runtimeRunning: false, runtimeQuitPending: false, serverRunning: false,
        })).toBe(true);
        expect(shouldUseImmediateFailedStartupExit({
            ready: true, runtimeRunning: false, runtimeQuitPending: false, serverRunning: false,
        })).toBe(false);
        expect(shouldUseImmediateFailedStartupExit({
            ready: false, runtimeRunning: true, runtimeQuitPending: false, serverRunning: false,
        })).toBe(false);
        expect(shouldUseImmediateFailedStartupExit({
            ready: false, runtimeRunning: false, runtimeQuitPending: true, serverRunning: false,
        })).toBe(false);
        expect(shouldUseImmediateFailedStartupExit({
            ready: false, runtimeRunning: false, runtimeQuitPending: false, serverRunning: true,
        })).toBe(false);
    });

    it("logs terminal cleanup, exits immediately, and never calls graceful quit", async () => {
        const order: string[] = [];
        const startupCheckpoint = vi.fn((stage: string, detail?: string) => order.push(`${stage}:${detail ?? ""}`));
        const app = { exit: vi.fn(() => order.push("exit")), quit: vi.fn() };
        const exitFailedStartupImmediately = vm.runInNewContext(mainFunction("exitFailedStartupImmediately"), {
            canImmediateFailedStartupExit: () => true,
            startupCheckpoint,
            completeFailedStartupCleanup: vi.fn(() => order.push("cleanup")),
            app,
        }) as () => boolean;
        expect(exitFailedStartupImmediately()).toBe(true);
        expect(order).toEqual([
            "release:skipped", "cleanup:terminal-begin", "cleanup", "cleanup:terminal-complete", "prompt:quit", "exit",
        ]);
        expect(app.exit).toHaveBeenCalledWith(0);
        expect(app.quit).not.toHaveBeenCalled();

        const blocked = { exit: vi.fn(), quit: vi.fn() };
        const denied = vm.runInNewContext(mainFunction("exitFailedStartupImmediately"), {
            canImmediateFailedStartupExit: () => false,
            startupCheckpoint: vi.fn(), completeFailedStartupCleanup: vi.fn(), app: blocked,
        }) as () => boolean;
        expect(denied()).toBe(false);
        expect(blocked.exit).not.toHaveBeenCalled();
    });
});

describe("failed startup window release", () => {
    it("destroys only a live hidden window", () => {
        const hidden = { isDestroyed: vi.fn(() => false), isVisible: vi.fn(() => false), destroy: vi.fn() };
        expect(releaseStartupWindow(hidden)).toBe(true);
        expect(hidden.destroy).toHaveBeenCalledOnce();
        const visible = { isDestroyed: vi.fn(() => false), isVisible: vi.fn(() => true), destroy: vi.fn() };
        expect(releaseStartupWindow(visible)).toBe(false);
        expect(visible.destroy).not.toHaveBeenCalled();
        const destroyed = { isDestroyed: vi.fn(() => true), isVisible: vi.fn(() => false), destroy: vi.fn() };
        expect(releaseStartupWindow(destroyed)).toBe(false);
        expect(destroyed.destroy).not.toHaveBeenCalled();
        expect(releaseStartupWindow(null)).toBe(false);
    });
});

describe("single-instance admission", () => {
    it("routes duplicate launch arguments only after acquiring the lock", () => {
        const listeners: Array<{ event: string; listener: (event: unknown, commandLine: string[]) => void }> = [];
        const app = {
            requestSingleInstanceLock: vi.fn(() => true),
            on: vi.fn((event: string, listener: (event: unknown, commandLine: string[]) => void) => {
                listeners.push({ event, listener });
            }),
        };
        const route = vi.fn();
        expect(acquireSingleInstance(app, route)).toBe(true);
        expect(app.requestSingleInstanceLock).toHaveBeenCalledOnce();
        expect(listeners).toHaveLength(1);
        expect(listeners[0]!.event).toBe("second-instance");
        listeners[0]!.listener({}, ["app", "vrooli://callback"]);
        expect(route).toHaveBeenCalledWith(["app", "vrooli://callback"]);
    });

    it("refuses a duplicate without registering a listener or starting work", () => {
        const app = {
            requestSingleInstanceLock: vi.fn(() => false),
            on: vi.fn(),
        };
        const route = vi.fn();
        expect(acquireSingleInstance(app, route)).toBe(false);
        expect(app.on).not.toHaveBeenCalled();
        expect(route).not.toHaveBeenCalled();
    });
});


function mainFunction(name: string): string {
    const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
    const declaration = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === name);
    if (!declaration) throw new Error(`Missing ${name}`);
    return ts.transpileModule(`(${declaration.getText(source)})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
}

function loadMainFunctions(
    names: string[],
    context: Record<string, unknown>,
): Record<string, (...args: any[]) => any> {
    const source = ts.createSourceFile("main.ts", fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true);
    const definitions = names.map(name => {
        const declaration = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === name);
        if (!declaration) throw new Error(`Missing ${name}`);
        const script = ts.transpileModule(`(${declaration.getText(source)})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
        return `const ${name} = ${script};`;
    }).join("\n");
    const defaults: Record<string, unknown> = {
        recordTelemetry: vi.fn(async () => {}),
        console: { log: vi.fn(), warn: vi.fn(), error: vi.fn() },
        runtimeProcess: null,
        runtimeShutdownPromise: null,
        shutdownRuntime: vi.fn(async () => {}),
        serverProcess: null,
        splashManager: null,
        setTimeout,
        clearTimeout,
        AbortSignal,
    };
    for (const [key, value] of Object.entries(defaults)) {
        if (!(key in context)) context[key] = value;
    }
    return vm.runInNewContext(`${definitions}\n({ ${names.join(", ")} });`, context) as Record<string, (...args: any[]) => any>;
}

function loadShowStartupProblem(context: Record<string, unknown>): (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void {
    return loadMainFunctions(["settleStartup", "showStartupProblem"], context).showStartupProblem as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;
}

describe("native startup recovery", () => {
    it("shows the native prompt before teardown, relaunches basic graphics once, and cleans up once", async () => {
        let resolveDialog!: (result: { response: number }) => void;
        const showMessageBox = vi.fn(() => new Promise<{ response: number }>(resolve => { resolveDialog = resolve; }));
        const relaunch = vi.fn();
        const quit = vi.fn();
        const order: string[] = [];
        const closeSplashWindow = vi.fn(async () => { order.push("splash closed"); });
        const destroy = vi.fn(() => order.push("window destroyed"));
        const releasePresentation = vi.fn();
        const focus = vi.fn();
        const startupCheckpoint = vi.fn();
        const showStartupProblem = loadShowStartupProblem({
            startupProblemGate: createStartupTerminalGate(),
            startupActionGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint,
            exitFailedStartupImmediately: () => false,
            splashManager: { releasePresentation, clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(), onRetry: vi.fn() },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow,
            dialog: { showMessageBox },
            app: { relaunch, quit, focus },
            process: { argv: ["Vrooli Onboarding.exe", "--remote-debugging-port=1"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;

        showStartupProblem({ title: "The window couldn’t open", message: "m", suggestion: "s", code: "START_GRAPHICS" });
        showStartupProblem({ title: "Second report", message: "m", suggestion: "s", code: "START_GRAPHICS" });
        expect(showMessageBox).toHaveBeenCalledOnce();
        expect(showMessageBox.mock.calls[0]).toHaveLength(1);
        expect(showMessageBox).toHaveBeenCalledWith(expect.objectContaining({ type: "warning" }));
        expect(releasePresentation).toHaveBeenCalledOnce();
        expect(focus).not.toHaveBeenCalled();
        expect(destroy).not.toHaveBeenCalled();
        expect(closeSplashWindow).not.toHaveBeenCalled();
        expect(startupCheckpoint).toHaveBeenCalledWith("prompt", "native-graphics");
        resolveDialog({ response: 0 });

        await vi.waitFor(() => expect(quit).toHaveBeenCalledOnce());
        expect(showMessageBox).toHaveBeenCalledOnce();
        expect(relaunch).toHaveBeenCalledOnce();
        expect(relaunch).toHaveBeenCalledWith({ args: ["--disable-gpu", "--remote-debugging-port=1"] });
        expect(closeSplashWindow).toHaveBeenCalledOnce();
        expect(destroy).toHaveBeenCalledOnce();
        expect(order).toEqual(["window destroyed", "splash closed"]);
        expect(startupCheckpoint).toHaveBeenCalledWith("release", "begin");
        expect(startupCheckpoint).toHaveBeenCalledWith("release", "destroyed");
        expect(startupCheckpoint).toHaveBeenCalledWith("cleanup", "splash-complete");
        expect(startupCheckpoint).toHaveBeenCalledWith("prompt", "quit");
    });

    it("keeps in-window startup recovery alive and exits terminally on its retry action", async () => {
        let retryCallback: (() => void) | undefined;
        const destroy = vi.fn();
        const updateStatus = vi.fn();
        const releasePresentation = vi.fn();
        const showMessageBox = vi.fn();
        const relaunch = vi.fn();
        const quit = vi.fn();
        const exitFailedStartupImmediately = vi.fn(() => true);
        const startupCheckpoint = vi.fn();
        const showStartupProblem = loadShowStartupProblem({
            startupProblemGate: createStartupTerminalGate(),
            startupActionGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint,
            exitFailedStartupImmediately,
            splashManager: {
                releasePresentation,
                clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus,
                onRetry: (callback: () => void) => { retryCallback = callback; },
            },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow: vi.fn(async () => {}),
            dialog: { showMessageBox },
            app: { relaunch, quit, focus: vi.fn() },
            process: { argv: ["Vrooli Onboarding.exe"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;
        showStartupProblem({ title: "Startup failed", message: "m", suggestion: "s", code: "START_SERVICE" });
        expect(updateStatus).toHaveBeenCalledOnce();
        expect(releasePresentation).not.toHaveBeenCalled();
        expect(showMessageBox).not.toHaveBeenCalled();
        expect(startupCheckpoint).toHaveBeenCalledWith("prompt", "shown");
        expect(startupCheckpoint).toHaveBeenCalledWith("release", "skipped");
        expect(destroy).not.toHaveBeenCalled();
        retryCallback!();
        retryCallback!();
        expect(relaunch).toHaveBeenCalledOnce();
        expect(exitFailedStartupImmediately).toHaveBeenCalledOnce();
        expect(quit).not.toHaveBeenCalled();
    });

    it("skips synchronous window destruction and closes terminally after a failed startup prompt", async () => {
        let resolveDialog!: (result: { response: number }) => void;
        const showMessageBox = vi.fn(() => new Promise<{ response: number }>(resolve => { resolveDialog = resolve; }));
        const destroy = vi.fn();
        const closeSplashWindow = vi.fn(async () => {});
        const quit = vi.fn();
        const exitFailedStartupImmediately = vi.fn(() => true);
        const showStartupProblem = loadShowStartupProblem({
            startupProblemGate: createStartupTerminalGate(),
            startupActionGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint: vi.fn(),
            exitFailedStartupImmediately,
            splashManager: { releasePresentation: vi.fn(), clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(), onRetry: vi.fn() },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow,
            dialog: { showMessageBox },
            app: { relaunch: vi.fn(), quit, focus: vi.fn() },
            process: { argv: ["Vrooli Onboarding.exe"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;
        showStartupProblem({ title: "The window couldn’t open", message: "m", suggestion: "s", code: "START_GRAPHICS" });
        resolveDialog({ response: 1 });
        await vi.waitFor(() => expect(exitFailedStartupImmediately).toHaveBeenCalledOnce());
        expect(destroy).not.toHaveBeenCalled();
        expect(closeSplashWindow).not.toHaveBeenCalled();
        expect(quit).not.toHaveBeenCalled();
    });

    it("releases the splash before the native prompt for a window failure", async () => {
        const order: string[] = [];
        const releasePresentation = vi.fn(() => order.push("released"));
        const showMessageBox = vi.fn(() => {
            order.push("prompt");
            return new Promise<{ response: number }>(() => {});
        });
        const showStartupProblem = loadShowStartupProblem({
            startupProblemGate: createStartupTerminalGate(),
            startupActionGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint: vi.fn(),
            exitFailedStartupImmediately: () => false,
            splashManager: { releasePresentation, clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(), onRetry: vi.fn() },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy: vi.fn() },
            closeSplashWindow: vi.fn(async () => {}),
            dialog: { showMessageBox },
            app: { relaunch: vi.fn(), quit: vi.fn(), focus: vi.fn() },
            process: { argv: ["Vrooli Onboarding.exe"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;

        showStartupProblem({ title: "The window couldn’t open", message: "m", suggestion: "s", code: "START_WINDOW" });
        expect(releasePresentation).toHaveBeenCalledOnce();
        expect(showMessageBox).toHaveBeenCalledWith(expect.objectContaining({ buttons: ["Try again", "Close"] }));
        expect(order).toEqual(["released", "prompt"]);
    });
});

describe("startup exit sequence", () => {
    function createAttempt(options: {
        ready?: boolean;
        runtimeProcess?: unknown;
        shutdown?: () => Promise<void>;
    } = {}) {
        const order: string[] = [];
        let retryCallback: (() => void) | undefined;
        const app = {
            relaunch: vi.fn(() => order.push("relaunch")),
            exit: vi.fn(() => order.push("exit")),
            quit: vi.fn(() => order.push("quit")),
            focus: vi.fn(),
        };
        const context: Record<string, any> = {
            startupProblemGate: createStartupTerminalGate(),
            startupActionGate: createStartupTerminalGate(),
            startupCheckpoint: vi.fn((stage: string, detail?: string) => order.push(`${stage}:${detail ?? ""}`)),
            recordTelemetry: vi.fn(async () => {}),
            console: { log: vi.fn() },
            runtimeProcess: options.runtimeProcess ?? null,
            runtimeShutdownPromise: null,
            serverProcess: null,
            runtimeQuitPending: false,
            telemetryRecorder: {
                session: { readyAt: options.ready ? "ready" : null },
                recordSessionOutcome: vi.fn(async () => {}),
            },
            shouldUseImmediateFailedStartupExit: (state: {
                ready: boolean; runtimeRunning: boolean; runtimeQuitPending: boolean; serverRunning: boolean;
            }) => !state.ready && !state.runtimeRunning && !state.runtimeQuitPending && !state.serverRunning,
            completeFailedStartupCleanup: vi.fn(() => order.push("terminal-cleanup")),
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: null,
            releaseStartupWindow: vi.fn(() => false),
            closeSplashWindow: vi.fn(async () => {}),
            splashManager: {
                releasePresentation: vi.fn(), clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(),
                onRetry: (callback: () => void) => { retryCallback = callback; },
                close: vi.fn(async () => ({ success: true })),
            },
            dialog: { showMessageBox: vi.fn(() => new Promise(() => {})) },
            app,
            process: { argv: ["Vrooli Onboarding.exe"], platform: "win32", arch: "x64" },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        };
        context.shutdownRuntime = vi.fn(async () => {
            order.push("shutdown");
            if (options.shutdown) await options.shutdown();
            if (context.runtimeProcess) context.runtimeProcess = null;
        });
        const loaded = loadMainFunctions([
            "canImmediateFailedStartupExit",
            "exitFailedStartupImmediately",
            "settleStartup",
            "handleStartupCancellation",
            "showStartupProblem",
        ], context);
        return {
            context,
            order,
            app,
            shutdownRuntime: context.shutdownRuntime as ReturnType<typeof vi.fn>,
            showStartupProblem: loaded.showStartupProblem as (report: { title: string; message: string; suggestion: string; code: string }) => void,
            settleStartup: loaded.settleStartup as (action: "retry" | "close" | "cancel") => Promise<void>,
            handleStartupCancellation: loaded.handleStartupCancellation as () => Promise<void>,
            retry: () => retryCallback,
        };
    }

    it("closes the replacement attempt after failure -> retry -> Close and ignores the old owner", async () => {
        const first = createAttempt();
        first.showStartupProblem({ title: "A local service stopped", message: "m", suggestion: "s", code: "START_SERVICE" });
        expect(first.retry()).toBeDefined();
        first.retry()!();
        first.retry()!();
        await Promise.resolve();
        await Promise.resolve();
        expect(first.app.relaunch).toHaveBeenCalledOnce();
        expect(first.app.exit).toHaveBeenCalledWith(0);
        expect(first.app.quit).not.toHaveBeenCalled();
        expect(first.order.indexOf("relaunch")).toBeGreaterThanOrEqual(0);
        expect(first.order.indexOf("relaunch")).toBeLessThan(first.order.indexOf("terminal-cleanup"));
        expect(first.order.indexOf("terminal-cleanup")).toBeLessThan(first.order.indexOf("exit"));
        await first.handleStartupCancellation();
        expect(first.app.exit).toHaveBeenCalledOnce();

        const second = createAttempt();
        second.showStartupProblem({ title: "A local service stopped", message: "m", suggestion: "s", code: "START_SERVICE" });
        await second.handleStartupCancellation();
        expect(second.app.exit).toHaveBeenCalledWith(0);
        expect(second.app.relaunch).not.toHaveBeenCalled();
        expect(second.app.quit).not.toHaveBeenCalled();
        expect(second.shutdownRuntime).not.toHaveBeenCalled();
        second.retry()!();
        await Promise.resolve();
        expect(second.app.relaunch).not.toHaveBeenCalled();
        expect(second.app.exit).toHaveBeenCalledOnce();
    });

    it("waits for in-flight runtime cleanup before retrying and keeps Close from winning later", async () => {
        let finishShutdown!: () => void;
        const attempt = createAttempt({
            runtimeProcess: { pid: 77 },
            shutdown: () => new Promise<void>(resolve => { finishShutdown = resolve; }),
        });
        attempt.showStartupProblem({ title: "A local service stopped", message: "m", suggestion: "s", code: "START_SERVICE" });
        attempt.retry()!();
        await Promise.resolve();
        expect(attempt.shutdownRuntime).toHaveBeenCalledOnce();
        expect(attempt.app.relaunch).not.toHaveBeenCalled();
        await attempt.handleStartupCancellation();
        expect(attempt.app.exit).not.toHaveBeenCalled();
        finishShutdown();
        await vi.waitFor(() => expect(attempt.app.exit).toHaveBeenCalledOnce());
        expect(attempt.order.indexOf("shutdown")).toBeLessThan(attempt.order.indexOf("relaunch"));
        expect(attempt.order.indexOf("relaunch")).toBeLessThan(attempt.order.indexOf("exit"));
        expect(attempt.app.quit).not.toHaveBeenCalled();
    });

    it("uses the normal quit path for a healthy ready app so quit consent is not bypassed", async () => {
        const attempt = createAttempt({ ready: true });
        await attempt.settleStartup("close");
        expect(attempt.app.exit).not.toHaveBeenCalled();
        expect(attempt.app.quit).toHaveBeenCalledOnce();
    });
});

describe("runtime shutdown handoff", () => {
    it("shares one shutdown request and clears runtime ownership after exit", async () => {
        let onExit: (() => void) | undefined;
        const child = {
            pid: 9001,
            exitCode: null as number | null,
            signalCode: null,
            once: vi.fn((event: string, listener: () => void) => { if (event === "exit") onExit = listener; }),
            removeListener: vi.fn(),
            kill: vi.fn(),
        };
        const request = vi.fn(async () => ({}));
        const signal = vi.fn();
        const context: Record<string, any> = {
            startupCheckpoint: vi.fn(),
            runtimeProcess: child,
            runtimeShutdownPromise: null,
            runtimeControlClient: { request },
            RUNTIME_CONTROL: { ENABLED: true },
            signalBundledRuntimeGroup: signal,
            process: { platform: "linux" },
        };
        const shutdownRuntime = loadMainFunctions(["shutdownRuntime"], context).shutdownRuntime as () => Promise<void>;
        const first = shutdownRuntime();
        const second = shutdownRuntime();
        expect(second).toBe(first);
        expect(request).toHaveBeenCalledOnce();
        await vi.waitFor(() => expect(child.once).toHaveBeenCalled());
        child.exitCode = 0;
        onExit!();
        await Promise.all([first, second]);
        expect(context.runtimeProcess).toBeNull();
        expect(context.runtimeShutdownPromise).toBeNull();
        expect(signal).toHaveBeenCalledWith(child, "SIGKILL");
        expect(child.kill).not.toHaveBeenCalled();
    });

    it("does not request shutdown or signal a stale Windows PID once the old child exited", async () => {
        const child = {
            pid: 9002,
            exitCode: 0,
            signalCode: null,
            once: vi.fn(),
            removeListener: vi.fn(),
            kill: vi.fn(),
        };
        const request = vi.fn(async () => ({}));
        const signal = vi.fn();
        const context: Record<string, any> = {
            startupCheckpoint: vi.fn(),
            runtimeProcess: child,
            runtimeShutdownPromise: null,
            runtimeControlClient: { request },
            RUNTIME_CONTROL: { ENABLED: true },
            signalBundledRuntimeGroup: signal,
            process: { platform: "win32" },
        };
        const shutdownRuntime = loadMainFunctions(["shutdownRuntime"], context).shutdownRuntime as () => Promise<void>;
        await shutdownRuntime();
        expect(request).not.toHaveBeenCalled();
        expect(signal).not.toHaveBeenCalled();
        expect(child.kill).not.toHaveBeenCalled();
        expect(context.runtimeProcess).toBeNull();
        expect(context.runtimeShutdownPromise).toBeNull();
    });
});
