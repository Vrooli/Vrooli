import { relaunchAppImage, relaunchTrial } from "./appimage-relaunch";
import type { OutgoingHttpHeaders } from "node:http";
import type { UpdateTrial } from "./update-trial";
import { randomUUID } from "node:crypto";
import { app, dialog, type BrowserWindow, type MessageBoxOptions } from "electron";
import type { TelemetryLevel } from "../telemetry/types";
import { createUpdateApplyTransition, type VerifiedUpdate } from "./update-apply";
import { installVerifiedAppImage } from "./appimage-install";
import {
    createUpdateStateWriter, markUpdateIntentApplying, writeUpdateIntent,
    type UpdateRecoveryFileSystem, type UpdateState, type UpdateStateName,
} from "./update-recovery";

// The generated entry supplies electron-updater. Tests use the same event
// boundary without loading Electron or opening a real release feed.
export interface DesktopUpdateClient {
    requestHeaders?: OutgoingHttpHeaders | null;
    autoInstallOnAppQuit: boolean;
    autoDownload: boolean;
    allowPrerelease: boolean;
    channel: string | null;
    on(event: "checking-for-update", listener: () => void): unknown;
    on(event: "update-available" | "update-downloaded", listener: (info: { version: string }) => void): unknown;
    on(event: "download-progress", listener: (progress: { percent: number }) => void): unknown;
    on(event: "error", listener: (error: Error) => void): unknown;
    quitAndInstall(silent: boolean, restart: boolean): void;
    checkForUpdatesAndNotify(): Promise<unknown>;
    checkForUpdates(): Promise<{ isUpdateAvailable?: boolean; updateInfo?: unknown } | null>;
}

interface DesktopUpdaterDependencies {
    trial?: UpdateTrial | undefined;
    appConfig: { ENABLE_AUTO_UPDATER: boolean; APP_ID: string; APP_VERSION: string };
    updateConfig: { PROVIDER: string; CHANNEL: string; SERVER_URL: string; AUTO_CHECK: boolean };
    isUpdateApplyTest: boolean;
    getMainWindow: () => BrowserWindow | null;
    getUpdater: () => DesktopUpdateClient;
    recoveryFS: UpdateRecoveryFileSystem;
    getUpdateIntentPath: () => string;
    getUpdateStatePath: () => string;
    installedExecutableDigest: () => Promise<string | undefined>;
    recordTelemetry: (event: string, details?: Record<string, unknown>, level?: TelemetryLevel) => Promise<void>;
}

