import { relaunchAppImage, relaunchTrial } from "./appimage-relaunch";
import type { OutgoingHttpHeaders } from "node:http";
import type { UpdateTrial } from "./update-trial";
import { randomUUID } from "node:crypto";
import { app, dialog, type BrowserWindow, type MessageBoxOptions } from "electron";
import type { TelemetryLevel } from "../telemetry/types";
import {
    createUpdateApplyTransition, isNewerReleaseVersion, validReleaseVersion, validateUpdateBinding,
    type UpdateTarget, type VerifiedUpdate,
} from "./update-apply";
import { installVerifiedAppImage } from "./appimage-install";
import {
    createUpdateStateWriter, markUpdateIntentApplying, writeUpdateIntent,
    type UpdateRecoveryFileSystem, type UpdateState, type UpdateStateName, updateStateNames,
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

type RecordedUpdate = {
    state: UpdateStateName;
    toVersion: string | undefined;
    channel: string | undefined;
    artifactRef: string | undefined;
    observedAt: string | undefined;
};

function safeText(value: unknown, maxLength: number): string | undefined {
    return typeof value === "string" && value.length > 0 && value.length <= maxLength &&
        !/[\u0000-\u001f\u007f]/.test(value) ? value : undefined;
}

function safeErrorCode(error: unknown): string {
    const code = typeof error === "object" && error !== null ? (error as { code?: unknown }).code : undefined;
    if (typeof code === "string" && /^[A-Za-z0-9_.-]{1,64}$/.test(code)) return code;
    const name = error instanceof Error ? error.name : "";
    return /^[A-Za-z0-9_.-]{1,64}$/.test(name) ? name : "error";
}

function isOfflineError(error: unknown): boolean {
    const code = typeof error === "object" && error !== null ? (error as { code?: unknown }).code : undefined;
    const message = error instanceof Error ? error.message : typeof error === "string" ? error : "";
    const text = `${typeof code === "string" ? code : ""} ${message}`;
    return /ENOTFOUND|EAI_AGAIN|ECONNREFUSED|ECONNRESET|ETIMEDOUT|ENETUNREACH|EHOSTUNREACH|ERR_INTERNET_DISCONNECTED|ERR_NAME_NOT_RESOLVED|ERR_CONNECTION|ERR_NETWORK|ERR_PROXY|getaddrinfo|offline|network|unavailable/i.test(text);
}

function updateInfoVersion(info: unknown): string | undefined {
    if (typeof info !== "object" || info === null) return undefined;
    const version = (info as { version?: unknown }).version;
    return typeof version === "string" && version.trim() ? version.trim() : undefined;
}

export function createDesktopUpdater({
    trial, appConfig, updateConfig, isUpdateApplyTest, getMainWindow, getUpdater,
    recoveryFS, getUpdateIntentPath, getUpdateStatePath, installedExecutableDigest, recordTelemetry,
}: DesktopUpdaterDependencies) {
    const { APP_ID: applicationId, APP_VERSION: fromVersion } = appConfig;
    const { CHANNEL: channel, PROVIDER: provider } = updateConfig;
    const target = { applicationId, channel, platform: process.platform, arch: process.arch };
    const bindingTarget: UpdateTarget = { ...target, serverURL: updateConfig.SERVER_URL, fromVersion };
    // Windows needs a signed payload inventory and a native recovery trial
    // before electron-updater may even download a replacement.
    const windowsUpdateHeld = process.platform === "win32";
    const enabled = !windowsUpdateHeld && appConfig.ENABLE_AUTO_UPDATER && app.isPackaged && provider !== "none";
    let transition: ReturnType<typeof createUpdateApplyTransition> | undefined;
    let client: DesktopUpdateClient | undefined;
    let writer: ReturnType<typeof createUpdateStateWriter> | undefined;
    let checking = false;
    let pendingTrial = false;
    let quitApproved = false;
    let lastAvailablePromptVersion: string | undefined;

    async function persistUpdateState(state: UpdateStateName, fields: Partial<UpdateState> = {}, required = false): Promise<void> {
        try {
            writer ??= createUpdateStateWriter(recoveryFS, getUpdateStatePath());
            await writer({ ...fields, schemaVersion: 1, state, observedAt: new Date().toISOString() });
        } catch (error) {
            await recordTelemetry("update_state_persist_failed", { state, error: safeErrorCode(error) }, "warn");
            if (required) throw error;
        }
    }

    async function prompt(options: MessageBoxOptions): Promise<number | undefined> {
        const window = getMainWindow();
        const live = window && !window.isDestroyed() ? window : undefined;
        try {
            const result = live ? await dialog.showMessageBox(live, options) : await dialog.showMessageBox(options);
            if (live && (live.isDestroyed() || getMainWindow() !== live)) return undefined;
            return result?.response;
        } catch {
            await recordTelemetry("update_dialog_unavailable", { channel }, "warn");
        }
        return undefined;
    }

    function setCheckingIndicator(active: boolean): void {
        const window = getMainWindow();
        if (!window || window.isDestroyed() || typeof window.setProgressBar !== "function") return;
        try {
            // Electron uses a value above 1 for the native indeterminate taskbar state.
            window.setProgressBar(active ? 2 : -1);
        } catch {
            // A missing taskbar must not block the update check.
        }
    }

    async function readRecordedUpdate(): Promise<RecordedUpdate | undefined> {
        try {
            const encoded = await recoveryFS.readFile(getUpdateStatePath(), "utf-8");
            if (typeof encoded !== "string" || encoded.length === 0 || encoded.length > 4096) return undefined;
            const value = JSON.parse(encoded) as Partial<UpdateState> | null;
            if (!value || typeof value !== "object" || value.schemaVersion !== 1) return undefined;
            if (typeof value.state !== "string" || !updateStateNames.includes(value.state as UpdateStateName)) return undefined;
            if (value.applicationId && value.applicationId !== applicationId) return undefined;
            if (value.channel && value.channel !== channel) return undefined;
            return {
                state: value.state as UpdateStateName,
                toVersion: safeText(value.toVersion, 128),
                channel: safeText(value.channel, 64),
                artifactRef: safeText(value.artifactRef, 512),
                observedAt: safeText(value.observedAt, 64),
            };
        } catch {
            return undefined;
        }
    }

    function recoveryDetail(recorded: RecordedUpdate | undefined): string {
        if (!recorded?.toVersion || recorded.toVersion === fromVersion) return "";
        if (!["recovering", "failed", "apply_pending", "applying", "installing", "relaunched"].includes(recorded.state)) return "";
        const channelText = recorded.channel ? ` on the ${recorded.channel} channel` : "";
        const artifact = recorded.artifactRef ? ` Artifact: ${recorded.artifactRef}.` : "";
        const observed = recorded.observedAt ? ` Observed: ${recorded.observedAt}.` : "";
        return ` Previous update to version ${recorded.toVersion}${channelText} is recorded as ${recorded.state}.${artifact}${observed}`;
    }

    function unavailableDialog(recorded?: RecordedUpdate): MessageBoxOptions {
        const installed = `Installed version: ${fromVersion}.`;
        if (windowsUpdateHeld) {
            const hold = "Windows updates are on hold for this build until an approved, signed release and recovery path are available.";
            const heldVersion = recorded?.toVersion && recorded.toVersion !== fromVersion ? recorded.toVersion : undefined;
            if (recorded && heldVersion) {
                const channelText = recorded.channel ? ` on the ${recorded.channel} channel` : "";
                const verified = recorded.state === "verified";
                const available = recorded.state === "offered" || recorded.state === "downloading";
                const recordLabel = verified ? "A verified update is recorded"
                    : available ? "An available update is recorded" : "An update record exists";
                const identity = [
                    `Recorded update state: ${recorded.state}.`,
                    recorded.artifactRef ? `Artifact: ${recorded.artifactRef}.` : "",
                    recorded.observedAt ? `Observed: ${recorded.observedAt}.` : "",
                ].filter(Boolean).join(" ");
                const opening = verified ? `Version ${heldVersion} was verified${channelText}, but Windows updates are on hold.`
                    : available ? `Version ${heldVersion} is available${channelText}, but Windows updates are on hold.`
                        : `Version ${heldVersion} was recorded${channelText}, but Windows updates are on hold.`;
                return {
                    type: "info", title: "Windows updates",
                    message: opening,
                    detail: `${installed} ${recordLabel} ${identity} ${hold} The app will stay open. No update was downloaded or installed by this check, and automatic installation stays on hold. Safe next step: keep using version ${fromVersion}; install an approved update from the verified release source when an approved Windows release and recovery path are available.`,
                    buttons: ["OK"], defaultId: 0, cancelId: 0,
                };
            }
            return {
                type: "info", title: "Windows updates",
                message: "This version cannot update the desktop app automatically.",
                detail: `${installed} ${hold} The app will stay open. No update was downloaded or installed. Safe next step: keep using version ${fromVersion}; install an approved update from the verified release source when an approved Windows release and recovery path are available.`,
                buttons: ["OK"], defaultId: 0, cancelId: 0,
            };
        }
        let message: string;
        let nextStep: string;
        if (provider === "none") {
            message = "Updates are disabled because this build has no verified update source.";
            nextStep = "install a newer build from the same trusted source, or ask the provider for an approved installer.";
        } else if (!appConfig.ENABLE_AUTO_UPDATER) {
            message = "Updates are disabled for this installation.";
            nextStep = "install a newer build from the same trusted source, or ask the provider for an approved installer.";
        } else {
            message = "Updates are available only in the installed app.";
            nextStep = "run the installed build to check for updates.";
        }
        return {
            type: "info", title: "Updates Unavailable", message,
            detail: `${installed} No update was downloaded or installed. Safe next step: ${nextStep}`,
            buttons: ["OK"], defaultId: 0, cancelId: 0,
        };
    }

    function validateOffer(info: unknown, version: string | undefined): { ok: true } | { ok: false; reason: string } {
        if (!version) return { ok: false, reason: "successor version is missing" };
        if (!validReleaseVersion(version)) return { ok: false, reason: "invalid successor version" };
        if (!isNewerReleaseVersion(version, fromVersion)) {
            return { ok: false, reason: "successor version must be newer than the installed version" };
        }
        const binding = validateUpdateBinding(info, bindingTarget);
        if (!binding.ok) return { ok: false, reason: binding.reason ?? "update binding mismatch" };
        return { ok: true };
    }

    function announceAvailable(version: string | undefined): void {
        const key = version ?? "unknown";
        if (lastAvailablePromptVersion === key) return;
        lastAvailablePromptVersion = key;
        void prompt({
            type: "info", title: "Update Available",
            message: version
                ? `Version ${version} is available on the ${channel} channel.`
                : `An update is available on the ${channel} channel.`,
            detail: `Installed version: ${fromVersion}. The update will download automatically. You will be asked before anything is installed.`,
            buttons: ["OK"], defaultId: 0, cancelId: 0,
        });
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
        void persistUpdateState("failed", { ...target, reason: "Update installation failed" });
        void recordTelemetry("update_apply_failed", { channel, error: safeErrorCode(error) }, "error");
        void prompt({
            type: "error", title: "Update Failed",
            message: "The update could not be installed.",
            detail: `Installed version: ${fromVersion}. Your current version is unchanged. No new update was installed. Safe next step: save your work and choose Help > Check for Updates to try again, or install the approved update from the verified release source.`,
            buttons: ["OK"], defaultId: 0, cancelId: 0,
        });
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
            updater, target: bindingTarget, prepare, onFailure,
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
            if (install.phase === "applying" || install.phase === "installing") return;
            const version = typeof info.version === "string" ? info.version.trim() : "";
            const offer = validateOffer(info, version || undefined);
            if (!offer.ok) {
                void persistUpdateState("failed", { ...target, ...(version && { toVersion: version }), reason: offer.reason });
                void recordTelemetry("update_offer_rejected", { version, channel, reason: offer.reason }, "warn");
                return;
            }
            downloading = false;
            quitApproved = false;
            pendingTrial = false;
            void persistUpdateState("offered", { ...target, toVersion: version });
            void recordTelemetry("update_available", { version, channel, application_id: applicationId, platform: target.platform, arch: target.arch });
            announceAvailable(version);
        });
        updater.on("error", () => {
            confirmation++;
            quitApproved = false;
            pendingTrial = false;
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
                quitApproved = false;
                pendingTrial = false;
                const version = typeof info.version === "string" ? info.version.trim() : "";
                void persistUpdateState("failed", {
                    ...target, ...(version && { toVersion: version }), reason: "Update verification failed",
                });
                void recordTelemetry("update_rejected", { version: info.version, channel, reason: result.reason }, "error");
                void prompt({
                    type: "error", title: "Update Not Installed",
                    message: "The downloaded update could not be verified.",
                    detail: `Installed version: ${fromVersion}. The update did not match this app's verified ${channel} release channel or artifact. No update was installed. Safe next step: choose Help > Check for Updates to try again, or install an approved update from the verified release source.`,
                    buttons: ["OK"], defaultId: 0, cancelId: 0,
                });
                return;
            }
            pendingTrial = !!result.update.trialId;
            quitApproved = false;
            const { version, artifactRef } = result.update;
            void persistUpdateState("verified", { ...target, toVersion: version, artifactRef });
            void recordTelemetry("update_verified", {
                version, channel, application_id: applicationId, platform: target.platform, arch: target.arch, to_artifact_ref: artifactRef,
            });
            const restart = () => { quitApproved = false; void install.apply(true).catch(onFailure); };
            if (result.update.trialId) {
                // Never apply a trial silently at quit. The user must be present
                // for its first launch and can decline even after download.
                void prompt({
                    type: "question", title: "Try this update?",
                    message: `Restart to try version ${version} on the ${channel} channel?`,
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
                type: "info", title: "Update Ready",
                message: `Version ${version} is ready on the ${channel} channel.`,
                detail: `Installed version: ${fromVersion}. Save your work before restarting. Choose Later to install when you quit. No update installs until you choose.`,
                buttons: ["Restart Now", "Later"], defaultId: 1, cancelId: 1,
            }).then((response) => {
                if (ticket !== confirmation || install.phase !== "pending") return;
                if (response === 0) restart();
                else if (response === 1) quitApproved = true;
            });
        });
        if (updateConfig.AUTO_CHECK) setTimeout(() => {
            // Keep the shell's own dialogs and consent; electron-updater's
            // toast would announce an install-on-quit policy we do not own.
            void Promise.resolve().then(() => updater.checkForUpdates())
                .catch(() => recordTelemetry("update_check_failed", { channel, reason: "automatic" }, "warn"));
        }, 3000);
    }

    async function checkForUpdatesManually(): Promise<void> {
        if (checking) {
            await prompt({
                type: "info", title: "Checking for Updates",
                message: "An update check is already in progress.",
                detail: `Installed version: ${fromVersion}. Wait for the result or try again shortly.`,
                buttons: ["OK"], defaultId: 0, cancelId: 0,
            });
            return;
        }
        if (enabled && !client) setupAutoUpdater();
        if (!enabled || !client) {
            const recorded = windowsUpdateHeld ? await readRecordedUpdate() : undefined;
            const reason = windowsUpdateHeld ? "windows_update_held"
                : provider === "none" ? "no_update_source"
                    : !appConfig.ENABLE_AUTO_UPDATER ? "updates_disabled" : "not_packaged";
            await recordTelemetry("update_check_unavailable", { reason }, "info");
            await prompt(unavailableDialog(recorded));
            return;
        }
        if (transition?.phase === "applying" || transition?.phase === "installing") {
            await prompt({
                type: "info", title: "Update in Progress",
                message: "An update is already being installed.",
                detail: `Installed version: ${fromVersion}. Wait for the app to restart. No other update was downloaded or installed.`,
                buttons: ["OK"], defaultId: 0, cancelId: 0,
            });
            return;
        }
        checking = true;
        lastAvailablePromptVersion = undefined;
        setCheckingIndicator(true);
        const recorded = await readRecordedUpdate();
        const recovery = recoveryDetail(recorded);
        try {
            const result = await client.checkForUpdates();
            if (!result || (typeof result.isUpdateAvailable !== "boolean" && !result.updateInfo)) {
                throw new Error("Update service unavailable");
            }
            const info = result.updateInfo;
            const hasInfo = info !== undefined && info !== null;
            const version = updateInfoVersion(info);
            const available = typeof result.isUpdateAvailable === "boolean"
                ? result.isUpdateAvailable
                : version !== undefined && version !== fromVersion;
            if (available) {
                if (!hasInfo) {
                    announceAvailable(undefined);
                    return;
                }
                const offer = validateOffer(info, version);
                if (!offer.ok) {
                    await persistUpdateState("failed", {
                        ...target, ...(version && { toVersion: version }), reason: offer.reason,
                    });
                    await recordTelemetry("update_offer_rejected", { version, channel, reason: offer.reason }, "warn");
                    await prompt({
                        type: "error", title: "Update Check Failed",
                        message: "The update service returned an offer that could not be verified.",
                        detail: `Installed version: ${fromVersion}.${recovery} The offer did not match this app's verified ${channel} release channel or artifact. No update was downloaded or installed. Safe next step: check the update source or choose Help > Check for Updates again later.`,
                        buttons: ["OK"], defaultId: 0, cancelId: 0,
                    });
                    return;
                }
                void persistUpdateState("offered", { ...target, toVersion: version! });
                announceAvailable(version);
                return;
            }
            if (version && version !== fromVersion) {
                await prompt({
                    type: "error", title: "Update Check Failed",
                    message: "The update service returned conflicting version information.",
                    detail: `Installed version: ${fromVersion}.${recovery} No update was downloaded or installed. Safe next step: choose Help > Check for Updates again later.`,
                    buttons: ["OK"], defaultId: 0, cancelId: 0,
                });
                return;
            }
            await prompt({
                type: "info", title: "No Updates",
                message: `Version ${fromVersion} is current on the ${channel} channel.`,
                detail: `${recovery ? recovery.trim() + " " : ""}Installed version: ${fromVersion}. No update was downloaded or installed.`,
                buttons: ["OK"], defaultId: 0, cancelId: 0,
            });
        } catch (error) {
            const offline = isOfflineError(error);
            await recordTelemetry("update_check_failed", { channel, reason: offline ? "offline" : safeErrorCode(error) }, "warn");
            await persistUpdateState("failed", { ...target, reason: offline ? "Update service offline" : "Update check failed" });
            if (offline) {
                await prompt({
                    type: "error", title: "Update Check Failed",
                    message: "The update service could not be reached. This computer may be offline.",
                    detail: `Installed version: ${fromVersion}.${recovery} No update was downloaded or installed. Safe next step: check your connection and choose Help > Check for Updates again.`,
                    buttons: ["OK"], defaultId: 0, cancelId: 0,
                });
            } else {
                await prompt({
                    type: "error", title: "Update Check Failed",
                    message: "Could not check for updates.",
                    detail: `Installed version: ${fromVersion}.${recovery} No update was downloaded or installed. Safe next step: check the update source or connection and choose Help > Check for Updates again.`,
                    buttons: ["OK"], defaultId: 0, cancelId: 0,
                });
            }
        } finally {
            setCheckingIndicator(false);
            checking = false;
        }
    }

    return {
        enabled, setupAutoUpdater, checkForUpdatesManually, persistUpdateState,
        beforeQuit: (event: { preventDefault(): void }) => {
            if (pendingTrial && transition?.phase === "pending") return false;
            if (transition?.phase === "pending" && !quitApproved) return false;
            return transition?.beforeQuit(event) ?? false;
        },
    };
}
