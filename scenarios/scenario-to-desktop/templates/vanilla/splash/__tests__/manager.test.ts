/**
 * Splash Window Manager Tests
 *
 * DOC: docs/internal/SEAMS.md#splash-manager-tests
 *
 * Tests for the SplashWindowManager class.
 * Uses mocks to test without Electron.
 */

import { describe, it, expect, vi, type Mock } from "vitest";
import type { BrowserWindow } from "electron";
import type {
    ISplashWindowManager,
    SplashStatus,
    SplashWindowConfig,
} from "../types";
import type { IPathResolver, IIpcMain, IClipboard, SplashManagerDeps } from "../manager";
import { SplashWindowManager } from "../manager";
import { DEFAULT_SPLASH_CONFIG, SPLASH_IPC_CHANNELS } from "../types";

// Mock BrowserWindow
interface MockBrowserWindow {
    loadFile: Mock;
    on: Mock;
    isDestroyed: Mock;
    isVisible: Mock;
    destroy: Mock;
    hide: Mock;
    blur: Mock;
    setAlwaysOnTop: Mock;
    setFocusable: Mock;
    handlers: Map<string, Function[]>;
    webContents: {
        mainFrame: object;
        send: Mock;
        on: Mock;
    };
}

function createMockBrowserWindow(): MockBrowserWindow {
    const handlers = new Map<string, Function[]>();
    const window: MockBrowserWindow = {
        loadFile: vi.fn().mockResolvedValue(undefined),
        handlers,
        on: vi.fn((event: string, handler: Function) => {
            const current = handlers.get(event) ?? [];
            current.push(handler);
            handlers.set(event, current);
        }),
        isDestroyed: vi.fn().mockReturnValue(false),
        isVisible: vi.fn().mockReturnValue(true),
        destroy: vi.fn(),
        hide: vi.fn(),
        blur: vi.fn(),
        setAlwaysOnTop: vi.fn(),
        setFocusable: vi.fn(),
        webContents: {
            mainFrame: {},
            send: vi.fn(),
            on: vi.fn(),
        },
    };
    return window;
}

function emitWindowEvent(window: MockBrowserWindow, event: string): void {
    for (const handler of window.handlers.get(event) ?? []) handler();
}

// Mock WindowFactory
function createMockWindowFactory(mockWindow?: MockBrowserWindow) {
    const window = mockWindow ?? createMockBrowserWindow();
    return {
        window,
        createWindow: vi.fn().mockReturnValue(window),
    };
}

// Mock PathResolver
function createMockPathResolver(): IPathResolver {
    return {
        getAppPath: vi.fn().mockReturnValue("/app"),
        join: vi.fn((...segments: string[]) => segments.join("/")),
    };
}

// Mock IpcMain
function createMockIpcMain(): IIpcMain & { listeners: Map<string, Function[]>; removeListener: Mock } {
    const listeners = new Map<string, Function[]>();
    return {
        listeners,
        on: vi.fn((channel: string, listener: Function) => {
            if (!listeners.has(channel)) {
                listeners.set(channel, []);
            }
            listeners.get(channel)!.push(listener);
        }),
        removeListener: vi.fn((channel: string, listener: Function) => {
            const remaining = (listeners.get(channel) ?? []).filter(candidate => candidate !== listener);
            if (remaining.length) listeners.set(channel, remaining);
            else listeners.delete(channel);
        }),
    };
}

// Mock Clipboard
function createMockClipboard(): IClipboard & { writeText: Mock } {
    return {
        writeText: vi.fn(),
    };
}

function createMockDeps(overrides?: Partial<{
    windowFactory: ReturnType<typeof createMockWindowFactory>;
    pathResolver: IPathResolver;
    ipcMain: ReturnType<typeof createMockIpcMain>;
    clipboard: ReturnType<typeof createMockClipboard>;
}>): {
    deps: SplashManagerDeps;
    mocks: {
        windowFactory: ReturnType<typeof createMockWindowFactory>;
        pathResolver: IPathResolver;
        ipcMain: ReturnType<typeof createMockIpcMain>;
        clipboard: ReturnType<typeof createMockClipboard>;
    };
} {
    const windowFactory = overrides?.windowFactory ?? createMockWindowFactory();
    const pathResolver = overrides?.pathResolver ?? createMockPathResolver();
    const ipcMain = overrides?.ipcMain ?? createMockIpcMain();
    const clipboard = overrides?.clipboard ?? createMockClipboard();

    return {
        deps: {
            windowFactory,
            pathResolver,
            ipcMain,
            clipboard,
            log: vi.fn(), // Silence logs in tests
        },
        mocks: { windowFactory, pathResolver, ipcMain, clipboard },
    };
}

