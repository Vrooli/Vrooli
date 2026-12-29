import { EventEmitter } from "node:events";
import type { BrowserWindow } from "electron";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createDesktopUpdater, type DesktopUpdateClient } from "../desktop-updater";

const { application, show } = vi.hoisted(() => ({
    application: { isPackaged: true, quit: vi.fn(), relaunch: vi.fn() },
    show: vi.fn<(window: unknown, options?: unknown) => Promise<{ response: number }>>(),
}));
vi.mock("electron", () => ({ app: application, dialog: { showMessageBox: show } }));

class UpdateFixture extends EventEmitter implements DesktopUpdateClient {
    autoInstallOnAppQuit = true;
    autoDownload = false;
    allowPrerelease = false;
    channel: string | null = null;
    quitAndInstall = vi.fn();
    checkForUpdatesAndNotify = vi.fn(async () => null);
    checkForUpdates = vi.fn<DesktopUpdateClient["checkForUpdates"]>().mockResolvedValue(null);
}

function fixture(options: {
    enabled?: boolean; provider?: string; channel?: string; auto?: boolean; confirm?: boolean;
    visible?: boolean; initialState?: Record<string, unknown>;
} = {}) {
    const updater = new UpdateFixture();
    const files = new Map<string, string>();
    if (options.initialState) files.set("state", JSON.stringify(options.initialState));
    const progress = vi.fn();
    const window = { isDestroyed: () => false, setProgressBar: progress } as unknown as BrowserWindow;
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
    return { desktop, updater, getUpdater, files, events, writeFile, progress };
}

const offer = { version: "1.1.0", sha512: "fixture-successor" };

function shownOptions(call: unknown[] | undefined): Record<string, unknown> {
    return ((call?.[1] ?? call?.[0]) ?? {}) as Record<string, unknown>;
}

