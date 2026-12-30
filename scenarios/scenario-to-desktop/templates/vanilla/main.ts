/**
 * Desktop App Main Process
 *
 * DOC: docs/internal/SEAMS.md#main-process
 *
 * This is the orchestration layer for the Electron desktop application.
 * All domain logic has been extracted into focused modules:
 * - telemetry/  - Event recording and upload
 * - runtime/    - Bundled runtime process management
 * - storage/    - Sandboxed file system access
 * - ipc/        - IPC handler registration
 * - auth/       - Authentication management
 * - bundle/     - Bundle manifest validation
 * - splash/     - Splash window management
 * - window-state/ - Window position persistence
 */

// Must stay first: guard closed inherited stdio pipes before any module logs.
import "./runtime/stdio-pipe-guard";

import { app, BrowserWindow, net as electronNet, protocol, session, shell, ipcMain, dialog, clipboard, safeStorage, screen, contentTracing } from "electron";
import { type ChildProcess, fork, spawn } from "node:child_process";
import { inheritedPanInsertionOwner, installPanInsertion } from "./native/pan-insertion";
import { configuredLocalActivationCapture } from "./native/activation-owner";
import { developerToolsEnabled, installDesktopMenus } from "./native/menus";
import { createMainWindowActivation, prepareMainWindow } from "./native/main-window";
import { installEditingMenu } from "./native/editing-menu";
import { installPresentation, type PresentationController } from "./native/presentation";
import { createHash, randomUUID } from "node:crypto";
import { createLoopbackAuthorization } from "./auth/loopback-authorization";
import * as fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { autoUpdater } from "electron-updater";
import { createUpdateTrial } from "./storage/update-trial";
import { createDesktopUpdater } from "./storage/desktop-updater";
import { createUpdateReceiptHandlers } from "./storage/update-receipt";

// DOC: docs/internal/SEAMS.md#splash-window-module
import {
    type ISplashWindowManager,
    type SplashStatus,
    type StartupPhase,
    type ReadinessConfig,
    createSplashManager,
    createElectronReadinessChecker,
    checkServerReadiness,
    DEFAULT_READINESS_CONFIG,
    PHASE_MESSAGES,
} from "./splash";

// DOC: docs/internal/SEAMS.md#window-state-module
import {
    type IWindowStateManager,
    WindowStateManager,
    createWindowStateStorage,
    createDisplayProvider,
} from "./window-state";

// DOC: docs/internal/SEAMS.md#telemetry-module
import {
    type ITelemetryRecorder,
    type ITelemetryUploader,
    type TelemetryLevel,
    createTelemetryRecorder,
    createTelemetryUploader,
    createFetchHttpClient,
    createNodeFileSystem as createTelemetryFileSystem,
    createNodePathUtils as createTelemetryPathUtils,
    createPackagedLaunchRecorder,
    type PackagedLaunchRecorder,
    createLaunchProfiler,
    reportLaunchProfiler,
    type ProfileMode,
} from "./telemetry";

// DOC: docs/internal/SEAMS.md#runtime-module
import {
    type IRuntimeControlClient,
    type RuntimeDiagnostics,
    type RuntimeReadyResponse,
    type RuntimePortsResponse,
    type RuntimeTelemetryResponse,
    type RuntimeSecretsResponse,
    type RuntimeSecret,
    type RuntimeValidationResponse,
    createExitTracker,
    createRuntimeControlClient,
    createFetchRuntimeHttpClient,
    createRealTimer,
    createNodeRuntimeFileSystem,
} from "./runtime";

// DOC: docs/internal/SEAMS.md#storage-module
import {
    type IAppStorage,
    createAppStorage,
    createNodeStorageFileSystem,
    createNodeStoragePathUtils,
} from "./storage";
import { createUpdateSession } from "./storage/update-session";

import { createRendererAuthority, protectRendererNavigation, isExternalBrowserURL } from "./ipc/renderer-authority";
import { pathToFileURL } from "url";

// DOC: docs/internal/SEAMS.md#ipc-module
import {
    registerAllHandlers,
    type HandlerRegistration,
} from "./ipc";

// DOC: docs/internal/SEAMS.md#auth-module
import {
    type IAuthManager,
    createAuthManager,
    parseConfiguredCredentialStatus,
    createElectronSafeStorage,
    createElectronAuthHttpClient,
    createElectronShell,
    createRealAuthTimer,
    createRealUuidGenerator,
} from "./auth";
import { resolveLocalIdentityProof } from "./auth/local-identity-proof";

import { startDesktopBundledRuntime } from "./runtime/bundled-startup";
import { startupReport, waitForRenderer } from "./runtime/startup-failure";
import {
    acquireSingleInstance,
    createStartupTerminalGate,
    formatStartupCheckpoint,
    relaunchArguments,
    releaseStartupWindow,
    shouldUseImmediateFailedStartupExit,
    type StartupCheckpointDetail,
    type StartupCheckpointStage,
} from "./runtime/startup-recovery";
import { createSmokeTestProtocol } from "./runtime/smoke-probe";
import { isOwnedValidationURL, readDesktopValidationContext, resolveValidationLpbsURL, validationHeaders, validationOrigins } from "./runtime/validation-context";
import { v8CacheOptionsForProfile } from "./runtime/v8-cache-options";
import { InstalledAppWindows } from "./runtime/installed-app-window";
import { reapExportSpools } from "./runtime/installed-export-files";
import { DeviceControlRenderer } from "./runtime/device-control-renderer";
import { signalBundledRuntimeGroup } from "./runtime/process-lifetime";
import { createSecureDesktopSchemeHandler, registerSecureDesktopScheme, SECURE_DESKTOP_URL } from "./runtime/secure-custom-scheme";

// ===== TEMPLATE CONFIGURATION - GENERATED BY SCENARIO-TO-DESKTOP =====
const APP_CONFIG = {
    APP_NAME: "{{APP_NAME}}",
    APP_ID: "{{APP_ID}}",
    APP_DISPLAY_NAME: "{{APP_DISPLAY_NAME}}",
    APP_VERSION: "{{VERSION}}",
    PACKAGING_STRATEGY: "{{PACKAGING_STRATEGY}}",
    APP_URL: "{{APP_URL}}",
    SERVER_TYPE: "{{SERVER_TYPE}}" as "node" | "static" | "external" | "executable",
    SERVER_PORT: {{SERVER_PORT}},
    SERVER_PATH: "{{SERVER_PATH}}",
    API_ENDPOINT: "{{API_ENDPOINT}}",
    DEPLOYMENT_MODE: "{{DEPLOYMENT_MODE}}" as "external-server" | "cloud-api" | "bundled",
    OPTIMIZATION_PROFILE: {
        sharedRuntimeReadiness: {{OPT_SHARED_RUNTIME_READINESS}},
        secureCustomSchemeUI: {{OPT_SECURE_CUSTOM_SCHEME_UI}},
        v8SnapshotCodeCache: {{OPT_V8_SNAPSHOT_CODE_CACHE}},
        electronFuses: {{OPT_ELECTRON_FUSES}},
    },
    WINDOW_WIDTH: {{WINDOW_WIDTH}},
    WINDOW_HEIGHT: {{WINDOW_HEIGHT}},
    WINDOW_BACKGROUND: "{{WINDOW_BACKGROUND}}",
    WINDOW_TITLE: "{{APP_DISPLAY_NAME}}",
    ENABLE_SPLASH: {{ENABLE_SPLASH}},
    ENABLE_MENU: {{ENABLE_MENU}},
    ENABLE_SYSTEM_TRAY: {{ENABLE_SYSTEM_TRAY}},
    // Store installations receive updates from Windows.
    ENABLE_AUTO_UPDATER: {{ENABLE_AUTO_UPDATER}} && !process.windowsStore,
    ENABLE_SINGLE_INSTANCE: {{ENABLE_SINGLE_INSTANCE}},
    ENABLE_DEV_TOOLS: {{ENABLE_DEV_TOOLS}},
    SERVER_CHECK_INTERVAL_MS: 500,
    SERVER_CHECK_TIMEOUT_MS: 30000,
};

if (APP_CONFIG.OPTIMIZATION_PROFILE.v8SnapshotCodeCache &&
    (globalThis as typeof globalThis & { __VROOLI_STARTUP_SNAPSHOT_READY__?: boolean }).__VROOLI_STARTUP_SNAPSHOT_READY__ !== true) {
    throw new Error("The optimized profile requires the generated Electron startup snapshot");
}

const LOCAL_VROOLI_BOOTSTRAP = {
    ENABLE: {{AUTO_MANAGE_VROOLI}},
    SCENARIO_NAME: "{{SCENARIO_NAME}}",
    VROOLI_BINARY: "{{VROOLI_BINARY_PATH}}",
};

const BUNDLED_RUNTIME = {
    SUPPORTED: {{BUNDLED_RUNTIME_SUPPORTED}},
    ROOT: "{{BUNDLED_RUNTIME_ROOT}}",
    IPC_HOST: "{{BUNDLED_RUNTIME_IPC_HOST}}",
    // No baked control port: the bundle manifest is the only declaration, and
    // the runtime publishes the port it actually bound to runtime/ipc_port.
    TOKEN_REL: "{{BUNDLED_RUNTIME_TOKEN_PATH}}",
    UI_SERVICE: "{{BUNDLED_RUNTIME_UI_SERVICE}}",
    UI_PORT_NAME: "{{BUNDLED_RUNTIME_UI_PORT_NAME}}",
    TELEMETRY_UPLOAD_URL: "{{BUNDLED_RUNTIME_TELEMETRY_UPLOAD_URL}}",
    DOCS_URL: "docs/deployment/tiers/tier-2-desktop.md",
};

const BUNDLED_TARGET_PATH = process.env.S2D_BUNDLED_TARGET_PATH || "";

// Port configuration from service.json
const PORTS: Record<string, { envVar: string; port: number }> = {{PORTS_CONFIG}};

const UPDATE_CONFIG = {
    CHANNEL: "{{UPDATE_CHANNEL}}" as "dev" | "beta" | "stable",
    PROVIDER: "{{UPDATE_PROVIDER}}" as "github" | "generic" | "none",
    AUTO_CHECK: {{UPDATE_AUTO_CHECK}},
    SERVER_URL: "{{UPDATE_SERVER_URL}}",
};

const AUTH_CONFIG = {
    PROTOCOL: "vrooli",
    LPBS_URL: resolveValidationLpbsURL(process.env, "{{LPBS_URL}}"),
    TOKENS_FILE: "auth/tokens.enc",
    USER_FILE: "auth/user.json",
    TOKEN_REFRESH_BUFFER_MS: 5 * 60 * 1000,
};

// ===== MODULE STATE =====
let serverProcess: ChildProcess | null = null;
let runtimeProcess: ChildProcess | null = null;
let runtimeShutdownPromise: Promise<void> | null = null;
let runtimeQuitPending = false;
let singleInstanceRefused = false;
const startupProblemGate = createStartupTerminalGate();
const startupActionGate = createStartupTerminalGate();
const startupTraceOrigin = Date.now();
function startupCheckpoint(stage: StartupCheckpointStage, detail?: StartupCheckpointDetail): void {
    console.log(formatStartupCheckpoint(stage, detail, Date.now() - startupTraceOrigin));
}
const rendererDeadlineDetails = {
    "deadline-armed": "armed",
    "deadline-fired": "fired",
    "deadline-cleared": "cleared",
    "loader-invoked": "invoked",
    "loader-returned": "returned",
    "loader-settled": "settled",
} as const;
function canImmediateFailedStartupExit(): boolean {
    return shouldUseImmediateFailedStartupExit({
        ready: Boolean(telemetryRecorder?.session.readyAt),
        runtimeRunning: Boolean(runtimeProcess),
        runtimeQuitPending,
        serverRunning: Boolean(serverProcess),
    });
}

function completeFailedStartupCleanup(): void {
    runLoopbackAuthorization.cancel();
    presentationController?.prepareQuit();
    void packagedLaunch.complete();
    void telemetryRecorder?.recordSessionOutcome();
    void recordTelemetry("app_shutdown");
    if (ipcRegistration) ipcRegistration.unregister();
    if (authManager) authManager.dispose();
}

