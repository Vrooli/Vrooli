import { expect, it, vi } from "vitest";
import { createDesktopUpdater } from "../desktop-updater";

const { updater, handlers } = vi.hoisted(() => {
    const handlers = new Map<string, (info: unknown) => void>();
    return {
        handlers,
        updater: {
            autoInstallOnAppQuit: true,
            on: (event: string, handler: (info: unknown) => void) => handlers.set(event, handler),
            quitAndInstall: vi.fn(),
        },
    };
});

vi.mock("electron", () => ({ app: { isPackaged: true }, dialog: {}, autoUpdater: {} }));
vi.mock("electron-updater", () => ({ autoUpdater: updater }));

it("routes ordinary quit through verified update application and records intent before install", async () => {
    const files = new Map<string, string>();
    let filesAtInstall: Map<string, string> | undefined;
    updater.quitAndInstall.mockImplementation(() => {
        filesAtInstall = new Map(files);
    });
    const desktop = createDesktopUpdater({
        appConfig: { ENABLE_AUTO_UPDATER: true, APP_ID: "fixture", APP_VERSION: "1.0.0" },
        updateConfig: { PROVIDER: "generic", CHANNEL: "stable", SERVER_URL: "https://fixture.invalid", AUTO_CHECK: false },
        getMainWindow: () => null,
        isUpdateApplyTest: false,
        recoveryFS: {
            async readFile(path) {
                if (!files.has(path)) throw Object.assign(new Error("fixture file missing"), { code: "ENOENT" });
                return files.get(path)!;
            },
            async writeFile(path, content) { files.set(path, content); },
        },
        getUpdateIntentPath: () => "intent",
        getUpdateStatePath: () => "state",
        installedExecutableDigest: async () => "sha256:fixture-predecessor",
        recordTelemetry: async () => {},
    });
    desktop.setupAutoUpdater();
    expect(updater.autoInstallOnAppQuit).toBe(false);
    const quit = { preventDefault: vi.fn() };
    handlers.get("update-downloaded")?.({ version: "1.1.0" });
    expect(desktop.beforeQuit(quit)).toBe(false);
    expect(updater.quitAndInstall).not.toHaveBeenCalled();

    handlers.get("update-available")?.({ version: "1.1.0" });
    handlers.get("update-downloaded")?.({ version: "1.1.0", sha512: "fixture-successor" });
    expect(desktop.beforeQuit(quit)).toBe(true);
    expect(quit.preventDefault).toHaveBeenCalledOnce();
    await vi.waitFor(() => expect(updater.quitAndInstall.mock.calls).toEqual([[true, false]]));
    expect(JSON.parse(filesAtInstall?.get("intent") ?? "").state).toBe("applying");
    expect(JSON.parse(filesAtInstall?.get("state") ?? "").state).toBe("installing");
});