describe("SplashWindowManager", () => {
    describe("constructor", () => {
        it("uses default config when none provided", () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            // Manager should be created successfully
            expect(manager).toBeDefined();
        });

        it("merges provided config with defaults", () => {
            const { deps } = createMockDeps();
            const customConfig: Partial<SplashWindowConfig> = {
                width: 500,
                height: 400,
            };
            const manager = new SplashWindowManager(deps, customConfig);

            expect(manager).toBeDefined();
        });
    });

    describe("create()", () => {
        it("creates a BrowserWindow with correct options", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            await manager.create();

            expect(mocks.windowFactory.createWindow).toHaveBeenCalledWith(
                expect.objectContaining({
                    width: DEFAULT_SPLASH_CONFIG.width,
                    height: DEFAULT_SPLASH_CONFIG.height,
                    frame: DEFAULT_SPLASH_CONFIG.frame,
                    alwaysOnTop: DEFAULT_SPLASH_CONFIG.alwaysOnTop,
                    transparent: DEFAULT_SPLASH_CONFIG.transparent,
                })
            );
        });

        it("uses alwaysOnTop: false by default (prevents focus trapping)", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            await manager.create();

            expect(mocks.windowFactory.createWindow).toHaveBeenCalledWith(
                expect.objectContaining({
                    alwaysOnTop: false,
                })
            );
        });

        it("loads the splash HTML file", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            await manager.create();

            expect(mocks.windowFactory.window.loadFile).toHaveBeenCalledWith(
                expect.stringContaining("splash.html")
            );
        });

        it("observes first paint from the compiled splash preload exactly once", async () => {
            const { deps, mocks } = createMockDeps();
            const onPhase = vi.fn();
            const manager = new SplashWindowManager(deps, { onPhase });
            await manager.create();
            expect(mocks.windowFactory.createWindow).toHaveBeenCalledWith(expect.objectContaining({
                webPreferences: expect.objectContaining({ preload: "/app/dist/splash-preload.js" }),
            }));
            const source = mocks.windowFactory.window.webContents;
            const receive = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.FIRST_PAINT)![0]!;
            const event = { sender: source, senderFrame: source.mainFrame };
            const observedAt = "2026-12-17T12:34:56.123Z";
            receive({ ...event, sender: {} }, observedAt);
            receive({ ...event, senderFrame: {} }, observedAt);
            receive(event, "bad timestamp");
            expect(onPhase.mock.calls.some(([phase]) => phase === "first_paint")).toBe(false);
            receive(event, observedAt);
            receive(event, "2026-12-17T12:34:57.000Z");
            expect(onPhase.mock.calls.filter(([phase]) => phase === "first_paint")).toEqual([["first_paint", observedAt]]);
        });

        it("sets up IPC listeners", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            await manager.create();

            expect(mocks.ipcMain.on).toHaveBeenCalledWith(
                SPLASH_IPC_CHANNELS.ESCAPE_PRESSED,
                expect.any(Function)
            );
            expect(mocks.ipcMain.on).toHaveBeenCalledWith(
                SPLASH_IPC_CHANNELS.FIRST_PAINT,
                expect.any(Function)
            );
        });

        it("returns true on success", async () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            const result = await manager.create();

            expect(result).toBe(true);
        });

        it("returns true if window already exists", async () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            await manager.create();
            const result = await manager.create();

            expect(result).toBe(true);
        });

        it("returns false on error", async () => {
            const windowFactory = createMockWindowFactory();
            windowFactory.window.loadFile.mockRejectedValue(new Error("Load failed"));
            const { deps } = createMockDeps({ windowFactory });
            const manager = new SplashWindowManager(deps);

            const result = await manager.create();

            expect(result).toBe(false);
        });
    });

    describe("updateStatus()", () => {
        it("sends status via IPC to the window", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            const status: SplashStatus = {
                phase: "initializing",
                message: "Starting up...",
                progress: 10,
            };
            manager.updateStatus(status);

            expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
                SPLASH_IPC_CHANNELS.STATUS_UPDATE,
                status
            );
        });

        it("does nothing if window is not created", () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            // Don't call create()
            manager.updateStatus({
                phase: "initializing",
                message: "Test",
            });

            expect(mocks.windowFactory.window.webContents.send).not.toHaveBeenCalled();
        });

        it("does nothing if window is destroyed", async () => {
            const windowFactory = createMockWindowFactory();
            windowFactory.window.isDestroyed.mockReturnValue(true);
            const { deps, mocks } = createMockDeps({ windowFactory });
            const manager = new SplashWindowManager(deps);
            await manager.create();

            manager.updateStatus({
                phase: "initializing",
                message: "Test",
            });

            expect(mocks.windowFactory.window.webContents.send).not.toHaveBeenCalled();
        });
    });

    describe("close()", () => {
        it("destroys the window", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            await manager.close();

            expect(mocks.windowFactory.window.destroy).toHaveBeenCalled();
        });

        it("returns success: true after closing", async () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            const result = await manager.close();

            expect(result.success).toBe(true);
        });

        it("returns alreadyClosed: true if window not created", async () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            const result = await manager.close();

            expect(result.success).toBe(true);
            expect(result.alreadyClosed).toBe(true);
        });

        it("returns alreadyClosed: true if window already destroyed", async () => {
            const windowFactory = createMockWindowFactory();
            windowFactory.window.isDestroyed.mockReturnValue(true);
            const { deps } = createMockDeps({ windowFactory });
            const manager = new SplashWindowManager(deps);
            await manager.create();

            const result = await manager.close();

            expect(result.success).toBe(true);
            expect(result.alreadyClosed).toBe(true);
        });

        it("removes only its own IPC listeners after close", async () => {
            const { deps, mocks } = createMockDeps();
            const foreign = vi.fn();
            mocks.ipcMain.on(SPLASH_IPC_CHANNELS.RETRY, foreign);
            const manager = new SplashWindowManager(deps);
            await manager.create();

            await manager.close();

            expect(mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.ESCAPE_PRESSED)).toBeUndefined();
            expect(mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.FIRST_PAINT)).toBeUndefined();
            expect(mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.RETRY)).toEqual([foreign]);
            expect(mocks.ipcMain.removeListener).toHaveBeenCalledWith(
                SPLASH_IPC_CHANNELS.ESCAPE_PRESSED,
                expect.any(Function)
            );
        });
    });

    describe("isVisible()", () => {
        it("returns false when window not created", () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);

            expect(manager.isVisible()).toBe(false);
        });

        it("returns true when window is visible", async () => {
            const { deps } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            expect(manager.isVisible()).toBe(true);
        });

        it("returns false when window is destroyed", async () => {
            const windowFactory = createMockWindowFactory();
            windowFactory.window.isDestroyed.mockReturnValue(true);
            const { deps } = createMockDeps({ windowFactory });
            const manager = new SplashWindowManager(deps);
            await manager.create();

            expect(manager.isVisible()).toBe(false);
        });

        it("returns false when window is not visible", async () => {
            const windowFactory = createMockWindowFactory();
            windowFactory.window.isVisible.mockReturnValue(false);
            const { deps } = createMockDeps({ windowFactory });
            const manager = new SplashWindowManager(deps);
            await manager.create();

            expect(manager.isVisible()).toBe(false);
        });
    });

    describe("onEscapePressed()", () => {
        it("registers callback for escape key", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            const callback = vi.fn();
            manager.onEscapePressed(callback);

            // Simulate escape key from IPC
            const escapeListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.ESCAPE_PRESSED)?.[0];
            escapeListener?.({} as any);

            expect(callback).toHaveBeenCalled();
        });

        it("calls multiple callbacks when escape is pressed", async () => {
            const { deps, mocks } = createMockDeps();
            const manager = new SplashWindowManager(deps);
            await manager.create();

            const callback1 = vi.fn();
            const callback2 = vi.fn();
            manager.onEscapePressed(callback1);
            manager.onEscapePressed(callback2);

            // Simulate escape key from IPC
            const escapeListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.ESCAPE_PRESSED)?.[0];
            escapeListener?.({} as any);

            expect(callback1).toHaveBeenCalled();
            expect(callback2).toHaveBeenCalled();
        });
    });
});