// Failed startup owns no ready renderer state. Skip synchronous Chromium
// window destruction when cleanup is already complete; Electron immediate
// exit avoids blocking on a stalled window while preserving relaunch.
function exitFailedStartupImmediately(): boolean {
    if (!canImmediateFailedStartupExit()) return false;
    startupCheckpoint("release", "skipped");
    startupCheckpoint("cleanup", "terminal-begin");
    completeFailedStartupCleanup();
    startupCheckpoint("cleanup", "terminal-complete");
    startupCheckpoint("prompt", "quit");
    app.exit(0);
    return true;
}
let mainWindow: BrowserWindow | null = null;
let systemTrayAvailable = false;
let panInsertionOwner: ReturnType<typeof inheritedPanInsertionOwner> | null = null;
let ownedRendererURL: string | null = null;
const isTrustedRenderer = createRendererAuthority(() => mainWindow && ownedRendererURL ? {
    sender: mainWindow.webContents, mainFrame: mainWindow.webContents.mainFrame, url: ownedRendererURL,
} : null);
let splashManager: ISplashWindowManager | null = null;
let windowStateManager: IWindowStateManager | null = null;
let presentationController: PresentationController | undefined;
const NATIVE_EXTENSION_CONFIG = JSON.parse("{{NATIVE_EXTENSION_CONFIG}}");
let ipcRegistration: HandlerRegistration | null = null;

// Module instances (initialized in app.whenReady)
let telemetryRecorder: ITelemetryRecorder | null = null;
let telemetryUploader: ITelemetryUploader | null = null;
let appStorage: IAppStorage | null = null;
let authManager: IAuthManager | null = null;
let runtimeControlClient: IRuntimeControlClient | null = null;
let exitTracker: ReturnType<typeof createExitTracker> | null = null;

// Session tracking
const sessionId = randomUUID();
let sessionKind = "app";
let runtimeAppDataRoot: string | null = null;

const runLoopbackAuthorization = createLoopbackAuthorization(url => shell.openExternal(url));

// Derived configuration
const SERVER_URL = APP_CONFIG.SERVER_TYPE === "external"
    ? APP_CONFIG.SERVER_PATH
    : `http://localhost:${APP_CONFIG.SERVER_PORT}`;
const desktopValidationContext = readDesktopValidationContext(process.env);
const desktopValidationAPIURL = process.env.VROOLI_VALIDATION_API_URL?.trim() ?? "";
const desktopValidationRendererURL = process.env.VROOLI_VALIDATION_RENDERER_URL?.trim() ?? "";
// Validation launches may point the generated renderer at the live scenario
// UI port. The baked-in template URL is only a build-time default and is not
// necessarily the port assigned to the scenario instance under test.
const desktopValidationTargetURL = desktopValidationRendererURL
    ? desktopValidationRendererURL
    : SERVER_URL;
// Chromium may expose the local renderer as 127.0.0.1 even when the generated
// app configuration names localhost. Treat that loopback alias as the same
// target-owned renderer origin; do not broaden this to arbitrary hosts.
const desktopValidationOrigins = validationOrigins([
    APP_CONFIG.APP_URL,
    APP_CONFIG.API_ENDPOINT,
    APP_CONFIG.SERVER_PATH,
    SERVER_URL,
    `http://127.0.0.1:${APP_CONFIG.SERVER_PORT}`,
    desktopValidationRendererURL,
    desktopValidationAPIURL,
]);

function installDesktopRequestPolicy(): void {
    // Endpoint overrides are also used by the local smoke harness, which does
    // not have a cross-scenario validation lease. Headers remain opt-in to the
    // full validation context while loopback routing still follows the
    // managed scenario API URL.
    if (!desktopValidationContext && !desktopValidationAPIURL && !deviceControlRenderer) return;
    const headers = desktopValidationContext ? validationHeaders(desktopValidationContext) : {};
    let validationAPI: URL | null = null;
    try {
        validationAPI = desktopValidationAPIURL ? new URL(desktopValidationAPIURL) : null;
    } catch {
        validationAPI = null;
    }
    if (validationAPI && !deviceControlRenderer) {
        session.defaultSession.webRequest.onBeforeRequest({ urls: ["<all_urls>"] }, (details, callback) => {
            try {
                const requestURL = new URL(details.url);
                if (requestURL.pathname.startsWith("/api/") && isOwnedValidationURL(details.url, desktopValidationOrigins) && requestURL.origin !== validationAPI?.origin) {
                    requestURL.protocol = validationAPI.protocol;
                    requestURL.host = validationAPI.host;
                    callback({ cancel: false, redirectURL: requestURL.toString() });
                    return;
                }
            } catch {
                // Invalid URLs are left to Chromium's normal request handling.
            }
            callback({ cancel: false });
        });
    }
    session.defaultSession.webRequest.onBeforeSendHeaders({ urls: ["<all_urls>"] }, (details, callback) => {
        if (desktopValidationContext && isOwnedValidationURL(details.url, desktopValidationOrigins)) {
            details.requestHeaders = { ...details.requestHeaders, ...headers };
        }
        deviceControlRenderer?.authorize(details, mainWindow?.webContents);
        callback({ cancel: false, requestHeaders: details.requestHeaders });
    });
}
const shouldBootstrapLocalVrooli = APP_CONFIG.DEPLOYMENT_MODE === "external-server"
    && LOCAL_VROOLI_BOOTSTRAP.ENABLE
    && Boolean(LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME);
const isBundledMode = APP_CONFIG.DEPLOYMENT_MODE === "bundled";
const isDeviceControl = LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME === "device-control";
// The installed Device Control UI needs Chromium's frame and origin
// attribution. A second main-process fetch for custom schemes loses both.
const deviceControlRenderer = isBundledMode && LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME === "device-control"
    ? new DeviceControlRenderer() : undefined;
const useSecureDesktopScheme = !deviceControlRenderer && APP_CONFIG.OPTIMIZATION_PROFILE.secureCustomSchemeUI;
// Scheme registration must precede app readiness. The companion file only
// selects shell support. The runtime independently verifies its build pin.
const installedAppWindows = isBundledMode && !deviceControlRenderer &&
    bundleCandidates().some(root => fs.existsSync(path.join(root, "catalog", "desktop.v1.json")))
    ? new InstalledAppWindows() : undefined;
registerSecureDesktopScheme(protocol, useSecureDesktopScheme || Boolean(installedAppWindows));
let secureDesktopSchemeInstalled = false;
const isSmokeTest = process.argv.includes("--smoke-test") || process.env.SMOKE_TEST === "1";
// Test harness only: accepts the normal update-ready confirmation after the
// updater has verified and downloaded an update. Regular desktop sessions
// retain the user-facing confirmation dialog.
const isUpdateApplyTest = process.env.VROOLI_DESKTOP_UPDATE_APPLY_TEST === "1";
if (isSmokeTest) sessionKind = "smoke_test";
const smokeTestUploadURL = process.env.SMOKE_TEST_UPLOAD_URL || "";
const smokeTestTimeoutCandidate = Number(process.env.SMOKE_TEST_TIMEOUT_MS || "");
const smokeTestTimeoutMs = Number.isFinite(smokeTestTimeoutCandidate) && smokeTestTimeoutCandidate > 0
    ? smokeTestTimeoutCandidate
    : APP_CONFIG.SERVER_CHECK_TIMEOUT_MS;
// The smoke orchestrator supplies a deployment-mode-specific budget (bundled
// startup is slower than an already-running external server). Normal desktop
// launches retain the baked-in server readiness timeout.
const serverCheckTimeoutMs = isSmokeTest ? smokeTestTimeoutMs : APP_CONFIG.SERVER_CHECK_TIMEOUT_MS;
// Demo mode: after the headless smoke test passes, the Go service launches
// the app a second time WITHOUT --smoke-test to capture the real startup
// experience (splash screen, window frame, natural positioning) on video.
const isSmokeTestDemo = process.env.SMOKE_TEST_DEMO === "1";
// The smoke-test service sets this for the full scripted desktop journey.
// Keep a long safe fallback for older launchers that omit the variable.
const smokeTestDemoHoldMs = Number(process.env.SMOKE_TEST_DEMO_HOLD_MS) || 30000;
const smokeTestDemoReleaseFile = process.env.SMOKE_TEST_DEMO_RELEASE_FILE || "";

async function waitForDemoReleaseOrHold(): Promise<void> {
    if (!smokeTestDemoReleaseFile) { await delay(smokeTestDemoHoldMs); return; }
    const deadline = Date.now() + smokeTestDemoHoldMs;
    while (Date.now() < deadline) {
        try { await fs.promises.access(smokeTestDemoReleaseFile); return; } catch { /* keep waiting */ }
        await delay(200);
    }
}

const packagedLaunch: PackagedLaunchRecorder = createPackagedLaunchRecorder({
    runId: process.env.SMOKE_TEST_RUN_ID,
    electronCreatedAt: process.getCreationTime(),
    runKind: isSmokeTestDemo ? "demo" : "protocol",
    tracePath: process.env.S2D_PACKAGED_LAUNCH_PATH,
    scenario: LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME || APP_CONFIG.APP_NAME,
    strategy: APP_CONFIG.PACKAGING_STRATEGY,
    optimizationToggles: APP_CONFIG.OPTIMIZATION_PROFILE,
    condition: process.env.SMOKE_TEST_CONDITION,
    record: (event, details, level) => recordTelemetry(event, details, level),
});
const profileModeValue = process.env.S2D_PROFILE_MODE?.trim() || "disabled";
const profileMode: ProfileMode = ["disabled", "chromium", "cpu", "heap", "all"].includes(profileModeValue) ? profileModeValue as ProfileMode : "disabled";
const launchProfiler = createLaunchProfiler(profileMode, process.env.S2D_PROFILE_DIR || path.join(app.getPath("userData"), "performance"), {
    startChromium: () => contentTracing.startRecording({ included_categories: ["blink", "browser", "gpu", "renderer", "v8"] }),
    stopChromium: (filePath) => contentTracing.stopRecording(filePath).then(() => undefined),
});
const { start: startLaunchProfiler, stop: stopLaunchProfiler } = reportLaunchProfiler(launchProfiler, profileMode, recordTelemetry);
let demoTraceFinalizing = false;
let demoRecordingEnded = false;

// Stability check configuration
const POST_SUCCESS_STABILITY_DELAY_MS = 2000;
const STABILITY_CHECK_INTERVAL_MS = 200;

// Runtime control configuration. In bundled mode PORT is a placeholder until
// startBundledRuntime reads the port the runtime published; only the
// RUNTIME_CONTROL_PORT path (attaching to an already-running runtime) uses it.
const RUNTIME_CONTROL = {
    ENABLED: (isBundledMode && BUNDLED_RUNTIME.SUPPORTED) || Boolean(
        process.env.RUNTIME_CONTROL_HOST ||
        process.env.RUNTIME_CONTROL_PORT ||
        process.env.RUNTIME_CONTROL_TOKEN_PATH ||
        process.env.RUNTIME_TELEMETRY_UPLOAD_URL
    ),
    HOST: process.env.RUNTIME_CONTROL_HOST || BUNDLED_RUNTIME.IPC_HOST || "127.0.0.1",
    PORT: Number(process.env.RUNTIME_CONTROL_PORT) || 0,
    TOKEN_PATH_ENV: process.env.RUNTIME_CONTROL_TOKEN_PATH || "",
    TELEMETRY_UPLOAD_URL: process.env.RUNTIME_TELEMETRY_UPLOAD_URL || BUNDLED_RUNTIME.TELEMETRY_UPLOAD_URL || "",
    LOG_LINES: Number(process.env.RUNTIME_CONTROL_LOG_LINES || 200),
};

// Local Vrooli state
const localVrooliRuntime = { startedByApp: false, vrooliBinary: "" };
interface LocalBootstrapState {
    vrooliPath?: string;
    setupCompleted?: boolean;
    desktopInstallationId?: string;
}

let bootstrapStateCache: LocalBootstrapState | null = null;
let desktopInstallationIdPromise: Promise<string> | null = null;
let bootstrapStatePath: string | null = null;