export function createDesktopUpdater({
    trial, appConfig, updateConfig, isUpdateApplyTest, getMainWindow, getUpdater,
    recoveryFS, getUpdateIntentPath, getUpdateStatePath, installedExecutableDigest, recordTelemetry,
}: DesktopUpdaterDependencies) {
    const { APP_ID: applicationId, APP_VERSION: fromVersion } = appConfig;
    const { CHANNEL: channel, PROVIDER: provider } = updateConfig;
    const target = { applicationId, channel, platform: process.platform, arch: process.arch };
    // Windows needs a signed payload inventory and a native recovery trial
    // before electron-updater may even download a replacement.
    const windowsUpdateHeld = process.platform === "win32";
    const enabled = !windowsUpdateHeld && appConfig.ENABLE_AUTO_UPDATER && app.isPackaged && provider !== "none";
    let transition: ReturnType<typeof createUpdateApplyTransition> | undefined;
    let client: DesktopUpdateClient | undefined;
    let writer: ReturnType<typeof createUpdateStateWriter> | undefined;
    let checking = false;
    let pendingTrial = false;

    async function persistUpdateState(state: UpdateStateName, fields: Partial<UpdateState> = {}, required = false): Promise<void> {
        try {
            writer ??= createUpdateStateWriter(recoveryFS, getUpdateStatePath());
            await writer({ ...fields, schemaVersion: 1, state, observedAt: new Date().toISOString() });
        } catch (error) {
            await recordTelemetry("update_state_persist_failed", { state, error: String(error) }, "warn");
            if (required) throw error;
        }
    }

    async function prompt(options: MessageBoxOptions): Promise<number | undefined> {
        const window = getMainWindow();
        if (!window || window.isDestroyed()) return;
        try {
            const result = await dialog.showMessageBox(window, options);
            if (!window.isDestroyed() && getMainWindow() === window) return result.response;
        } catch {
            await recordTelemetry("update_dialog_unavailable", { channel }, "warn");
        }
        return undefined;
    }

    async function prepare({ version: toVersion, artifactRef }: VerifiedUpdate): Promise<void> {
        const marker = getUpdateIntentPath();
        const fromArtifactRef = await installedExecutableDigest();
        await writeUpdateIntent(recoveryFS, marker, {
            ...target, schemaVersion: 1, fromVersion, toVersion, requestedAt: new Date().toISOString(), nonce: randomUUID(),
            ...(fromArtifactRef && { fromArtifactRef }), toArtifactRef: artifactRef, state: "apply_pending",
        });
        const fields = { ...target, fromVersion, toVersion, artifactRef };
        await persistUpdateState("apply_pending", fields, true);
        await markUpdateIntentApplying(recoveryFS, marker);
        await persistUpdateState("applying", fields, true);
        await persistUpdateState("installing", {}, true);
        await recordTelemetry("update_apply_requested", { version: toVersion, channel, to_artifact_ref: artifactRef });
    }

    function onFailure(error: unknown) {
        void persistUpdateState("failed", { reason: String(error) });
        void recordTelemetry("update_apply_failed", { error: String(error) }, "error");
    }

    function setupAutoUpdater(): void {
        if (!enabled || client) return;
        const updater = getUpdater();
        client = updater;
        trial?.attach(updater);
        updater.autoDownload = true;
        // The default stable feed is latest-<platform>.yml. Explicitly
        // assigning stable would request a file electron-builder never emits.
        if (channel !== "stable") updater.channel = channel;
        if (provider === "github") updater.allowPrerelease = channel !== "stable";
        const install = createUpdateApplyTransition({
            updater, target: { ...target, serverURL: updateConfig.SERVER_URL }, prepare, onFailure,
            install: async (restart, update) => {
                if (update.trialId) {
                    if (!trial || !restart) throw new Error("Trial needs a supervised restart");
                    const staged = await trial.stage(update);
                    relaunchTrial(staged, options => app.relaunch(options));
                    app.quit();
                    return;
                }
                if (process.platform === "linux" && process.env.APPIMAGE) {
                    if (!update.downloadedFile) throw new Error("verified AppImage download path is unavailable");
                    // Replace the existing shortcut target atomically. The default
                    // AppImage installer can execute the new image before relaunch.
                    const successor = await installVerifiedAppImage({
                        currentPath: process.env.APPIMAGE,
                        downloadedFile: update.downloadedFile, artifactRef: update.artifactRef,
                    });
                    if (restart) relaunchAppImage(successor, options => app.relaunch(options));
                    app.quit();
                    return;
                }
                updater.quitAndInstall(!restart, restart);
            },
        });
        transition = install;
        let downloading = false;
        let confirmation = 0;
        updater.on("checking-for-update", () => {
            void recordTelemetry("update_check_started", { channel });
        });
        updater.on("update-available", (info) => {
            const version = typeof info.version === "string" ? info.version.trim() : "";
            if (!version || version === fromVersion) {
                void recordTelemetry("update_offer_rejected", { version, channel, reason: "invalid successor version" }, "warn");
                return;
            }
            downloading = false;
            void persistUpdateState("offered", { ...target, toVersion: version });
            void recordTelemetry("update_available", { version, channel, application_id: applicationId, platform: target.platform, arch: target.arch });
            void prompt({
                type: "info", title: "Update Available",
                message: `Version ${version} will download automatically.`, buttons: ["OK"],
            });
        });
        updater.on("error", () => {
            confirmation++;
            install.failed();
            void persistUpdateState("failed", { ...target, reason: "Update service error" });
            void recordTelemetry("update_error", { channel }, "error");
        });
        updater.on("download-progress", ({ percent }) => {
            if (downloading || !(percent > 0)) return;
            downloading = true;
            void persistUpdateState("downloading", target);
        });
        updater.on("update-downloaded", (info) => {
            if (install.phase === "applying" || install.phase === "installing") return;
            const ticket = ++confirmation;
            const result = install.downloaded(info);
            if (!result.ok) {
                void persistUpdateState("failed", { ...target, toVersion: info.version, reason: result.reason });
                void recordTelemetry("update_rejected", { version: info.version, channel, reason: result.reason }, "error");
                return;
            }
            pendingTrial = !!result.update.trialId;
            const { version, artifactRef } = result.update;
            void persistUpdateState("verified", { ...target, toVersion: version, artifactRef });
            void recordTelemetry("update_verified", {
                version, channel, application_id: applicationId, platform: target.platform, arch: target.arch, to_artifact_ref: artifactRef,
            });
            const restart = () => { void install.apply(true).catch(onFailure); };
            if (result.update.trialId) {
                // Never apply a trial silently at quit. The user must be present
                // for its first launch and can decline even after download.
                void prompt({
                    type: "question", title: "Try this update?",
                    message: `Restart to try version ${version}?`,
                    detail: "Save your work first. Your current app stays in place until the new version opens. This sends an anonymous startup result.",
                    buttons: ["Restart and Try", "Skip"], defaultId: 1, cancelId: 1,
                }).then(response => {
                    if (response === 0 && ticket === confirmation && trial?.enabled) restart();
                    else if (ticket === confirmation) install.failed();
                });
                return;
            }
            if (isUpdateApplyTest) { restart(); return; }
            void prompt({
                type: "info", title: "Update Ready", message: `Version ${version} is ready.`,
                detail: "Save your work before restarting. Choose Later to install when you quit.",
                buttons: ["Restart Now", "Later"], defaultId: 1, cancelId: 1,
            }).then((response) => {
                if (response === 0 && ticket === confirmation && install.phase === "pending") restart();
            });
        });
        if (updateConfig.AUTO_CHECK) setTimeout(() => {
            void updater.checkForUpdatesAndNotify().catch(() => recordTelemetry("update_check_failed", { channel }, "warn"));
        }, 3000);
    }

    async function checkForUpdatesManually(): Promise<void> {
        if (windowsUpdateHeld) {
            await prompt({
                type: "info", title: "Windows updates",
                message: "This version cannot update the desktop app automatically.",
                detail: "The app will stay open. No update was downloaded or installed.",
                buttons: ["OK"],
            });
            return;
        }
        if (!client || checking) return;
        checking = true;
        try {
            const result = await client.checkForUpdates();
            if (!result || (result.isUpdateAvailable === undefined && !result.updateInfo)) {
                throw new Error("Update service unavailable");
            }
            if (result.isUpdateAvailable === false) {
                await prompt({
                    type: "info", title: "No Updates", message: "You are running the latest version.", buttons: ["OK"],
                });
            }
        } catch {
            await prompt({
                type: "error", title: "Update Check Failed",
                message: "Could not check for updates. Check your connection and try again.", buttons: ["OK"],
            });
        } finally {
            checking = false;
        }
    }

    return {
        enabled, setupAutoUpdater, checkForUpdatesManually, persistUpdateState,
        beforeQuit: (event: { preventDefault(): void }) => pendingTrial && transition?.phase === "pending" ? false : transition?.beforeQuit(event) ?? false,
    };
}
