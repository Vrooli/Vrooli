import { randomUUID } from "node:crypto";
import { app, autoUpdater as electronAutoUpdater, dialog, type BrowserWindow } from "electron";
import { autoUpdater } from "electron-updater";
import type { TelemetryLevel } from "../telemetry/types";
import { createUpdateApplyTransition } from "./update-apply";
import { createUpdateStateWriter, markUpdateIntentApplying, writeUpdateIntent, type UpdateRecoveryFileSystem, type UpdateState, type UpdateStateName } from "./update-recovery";

interface DesktopUpdaterDependencies {
    appConfig: { ENABLE_AUTO_UPDATER: boolean; APP_ID: string; APP_VERSION: string };
    updateConfig: { PROVIDER: string; CHANNEL: string; SERVER_URL: string; AUTO_CHECK: boolean };
    isUpdateApplyTest: boolean;
    getMainWindow(): BrowserWindow | null;
    recoveryFS: UpdateRecoveryFileSystem;
    getUpdateIntentPath(): string;
    getUpdateStatePath(): string;
    installedExecutableDigest(): Promise<string | undefined>;
    recordTelemetry(event: string, details?: Record<string, unknown>, level?: TelemetryLevel): Promise<void>;
}

export function createDesktopUpdater({
    appConfig: APP_CONFIG, updateConfig: UPDATE_CONFIG, isUpdateApplyTest, getMainWindow,
    recoveryFS, getUpdateIntentPath, getUpdateStatePath, installedExecutableDigest, recordTelemetry,
}: DesktopUpdaterDependencies) {
    let updateApplyTransition: ReturnType<typeof createUpdateApplyTransition> | undefined;

    let updateStateWriter: ReturnType<typeof createUpdateStateWriter> | undefined;
    async function persistUpdateState(state: UpdateStateName, fields: Partial<UpdateState> = {}, required = false): Promise<void> {
        try {
            updateStateWriter ??= createUpdateStateWriter(recoveryFS, getUpdateStatePath());
            await updateStateWriter({
                ...fields,
                schemaVersion: 1,
                state,
                observedAt: new Date().toISOString(),
            });
        } catch (error) {
            await recordTelemetry("update_state_persist_failed", { state, error: String(error) }, "warn");
            if (required) throw error;
        }
    }

    function setupAutoUpdater(): void {
        if (!APP_CONFIG.ENABLE_AUTO_UPDATER || !app.isPackaged || UPDATE_CONFIG.PROVIDER === "none") { console.log("[Desktop App] Auto-updater disabled"); return; }
        autoUpdater.logger = console;
        autoUpdater.autoDownload = true;

        // electron-updater resolves its default stable feed as latest-<platform>.yml.
        // Assigning "stable" explicitly changes that lookup to stable-<platform>.yml,
        // which electron-builder does not emit for its normal stable channel.
        if (UPDATE_CONFIG.CHANNEL !== "stable") autoUpdater.channel = UPDATE_CONFIG.CHANNEL;
        if (UPDATE_CONFIG.PROVIDER === "github") autoUpdater.allowPrerelease = UPDATE_CONFIG.CHANNEL !== "stable";
        console.log(`[Desktop App] Auto-updater configured: Provider=${UPDATE_CONFIG.PROVIDER}, Channel=${UPDATE_CONFIG.CHANNEL}`);
        autoUpdater.on("checking-for-update", () => { console.log("[Desktop App] Checking for update..."); recordTelemetry("update_check_started", { channel: UPDATE_CONFIG.CHANNEL }); });
        autoUpdater.on("update-available", info => {
            const version = String(info.version || "").trim();
            if (!version || version === APP_CONFIG.APP_VERSION) {
                void recordTelemetry("update_offer_rejected", { version, channel: UPDATE_CONFIG.CHANNEL, reason: "invalid successor version" }, "warn");
                return;
            }
            void persistUpdateState("offered", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch, toVersion: version });
            console.log("[Desktop App] Update available:", version);
            void recordTelemetry("update_available", { version, channel: UPDATE_CONFIG.CHANNEL, application_id: APP_CONFIG.APP_ID, platform: process.platform, arch: process.arch });
            const mainWindow = getMainWindow();
            if (mainWindow && !mainWindow.isDestroyed()) void dialog.showMessageBox(mainWindow, { type: "info", title: "Update Available", message: `A new version (${version}) is available and will be downloaded automatically.`, buttons: ["OK"] });
        });
        autoUpdater.on("update-not-available", info => { console.log("[Desktop App] Already on latest version:", info.version); });
        autoUpdater.on("error", err => { updateApplyTransition?.failed(); console.error("[Desktop App] Update error:", err.message); void persistUpdateState("failed", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, reason: err.message }); void recordTelemetry("update_error", { error: err.message, channel: UPDATE_CONFIG.CHANNEL }); });
        autoUpdater.on("download-progress", progressObj => { console.log(`[Desktop App] Download progress: ${Math.round(progressObj.percent)}%`); if (progressObj.percent > 0) void persistUpdateState("downloading", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch }); });
        updateApplyTransition = createUpdateApplyTransition({
            updater: autoUpdater,
            target: { applicationId: APP_CONFIG.APP_ID, serverURL: UPDATE_CONFIG.SERVER_URL, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch },
            prepare: async update => {
                const markerPath = getUpdateIntentPath();
                await writeUpdateIntent(recoveryFS, markerPath, {
                    schemaVersion: 1,
                    fromVersion: APP_CONFIG.APP_VERSION,
                    toVersion: update.version,
                    requestedAt: new Date().toISOString(),
                    nonce: randomUUID(),
                    applicationId: APP_CONFIG.APP_ID,
                    channel: UPDATE_CONFIG.CHANNEL,
                    platform: process.platform,
                    arch: process.arch,
                    fromArtifactRef: await installedExecutableDigest(),
                    toArtifactRef: update.artifactRef,
                    state: "apply_pending",
                });
                await persistUpdateState("apply_pending", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch, fromVersion: APP_CONFIG.APP_VERSION, toVersion: update.version, artifactRef: update.artifactRef }, true);
                await markUpdateIntentApplying(recoveryFS, markerPath);
                await persistUpdateState("applying", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch, fromVersion: APP_CONFIG.APP_VERSION, toVersion: update.version, artifactRef: update.artifactRef }, true);
                await persistUpdateState("installing", {}, true);
                await recordTelemetry("update_apply_requested", { version: update.version, channel: UPDATE_CONFIG.CHANNEL, to_artifact_ref: update.artifactRef });
            },
            install: restart => {
                autoUpdater.autoRunAppAfterInstall = restart;
                // AppImageUpdater replaces the file but its default restart drops
                // argv, including a selected user-data-dir. Electron owns the
                // relaunch so the same profile (and validation target) survives.
                if (restart && process.platform === "linux" && process.env.APPIMAGE) {
                    let successor = process.env.APPIMAGE;
                    const renamed = (destination: string) => { successor = destination; };
                    const cleanup = () => {
                        autoUpdater.removeListener("appimage-filename-updated", renamed);
                        autoUpdater.removeListener("error", cleanup);
                        electronAutoUpdater.removeListener("before-quit-for-update", relaunch);
                    };
                    const relaunch = () => {
                        cleanup();
                        app.relaunch({ execPath: successor, args: process.argv.slice(1) });
                    };
                    autoUpdater.once("appimage-filename-updated", renamed);
                    autoUpdater.once("error", cleanup);
                    electronAutoUpdater.once("before-quit-for-update", relaunch);
                    autoUpdater.autoRunAppAfterInstall = false;
                    autoUpdater.quitAndInstall(false, false);
                } else {
                    autoUpdater.quitAndInstall(!restart, restart);
                }
            },
            onFailure: error => { void persistUpdateState("failed", { reason: String(error) }); void recordTelemetry("update_apply_failed", { error: String(error) }, "error"); },
        });
        autoUpdater.on("update-downloaded", info => {
            if (updateApplyTransition!.phase === "applying" || updateApplyTransition!.phase === "installing") return;
            console.log("[Desktop App] Update downloaded:", info.version);
            const result = updateApplyTransition!.downloaded(info);
            if (!result.ok) {
                void persistUpdateState("failed", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch, toVersion: String(info.version), reason: result.reason });
                void recordTelemetry("update_rejected", { version: info.version, channel: UPDATE_CONFIG.CHANNEL, reason: result.reason }, "error");
                return;
            }
            void persistUpdateState("verified", { applicationId: APP_CONFIG.APP_ID, channel: UPDATE_CONFIG.CHANNEL, platform: process.platform, arch: process.arch, toVersion: result.update.version, artifactRef: result.update.artifactRef });
            void recordTelemetry("update_verified", { version: info.version, channel: UPDATE_CONFIG.CHANNEL, application_id: APP_CONFIG.APP_ID, platform: process.platform, arch: process.arch, to_artifact_ref: result.update.artifactRef });
            const applyUpdate = () => updateApplyTransition!.apply(true).catch(error => { void persistUpdateState("failed", { reason: String(error) }); void recordTelemetry("update_apply_failed", { error: String(error) }, "error"); });
            if (isUpdateApplyTest) { void applyUpdate(); return; }
            const mainWindow = getMainWindow();
            if (mainWindow && !mainWindow.isDestroyed()) void dialog.showMessageBox(mainWindow, { type: "info", title: "Update Ready", message: `Version ${info.version} has been downloaded. Restart now, or install when you quit the application.`, buttons: ["Restart Now", "Later"], defaultId: 0 }).then(({ response }) => { if (response === 0) void applyUpdate(); });
        });
        if (UPDATE_CONFIG.AUTO_CHECK) setTimeout(() => { console.log("[Desktop App] Performing automatic update check..."); autoUpdater.checkForUpdatesAndNotify().catch(err => { console.error("[Desktop App] Failed to check for updates:", err.message); }); }, 3000);
    }

    async function checkForUpdatesManually(): Promise<void> {
        const mainWindow = getMainWindow();
        if (UPDATE_CONFIG.PROVIDER === "none") { if (mainWindow && !mainWindow.isDestroyed()) dialog.showMessageBox(mainWindow, { type: "info", title: "Updates Disabled", message: "Auto-updates are not configured for this application.", buttons: ["OK"] }); return; }
        try {
            console.log("[Desktop App] Manual update check triggered");
            const result = await autoUpdater.checkForUpdates();
            if (!result?.updateInfo && mainWindow && !mainWindow.isDestroyed()) dialog.showMessageBox(mainWindow, { type: "info", title: "No Updates", message: "You are running the latest version.", buttons: ["OK"] });
        } catch (err) { console.error("[Desktop App] Manual update check failed:", err); if (mainWindow && !mainWindow.isDestroyed()) dialog.showMessageBox(mainWindow, { type: "error", title: "Update Check Failed", message: `Could not check for updates: ${err instanceof Error ? err.message : String(err)}`, buttons: ["OK"] }); }
    }

    return {
        setupAutoUpdater, checkForUpdatesManually, persistUpdateState,
        beforeQuit: (event: { preventDefault(): void }) => updateApplyTransition?.beforeQuit(event) ?? false,
    };
}
