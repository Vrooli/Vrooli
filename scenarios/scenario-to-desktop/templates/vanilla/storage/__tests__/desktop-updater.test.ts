import { EventEmitter } from "node:events";
import type { BrowserWindow } from "electron";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createDesktopUpdater, type DesktopUpdateClient } from "../desktop-updater";

const { application, show } = vi.hoisted(() => ({
    application: { isPackaged: true, quit: vi.fn(), relaunch: vi.fn() },
    show: vi.fn<() => Promise<{ response: number }>>(),
}));
vi.mock("electron", () => ({ app: application, dialog: { showMessageBox: show } }));

class UpdateFixture extends EventEmitter implements DesktopUpdateClient {
    autoInstallOnAppQuit = true;
    autoDownload = false;
    allowPrerelease = false;
    channel: string | null = null;
    quitAndInstall = vi.fn();
    checkForUpdatesAndNotify = vi.fn(async () => null);
    checkForUpdates = vi.fn<DesktopUpdateClient["checkForUpdates"]>();
}

function fixture(options: { enabled?: boolean; provider?: string; channel?: string; auto?: boolean; confirm?: boolean; visible?: boolean } = {}) {
    const updater = new UpdateFixture();
    const files = new Map<string, string>();
    const window = { isDestroyed: () => false } as BrowserWindow;
    const getUpdater = vi.fn(() => updater);
    const events = vi.fn(async () => {});
    const writeFile = vi.fn(async (file: string, content: string) => { files.set(file, content); });
    const desktop = createDesktopUpdater({
        appConfig: { ENABLE_AUTO_UPDATER: options.enabled ?? true, APP_ID: "fixture", APP_VERSION: "1.0.0" },
        updateConfig: {
            PROVIDER: options.provider ?? "generic", CHANNEL: options.channel ?? "stable",
            SERVER_URL: "https://fixture.invalid", AUTO_CHECK: options.auto ?? false,
        },
        getMainWindow: () => options.visible ? window : null,
        getUpdater, isUpdateApplyTest: options.confirm ?? false,
        recoveryFS: {
            async readFile(path) {
                const data = files.get(path);
                if (data === undefined) throw Object.assign(new Error("fixture file missing"), { code: "ENOENT" });
                return data;
            },
            writeFile,
        },
        getUpdateIntentPath: () => "intent", getUpdateStatePath: () => "state",
        installedExecutableDigest: async () => "sha256:fixture-predecessor", recordTelemetry: events,
    });
    return { desktop, updater, getUpdater, files, events, writeFile };
}

const offer = { version: "1.1.0", sha512: "fixture-successor" };
afterEach(() => {
    application.isPackaged = true;
    show.mockReset();
    vi.useRealTimers();
    vi.unstubAllEnvs();
});