// ===== SMOKE TEST PROTOCOL =====
const SmokeTestProtocol = createSmokeTestProtocol(sessionId);

// ===== HELPER FUNCTIONS =====

function delay(ms: number): Promise<void> {
    return new Promise(resolve => setTimeout(resolve, ms));
}

// Deterministic launch-latency seam used by generated smoke fixtures. It is
// deliberately opt-in, bounded, and inactive for normal desktop sessions.
function configuredStartupDelay(phase: string): number {
    if (!isSmokeTest) return 0;
    const candidate = Number(process.env[`S2D_TEST_DELAY_${phase.toUpperCase()}`] || 0);
    if (!Number.isFinite(candidate) || candidate <= 0) return 0;
    return Math.min(Math.floor(candidate), 30_000);
}

async function applyStartupDelay(phase: string): Promise<void> {
    const durationMs = configuredStartupDelay(phase);
    if (durationMs <= 0) return;
    await recordTelemetry("launch_fixture_delay", { phase, duration_ms: durationMs });
    await delay(durationMs);
}

async function pathExists(filePath: string): Promise<boolean> {
    try {
        await fs.promises.access(filePath);
        return true;
    } catch {
        return false;
    }
}

function getRuntimeAppDataRoot(): string {
    if (runtimeAppDataRoot) return runtimeAppDataRoot;
    runtimeAppDataRoot = path.join(app.getPath("userData"), "runtime");
    return runtimeAppDataRoot;
}

function getUpdateIntentPath(): string {
    return path.join(app.getPath("userData"), "update-intent.json");
}

function getUpdateReceiptPath(): string {
    return path.join(app.getPath("userData"), "update-receipt.json");
}

function getUpdateStatePath(): string {
    return path.join(app.getPath("userData"), "update-state.json");
}

const recoveryFS = createUpdateRecoveryFileSystem(fs.promises);
let installedExecutable = (process.platform === "linux" && process.env.APPIMAGE) || process.execPath;
const receipts = createUpdateReceiptHandlers({
    appID: APP_CONFIG.APP_ID, installedExecutable,
    openExecutable: () => fs.createReadStream(installedExecutable),
    env: process.env, fetch, recoveryFS, getUpdateReceiptPath, recordTelemetry,
});
const updateTrial = process.platform === "linux" && process.env.APPIMAGE &&
    UPDATE_CONFIG.PROVIDER === "generic" && UPDATE_CONFIG.CHANNEL === "stable" &&
    /^https:\/\/[^/]+\/.*updates\/[^/]+\/stable\/?$/.test(UPDATE_CONFIG.SERVER_URL)
    ? createUpdateTrial({ userData: app.getPath("userData"), image: process.env.APPIMAGE, version: APP_CONFIG.APP_VERSION, server: UPDATE_CONFIG.SERVER_URL })
    : undefined;
const desktopUpdater = createDesktopUpdater({
    trial: updateTrial,
    appConfig: APP_CONFIG, updateConfig: UPDATE_CONFIG, isUpdateApplyTest,
    getMainWindow: () => mainWindow,
    getUpdater: () => autoUpdater,
    recoveryFS, getUpdateIntentPath, getUpdateStatePath,
    installedExecutableDigest: receipts.installedExecutableDigest, recordTelemetry,
});
const { persistUpdateState, setupAutoUpdater, checkForUpdatesManually } = desktopUpdater;

const { recoverUpdateIntent, finalizeUpdateReceipt } = createUpdateSession({
    version: APP_CONFIG.APP_VERSION, installedExecutable: () => installedExecutable,
    receipts, recoveryFS, getUpdateIntentPath, persistUpdateState, recordTelemetry,
});

function createUpdateRecoveryFileSystem(promises: typeof fs.promises) {
    return {
        readFile: (filePath: string, encoding: "utf-8") => promises.readFile(filePath, encoding),
        writeFile: (filePath: string, content: string, encoding?: "utf-8") => encoding ? promises.writeFile(filePath, content, encoding) : promises.writeFile(filePath, content),
        rename: (from: string, to: string) => promises.rename(from, to),
        unlink: (filePath: string) => promises.unlink(filePath),
    };
}

async function recordTelemetry(event: string, details: Record<string, unknown> = {}, level: TelemetryLevel = "info"): Promise<void> {
    if (!telemetryRecorder) return;
    await telemetryRecorder.record(event, details, level);
}

async function finalizeDemoTrace(): Promise<void> {
    if (!isSmokeTestDemo || demoTraceFinalizing) return;
    demoTraceFinalizing = true;
    if (!demoRecordingEnded) {
        demoRecordingEnded = true;
        await packagedLaunch.emit("recording_ended", "screen-recorder", "recorder");
    }
    await recordPackagedRuntimeWaterfallMarks();
    await packagedLaunch.complete();
    await stopLaunchProfiler();
    await shutdownRuntime();
    app.quit();
    process.exit(0);
}

async function recordPackagedRuntimeWaterfallMarks(): Promise<void> {
    const appSessionStartedAt = telemetryRecorder?.session.startedAt;
    if (!isSmokeTestDemo || !runtimeControlClient || !appSessionStartedAt) return;
    const sessionStartedAt = Date.parse(appSessionStartedAt);
    try {
        const telemetry = await runtimeControlClient.request<RuntimeTelemetryResponse>("/telemetry");
        if (typeof telemetry === "string" || !telemetry.path) return;
        const contents = await fs.promises.readFile(telemetry.path, "utf8");
        for (const line of contents.split(/\r?\n/)) {
            if (!line.trim()) continue;
            try {
                const event = JSON.parse(line) as { ts?: string; event?: string; service_id?: string; details?: Record<string, unknown> };
                const serviceId = String(event.service_id || event.details?.service_id || "").trim();
                const observedAt = event.ts || "";
                const observedTime = Date.parse(observedAt);
                if (!serviceId || !Number.isFinite(observedTime) || observedTime < sessionStartedAt) continue;
                if (event.event === "service_start") {
                    await packagedLaunch.emit("runtime_service_event", serviceId, "backend", {
                        mark_name: `service_spawned:${serviceId}`, observed_at: observedAt,
                    });
                } else if (event.event === "service_health_probe" && event.details?.success === true) {
                    const attempt = Math.max(1, Number(event.details.attempt) || 1);
                    await packagedLaunch.emit("runtime_service_event", serviceId, "backend", {
                        mark_name: `service_health_success:${serviceId}:attempt-${attempt}`, observed_at: observedAt,
                    });
                }
            } catch { /* malformed runtime telemetry does not invalidate the launch */ }
        }
    } catch (error) {
        await recordTelemetry("packaged_runtime_waterfall_unavailable", { reason: String(error) }, "warn");
    }
}

// ===== RUNTIME CONTROL CLIENT INTEGRATION =====

async function resolveRuntimeTokenPath(): Promise<string | null> {
    if (!RUNTIME_CONTROL.ENABLED) return null;
    if (RUNTIME_CONTROL.TOKEN_PATH_ENV) return RUNTIME_CONTROL.TOKEN_PATH_ENV;
    if (!app.isReady()) await app.whenReady();
    const rel = BUNDLED_RUNTIME.TOKEN_REL || "runtime/auth-token";
    return path.join(app.getPath("userData"), rel);
}

async function getLocalSessionToken(): Promise<string | null> {
    const tokenPath = await resolveRuntimeTokenPath();
    if (!tokenPath) return null;
    try {
        const token = (await fs.promises.readFile(tokenPath, "utf8")).trim();
        return token || null;
    } catch {
        return null;
    }
}

async function initializeRuntimeControlClient(): Promise<void> {
    if (!RUNTIME_CONTROL.ENABLED) return;
    // The bundled path fills PORT from the port the runtime published. Anything
    // else must be told the port explicitly: guessing a well-known one dials
    // whatever happens to be listening there instead of failing.
    if (!Number.isInteger(RUNTIME_CONTROL.PORT) || RUNTIME_CONTROL.PORT <= 0 || RUNTIME_CONTROL.PORT > 65535) {
        throw new Error("Runtime control is enabled but no control port is known; set RUNTIME_CONTROL_PORT or start the bundled runtime.");
    }
    const tokenPath = await resolveRuntimeTokenPath();
    // DOC: docs/internal/SEAMS.md#runtime-control-client
    // Factory order: (http, fs, timer, config) - matches control-client.ts signature
    runtimeControlClient = createRuntimeControlClient(
        createFetchRuntimeHttpClient(),              // Uses global fetch (no argument needed)
        createNodeRuntimeFileSystem(fs.promises),    // Requires fs.promises, not fs
        createRealTimer(),                           // Real timer for production
        {
            enabled: RUNTIME_CONTROL.ENABLED,
            host: RUNTIME_CONTROL.HOST,
            port: RUNTIME_CONTROL.PORT,
            tokenPath: tokenPath ?? "",              // Empty string if undefined (module handles this)
            telemetryUploadUrl: RUNTIME_CONTROL.TELEMETRY_UPLOAD_URL,
            logLines: 100,                           // Default log tail lines for diagnostics
        }
    );
}

async function collectRuntimeDiagnostics(): Promise<RuntimeDiagnostics> {
    if (!runtimeControlClient) throw new Error("Runtime control client not initialized");
    const [ready, ports, telemetry] = await Promise.all([
        runtimeControlClient.request<RuntimeReadyResponse>("/readyz"),
        runtimeControlClient.request<RuntimePortsResponse>("/ports"),
        runtimeControlClient.request<RuntimeTelemetryResponse>("/telemetry"),
    ]);
    const logs: Record<string, string> = {};
    const services = new Set<string>();
    Object.keys((ready as RuntimeReadyResponse)?.details || {}).forEach(svc => services.add(svc));
    Object.keys((ports as RuntimePortsResponse)?.services || {}).forEach(svc => services.add(svc));
    for (const serviceId of services) {
        try {
            const logData = await runtimeControlClient.request<string>(
                `/logs/tail?serviceId=${encodeURIComponent(serviceId)}&lines=${RUNTIME_CONTROL.LOG_LINES}`,
                { expectText: true }
            );
            if (typeof logData === "string") logs[serviceId] = logData;
        } catch (error) {
            logs[serviceId] = `Failed to load logs: ${error}`;
        }
    }
    const diagnostics: RuntimeDiagnostics = { ready: ready as RuntimeReadyResponse, ports: ports as RuntimePortsResponse, logs };
    if ((ready as RuntimeReadyResponse)?.gpu) diagnostics.gpu = (ready as RuntimeReadyResponse).gpu;
    const tel = typeof telemetry === "string" ? undefined : telemetry;
    if (tel?.path) diagnostics.telemetryPath = tel.path;
    if (tel?.upload_url) diagnostics.telemetryUploadUrl = tel.upload_url;
    return diagnostics;
}

