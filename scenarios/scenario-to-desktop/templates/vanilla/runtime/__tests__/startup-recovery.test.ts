import fs from "node:fs";
import vm from "node:vm";
import ts from "typescript";
import { describe, expect, it, vi } from "vitest";
import { acquireSingleInstance, createStartupTerminalGate, formatStartupCheckpoint, relaunchArguments, releaseStartupWindow, shouldUseImmediateFailedStartupExit } from "../startup-recovery";

describe("startup recovery ownership", () => {
    it("claims a terminal startup transition exactly once", () => {
        const gate = createStartupTerminalGate();
        expect(gate.claim()).toBe(true);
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

describe("native startup recovery", () => {
    it("shows the native prompt before teardown, relaunches basic graphics once, and cleans up once", async () => {
        let resolveDialog!: (result: { response: number }) => void;
        const showMessageBox = vi.fn(() => new Promise<{ response: number }>(resolve => { resolveDialog = resolve; }));
        const relaunch = vi.fn();
        const quit = vi.fn();
        const order: string[] = [];
        const closeSplashWindow = vi.fn(async () => { order.push("splash closed"); });
        const destroy = vi.fn(() => order.push("window destroyed"));
        const startupCheckpoint = vi.fn();
        const showStartupProblem = vm.runInNewContext(mainFunction("showStartupProblem"), {
            startupTerminalGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint,
            exitFailedStartupImmediately: () => false,
            splashManager: { getDialogOwner: () => ({}), clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(), onRetry: vi.fn() },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow,
            dialog: { showMessageBox },
            app: { relaunch, quit },
            process: { argv: ["Vrooli Onboarding.exe", "--remote-debugging-port=1"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;

        showStartupProblem({ title: "The window couldn’t open", message: "m", suggestion: "s", code: "START_GRAPHICS" });
        showStartupProblem({ title: "Second report", message: "m", suggestion: "s", code: "START_GRAPHICS" });
        expect(showMessageBox).toHaveBeenCalledOnce();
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
        const relaunch = vi.fn();
        const quit = vi.fn();
        const exitFailedStartupImmediately = vi.fn(() => true);
        const startupCheckpoint = vi.fn();
        const showStartupProblem = vm.runInNewContext(mainFunction("showStartupProblem"), {
            startupTerminalGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint,
            exitFailedStartupImmediately,
            splashManager: {
                getDialogOwner: () => null,
                clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus,
                onRetry: (callback: () => void) => { retryCallback = callback; },
            },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow: vi.fn(async () => {}),
            dialog: { showMessageBox: vi.fn() },
            app: { relaunch, quit },
            process: { argv: ["Vrooli Onboarding.exe"] },
            APP_CONFIG: { APP_DISPLAY_NAME: "Vrooli Onboarding", APP_VERSION: "1" },
            sessionId: "session",
        }) as (report: { title: string; message: string; suggestion: string; code: string }, recoverable?: boolean) => void;
        showStartupProblem({ title: "Startup failed", message: "m", suggestion: "s", code: "START_SERVICE" });
        expect(updateStatus).toHaveBeenCalledOnce();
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
        const showStartupProblem = vm.runInNewContext(mainFunction("showStartupProblem"), {
            startupTerminalGate: createStartupTerminalGate(),
            relaunchArguments,
            releaseStartupWindow,
            startupCheckpoint: vi.fn(),
            exitFailedStartupImmediately,
            splashManager: { getDialogOwner: () => ({}), clearLogs: vi.fn(), onCopyLogs: vi.fn(), updateStatus: vi.fn(), onRetry: vi.fn() },
            telemetryRecorder: { session: { readyAt: null } },
            presentationController: { prepareQuit: vi.fn() },
            mainWindow: { isDestroyed: () => false, isVisible: () => false, destroy },
            closeSplashWindow,
            dialog: { showMessageBox },
            app: { relaunch: vi.fn(), quit },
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
});