describe("regression: alwaysOnTop should be false by default", () => {
    /**
     * This test documents the bug that was fixed:
     * Previously, alwaysOnTop was true, which caused focus trapping
     * where the splash window would appear above all windows including
     * error dialogs, making it impossible to interact with them.
     */
    it("creates window without alwaysOnTop", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);

        await manager.create();

        const calls = mocks.windowFactory.createWindow.mock.calls;
        expect(calls.length).toBeGreaterThan(0);
        const windowOptions = calls[0]?.[0] as { alwaysOnTop?: boolean } | undefined;
        expect(windowOptions?.alwaysOnTop).toBe(false);
    });
});

describe("native recovery presentation release", () => {
    it("releases presentation synchronously without destroying and suppresses late show/ready/focus", async () => {
        const { deps, mocks } = createMockDeps();
        const onPhase = vi.fn();
        const manager: ISplashWindowManager = new SplashWindowManager(deps, { alwaysOnTop: true, onPhase });
        await manager.create();
        const window = mocks.windowFactory.window;
        onPhase.mockClear();

        const order: string[] = [];
        window.setAlwaysOnTop.mockImplementation(() => order.push("always-on-top"));
        window.setFocusable.mockImplementation(() => order.push("focusable"));
        window.blur.mockImplementation(() => order.push("blur"));
        window.hide.mockImplementation(() => order.push("hide"));

        manager.releasePresentation();

        expect(order).toEqual(["always-on-top", "focusable", "blur", "hide"]);
        expect(window.setAlwaysOnTop).toHaveBeenCalledWith(false);
        expect(window.setFocusable).toHaveBeenCalledWith(false);
        expect(window.destroy).not.toHaveBeenCalled();

        window.hide.mockClear();
        window.blur.mockClear();
        const releaseOrder: string[] = [];
        window.hide.mockImplementation(() => releaseOrder.push("hide"));
        window.blur.mockImplementation(() => releaseOrder.push("blur"));
        emitWindowEvent(window, "show");
        expect(releaseOrder).toEqual(["hide", "blur"]);
        releaseOrder.length = 0;
        emitWindowEvent(window, "focus");
        expect(releaseOrder).toEqual(["hide", "blur"]);

        emitWindowEvent(window, "ready-to-show");
        expect(onPhase).not.toHaveBeenCalled();

        const hideCalls = window.hide.mock.calls.length;
        manager.releasePresentation();
        expect(window.hide.mock.calls.length).toBe(hideCalls);
    });

    it("does not emit a late shown phase when released while loading", async () => {
        let resolveLoad!: () => void;
        const windowFactory = createMockWindowFactory();
        windowFactory.window.loadFile.mockReturnValue(new Promise<void>(resolve => { resolveLoad = resolve; }));
        const onPhase = vi.fn();
        const { deps } = createMockDeps({ windowFactory });
        const manager = new SplashWindowManager(deps, { onPhase });

        const creation = manager.create();
        await vi.waitFor(() => expect(windowFactory.window.loadFile).toHaveBeenCalled());
        manager.releasePresentation();
        resolveLoad();
        expect(await creation).toBe(true);

        expect(windowFactory.window.setFocusable).toHaveBeenCalledWith(false);
        expect(windowFactory.window.hide).toHaveBeenCalled();
        expect(onPhase.mock.calls.filter(([phase]) => phase === "shown" || phase === "ready_to_show")).toEqual([]);
    });

    it("uses destroy() for immediate closure", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        await manager.close();

        // destroy() should be called, not close()
        expect(mocks.windowFactory.window.destroy).toHaveBeenCalled();
    });
});