async function showRuntimeDiagnostics(): Promise<void> {
    if (!RUNTIME_CONTROL.ENABLED) {
        await dialog.showMessageBox({ type: "info", title: "Runtime diagnostics unavailable", message: "Runtime control is disabled for this build." });
        return;
    }
    try {
        const diagnostics = await collectRuntimeDiagnostics();
        const messageLines = [`Ready: ${diagnostics.ready.ready ? "yes" : "no"}`, `Services: ${Object.keys(diagnostics.ports.services || diagnostics.ready.details || {}).length}`];
        const detailLines: string[] = [];
        // Build detail lines (GPU, readiness, ports, logs)
        const gpuInfo = diagnostics.gpu || diagnostics.ready.gpu;
        if (gpuInfo) {
            detailLines.push(`GPU: ${gpuInfo.available ? "available" : "not available"}${gpuInfo.method ? ` via ${gpuInfo.method}` : ""}${gpuInfo.reason ? ` (${gpuInfo.reason})` : ""}`);
        }
        for (const [svc, info] of Object.entries(diagnostics.ready.details || {})) {
            detailLines.push(`- ${svc}: ${info.ready ? "ready" : "not ready"}${info.message || info.reason ? ` (${info.message || info.reason})` : ""}`);
        }
        if (diagnostics.ports.services) {
            detailLines.push("Ports:");
            for (const [svc, svcPorts] of Object.entries(diagnostics.ports.services)) {
                detailLines.push(`- ${svc}: ${Object.entries(svcPorts as Record<string, number>).map(([n, v]) => `${n}=${v}`).join(", ")}`);
            }
        }
        const buttons: string[] = ["Close"];
        const uploadURL = RUNTIME_CONTROL.TELEMETRY_UPLOAD_URL || diagnostics.telemetryUploadUrl || "";
        if (diagnostics.telemetryPath) buttons.unshift("Copy telemetry path");
        if (uploadURL && diagnostics.telemetryPath) buttons.unshift("Upload telemetry");
        const result = await dialog.showMessageBox({
            type: diagnostics.ready.ready ? "info" : "warning",
            title: "Bundled runtime diagnostics",
            message: messageLines.join("\n"),
            detail: detailLines.join("\n"),
            buttons,
            defaultId: buttons.length - 1,
            cancelId: buttons.length - 1,
        });
        const picked = buttons[result.response];
        if (picked === "Copy telemetry path" && diagnostics.telemetryPath) {
            clipboard.writeText(diagnostics.telemetryPath);
            void recordTelemetry("runtime_diag_copy_path", { path: diagnostics.telemetryPath });
        } else if (picked === "Upload telemetry" && diagnostics.telemetryPath && uploadURL && telemetryUploader) {
            try {
                await telemetryUploader.upload(diagnostics.telemetryPath, uploadURL, "manual");
                await dialog.showMessageBox({ type: "info", title: "Telemetry uploaded", message: "Runtime telemetry uploaded successfully." });
            } catch (error) {
                await dialog.showMessageBox({ type: "error", title: "Telemetry upload failed", message: String(error) });
            }
        }
    } catch (error) {
        await dialog.showMessageBox({ type: "error", title: "Runtime diagnostics", message: `Failed to query runtime: ${error}` });
    }
}

// ===== SECRET PROMPT UI =====

function escapeHTML(input: string): string {
    return input.replace(/[&<>"']/g, char => {
        const map: Record<string, string> = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
        return map[char] || char;
    });
}

