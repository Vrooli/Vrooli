import type { BrowserWindow } from "electron";
import type { PresentationController } from "./presentation";

type Mode = Parameters<PresentationController["reveal"]>[0];

// Once the runtime has supplied the trusted destination, a hidden window
// can be prepared during the server probe. Keep navigation outside this join.
export async function prepareMainWindow(
    create: () => Promise<BrowserWindow>,
    checkServer: () => Promise<void>,
    parallel: boolean,
): Promise<BrowserWindow> {
    if (!parallel) {
        const window = await create();
        await checkServer();
        return window;
    }
    const [window, server] = await Promise.allSettled([create(), checkServer()]);
    if (window.status === "rejected") throw window.reason;
    if (server.status === "rejected") {
        if (!window.value.isDestroyed()) window.value.destroy();
        throw server.reason;
    }
    return window.value;
}

interface WindowActivation {
    canActivate(): boolean;
    getWindow(): BrowserWindow | null;
    getPresentation(): Pick<PresentationController, "reveal"> | undefined;
    create(): Promise<BrowserWindow>;
    loadAndShow(window: BrowserWindow): Promise<void>;
    onFailure(): void;
}

// Dock, tray, single-instance and authentication callbacks all address the
// same renderer. A new window is not available until its document has loaded.
export function createMainWindowActivation(options: WindowActivation) {
    let opening: Promise<BrowserWindow | null> | undefined;
    async function reopen(mode: Mode): Promise<BrowserWindow | null> {
        let window: BrowserWindow | undefined;
        try {
            window = await options.create();
            if (options.canActivate()) await options.loadAndShow(window);
            if (!options.canActivate() || window.isDestroyed()) {
                if (!window.isDestroyed()) window.destroy();
                return null;
            }
            if (mode !== "expanded") options.getPresentation()?.reveal(mode);
            return window;
        } catch {
            // Never focus an uninitialized window on a subsequent activation.
            const failed = window ?? options.getWindow();
            if (failed && !failed.isDestroyed()) failed.destroy();
            if (options.canActivate()) options.onFailure();
            return null;
        }
    }

    return function activate(mode: Mode = "expanded"): Promise<BrowserWindow | null> {
        if (!options.canActivate()) return Promise.resolve(null);
        if (opening) return opening;
        const window = options.getWindow();
        if (window && !window.isDestroyed()) {
            const presentation = options.getPresentation();
            if (presentation) {
                presentation.reveal(mode);
            } else {
                if (window.isMinimized()) window.restore();
                window.show();
                window.focus();
            }
            return Promise.resolve(window);
        }
        opening = reopen(mode).finally(() => { opening = undefined; });
        return opening;
    };
}