function titleOf(call: unknown[]): string | undefined {
    return typeof shownOptions(call).title === "string" ? shownOptions(call).title as string : undefined;
}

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
            const detail = String(shownOptions(show.mock.calls[0]).detail);
            expect(detail).toContain("Installed version: 1.0.0");
            expect(detail).toContain("No update was downloaded or installed");
            expect(detail).toContain("Safe next step:");
            expect(desktop.beforeQuit({ preventDefault: vi.fn() })).toBe(false);
            expect(updater.quitAndInstall).not.toHaveBeenCalled();
        } finally {
            Object.defineProperty(process, "platform", platform);
        }
    });

    it("explains a held Windows update with verified recovery facts and no install", async () => {
        const platform = Object.getOwnPropertyDescriptor(process, "platform")!;
        try {
            Object.defineProperty(process, "platform", { value: "win32" });
            const { desktop, getUpdater, updater, progress } = fixture({
                enabled: true, visible: true,
                initialState: {
                    schemaVersion: 1, state: "verified", applicationId: "fixture", channel: "stable",
                    platform: "win32", arch: process.arch, fromVersion: "1.0.0", toVersion: "1.1.0",
                    artifactRef: "sha512:verified-artifact", observedAt: "2026-12-29T00:00:00.000Z",
                },
            });
            desktop.setupAutoUpdater();
            await desktop.checkForUpdatesManually();
            expect(getUpdater).not.toHaveBeenCalled();
            const options = shownOptions(show.mock.calls[0]);
            expect(options.title).toBe("Windows updates");
            expect(String(options.message)).toContain("1.1.0");
            expect(String(options.message)).toContain("stable");
            const detail = String(options.detail);
            expect(detail).toContain("Installed version: 1.0.0");
            expect(detail).toContain("verified");
            expect(detail).toContain("sha512:verified-artifact");
            expect(detail).toContain("2026-12-29T00:00:00.000Z");
            expect(detail).toContain("No update was downloaded or installed");
            expect(detail).toContain("hold");
            expect(updater.quitAndInstall).not.toHaveBeenCalled();
            expect(progress).not.toHaveBeenCalled();
        } finally {
            Object.defineProperty(process, "platform", platform);
        }
    });

    it("keeps Help > Check for Updates honest for private builds without a verified source", async () => {
        const none = fixture({ provider: "none", auto: true, visible: true });
        none.desktop.setupAutoUpdater();
        await none.desktop.checkForUpdatesManually();
        const noneOptions = shownOptions(show.mock.calls[0]);
        expect(noneOptions.title).toBe("Updates Unavailable");
        expect(String(noneOptions.message)).toContain("verified update source");
        const noneDetail = String(noneOptions.detail);
        expect(noneDetail).toContain("Installed version: 1.0.0");
        expect(noneDetail).toContain("Safe next step:");
        expect(noneDetail).toContain("No update was downloaded or installed");
        expect(none.getUpdater).not.toHaveBeenCalled();
        expect(none.updater.quitAndInstall).not.toHaveBeenCalled();

        show.mockReset();
        const disabled = fixture({ enabled: false, auto: true, visible: true });
        await disabled.desktop.checkForUpdatesManually();
        const disabledOptions = shownOptions(show.mock.calls[0]);
        expect(disabledOptions.title).toBe("Updates Unavailable");
        expect(String(disabledOptions.message)).toContain("disabled");
        expect(String(disabledOptions.detail)).toContain("Installed version: 1.0.0");
        expect(String(disabledOptions.detail)).toContain("Safe next step:");
        expect(disabled.getUpdater).not.toHaveBeenCalled();
    });

    it.each([
        { enabled: false }, { provider: "none" }, { packaged: false },
    ])("never initializes a release feed for %o", async (options) => {
        application.isPackaged = !("packaged" in options);
        const { desktop, getUpdater, updater, progress } = fixture({ ...options, auto: true, visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        await desktop.checkForUpdatesManually();
        expect(desktop.enabled).toBe(false);
        expect(getUpdater).not.toHaveBeenCalled();
        expect(progress).not.toHaveBeenCalled();
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
        const dialog = shownOptions(show.mock.calls[0]);
        expect(dialog.title).toBe("Updates Unavailable");
        expect(String(dialog.detail)).toContain("Installed version: 1.0.0");
        expect(String(dialog.detail)).toContain("Safe next step:");
    });

    it("shows a checking state, avoids duplicate checks, and reports the verified current channel", async () => {
        const { desktop, updater, progress } = fixture({ visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        let resolveCheck!: (result: { isUpdateAvailable: boolean; updateInfo?: unknown }) => void;
        updater.checkForUpdates.mockImplementation(() => new Promise(resolve => { resolveCheck = resolve; }));
        const first = desktop.checkForUpdatesManually();
        expect(progress).toHaveBeenCalledWith(2);
        await vi.waitFor(() => expect(updater.checkForUpdates).toHaveBeenCalledOnce());
        await desktop.checkForUpdatesManually();
        expect(updater.checkForUpdates).toHaveBeenCalledOnce();
        expect(show.mock.calls.some(call => titleOf(call) === "Checking for Updates")).toBe(true);
        resolveCheck({ isUpdateAvailable: false, updateInfo: { version: "1.0.0" } });
        await first;
        expect(progress.mock.calls.at(-1)).toEqual([-1]);
        const current = show.mock.calls.find(call => titleOf(call) === "No Updates");
        expect(current).toBeDefined();
        const options = shownOptions(current);
        expect(String(options.message)).toContain("Version 1.0.0 is current on the stable channel");
        expect(String(options.detail)).toContain("Installed version: 1.0.0");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("reports an available update on the verified channel without installing it", async () => {
        const { desktop, updater } = fixture({ visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockResolvedValue({
            isUpdateAvailable: true,
            updateInfo: {
                version: "1.1.0", sha512: "abc123",
                vrooli: {
                    applicationId: "fixture", channel: "stable",
                    platform: process.platform === "win32" ? "win" : process.platform,
                    arch: process.arch, artifactRef: "sha512:abc123",
                },
            },
        });
        await desktop.checkForUpdatesManually();
        const available = show.mock.calls.find(call => titleOf(call) === "Update Available");
        expect(available).toBeDefined();
        const options = shownOptions(available);
        expect(String(options.message)).toContain("Version 1.1.0 is available on the stable channel");
        expect(String(options.detail)).toContain("Installed version: 1.0.0");
        expect(String(options.detail)).toContain("asked before anything is installed");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("rejects an offer whose verified channel does not match the configured channel", async () => {
        const { desktop, updater, files } = fixture({ visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockResolvedValue({
            isUpdateAvailable: true,
            updateInfo: {
                version: "1.1.0", sha512: "abc123",
                vrooli: {
                    applicationId: "fixture", channel: "beta",
                    platform: process.platform === "win32" ? "win" : process.platform,
                    arch: process.arch, artifactRef: "sha512:abc123",
                },
            },
        });
        await desktop.checkForUpdatesManually();
        expect(show.mock.calls.some(call => titleOf(call) === "Update Available")).toBe(false);
        const failed = show.mock.calls.find(call => titleOf(call) === "Update Check Failed");
        expect(failed).toBeDefined();
        const detail = String(shownOptions(failed).detail);
        expect(detail).toContain("verified stable release channel");
        expect(detail).toContain("Installed version: 1.0.0");
        expect(detail).toContain("No update was downloaded or installed");
        expect(JSON.parse(files.get("state") ?? "{}").state).toBe("failed");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("reports offline and error states with installed version, next step, and no credential leakage", async () => {
        const { desktop, updater, events } = fixture({ visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockRejectedValueOnce(
            Object.assign(new Error("getaddrinfo ENOTFOUND secret.example?token=super-secret"), { code: "ENOTFOUND" }),
        );
        await desktop.checkForUpdatesManually();
        const offline = show.mock.calls.find(call => titleOf(call) === "Update Check Failed");
        expect(offline).toBeDefined();
        expect(String(shownOptions(offline).message)).toContain("offline");
        expect(String(shownOptions(offline).detail)).toContain("Installed version: 1.0.0");
        expect(String(shownOptions(offline).detail)).toContain("Safe next step:");
        expect(JSON.stringify(show.mock.calls)).not.toContain("super-secret");
        expect(JSON.stringify(events.mock.calls)).not.toContain("super-secret");

        show.mockReset();
        show.mockResolvedValue({ response: 0 });
        updater.checkForUpdates.mockRejectedValueOnce(new Error("boom token=super-secret"));
        await desktop.checkForUpdatesManually();
        const failed = show.mock.calls.find(call => titleOf(call) === "Update Check Failed");
        expect(failed).toBeDefined();
        expect(String(shownOptions(failed).message)).toBe("Could not check for updates.");
        expect(String(shownOptions(failed).detail)).toContain("Installed version: 1.0.0");
        expect(JSON.stringify(show.mock.calls)).not.toContain("super-secret");
        expect(JSON.stringify(events.mock.calls)).not.toContain("super-secret");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("shows previous recovery facts without claiming an update is current or installing it", async () => {
        const { desktop, updater } = fixture({
            visible: true,
            initialState: {
                schemaVersion: 1, state: "recovering", applicationId: "fixture", channel: "stable",
                platform: process.platform, arch: process.arch, fromVersion: "1.0.0", toVersion: "1.1.0",
                artifactRef: "sha512:recovery-artifact", observedAt: "2026-12-29T00:00:00.000Z",
            },
        });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        updater.checkForUpdates.mockResolvedValue({ isUpdateAvailable: false, updateInfo: { version: "1.0.0" } });
        await desktop.checkForUpdatesManually();
        const detail = String(shownOptions(show.mock.calls.find(call => titleOf(call) === "No Updates")).detail);
        expect(detail).toContain("Previous update to version 1.1.0 on the stable channel is recorded as recovering");
        expect(detail).toContain("sha512:recovery-artifact");
        expect(detail).toContain("Installed version: 1.0.0");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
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

    it("routes ordinary quit through verified update application only after explicit Later consent", async () => {
        vi.stubEnv("APPIMAGE", "");
        const { desktop, updater, files } = fixture({ visible: true });
        let filesAtInstall: Map<string, string> | undefined;
        updater.quitAndInstall.mockImplementation(() => { filesAtInstall = new Map(files); });
        show.mockImplementation(async (...args: unknown[]) => {
            const options = shownOptions(args);
            return { response: options.title === "Update Ready" ? 1 : 0 };
        });
        desktop.setupAutoUpdater();
        expect(updater.autoInstallOnAppQuit).toBe(false);
        expect(updater.channel).toBeNull();
        updater.emit("update-available", offer);
        updater.emit("download-progress", { percent: 1 });
        updater.emit("download-progress", { percent: 45 });
        updater.emit("update-downloaded", offer);
        await vi.waitFor(() => expect(show.mock.calls.some(call => titleOf(call) === "Update Ready")).toBe(true));
        await new Promise(resolve => setImmediate(resolve));
        const ready = shownOptions(show.mock.calls.find(call => titleOf(call) === "Update Ready"));
        expect(String(ready.message)).toContain("Version 1.1.0 is ready on the stable channel");
        expect(String(ready.detail)).toContain("Installed version: 1.0.0");
        expect(String(ready.detail)).toContain("No update installs until you choose");
        const quit = { preventDefault: vi.fn() };
        expect(desktop.beforeQuit(quit)).toBe(true);
        expect(quit.preventDefault).toHaveBeenCalledOnce();
        await vi.waitFor(() => expect(updater.quitAndInstall.mock.calls).toEqual([[true, false]]));
        expect(JSON.parse(filesAtInstall?.get("intent") ?? "")).toMatchObject({
            state: "applying", fromArtifactRef: "sha256:fixture-predecessor", toArtifactRef: "sha512:fixture-successor",
        });
        expect(JSON.parse(filesAtInstall?.get("state") ?? "").state).toBe("installing");
    });

    it("does not install a verified update on quit without an explicit consent answer", async () => {
        const { desktop, updater } = fixture({ visible: true });
        show.mockResolvedValue(undefined as unknown as { response: number });
        desktop.setupAutoUpdater();
        updater.emit("update-downloaded", offer);
        await vi.waitFor(() => expect(show.mock.calls.some(call => titleOf(call) === "Update Ready")).toBe(true));
        await new Promise(resolve => setImmediate(resolve));
        const quit = { preventDefault: vi.fn() };
        expect(desktop.beforeQuit(quit)).toBe(false);
        expect(quit.preventDefault).not.toHaveBeenCalled();
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
    });

    it("reports an unverified download without installing it", async () => {
        const { desktop, updater } = fixture({ visible: true });
        show.mockResolvedValue({ response: 0 });
        desktop.setupAutoUpdater();
        updater.emit("update-available", offer);
        updater.emit("update-downloaded", { version: "1.1.0" });
        await vi.waitFor(() => expect(show.mock.calls.some(call => titleOf(call) === "Update Not Installed")).toBe(true));
        const failed = shownOptions(show.mock.calls.find(call => titleOf(call) === "Update Not Installed"));
        expect(String(failed.message)).toContain("could not be verified");
        expect(String(failed.detail)).toContain("Installed version: 1.0.0");
        expect(String(failed.detail)).toContain("No update was installed");
        expect(updater.quitAndInstall).not.toHaveBeenCalled();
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
        expect(updater.checkForUpdates).toHaveBeenCalledOnce();
        expect(updater.checkForUpdatesAndNotify).not.toHaveBeenCalled();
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
        expect(show.mock.calls.some(call => titleOf(call) === "No Updates")).toBe(false);
    });

    it("never treats a restart answer about one download as consent for its replacement", async () => {
        vi.stubEnv("APPIMAGE", "");
        const { desktop, updater } = fixture({ visible: true });
        desktop.setupAutoUpdater();
        const resolvers: Array<(value: { response: number }) => void> = [];
        show.mockImplementation(() => new Promise(resolve => { resolvers.push(resolve); }));
        updater.emit("update-downloaded", offer);
        await vi.waitFor(() => expect(resolvers).toHaveLength(1));
        updater.emit("update-downloaded", { version: "1.2.0", sha512: "new-candidate" });
        await vi.waitFor(() => expect(resolvers).toHaveLength(2));
        resolvers[0]?.({ response: 0 });
        await new Promise(resolve => setImmediate(resolve));
        const quit = { preventDefault: vi.fn() };
        expect(desktop.beforeQuit(quit)).toBe(false);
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