async function promptForSecretValue(secret: RuntimeSecret): Promise<string | null> {
    const channel = `secret-submit-${Date.now()}-${Math.random().toString(16).slice(2)}`;
    const modal = new BrowserWindow({
        modal: true, width: 460, height: 320, resizable: false, minimizable: false, maximizable: false,
        title: `Configure ${APP_CONFIG.APP_DISPLAY_NAME}`,
        webPreferences: { nodeIntegration: true, contextIsolation: false },
        show: false,
        ...(mainWindow && { parent: mainWindow }),
    });
    const label = escapeHTML(secret.prompt?.label || secret.id);
    const description = escapeHTML(secret.prompt?.description || secret.description || "Enter a value for this secret.");
    const body = `<!doctype html><html><body style="font-family:sans-serif;padding:16px;background:#0f172a;color:#e2e8f0;"><h2 style="margin-top:0;">${label}</h2><p style="margin-bottom:12px;">${description}</p><form id="secret-form" style="display:flex;flex-direction:column;gap:12px;"><input id="secret-value" type="password" placeholder="Value" autofocus style="padding:10px 12px;border-radius:8px;border:1px solid #334155;background:#1e293b;color:#e2e8f0;"><div style="display:flex;justify-content:flex-end;gap:8px;"><button type="button" id="cancel" style="padding:8px 12px;border-radius:6px;border:1px solid #334155;background:#0f172a;color:#e2e8f0;">Cancel</button><button type="submit" style="padding:8px 12px;border-radius:6px;border:none;background:#10b981;color:#0f172a;font-weight:600;">Save</button></div></form><script>const{ipcRenderer}=require('electron');const form=document.getElementById('secret-form');const input=document.getElementById('secret-value');form.addEventListener('submit',e=>{e.preventDefault();ipcRenderer.send('${channel}',input.value);});document.getElementById('cancel').addEventListener('click',()=>{ipcRenderer.send('${channel}',null);});</script></body></html>`;
    await modal.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(body)}`);
    modal.once("ready-to-show", () => modal.show());
    return new Promise<string | null>(resolve => {
        let settled = false;
        const finish = (value: string | null) => {
            if (settled) return;
            settled = true;
            ipcMain.removeAllListeners(channel);
            if (!modal.isDestroyed()) modal.close();
            resolve(value);
        };
        ipcMain.once(channel, (_event, value: string | null) => finish(value));
        modal.on("closed", () => finish(null));
    });
}

async function ensureRuntimeSecretsIfNeeded(): Promise<void> {
    if (!RUNTIME_CONTROL.ENABLED || !runtimeControlClient) return;
    try {
        const fetchSecrets = async (): Promise<RuntimeSecret[]> => {
            const status = await runtimeControlClient!.request<RuntimeSecretsResponse>("/secrets");
            return (status as RuntimeSecretsResponse)?.secrets || [];
        };
        const current = await fetchSecrets();
        const missing = current.filter(sec => sec.class === "user_prompt" && sec.required && !sec.has_value);
        if (missing.length === 0) return;
        const collected: Record<string, string> = {};
        for (const secret of missing) {
            const value = await promptForSecretValue(secret);
            if (value?.trim()) collected[secret.id] = value.trim();
        }
        if (Object.keys(collected).length === 0) throw new Error("Required secrets were not provided.");
        await runtimeControlClient.request("/secrets", { method: "POST", body: { secrets: collected } });
        const refreshed = await fetchSecrets();
        const stillMissing = refreshed.filter(sec => sec.class === "user_prompt" && sec.required && !sec.has_value);
        if (stillMissing.length > 0) throw new Error(`Secrets still missing: ${stillMissing.map(s => s.id).join(", ")}`);
    } catch (error) {
        console.error("[Desktop App] Failed to sync runtime secrets:", error);
        dialog.showErrorBox("Secrets required", String(error));
        throw error;
    }
}

// ===== LOCAL VROOLI BOOTSTRAP =====

async function getBootstrapStatePath(): Promise<string> {
    if (!bootstrapStatePath) {
        if (!app.isReady()) await app.whenReady();
        bootstrapStatePath = path.join(app.getPath("userData"), "local-vrooli-bootstrap.json");
    }
    return bootstrapStatePath;
}

async function loadBootstrapState(): Promise<LocalBootstrapState> {
    if (bootstrapStateCache) return bootstrapStateCache;
    try {
        const raw = await fs.promises.readFile(await getBootstrapStatePath(), "utf-8");
        bootstrapStateCache = JSON.parse(raw);
    } catch {
        bootstrapStateCache = {};
    }
    return bootstrapStateCache!;
}

async function saveBootstrapState(state: LocalBootstrapState): Promise<void> {
    bootstrapStateCache = state;
    await fs.promises.writeFile(await getBootstrapStatePath(), JSON.stringify(state, null, 2));
}

async function getDesktopInstallationId(): Promise<string> {
    if (!desktopInstallationIdPromise) {
        desktopInstallationIdPromise = (async () => {
            const statePath = await getBootstrapStatePath();
            let state: LocalBootstrapState;
            let stateReadFromDisk = false;
            try {
                const raw = await fs.promises.readFile(statePath, "utf-8");
                const parsed = JSON.parse(raw) as unknown;
                if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
                    throw new Error("saved desktop configuration is invalid");
                }
                state = parsed as LocalBootstrapState;
                bootstrapStateCache = state;
                stateReadFromDisk = true;
            } catch (error) {
                if (!(error instanceof Error && "code" in error && error.code === "ENOENT")) throw error;
                state = await loadBootstrapState();
            }
            if (state.desktopInstallationId !== undefined) {
                if (typeof state.desktopInstallationId === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(state.desktopInstallationId)) {
                    if (!stateReadFromDisk) await saveBootstrapState(state);
                    return state.desktopInstallationId;
                }
                throw new Error("saved desktop installation identity is invalid; refusing to create a replacement");
            }
            const installationId = randomUUID();
            state.desktopInstallationId = installationId;
            await saveBootstrapState(state);
            return installationId;
        })().catch((error: unknown) => {
            desktopInstallationIdPromise = null;
            throw error;
        });
    }
    return desktopInstallationIdPromise;
}

async function locateBinaryInPath(binary: string): Promise<string | null> {
    return new Promise(resolve => {
        const locator = process.platform === "win32" ? "where" : "which";
        const checker = spawn(locator, [binary], { shell: false });
        let output = "";
        checker.stdout?.on("data", data => { output += data.toString(); });
        checker.on("error", () => resolve(null));
        checker.on("close", code => {
            if (code === 0) {
                const line = output.split(/\r?\n/).find(item => item.trim().length > 0);
                resolve(line?.trim() || binary);
            } else {
                resolve(null);
            }
        });
    });
}

async function resolveVrooliCommand(): Promise<string | null> {
    if (!shouldBootstrapLocalVrooli) return null;
    if (localVrooliRuntime.vrooliBinary) return localVrooliRuntime.vrooliBinary;
    const preferred = LOCAL_VROOLI_BOOTSTRAP.VROOLI_BINARY?.trim();
    if (preferred && preferred !== "vrooli" && (preferred.includes(path.sep) || preferred.includes("/"))) {
        if (await pathExists(preferred)) { localVrooliRuntime.vrooliBinary = preferred; return preferred; }
    } else if (preferred && preferred !== "" && preferred !== "vrooli") {
        localVrooliRuntime.vrooliBinary = preferred; return preferred;
    }
    const state = await loadBootstrapState();
    if (state.vrooliPath && await pathExists(state.vrooliPath)) { localVrooliRuntime.vrooliBinary = state.vrooliPath; return state.vrooliPath; }
    const located = await locateBinaryInPath("vrooli");
    if (located) { localVrooliRuntime.vrooliBinary = located; return located; }
    if (process.platform === "win32") {
        const locatedCmd = await locateBinaryInPath("vrooli.cmd");
        if (locatedCmd) { localVrooliRuntime.vrooliBinary = locatedCmd; return locatedCmd; }
    }
    // Prompt user to locate binary
    const response = await dialog.showMessageBox({ type: "question", title: "Locate Vrooli", message: "The Vrooli CLI is required. Locate the vrooli binary or cancel.", buttons: ["Locate Vrooli", "Cancel"], defaultId: 0, cancelId: 1 });
    if (response.response !== 0) return null;
    const openResult = await dialog.showOpenDialog({ title: "Select vrooli executable", properties: ["openFile"], filters: [{ name: "Executable", extensions: process.platform === "win32" ? ["exe", "cmd", "bat"] : ["sh", ""] }] });
    if (openResult.canceled || openResult.filePaths.length === 0) return null;
    const userSelection = openResult.filePaths[0]!;
    const updatedState = await loadBootstrapState();
    updatedState.vrooliPath = userSelection;
    await saveBootstrapState(updatedState);
    localVrooliRuntime.vrooliBinary = userSelection;
    return userSelection;
}

async function runVrooliCommand(binary: string, args: string[], options: { timeoutMs?: number; ignoreErrors?: boolean } = {}): Promise<{ success: boolean; stdout: string; stderr: string; code: number }> {
    return new Promise(resolve => {
        const cmd = process.platform === "win32" && binary.includes(" ") ? `"${binary}"` : binary;
        const child = spawn(cmd, args, { shell: process.platform === "win32" });
        let stdout = "", stderr = "", finished = false;
        const timeout = options.timeoutMs ? setTimeout(() => { if (!finished) { finished = true; child.kill(); resolve({ success: false, stdout, stderr: `${stderr}\nCommand timed out`, code: -1 }); } }, options.timeoutMs) : null;
        child.stdout?.on("data", data => { stdout += data.toString(); });
        child.stderr?.on("data", data => { stderr += data.toString(); });
        child.on("error", error => { if (timeout) clearTimeout(timeout); if (!finished) { finished = true; resolve({ success: false, stdout, stderr: error.message, code: -1 }); } });
        child.on("close", code => { if (timeout) clearTimeout(timeout); if (!finished) { finished = true; resolve({ success: code === 0, stdout, stderr, code: code ?? -1 }); } });
    });
}

async function ensureLocalVrooliReady(): Promise<void> {
    if (!shouldBootstrapLocalVrooli) return;
    const vrooliBinary = await resolveVrooliCommand();
    if (!vrooliBinary) { void recordTelemetry("local_vrooli_bootstrap_skipped", { reason: "vrooli_not_found" }); dialog.showErrorBox("Vrooli CLI Missing", "Install the Vrooli CLI or run the scenario manually."); return; }
    const state = await loadBootstrapState();
    if (!state.setupCompleted) {
        void recordTelemetry("local_vrooli_setup_attempt");
        const setupResult = await runVrooliCommand(vrooliBinary, ["setup", "--yes", "yes", "--skip-sudo", "yes"], { timeoutMs: 5 * 60 * 1000 });
        if (!setupResult.success) { void recordTelemetry("local_vrooli_setup_failed", { stderr: setupResult.stderr }); dialog.showErrorBox("Vrooli Setup Failed", "Unable to run 'vrooli setup'. Please run it manually."); return; }
        state.setupCompleted = true;
        await saveBootstrapState(state);
    }
    const statusResult = await runVrooliCommand(vrooliBinary, ["scenario", "status", LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME!], { ignoreErrors: true, timeoutMs: 60 * 1000 });
    if (statusResult.success) { void recordTelemetry("local_vrooli_already_running"); return; }
    void recordTelemetry("local_vrooli_start_attempt");
    const startResult = await runVrooliCommand(vrooliBinary, ["scenario", "start", LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME!], { timeoutMs: 3 * 60 * 1000 });
    if (!startResult.success) { void recordTelemetry("local_vrooli_start_failed", { stderr: startResult.stderr }); dialog.showErrorBox("Unable to Start Scenario", `vrooli failed to start ${LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME}.`); return; }
    localVrooliRuntime.startedByApp = true;
    for (let i = 0; i < 10; i++) {
        const checkResult = await runVrooliCommand(vrooliBinary, ["scenario", "status", LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME!], { ignoreErrors: true, timeoutMs: 60 * 1000 });
        if (checkResult.success) { void recordTelemetry("local_vrooli_started"); return; }
        await delay(3000);
    }
    void recordTelemetry("local_vrooli_start_timeout");
    dialog.showErrorBox("Scenario Not Ready", `${LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME} did not become healthy in time.`);
}

async function shutdownLocalVrooli(): Promise<void> {
    if (!shouldBootstrapLocalVrooli || !localVrooliRuntime.startedByApp || !localVrooliRuntime.vrooliBinary) return;
    void recordTelemetry("local_vrooli_stop_attempt");
    await runVrooliCommand(localVrooliRuntime.vrooliBinary, ["scenario", "stop", LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME!], { timeoutMs: 60 * 1000, ignoreErrors: true });
    localVrooliRuntime.startedByApp = false;
}

// ===== SERVER READINESS =====

async function checkServerReady(url: string, timeout: number): Promise<void> {
    await applyStartupDelay("SERVER_READY");
    const httpClient = createElectronReadinessChecker(electronNet);
    const config: ReadinessConfig = { url, timeoutMs: timeout, pollIntervalMs: APP_CONFIG.SERVER_CHECK_INTERVAL_MS, acceptableStatusCodes: DEFAULT_READINESS_CONFIG.acceptableStatusCodes, acceptAny2xx: true };
    const result = await checkServerReadiness(httpClient, config, undefined, (attempt, elapsed) => {
        if (attempt % 10 === 0) console.log(`[Desktop App] Server check attempt ${attempt}, elapsed: ${elapsed}ms`);
        updateSplashStatus("loading-ui", "Waiting for a connection…");
    });
    if (result.ready) {
        console.log(`[Desktop App] Server ready at ${url} (status: ${result.statusCode}, took: ${result.durationMs}ms)`);
        void recordTelemetry("server_ready", { url, statusCode: result.statusCode, durationMs: result.durationMs });
        await packagedLaunch.emit("server_ready", "scenario-service", "scenario_service", { status: String(result.statusCode ?? "ok") });
    } else {
        const errorMsg = result.statusCode !== undefined
            ? `Server at ${url} returned status ${result.statusCode} (expected 2xx). ${result.error ?? ""}`.trim()
            : result.error ?? `Server not ready at ${url} within ${timeout}ms`;
        console.error(`[Desktop App] ${errorMsg}`);
        void recordTelemetry("dependency_unreachable", { url, timeoutMs: timeout, lastStatusCode: result.statusCode, error: result.error }, "error");
        throw new Error(errorMsg);
    }
}

// ===== SPLASH WINDOW HELPERS =====

function updateSplashStatus(phase: StartupPhase, customMessage?: string): void {
    if (!splashManager) return;
    const status: SplashStatus = { phase, message: customMessage ?? PHASE_MESSAGES[phase] };
    splashManager.updateStatus(status);
}

let graphicsStoppedDuringStartup = false;
if (isBundledMode && process.platform === "win32") {
    app.on("child-process-gone", (_event, details) => {
        if (details.type === "GPU" && details.reason !== "clean-exit" && !telemetryRecorder?.session.readyAt) {
            graphicsStoppedDuringStartup = true;
        }
    });
}

// Retry, Close, Escape cancellation, and native prompt answers share one
// terminal owner. Cleanup must finish before a retry is launched so the old
// attempt cannot stop or block the replacement. A ready app still uses the
// normal quit path so update consent and other quit guards stay authoritative.
async function settleStartup(
    action: "retry" | "close" | "cancel",
    options: { relaunch?: () => void; basicGraphics?: boolean; prepareWindows?: boolean } = {},
): Promise<void> {
    if (!startupActionGate.claim()) return;
    if (action === "cancel") {
        startupCheckpoint("cancellation", "begin");
        console.log("[Desktop App] Cancelling startup...");
        void recordTelemetry("startup_cancelled_by_user");
    }
    if (runtimeProcess || runtimeShutdownPromise) await shutdownRuntime();
    if (serverProcess) { serverProcess.kill(); serverProcess = null; }
    if (options.relaunch) {
        startupCheckpoint("relaunch", options.basicGraphics ? "basic-graphics" : "normal");
        options.relaunch();
    }
    if (options.prepareWindows) {
        // A frozen, never-shown renderer cannot finish beforeunload. The
        // supervisor is already stopped and these windows contain only startup
        // UI. Leave an active session entirely untouched.
        presentationController?.prepareQuit();
        if (exitFailedStartupImmediately()) return;
        startupCheckpoint("release", "begin");
        const released = releaseStartupWindow(mainWindow);
        startupCheckpoint("release", released ? "destroyed" : "skipped");
        startupCheckpoint("cleanup", "splash-begin");
        await closeSplashWindow();
        startupCheckpoint("cleanup", "splash-complete");
    } else if (action === "cancel") {
        if (exitFailedStartupImmediately()) return;
        startupCheckpoint("cleanup", "splash-begin");
        if (splashManager) { await splashManager.close(); splashManager = null; }
        startupCheckpoint("cleanup", "splash-complete");
        startupCheckpoint("release", "begin");
        const released = releaseStartupWindow(mainWindow);
        startupCheckpoint("release", released ? "destroyed" : "skipped");
    } else {
        if (exitFailedStartupImmediately()) return;
        presentationController?.prepareQuit();
        startupCheckpoint("release", "begin");
        const released = releaseStartupWindow(mainWindow);
        startupCheckpoint("release", released ? "destroyed" : "skipped");
        startupCheckpoint("cleanup", "splash-begin");
        await closeSplashWindow();
        startupCheckpoint("cleanup", "splash-complete");
    }
    startupCheckpoint("prompt", "quit");
    app.quit();
}

function showStartupProblem(report: { title: string; message: string; suggestion: string; code: string }, recoverable = true): void {
    if (startupActionGate.claimed() || !startupProblemGate.claim()) return;
    // If Chromium itself failed, its splash and retry button may be
    // unresponsive too. The system dialog can still close or relaunch.
    const basic = report.code === "START_GRAPHICS";
    if (!splashManager || basic || report.code === "START_WINDOW") {
        const retry = basic ? "Open with basic graphics" : "Try again";
        // Keep the stalled renderer alive until the decision. Focusing the
        // app here can bring the hidden splash back over the native prompt.
        splashManager?.releasePresentation();
        const options: Electron.MessageBoxOptions = {
            type: "warning", title: APP_CONFIG.APP_DISPLAY_NAME, message: report.title,
            detail: report.message + "\n\n" + report.suggestion,
            buttons: recoverable ? [retry, "Close"] : ["Close"], defaultId: 0, cancelId: recoverable ? 1 : 0,
        };
        startupCheckpoint("prompt", basic ? "native-graphics" : "native-window");
        const prompt = dialog.showMessageBox(options);
        startupCheckpoint("prompt", "shown");
        void prompt.then(
            ({ response }) => {
                const retryChosen = recoverable && response === 0;
                startupCheckpoint("prompt", retryChosen ? "resolved-retry" : "resolved-close");
                return retryChosen;
            },
            () => {
                startupCheckpoint("prompt", "rejected");
                return false;
            },
        ).then(retryChosen => settleStartup(retryChosen ? "retry" : "close", {
            relaunch: !retryChosen ? undefined : basic
                ? () => app.relaunch({ args: relaunchArguments(process.argv.slice(1), true) })
                : () => app.relaunch(),
            basicGraphics: basic,
            prepareWindows: (basic || report.code === "START_WINDOW") && !telemetryRecorder?.session.readyAt,
        }));
        return;
    }
    // Prepare a bounded, inspectable support note. Only this preview can be
    // copied. Never send service output, exception text or paths to the splash.
    const logs = [
        report.code,
        APP_CONFIG.APP_DISPLAY_NAME + " " + APP_CONFIG.APP_VERSION,
        process.platform + " " + process.arch,
        "Session " + sessionId,
    ];
    startupCheckpoint("prompt", "splash-error");
    splashManager.clearLogs();
    splashManager.onCopyLogs(() => logs.join("\n"));
    if (recoverable) splashManager.onRetry(() => {
        void settleStartup("retry", { relaunch: () => app.relaunch() });
    });
    splashManager.updateStatus({
        phase: "error",
        message: report.title,
        error: { title: report.title, message: report.message, suggestion: report.suggestion, recoverable, logs },
    });
    startupCheckpoint("prompt", "shown");
    // The in-window error remains interactive; release waits for the terminal
    // retry/close path so a stalled hidden window cannot block the UI update.
    startupCheckpoint("release", "skipped");
}

// ===== BUNDLED RUNTIME STARTUP =====

function bundleCandidates(): string[] {
    const bundleRoot = BUNDLED_RUNTIME.ROOT || "bundle";
    return [path.join(process.resourcesPath, bundleRoot), path.join(app.getAppPath(), bundleRoot)];
}

async function startBundledRuntime(): Promise<string> {
    return startDesktopBundledRuntime({
        resourcesPath: process.resourcesPath,
        appPath: app.getAppPath(),
        root: BUNDLED_RUNTIME.ROOT,
        appData: getRuntimeAppDataRoot(),
        tokenRelativePath: BUNDLED_RUNTIME.TOKEN_REL,
        parallelStart: APP_CONFIG.OPTIMIZATION_PROFILE.sharedRuntimeReadiness,
        ...(AUTH_CONFIG.LPBS_URL ? { nativeSession: { lpbsURL: AUTH_CONFIG.LPBS_URL } } : {}),
        prepareEnvironment(env) {
            deviceControlRenderer?.bindSupervisor(env);
            installedAppWindows?.bindSupervisor(env);
        },
        // A previous bundle may have cached a document at the same loopback
        // origin. Preserve cookies, IndexedDB, settings and the data root.
        onReplacement: () => session.defaultSession.clearCache(),
        launch: packagedLaunch,
        ...(isSmokeTest ? { smoke: SmokeTestProtocol } : {}),
        progress: phase => updateSplashStatus(phase),
        record: recordTelemetry,
        timeout: serverCheckTimeoutMs,
        endpoints: {
            uiService: BUNDLED_RUNTIME.UI_SERVICE,
            uiPortName: BUNDLED_RUNTIME.UI_PORT_NAME,
            targetPath: BUNDLED_TARGET_PATH,
        },
        adopt(runtime) {
            runtimeProcess = runtime.child;
            exitTracker = runtime.tracker;
            RUNTIME_CONTROL.TOKEN_PATH_ENV = runtime.tokenPath;
        },
        async connect(port) {
            RUNTIME_CONTROL.PORT = port;
            await initializeRuntimeControlClient();
            return runtimeControlClient!;
        },
        async prepare() {
            await ensureRuntimeSecretsIfNeeded();
            await applyStartupDelay("RUNTIME_READY");
        },
    });
}

function shutdownRuntime(): Promise<void> {
    if (runtimeShutdownPromise) return runtimeShutdownPromise;
    const child = runtimeProcess;
    const pending = (async () => {
        startupCheckpoint("cleanup", "runtime-begin");
        if (!child) { startupCheckpoint("cleanup", "runtime-complete"); return; }
        const hasExited = (): boolean => child.exitCode !== null || child.signalCode !== null;
        const waitForExit = async (timeoutMs: number): Promise<boolean> => await new Promise(resolve => {
            if (hasExited()) { resolve(true); return; }
            const timer = setTimeout(() => { child.removeListener("exit", onExit); resolve(false); }, timeoutMs);
            const onExit = () => { clearTimeout(timer); resolve(true); };
            child.once("exit", onExit);
        });
        let exited = hasExited();
        if (!exited) {
            if (RUNTIME_CONTROL.ENABLED && runtimeControlClient) {
                try { await runtimeControlClient.request("/shutdown", { method: "POST", signal: AbortSignal.timeout(2000) }); } catch (error) { console.warn("[Desktop App] Failed to request runtime shutdown", error); }
            }
            exited = await waitForExit(5000);
        }
        if (!exited) {
            signalBundledRuntimeGroup(child, "SIGTERM");
            exited = await waitForExit(2000);
        }
        // A clean supervisor exit does not prove every helper left its owned
        // process group. Reap the group after graceful shutdown as well. On
        // Windows, skip tree termination once the leader is gone so a stale
        // PID can never target a retry's new process.
        if (process.platform !== "win32" || !exited) {
            signalBundledRuntimeGroup(child, "SIGKILL");
            if (!exited) exited = await waitForExit(1000);
        }
        if (!exited) {
            // Keep the direct child as a final bounded fallback if group
            // signaling did not reap it.
            try { child.kill("SIGKILL"); } catch { /* process already exited */ }
            await waitForExit(1000);
        }
        startupCheckpoint("cleanup", "runtime-complete");
    })().finally(() => {
        if (runtimeShutdownPromise === pending) runtimeShutdownPromise = null;
        if (runtimeProcess === child) runtimeProcess = null;
    });
    runtimeShutdownPromise = pending;
    return pending;
}

// ===== SCENARIO SERVER (NON-BUNDLED MODES) =====

async function startScenarioServer(): Promise<void> {
    if (APP_CONFIG.SERVER_TYPE === "external") { console.log(`[Desktop App] Using external server: ${APP_CONFIG.SERVER_PATH}`); void recordTelemetry("external_server_mode", { serverPath: APP_CONFIG.SERVER_PATH }); return; }
    if (APP_CONFIG.SERVER_TYPE === "static") { console.log("[Desktop App] Using static files, no server to start"); return; }
    const serverPath = path.resolve(app.getAppPath(), APP_CONFIG.SERVER_PATH);
    console.log(`[Desktop App] Starting scenario server: ${serverPath}`);
    try {
        const serverStdioCfg: "inherit" | ["inherit", "inherit", "pipe"] = isSmokeTest ? ["inherit", "inherit", "pipe"] : "inherit";
        let serverStderr = "";
        if (APP_CONFIG.SERVER_TYPE === "node") {
            serverProcess = fork(serverPath, [], { env: { ...process.env, PORT: APP_CONFIG.SERVER_PORT.toString(), DESKTOP_MODE: "true", API_ENDPOINT: APP_CONFIG.API_ENDPOINT }, stdio: serverStdioCfg });
        } else if (APP_CONFIG.SERVER_TYPE === "executable") {
            serverProcess = spawn(serverPath, [], { env: { ...process.env, PORT: APP_CONFIG.SERVER_PORT.toString(), DESKTOP_MODE: "true", API_ENDPOINT: APP_CONFIG.API_ENDPOINT }, stdio: serverStdioCfg });
        }
        await packagedLaunch.emit("runtime_spawned", "scenario-service", "scenario_service", { mode: APP_CONFIG.SERVER_TYPE });
        void recordTelemetry("local_server_started", { mode: APP_CONFIG.SERVER_TYPE, serverPath });
        if (serverProcess) {
            if (isSmokeTest && serverProcess.stderr) serverProcess.stderr.on("data", (data: Buffer) => { const chunk = data.toString(); serverStderr += chunk; process.stderr.write(chunk); });
            serverProcess.on("error", error => { console.error(`[Desktop App] Server process error: ${error}`); if (isSmokeTest) SmokeTestProtocol.error("runtime", `Server error: ${error.message}`); else dialog.showErrorBox("Server Error", `Failed to start scenario server: ${error.message}`); });
            serverProcess.on("exit", (code, signal) => { console.log(`[Desktop App] Server process exited with code ${code} and signal ${signal}`); if (isSmokeTest && code !== 0 && code !== null) SmokeTestProtocol.error("runtime", serverStderr.trim() ? `Server crashed (exit ${code}): ${serverStderr.slice(0, 200)}` : `Server crashed with exit code ${code}`); });
        }
    } catch (error) {
        console.error(`[Desktop App] Failed to start server: ${error}`);
        if (isSmokeTest) SmokeTestProtocol.error("runtime", `Failed to start scenario server: ${error}`);
        throw error;
    }
}

// ===== WINDOW CREATION =====

function getAppIcon(): string | undefined {
    const iconPath = path.join(app.getAppPath(), "assets");
    if (process.platform === "win32") return path.join(iconPath, "icon.ico");
    if (process.platform === "darwin") return path.join(iconPath, "icon.icns");
    return path.join(iconPath, "icon.png");
}

async function createSplashWindowManager(): Promise<void> {
    if (!APP_CONFIG.ENABLE_SPLASH) {
        await packagedLaunch.emit("splash_created", "electron", "splash", { availability: "unavailable" });
        await packagedLaunch.emit("splash_load_completed", "electron", "splash", { availability: "unavailable" });
        await packagedLaunch.emit("splash_first_paint", "electron", "splash", { availability: "unavailable" });
        return;
    }
    console.log("[Desktop App] Creating splash window...");
    splashManager = createSplashManager(BrowserWindow, app, ipcMain, path, clipboard, {
        alwaysOnTop: false,
        allowEscapeClose: true,
        onPhase: async (phase, observedAt) => {
            if (phase === "load_completed") await applyStartupDelay("SPLASH_LOAD");
            const names = {
                created: "splash_created",
                load_completed: "splash_load_completed",
                ready_to_show: "splash_ready_to_show",
                shown: "splash_shown",
                first_paint: "splash_first_paint",
            } as const;
            void packagedLaunch.emit(names[phase], "electron", "splash", observedAt ? { observed_at: observedAt } : {});
        },
    });
    splashManager.onEscapePressed(() => { console.log("[Desktop App] User requested startup cancellation via ESC"); void handleStartupCancellation(); });
    const created = await splashManager.create();
    if (!created) { console.warn("[Desktop App] Failed to create splash window, continuing without it"); splashManager = null; }
}

async function handleStartupCancellation(): Promise<void> {
    await settleStartup("cancel");
}

async function closeSplashWindow(): Promise<void> {
    if (!splashManager) return;
    const result = await splashManager.close();
    if (!result.success && result.error) console.warn("[Desktop App] Error closing splash window:", result.error);
    splashManager = null;
}

async function createMainWindow(rendererURL: string = ownedRendererURL ?? ""): Promise<BrowserWindow> {
    if (!rendererURL) throw new Error("The shell-owned renderer destination is not configured");
    ownedRendererURL = rendererURL;
    console.log("[Desktop App] Creating main window (hidden)...");
    const storage = createWindowStateStorage(app, fs, path);
    const displayProvider = createDisplayProvider(screen);
    const debugLogPath = developerToolsEnabled(APP_CONFIG) ? path.join(app.getPath("userData"), "window-state-debug.log") : undefined;
    windowStateManager = new WindowStateManager({ storage, displayProvider, ...(debugLogPath && { debugLogPath }) }, { defaultWidth: APP_CONFIG.WINDOW_WIDTH, defaultHeight: APP_CONFIG.WINDOW_HEIGHT, minWidth: 400, minHeight: 300 });
    const windowState = await windowStateManager.getInitialState();
    const shouldRestoreFullScreen = windowStateManager.wasFullScreen();
    console.log("[Desktop App] Window state:", windowState);
    console.log("[Desktop App] Will restore fullscreen:", shouldRestoreFullScreen);
    const appIcon = getAppIcon();
    mainWindow = new BrowserWindow({
        ...(!shouldRestoreFullScreen && { x: windowState.x, y: windowState.y, width: windowState.width, height: windowState.height }),
        // Catalog shells have no document menu. Keep native shortcuts,
        // Alt-menu access and diagnostics without a permanent toolbar.
        autoHideMenuBar: Boolean(installedAppWindows) && process.platform !== "darwin",
        ...(isDeviceControl && { minWidth: 400, minHeight: 300 }),
        fullscreen: shouldRestoreFullScreen, show: false, backgroundColor: APP_CONFIG.WINDOW_BACKGROUND, title: APP_CONFIG.WINDOW_TITLE,
        webPreferences: { preload: path.join(__dirname, "preload.js"), nodeIntegration: false, contextIsolation: true, sandbox: true, devTools: developerToolsEnabled(APP_CONFIG), v8CacheOptions: v8CacheOptionsForProfile(APP_CONFIG.OPTIMIZATION_PROFILE.v8SnapshotCodeCache) },
        ...(appIcon && { icon: appIcon }),
    });
    const companionWindow = mainWindow;
    mainWindow.once("closed", () => {
        if (mainWindow !== companionWindow) return;
        mainWindow = null;
        presentationController = undefined;
    });
    const onPackagedLaunchMark = (event: Electron.IpcMainEvent, value: unknown) => {
        if (event.sender !== mainWindow?.webContents || typeof value !== "object" || value === null) return;
        const mark = value as { name?: unknown; observed_at?: unknown; source?: unknown };
        if ((mark.name !== "first_contentful_paint" && mark.name !== "app_interactive") || typeof mark.observed_at !== "string") return;
        const details: Record<string, string> = { observed_at: mark.observed_at };
        if (typeof mark.source === "string") details.source = mark.source;
        void packagedLaunch.emit(mark.name, "scenario-renderer", "webview_renderer", details);
    };
    ipcMain.on("packaged-launch-mark", onPackagedLaunchMark);
    mainWindow.once("closed", () => ipcMain.removeListener("packaged-launch-mark", onPackagedLaunchMark));
    if (!telemetryRecorder?.session.readyAt) await packagedLaunch.emit("main_window_created", "electron", "renderer");
    const presentation = installPresentation(mainWindow, NATIVE_EXTENSION_CONFIG, NATIVE_EXTENSION_CONFIG?.version >= 3 ? configuredLocalActivationCapture(process.env.VROOLI_DESKTOP_ACTIVATION_CONFIG, () => companionWindow.getNativeWindowHandle()) : undefined);
    presentationController = presentation;
    if (app.isPackaged && LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME === "audio-tools") {
        if (panInsertionOwner === null) panInsertionOwner = inheritedPanInsertionOwner(process.argv);
        installPanInsertion(companionWindow, isTrustedRenderer, panInsertionOwner);
    }
    windowStateManager.manage(mainWindow, presentation?.persistenceState);
    protectRendererNavigation(mainWindow.webContents, rendererURL);
    mainWindow.webContents.setWindowOpenHandler(({ url }) => { if (isExternalBrowserURL(url)) void shell.openExternal(url); return { action: "deny" }; });
    installEditingMenu(mainWindow);
    if (developerToolsEnabled(APP_CONFIG)) mainWindow.webContents.openDevTools();
    return mainWindow;
}

async function loadAndShowMainWindow(window: BrowserWindow): Promise<void> {
    if (!ownedRendererURL) throw new Error("The shell-owned renderer destination is not configured");
    const startup = !telemetryRecorder?.session.readyAt;
    if (startup && isBundledMode) {
        const destination = ownedRendererURL;
        // The startup owner releases or destroys this hidden window on failure.
        // Calling webContents.stop() here synchronously waits on the same
        // navigation that may be paused; do not add a teardown step that can
        // block before the failure reaches recovery.
        startupCheckpoint("navigation", "begin");
        await waitForRenderer(
            () => {
                startupCheckpoint("navigation", "load-begin");
                const loading = window.loadURL(destination);
                startupCheckpoint("navigation", "load-returned");
                return loading;
            },
            serverCheckTimeoutMs,
            () => graphicsStoppedDuringStartup && !app.commandLine.hasSwitch("disable-gpu"),
            stage => startupCheckpoint("deadline", rendererDeadlineDetails[stage]),
        );
        startupCheckpoint("navigation", "complete");
    } else if (APP_CONFIG.SERVER_TYPE === "static" && !isBundledMode) {
        await window.loadFile(path.resolve(app.getAppPath(), APP_CONFIG.SERVER_PATH));
    } else {
        await window.loadURL(ownedRendererURL);
    }
    if (startup) await packagedLaunch.emit("main_window_load_completed", "electron", "renderer");
    const shouldMaximize = windowStateManager?.wasMaximized() ?? false;
    if (shouldMaximize && process.platform !== "linux") window.maximize();
    if (startup) {
        updateSplashStatus("ready");
        await closeSplashWindow();
    }
    window.show();
    if (startup) await packagedLaunch.emit("main_window_shown", "electron", "renderer");
    if (shouldMaximize && process.platform === "linux") {
        await delay(50);
        if (!window.isDestroyed()) window.maximize();
    }
    if (!window.isDestroyed()) window.focus();
}

const activateMainWindow = createMainWindowActivation({
    canActivate: () => Boolean(telemetryRecorder?.session.readyAt) && !runtimeQuitPending,
    getWindow: () => mainWindow,
    getPresentation: () => presentationController,
    create: createMainWindow,
    loadAndShow: loadAndShowMainWindow,
    onFailure: () => dialog.showErrorBox(APP_CONFIG.APP_DISPLAY_NAME, "Could not reopen the window. Try opening the app again."),
});

function activateProtocol(url?: string): void {
    const callback = url?.includes("/auth/callback");
    if (callback && url) void authManager?.handleCallback(url);
    void activateMainWindow().then(window => {
        if (url && !callback && window && !window.isDestroyed()) window.webContents.send("protocol-url", url);
    });
}

// ===== SMOKE TEST RUNNER =====

async function runSmokeTest(): Promise<void> {
    SmokeTestProtocol.init();
    // Initialize telemetry for smoke test
    const userData = app.getPath("userData");
    const telemetryPath = path.join(userData, "deployment-telemetry.jsonl");
    telemetryRecorder = createTelemetryRecorder(createTelemetryFileSystem(fs.promises), { filePath: telemetryPath, sessionId, sessionKind, deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, serverType: APP_CONFIG.SERVER_TYPE });
    await telemetryRecorder.initialize();
    await startLaunchProfiler();
    await recordTelemetry("smoke_test_started", { deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, serverType: APP_CONFIG.SERVER_TYPE });
    let success = false, failureMessage = "", runtimeUrl = "";
    try {
        if (isBundledMode) {
            if (!BUNDLED_RUNTIME.SUPPORTED) { SmokeTestProtocol.error("config", "Bundled runtime not supported"); throw new Error("Bundled runtime not supported"); }
            runtimeUrl = await startBundledRuntime();
            SmokeTestProtocol.stage.uiServerCheck();
            await checkServerReady(runtimeUrl, smokeTestTimeoutMs);
            // Stability check
            console.log(`[Smoke Test] Server ready, performing ${POST_SUCCESS_STABILITY_DELAY_MS}ms stability check...`);
            const stabilityStartTime = Date.now();
            while (Date.now() - stabilityStartTime < POST_SUCCESS_STABILITY_DELAY_MS) {
                if (exitTracker?.hasExitedUnexpectedly()) { const exitInfo = exitTracker.info; const errorMsg = exitInfo.stderr.trim() ? `Runtime crashed during stability check (exit ${exitInfo.code}): ${exitInfo.stderr.slice(0, 200)}` : `Runtime crashed during stability check with exit code ${exitInfo.code}`; SmokeTestProtocol.error("runtime", errorMsg); throw new Error(errorMsg); }
                await delay(STABILITY_CHECK_INTERVAL_MS);
            }
            console.log("[Smoke Test] Stability check passed");
        } else if (APP_CONFIG.SERVER_TYPE === "static") {
            const staticPath = path.resolve(app.getAppPath(), APP_CONFIG.SERVER_PATH);
            if (!(await pathExists(staticPath))) { SmokeTestProtocol.error("config", `Static UI missing at ${staticPath}`); throw new Error(`Static UI missing at ${staticPath}`); }
        } else {
            runtimeUrl = desktopValidationTargetURL;
            SmokeTestProtocol.stage.uiServerCheck();
            await checkServerReady(desktopValidationTargetURL, smokeTestTimeoutMs);
        }
        if (isBundledMode && exitTracker?.hasExitedUnexpectedly()) { const exitInfo = exitTracker.info; const errorMsg = exitInfo.stderr.trim() ? `Runtime crashed before completion (exit ${exitInfo.code}): ${exitInfo.stderr.slice(0, 200)}` : `Runtime crashed before completion with exit code ${exitInfo.code}`; SmokeTestProtocol.error("runtime", errorMsg); throw new Error(errorMsg); }
        SmokeTestProtocol.ready();
        success = true;
    } catch (error) {
        failureMessage = String(error);
        if (failureMessage.includes("not ready") || failureMessage.includes("timeout") || failureMessage.includes("ECONNREFUSED")) SmokeTestProtocol.error("network", failureMessage);
        else if (!failureMessage.includes("SMOKE_TEST_ERROR")) SmokeTestProtocol.error("runtime", failureMessage);
    } finally { if (isBundledMode) await shutdownRuntime(); }
    await stopLaunchProfiler();
    if (success) await recordTelemetry("smoke_test_passed", { serverUrl: runtimeUrl || SERVER_URL }); else await recordTelemetry("smoke_test_failed", { error: failureMessage }, "error");
    SmokeTestProtocol.result(success, failureMessage);
    if (smokeTestUploadURL && telemetryRecorder) {
        try {
            telemetryUploader = createTelemetryUploader(createTelemetryFileSystem(fs.promises), createFetchHttpClient(), createTelemetryPathUtils(path), { scenarioName: LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME || APP_CONFIG.APP_NAME, deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, statePath: path.join(getRuntimeAppDataRoot(), "telemetry-upload.json") });
            await telemetryUploader.upload(telemetryRecorder.getFilePath()!, smokeTestUploadURL, "smoke-test");
            SmokeTestProtocol.upload(true);
        } catch (error) { SmokeTestProtocol.upload(false, String(error)); }
    }
    await packagedLaunch.emit("protocol_completed", "electron", "main", { result: success ? "passed" : "failed" }, success ? "info" : "error");
    await packagedLaunch.complete();
    SmokeTestProtocol.exit();
    // A smoke run has no user-facing windows and must not remain alive because
    // Electron retains an internal handle after app.exit(). The runtime has
    // already been shut down in the finally block, so force the one-shot
    // validation process to terminate after its final evidence marker.
    process.exit(success ? 0 : 1);
}

// ===== APP LIFECYCLE =====

app.whenReady().then(async () => {
    // Acquire singleton ownership before touching shared telemetry or
    // startup UI. A duplicate launch is refused with no side effects.
    if (!isSmokeTest && APP_CONFIG.ENABLE_SINGLE_INSTANCE) {
        const acquired = acquireSingleInstance(app, commandLine => {
            const protocolUrl = commandLine.find(arg => arg.startsWith(`${AUTH_CONFIG.PROTOCOL}://`) || arg.startsWith(`${APP_CONFIG.APP_NAME.toLowerCase()}://`));
            activateProtocol(protocolUrl);
        });
        if (!acquired) {
            singleInstanceRefused = true;
            app.quit();
            return;
        }
    }
    // Persist the initial markers before any launch work begins. These writes
    // used to be fire-and-forget at module load, which could leave a demo
    // trace empty when the short-lived Electron process was terminated.
    await packagedLaunch.emit("recorder_started", "smoke-orchestrator", "trace");
    await packagedLaunch.emit(isSmokeTestDemo ? "demo_spawn" : "protocol_started", "electron", "main");
    await packagedLaunch.emit("electron_ready", "electron", "main");
    if (isSmokeTest) { await runSmokeTest(); return; }
    try {
        if (APP_CONFIG.OPTIMIZATION_PROFILE.secureCustomSchemeUI && !isBundledMode) {
            throw new Error("secure custom-scheme UI is supported only for bundled runtime builds");
        }
        await createSplashWindowManager();
        console.log(`[Desktop App] Version: ${APP_CONFIG.APP_VERSION}`);
        updateSplashStatus("initializing");
        systemTrayAvailable = installDesktopMenus({
            updateTrial, appConfig: APP_CONFIG, updatesEnabled: desktopUpdater.enabled, updateChannel: UPDATE_CONFIG.CHANNEL,
            fileCommands: !isDeviceControl && !installedAppWindows,
            revealWindow: mode => { void activateMainWindow(mode); },
            companion: Boolean(NATIVE_EXTENSION_CONFIG), diagnosticsEnabled: RUNTIME_CONTROL.ENABLED,
            getWindow: () => mainWindow, getPresentation: () => presentationController,
            getAppIcon, openRuntimeDiagnostics: showRuntimeDiagnostics, checkForUpdatesManually,
        });

        // Recover interrupted exports only after taking ownership of this profile.
        const userData = app.getPath("userData");
        if (installedAppWindows) {
            await reapExportSpools(userData).catch(() => {
                console.warn("[Desktop App] A temporary export could not be cleared.");
            });
        }

        const telemetryPath = path.join(userData, "deployment-telemetry.jsonl");
        telemetryRecorder = createTelemetryRecorder(createTelemetryFileSystem(fs.promises), { filePath: telemetryPath, sessionId, sessionKind, deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, serverType: APP_CONFIG.SERVER_TYPE });
        await telemetryRecorder.initialize();
        await recoverUpdateIntent();
        await startLaunchProfiler();
        telemetryUploader = createTelemetryUploader(createTelemetryFileSystem(fs.promises), createFetchHttpClient(), createTelemetryPathUtils(path), { scenarioName: LOCAL_VROOLI_BOOTSTRAP.SCENARIO_NAME || APP_CONFIG.APP_NAME, deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, statePath: path.join(getRuntimeAppDataRoot(), "telemetry-upload.json") });
        appStorage = createAppStorage(createNodeStorageFileSystem(fs.promises), createNodeStoragePathUtils(path), { userDataPath: userData });
        await appStorage.ensureDir("");
        // DOC: docs/internal/SEAMS.md#auth-module
        // createAuthManager takes a single dependency object with all seams
        authManager = createAuthManager({
            storage: { resolvePath: (p: string) => appStorage!.resolvePath(p), readFile: (p: string) => appStorage!.readFile(p), readTextFile: (p: string) => appStorage!.readTextFile(p), writeFile: (p: string, d: Buffer | string) => appStorage!.writeFile(p, d), deleteFile: (p: string) => appStorage!.deleteFile(p), ensureDir: (p: string) => appStorage!.ensureDir(p) },
            safeStorage: createElectronSafeStorage(safeStorage),
            http: createElectronAuthHttpClient(electronNet, desktopValidationContext ? validationHeaders(desktopValidationContext) : undefined, desktopValidationOrigins),
            shell: createElectronShell(shell),
            timer: createRealAuthTimer(),
            uuid: createRealUuidGenerator(randomUUID),
            pathUtils: { dirname: (p: string) => path.dirname(p) },
            config: { protocol: AUTH_CONFIG.PROTOCOL, lpbsUrl: AUTH_CONFIG.LPBS_URL, tokensFile: AUTH_CONFIG.TOKENS_FILE, userFile: AUTH_CONFIG.USER_FILE, tokenRefreshBufferMs: AUTH_CONFIG.TOKEN_REFRESH_BUFFER_MS, appDisplayName: APP_CONFIG.APP_DISPLAY_NAME },
            onAuthChange: (event) => { if (mainWindow && !mainWindow.isDestroyed()) mainWindow.webContents.send("auth:changed", { event }); },
            onWindowFocus: () => { void activateMainWindow(); },
            onProtocolUrl: (url) => { if (mainWindow && !mainWindow.isDestroyed()) mainWindow.webContents.send("protocol-url", url); },
            onLoopbackAuthorization: runLoopbackAuthorization,
            createCodeChallenge: (verifier) => createHash("sha256").update(verifier).digest("base64url"),
            onResolveLocalIdentityProof: resolveLocalIdentityProof,
            onGetDesktopInstallationId: getDesktopInstallationId,
            onStoreEntitlementLease: async (lease) => {
                if (!runtimeControlClient) {
                    throw new Error("shared credential authority is unavailable");
                }
                await runtimeControlClient.request("/credentials/provision", {
                    method: "POST",
                    body: { identity: "vrooli/lpbs-account", field: "entitlement-lease", value: lease },
                });
            },
            onGetEntitlementLease: async () => {
                if (!runtimeControlClient) return null;
                try {
                    const result = await runtimeControlClient.request<{ value?: string }>(
                        "/credentials/resolve?identity=vrooli%2Flpbs-account&field=entitlement-lease",
                    );
                    return typeof result === "string" ? result : result.value ?? null;
                } catch {
                    return null;
                }
            },
            onClearEntitlementLease: async () => {
                if (!runtimeControlClient) return;
                await runtimeControlClient.request("/credentials/delete", {
                    method: "POST",
                    body: { identity: "vrooli/lpbs-account", field: "entitlement-lease" },
                });
            },
            onStoreLPBSCreditRefreshToken: async (refreshToken) => {
                if (!runtimeControlClient) throw new Error("shared credential authority is unavailable");
                await runtimeControlClient.request("/credentials/provision", {
                    method: "POST",
                    body: { identity: "vrooli/lpbs-account", field: "refresh-token", value: refreshToken },
                });
            },
            onHasLPBSCreditRefreshToken: async () => {
                if (!runtimeControlClient) throw new Error("shared credential authority is unavailable");
                const result = await runtimeControlClient.request<{ configured?: boolean }>(
                    "/credentials/status?identity=vrooli%2Flpbs-account&field=refresh-token",
                );
                return parseConfiguredCredentialStatus(result);
            },
            onClearLPBSCreditRefreshToken: async () => {
                if (!runtimeControlClient) throw new Error("shared credential authority is unavailable");
                await runtimeControlClient.request("/credentials/delete", {
                    method: "POST",
                    body: { identity: "vrooli/lpbs-account", field: "refresh-token" },
                });
            },
        });
        await authManager.initialize();
        installDesktopRequestPolicy();

        telemetryRecorder.setSessionStarted(new Date().toISOString());
        await recordTelemetry("app_start", { deploymentMode: APP_CONFIG.DEPLOYMENT_MODE, appVersion: APP_CONFIG.APP_VERSION });
        let targetUrl = desktopValidationTargetURL;

        if (isBundledMode) {
            if (!BUNDLED_RUNTIME.SUPPORTED) {
                void recordTelemetry("bundled_mode_blocked", {}, "warn");
                showStartupProblem({
                    title: "This copy is incomplete",
                    message: "The desktop app is missing its local services.",
                    suggestion: "Repair the installation from a trusted copy.",
                    code: "START_INCOMPLETE",
                }, false);
                return;
            }
            updateSplashStatus("validating-bundle");
            targetUrl = await startBundledRuntime();
        } else {
            if (shouldBootstrapLocalVrooli) { updateSplashStatus("starting-runtime", "Starting Vrooli on this computer…"); await ensureLocalVrooliReady(); }
            updateSplashStatus("starting-runtime");
            await startScenarioServer();
            if (RUNTIME_CONTROL.ENABLED) {
                try {
                    await initializeRuntimeControlClient();
                    updateSplashStatus("checking-health");
                    await runtimeControlClient!.waitForHealth(serverCheckTimeoutMs);
                    await ensureRuntimeSecretsIfNeeded();
                } catch {
                    void recordTelemetry("runtime_secrets_missing", {}, "error");
                    showStartupProblem({
                        title: "Check your connection settings",
                        message: "The app couldn’t connect to its local service.",
                        suggestion: "Check the service and its sign-in settings, then try again.",
                        code: "START_CONNECTION",
                    });
                    return;
                }
            }
        }

        // Register IPC handlers
        ipcRegistration = registerAllHandlers({
            ipcMain, isTrustedRenderer, dialog, fs: { writeFile: (p: string, d: string) => fs.promises.writeFile(p, d), readFile: (p: string, e: "utf-8") => fs.promises.readFile(p, e) },
            storage: appStorage!, authManager: authManager!, getLocalSessionToken, getMainWindow: () => mainWindow,
            systemInfo: { platform: process.platform, arch: process.arch, version: APP_CONFIG.APP_VERSION },
            ...(runtimeControlClient && installedAppWindows ? {
                openInstalledApp: (id: string) => installedAppWindows.open(runtimeControlClient!, id),
            } : {}),
            ...(runtimeControlClient ? { components: {
                list: () => runtimeControlClient!.request("/components"),
                install: (id: string) => runtimeControlClient!.request("/components", { method: "POST", body: { id } }),
                remove: (id: string, keepData: boolean) => runtimeControlClient!.request("/components", { method: "DELETE", body: { id, keep_data: keepData } }),
            } } : {}),
        });

        updateSplashStatus("loading-ui");
        deviceControlRenderer?.bind(targetUrl);
        const declaredRendererURL = useSecureDesktopScheme ? SECURE_DESKTOP_URL :
            APP_CONFIG.SERVER_TYPE === "static" && !isBundledMode ? pathToFileURL(path.resolve(app.getAppPath(), APP_CONFIG.SERVER_PATH)).href : targetUrl;
        const window = await prepareMainWindow(
            () => createMainWindow(declaredRendererURL),
            async () => {
                if (APP_CONFIG.SERVER_TYPE === "static" && !isBundledMode) return;
                updateSplashStatus("loading-ui", "Waiting for a connection…");
                await checkServerReady(targetUrl, serverCheckTimeoutMs);
            },
            isDeviceControl && isBundledMode,
        );
        if (useSecureDesktopScheme && !secureDesktopSchemeInstalled) {
            await protocol.handle("vrooli-desktop", createSecureDesktopSchemeHandler(targetUrl, (request) => electronNet.fetch(request)));
            secureDesktopSchemeInstalled = true;
        }
        updateSplashStatus("loading-ui");
        await applyStartupDelay("MAIN_WINDOW_LOAD");
        await loadAndShowMainWindow(window);
        telemetryRecorder.setSessionReady(new Date().toISOString());
        await packagedLaunch.emit("app_ready", "electron", "main");

        // Demo mode: the app has fully started and is visible. Hold for the
        // recording, then quit gracefully. This gives the screen capture a
        // realistic view of the complete startup experience.
        if (isSmokeTestDemo) {
            console.log(`[Desktop App] Demo recording: app ready, holding for ${smokeTestDemoHoldMs}ms`);
            await waitForDemoReleaseOrHold();
            console.log("[Desktop App] Demo recording: release or hold complete, quitting");
            presentationController?.prepareQuit();
            await finalizeDemoTrace();
            return;
        }

        console.log(`[Desktop App] ${APP_CONFIG.APP_DISPLAY_NAME} ready!`);
        if (updateTrial) {
            try {
                await updateTrial.finish(true);
            } catch {
                await recordTelemetry("trial_confirmation_unavailable", {}, "warn");
                // The supervisor returns to the verified predecessor when
                // the candidate exits without committing its rename.
                if (updateTrial.awaitingCommit) { app.quit(); return; }
            }
            installedExecutable = updateTrial.installedPath;
            process.env.APPIMAGE = installedExecutable;
        }
        await finalizeUpdateReceipt();
        setupAutoUpdater();
        void recordTelemetry("app_ready", { serverUrl: targetUrl, bundled: isBundledMode });
    } catch (error) {
        const report = startupReport(error, exitTracker?.info.code);
        startupCheckpoint("handling",
            report.code === "START_GRAPHICS" ? "basic-graphics" : report.code === "START_WINDOW" ? "normal" : "other");
        await updateTrial?.finish(false).catch(() => undefined);
        if (runtimeProcess) await shutdownRuntime();
        if (serverProcess) { serverProcess.kill(); serverProcess = null; }
        // A full drive can also reject the telemetry write. Recovery must
        // stay available without a diagnostic file or a network connection.
        void recordTelemetry("startup_error", { code: report.code }, "error").catch(() => undefined);
        void telemetryRecorder?.recordSessionOutcome(report.code).catch(() => undefined);
        if (updateTrial?.awaitingCommit) { app.quit(); return; }
        // Recovery owns window release after the native prompt resolves. The
        // prompt must not wait on synchronous destruction of a stalled window.
        showStartupProblem(report);
    }
});

