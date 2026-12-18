import type { BrowserWindow } from "electron";
import { describe, expect, it, vi } from "vitest";
import { createMainWindowActivation, prepareMainWindow } from "../main-window";

function fixture() {
    let destroyed = false;
    const window = {
        isMinimized: () => true, restore: vi.fn(), show: vi.fn(), focus: vi.fn(),
        destroy: vi.fn(() => { destroyed = true; }), isDestroyed: () => destroyed,
    };
    const current = window as unknown as BrowserWindow;
    const options = {
        canActivate: vi.fn(() => true),
        getWindow: vi.fn<() => BrowserWindow | null>(() => null),
        getPresentation: vi.fn<() => { reveal: () => void } | undefined>(),
        create: vi.fn(async () => current),
        loadAndShow: vi.fn(async (_window: BrowserWindow) => {}),
        onFailure: vi.fn(),
    };
    return { window, current, options, activate: createMainWindowActivation(options) };
}

describe("initial window preparation", () => {
    it.each([false, true])("waits for both the hidden window and confirmed server with parallel=%s", async parallel => {
        const { current, window } = fixture();
        let created!: (window: BrowserWindow) => void;
        const create = () => new Promise<BrowserWindow>(resolve => { created = resolve; });
        let checked!: () => void;
        const check = vi.fn(() => new Promise<void>(resolve => { checked = resolve; }));
        const start = prepareMainWindow(create, check, parallel);
        expect(check).toHaveBeenCalledTimes(parallel ? 1 : 0);
        created(current);
        await Promise.resolve();
        expect(check).toHaveBeenCalledOnce();
        checked();
        await expect(start).resolves.toBe(current);
        expect(window.show).not.toHaveBeenCalled();
    });

    it("discards a window still being created when the server probe fails", async () => {
        const { current, window } = fixture();
        let created!: (window: BrowserWindow) => void;
        const start = prepareMainWindow(
            () => new Promise(resolve => { created = resolve; }),
            async () => { throw new Error("server rejected"); },
            true,
        );
        await Promise.resolve();
        created(current);
        await expect(start).rejects.toThrow("server rejected");
        expect(window.destroy).toHaveBeenCalledOnce();
        expect(window.show).not.toHaveBeenCalled();
    });
});

describe("main window activation", () => {
    it("leaves smoke, initial startup and runtime teardown to the process lifecycle", async () => {
        const { activate, options } = fixture();
        options.canActivate.mockReturnValue(false);
        await expect(activate()).resolves.toBeNull();
        expect(options.create).not.toHaveBeenCalled();
        expect(options.getWindow).not.toHaveBeenCalled();
    });

    it("restores and focuses an existing window without navigating or losing work", async () => {
        const { activate, window, options, current } = fixture();
        options.getWindow.mockReturnValue(current);
        await expect(activate()).resolves.toBe(current);
        expect(window.restore).toHaveBeenCalledOnce();
        expect(window.show).toHaveBeenCalledOnce();
        expect(window.focus).toHaveBeenCalledOnce();
        expect(options.loadAndShow).not.toHaveBeenCalled();
    });

    it("preserves companion presentation modes", async () => {
        const { activate, window, options, current } = fixture();
        options.getWindow.mockReturnValue(current);
        const reveal = vi.fn();
        options.getPresentation.mockReturnValue({ reveal });
        await activate("palette");
        expect(reveal).toHaveBeenCalledWith("palette");
        expect(window.show).not.toHaveBeenCalled();
    });

    it("coalesces concurrent activations until the replacement renderer has loaded", async () => {
        const { activate, window, options, current } = fixture();
        let done!: () => void;
        const pending = new Promise<void>(resolve => { done = resolve; });
        options.loadAndShow.mockReturnValue(pending);
        const first = activate();
        await Promise.resolve();
        options.getWindow.mockReturnValue(current);
        expect(activate()).toBe(first);
        expect(options.loadAndShow).toHaveBeenCalledWith(current);
        expect(window.show).not.toHaveBeenCalled();
        done();
        await expect(first).resolves.toBe(current);
        expect(options.create).toHaveBeenCalledOnce();
    });

    it("discards a partially loaded window and permits another activation", async () => {
        const { activate, window, options } = fixture();
        options.loadAndShow.mockRejectedValueOnce(new Error("fixture navigation failed"));
        await expect(activate()).resolves.toBeNull();
        expect(window.destroy).toHaveBeenCalledOnce();
        expect(options.onFailure).toHaveBeenCalledOnce();
        await activate();
        expect(options.create).toHaveBeenCalledTimes(2);
    });

    it("does not show a new renderer if shutdown has begun during creation", async () => {
        const { activate, window, options } = fixture();
        const request = activate();
        options.canActivate.mockReturnValue(false);
        await expect(request).resolves.toBeNull();
        expect(options.loadAndShow).not.toHaveBeenCalled();
        expect(window.destroy).toHaveBeenCalledOnce();
        expect(options.onFailure).not.toHaveBeenCalled();
    });
});