describe("appendLog()", () => {
    it("sends log entry via IPC to the window", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const entry = {
            timestamp: new Date(),
            level: "info" as const,
            message: "Test log message",
        };
        manager.appendLog(entry);

        expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.LOG_APPEND,
            entry
        );
    });

    it("does nothing if window is not created", () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);

        manager.appendLog({
            timestamp: new Date(),
            level: "info",
            message: "Test",
        });

        expect(mocks.windowFactory.window.webContents.send).not.toHaveBeenCalled();
    });

    it("does nothing if window is destroyed", async () => {
        const windowFactory = createMockWindowFactory();
        windowFactory.window.isDestroyed.mockReturnValue(true);
        const { deps, mocks } = createMockDeps({ windowFactory });
        const manager = new SplashWindowManager(deps);
        await manager.create();

        manager.appendLog({
            timestamp: new Date(),
            level: "info",
            message: "Test",
        });

        expect(mocks.windowFactory.window.webContents.send).not.toHaveBeenCalled();
    });
});

describe("clearLogs()", () => {
    it("sends clear command via IPC to the window", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        manager.clearLogs();

        expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.LOG_CLEAR
        );
    });

    it("does nothing if window is not created", () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);

        manager.clearLogs();

        expect(mocks.windowFactory.window.webContents.send).not.toHaveBeenCalled();
    });
});