app.on("window-all-closed", () => { if (process.platform !== "darwin" && !(APP_CONFIG.ENABLE_SYSTEM_TRAY && systemTrayAvailable)) app.quit(); });
app.on("activate", () => { void activateMainWindow(); });
app.on("before-quit", (event) => {
    if (singleInstanceRefused) return;
    if (isSmokeTestDemo && !demoRecordingEnded) {
        event.preventDefault();
        presentationController?.prepareQuit();
        void finalizeDemoTrace();
        return;
    }
    if (presentationController && !presentationController.requestQuit()) { event.preventDefault(); return; }
    if (desktopUpdater.beforeQuit(event)) return;
    runLoopbackAuthorization.cancel();
    presentationController?.prepareQuit();
    if (runtimeProcess || runtimeQuitPending) {
        event.preventDefault();
        if (!runtimeQuitPending) {
            runtimeQuitPending = true;
            void shutdownRuntime().finally(() => {
                runtimeQuitPending = false;
                app.quit();
            });
        }
        return;
    }
    void packagedLaunch.complete();
    if (serverProcess) { console.log("[Desktop App] Terminating server process..."); serverProcess.kill(); serverProcess = null; }
    void shutdownLocalVrooli();
    if (!isSmokeTest) void telemetryRecorder?.recordSessionOutcome();
    void recordTelemetry("app_shutdown");
    if (ipcRegistration) ipcRegistration.unregister();
    if (authManager) authManager.dispose();
});