describe("the generated shell updater", () => {
    it("defers Windows downloads until a signed inventory and native recovery are available", async () => {
        const platform = Object.getOwnPropertyDescriptor(process, "platform")!;
        try {
            Object.defineProperty(process, "platform", { value: "win32" });
            const { desktop, getUpdater, updater } = fixture({ enabled: true, auto: true, visible: true });
            desktop.setupAutoUpdater();
            await desktop.checkForUpdatesManually();
            expect(desktop.enabled).toBe(false);
            expect(getUpdater).not.toHaveBeenCalled();
            expect(show).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({
                title: "Windows updates", detail: expect.stringContaining("The app will stay open"),
            }));
            expect(desktop.beforeQuit({ preventDefault: vi.fn() })).toBe(false);
            expect(updater.quitAndInstall).not.toHaveBeenCalled();
        } finally {
            Object.defineProperty(process, "platform", platform);
        }
    });

    it("never installs a trial on ordinary quit or without consent", async () => {
        const { desktop, updater } = fixture({ visible: true });
        desktop.setupAutoUpdater();
        show.mockResolvedValueOnce({ response: 0 });
        updater.emit("update-downloaded", { ...offer, vrooli: { trialId: "73" } });
        const quit = { preventDefault: vi.fn() };
        expect(desktop.beforeQuit(quit)).toBe(false);
        await vi.waitFor(() => expect(show).toHaveBeenCalledOnce());
        expect(quit.preventDefault).not.toHaveBeenCalled();
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("routes ordinary quit through verified update application and records intent before install", async () => {
        vi.stubEnv("APPIMAGE", "");
        const { desktop, updater, files } = fixture();
        let filesAtInstall: Map<string, string> | undefined;
        updater.quitAndInstall.mockImplementation(() => { filesAtInstall = new Map(files); });
        desktop.setupAutoUpdater();
        expect(updater.autoInstallOnAppQuit).toBe(false);
        expect(updater.channel).toBeNull();
        const quit = { preventDefault: vi.fn() };
        updater.emit("update-downloaded", { version: "1.1.0" });
        expect(desktop.beforeQuit(quit)).toBe(false);
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
        updater.emit("update-available", offer);
        updater.emit("download-progress", { percent: 1 });
        updater.emit("download-progress", { percent: 45 });
        updater.emit("update-downloaded", offer);
        expect(desktop.beforeQuit(quit)).toBe(true);
        expect(quit.preventDefault).toHaveBeenCalledOnce();
        await vi.waitFor(() => expect(updater.quitAndInstall.mock.calls).toEqual([[true, false]]));
        expect(JSON.parse(filesAtInstall?.get("intent") ?? "")).toMatchObject({
            state: "applying", fromArtifactRef: "sha256:fixture-predecessor", toArtifactRef: "sha512:fixture-successor",
        });
        expect(JSON.parse(filesAtInstall?.get("state") ?? "").state).toBe("installing");
    });

    it.each([
        { enabled: false }, { provider: "none" }, { packaged: false },
    ])("never initializes a release feed for %o", async (options) => {
        application.isPackaged = !("packaged" in options);
        const { desktop, getUpdater } = fixture({ ...options, auto: true });
        desktop.setupAutoUpdater();
        await desktop.checkForUpdatesManually();
        expect(desktop.enabled).toBe(false);
        expect(getUpdater).not.toHaveBeenCalled();
    });

    it("installs one listener set and one automatic timer using the configured channel", async () => {
        vi.useFakeTimers();
        const { desktop, updater } = fixture({ provider: "github", channel: "beta", auto: true });
        desktop.setupAutoUpdater();
        desktop.setupAutoUpdater();
        expect(updater.listenerCount("update-downloaded")).toBe(1);
        expect(updater.channel).toBe("beta");
        expect(updater.allowPrerelease).toBe(true);
        await vi.advanceTimersByTimeAsync(3000);
        expect(updater.checkForUpdatesAndNotify).toHaveBeenCalledOnce();
    });

    it("recognizes the current release even when the provider returns updateInfo", async () => {
        const { desktop, updater } = fixture({ visible: true });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockResolvedValue({ isUpdateAvailable: false, updateInfo: { version: "1.0.0" } });
        show.mockResolvedValue({ response: 0 });
        await desktop.checkForUpdatesManually();
        expect(show).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ title: "No Updates" }));
    });

    it("does not claim to be up to date when the provider is unreachable", async () => {
        const { desktop, updater } = fixture({ visible: true });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockResolvedValue(null);
        show.mockResolvedValue({ response: 0 });
        await desktop.checkForUpdatesManually();
        expect(show).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ title: "Update Check Failed" }));
    });

    it("never treats a restart answer about one download as consent for its replacement", async () => {
        vi.stubEnv("APPIMAGE", "");
        const { desktop, updater } = fixture({ visible: true });
        desktop.setupAutoUpdater();
        let accept!: () => void;
        show.mockResolvedValue({ response: 1 }).mockResolvedValueOnce({ response: 0 })
            .mockImplementationOnce(() => new Promise(resolve => { accept = () => resolve({ response: 0 }); }));
        updater.emit("update-available", offer);
        updater.emit("update-downloaded", offer);
        updater.emit("update-available", { version: "1.2.0" });
        updater.emit("update-downloaded", { version: "1.2.0", sha512: "new-candidate" });
        accept();
        await new Promise(resolve => setImmediate(resolve));
        expect(show).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({
            title: "Update Ready", cancelId: 1, defaultId: 1,
        }));
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("does not install when the recovery marker cannot be persisted", async () => {
        vi.stubEnv("APPIMAGE", "");
        const { desktop, updater, writeFile, events } = fixture({ confirm: true });
        writeFile.mockImplementation(async (file) => { if (file === "intent") throw new Error("write failed"); });
        desktop.setupAutoUpdater();
        updater.emit("update-available", offer);
        updater.emit("update-downloaded", offer);
        await vi.waitFor(() => expect(events).toHaveBeenCalledWith("update_apply_failed", expect.anything(), "error"));
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
        expect(desktop.beforeQuit({ preventDefault: vi.fn() })).toBe(false);
    });
});