describe("onCopyLogs()", () => {
    it("sets up IPC listener for copy logs request", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        expect(mocks.ipcMain.on).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.COPY_LOGS,
            expect.any(Function)
        );
    });

    it("calls callback and copies to clipboard when copy is requested", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const callback = vi.fn().mockReturnValue("Log content");
        manager.onCopyLogs(callback);

        // Simulate copy request from IPC
        const copyListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.COPY_LOGS)?.[0];
        copyListener?.({} as any);

        expect(callback).toHaveBeenCalled();
        expect(mocks.clipboard.writeText).toHaveBeenCalledWith("Log content");
    });

    it("sends success result back to window", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const callback = vi.fn().mockReturnValue("Log content");
        manager.onCopyLogs(callback);

        // Simulate copy request from IPC
        const copyListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.COPY_LOGS)?.[0];
        copyListener?.({} as any);

        expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.COPY_LOGS_RESULT,
            { success: true, logs: "Log content" }
        );
    });

    it("sends error result if callback throws", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const callback = vi.fn().mockImplementation(() => {
            throw new Error("Callback error");
        });
        manager.onCopyLogs(callback);

        // Simulate copy request from IPC
        const copyListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.COPY_LOGS)?.[0];
        copyListener?.({} as any);

        expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.COPY_LOGS_RESULT,
            { success: false, error: "Error: Callback error" }
        );
    });
});

describe("onRetry()", () => {
    it("sets up IPC listener for retry request", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        expect(mocks.ipcMain.on).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.RETRY,
            expect.any(Function)
        );
    });

    it("calls callback when retry is requested", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const callback = vi.fn();
        manager.onRetry(callback);

        // Simulate retry request from IPC
        const retryListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.RETRY)?.[0];
        retryListener?.({} as any);

        expect(callback).toHaveBeenCalled();
    });

    it("does not throw if callback is not registered", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        // Don't register callback, simulate retry request
        const retryListener = mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.RETRY)?.[0];

        expect(() => retryListener?.({} as any)).not.toThrow();
    });
});

describe("IPC listener cleanup", () => {
    it("removes copy logs listener on close", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        await manager.close();

        expect(mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.COPY_LOGS)).toBeUndefined();
        expect(mocks.ipcMain.removeListener).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.COPY_LOGS,
            expect.any(Function)
        );
    });

    it("removes retry listener on close", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        await manager.close();

        expect(mocks.ipcMain.listeners.get(SPLASH_IPC_CHANNELS.RETRY)).toBeUndefined();
        expect(mocks.ipcMain.removeListener).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.RETRY,
            expect.any(Function)
        );
    });

    it("does not duplicate listener removal when the window closes during creation", async () => {
        const windowFactory = createMockWindowFactory();
        const { deps, mocks } = createMockDeps({ windowFactory });
        const closeHandlers: Array<() => void> = [];
        windowFactory.window.on.mockImplementation((event: string, handler: () => void) => {
            if (event === "closed") closeHandlers.push(handler);
        });
        const manager = new SplashWindowManager(deps);
        await manager.create();
        expect(closeHandlers).toHaveLength(1);
        closeHandlers[0]!();
        closeHandlers[0]!();
        expect(mocks.ipcMain.listeners.size).toBe(0);
        expect(mocks.ipcMain.removeListener).toHaveBeenCalledTimes(4);
    });

    it("destroys the window and releases listeners when loading fails", async () => {
        const windowFactory = createMockWindowFactory();
        windowFactory.window.loadFile.mockRejectedValue(new Error("load failed"));
        const { deps, mocks } = createMockDeps({ windowFactory });
        const manager = new SplashWindowManager(deps);
        expect(await manager.create()).toBe(false);
        expect(windowFactory.window.destroy).toHaveBeenCalledOnce();
        expect(mocks.ipcMain.listeners.size).toBe(0);
    });
});

describe("error status with details", () => {
    it("sends error status with full details to window", async () => {
        const { deps, mocks } = createMockDeps();
        const manager = new SplashWindowManager(deps);
        await manager.create();

        const status: SplashStatus = {
            phase: "error",
            message: "Startup Error",
            error: {
                title: "Startup Error",
                message: "Failed to start",
                recoverable: true,
                suggestion: "Try restarting",
                logs: ["Log 1", "Log 2"],
                stderr: "Error output",
                exitCode: 1,
            },
        };
        manager.updateStatus(status);

        expect(mocks.windowFactory.window.webContents.send).toHaveBeenCalledWith(
            SPLASH_IPC_CHANNELS.STATUS_UPDATE,
            status
        );
    });
});