// Leave protocol ownership to the package that explicitly declares the scheme.
// A launch can otherwise replace another app's Windows link handler. Sign-in
// returns through the process-owned loopback listener.
app.on("open-url", (event, url) => { event.preventDefault(); activateProtocol(url); });

process.on("uncaughtException", error => { console.error("[Desktop App] Uncaught exception:", error); dialog.showErrorBox("Application Error", `An unexpected error occurred: ${error.message}`); });
process.on("unhandledRejection", (reason, promise) => { console.error("[Desktop App] Unhandled rejection at:", promise, "reason:", reason); });
process.on("SIGTERM", async () => {
    console.log("[Desktop App] Received SIGTERM, recording final telemetry...");
    try {
        await recordTelemetry("smoke_test_failed", { error: "Process terminated by SIGTERM (external timeout)", signal: "SIGTERM" }, "error");
        if (smokeTestUploadURL && telemetryRecorder && telemetryUploader) { try { await telemetryUploader.upload(telemetryRecorder.getFilePath()!, smokeTestUploadURL, "sigterm"); console.log("[Desktop App] Telemetry uploaded before exit"); } catch (uploadError) { console.error("[Desktop App] Failed to upload telemetry:", uploadError); } }
    } catch (telemetryError) { console.error("[Desktop App] Failed to record final telemetry:", telemetryError); }
    try { await shutdownRuntime(); } finally { process.exit(1); }
});
