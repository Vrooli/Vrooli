import { StartupFailure } from "./startup-failure";
import { spawn } from "node:child_process";
import { promises as fs } from "node:fs";
import path from "node:path";
import {
    createNodeBundleFileSystem, createNodeBundlePathUtils, createRealPlatformInfo,
    formatValidationErrors, validateBundlePreFlight,
} from "../bundle";
import type { TelemetryLevel } from "../telemetry/types";
import { bundledRuntimeEnvironment } from "./bundled-environment";
import { createExitTracker, ensureRuntimeStarting, observeRuntimeProcess } from "./exit-tracker";
import { bundledRuntimeSpawnOptions } from "./process-lifetime";
import type { StartupPhase } from "../splash/types";
import type { PackagedLaunchRecorder } from "../telemetry/packaged-launch";
import { waitForRuntimeStartup } from "./control-client";
import { bundledRuntimeBinary, pathExists, resolveBundleRoot, stageRuntimeManifest, waitForFile, waitForRuntimeIpcPort } from "./launch-helpers";
import { discoverBundledEndpoints } from "./service-ports";
import type { createSmokeTestProtocol } from "./smoke-probe";
import type { IRuntimeControlClient } from "./types";

interface BundledLaunchOptions {
    resourcesPath: string;
    appPath: string;
    root: string;
    appData: string;
    tokenRelativePath: string;
    prepareEnvironment?(env: NodeJS.ProcessEnv): void;
    onReplacement?(): Promise<void>;
    parallelStart: boolean;
    nativeSession?: { lpbsURL: string };
    launch: Pick<PackagedLaunchRecorder, "emit">;
    smoke?: ReturnType<typeof createSmokeTestProtocol> | undefined;
    progress(phase: StartupPhase, message: string, percent?: number): void;
    record(event: string, details: Record<string, unknown>, level?: TelemetryLevel): Promise<void>;
}

export async function launchBundledRuntime({
    resourcesPath, appPath, root, appData, tokenRelativePath, parallelStart, nativeSession,
    launch, smoke, progress, record, prepareEnvironment, onReplacement,
}: BundledLaunchOptions) {
    smoke?.stage.bundleResolving();
    progress("validating-bundle", "Resolving bundle...");
    let bundleRoot: string;
    try {
        bundleRoot = await resolveBundleRoot(resourcesPath, appPath, root || "bundle");
    } catch (error) {
        smoke?.error("config", (error as Error).message);
        throw new StartupFailure("files");
    }
    const { stagedManifestPath, portPath } = await stageRuntimeManifest(path.join(bundleRoot, "bundle.json"), appData, {
        reading: () => progress("validating-bundle", "Reading bundle manifest...", 10),
        allocating: () => progress("allocating-ports", "Allocating network ports...", 15),
        ...(onReplacement ? { replacing: onReplacement } : {}),
        ...(smoke ? { missing: (message: string) => smoke.error("config", message) } : {}),
    });

    console.log("[Desktop App] Performing pre-flight bundle validation...");
    const platform = createRealPlatformInfo();
    const validation = await validateBundlePreFlight(bundleRoot, stagedManifestPath,
        createNodeBundleFileSystem(fs), createNodeBundlePathUtils(path), platform);
    if (!validation.valid) {
        const details = formatValidationErrors(validation);
        smoke?.error("validation", `Bundle validation failed: ${details}`);
        await record("bundle_validation_failed", {
            errors: validation.errors.length, missingBinaries: validation.missingBinaries.length, missingAssets: validation.missingAssets.length,
        });
        throw new StartupFailure("files");
    }
    console.log("[Desktop App] Pre-flight bundle validation passed");

    const runtimePath = bundledRuntimeBinary(bundleRoot, platform);
    if (!(await pathExists(runtimePath))) throw new StartupFailure("files");
    const tokenPath = path.join(appData, tokenRelativePath || "runtime/auth-token");
    const args = ["--manifest", stagedManifestPath, "--bundle-root", bundleRoot, "--app-data", appData, "--dry-run=false"];
    const env = bundledRuntimeEnvironment(process.env, { appData, parallelStart, ...(nativeSession && { nativeSession }) });
    prepareEnvironment?.(env);
    const tracker = createExitTracker();
    let launchError: Error | undefined;
    smoke?.stage.runtimeStarting();
    progress("starting-runtime", "Starting runtime services...", 30);
    const child = spawn(runtimePath, args, { stdio: ["inherit", "inherit", "pipe"], env, ...bundledRuntimeSpawnOptions() });
    observeRuntimeProcess(child, tracker, {
        onSpawn: () => {
            void launch.emit("runtime_exec_completed", "bundled-runtime", "bundled_runtime", { observed_at: new Date().toISOString() });
        },
        onExit: (code, signal) => { void record("bundled_runtime_exit", { code, signal }); },
        onError: error => {
            launchError = error;
            void record("bundled_runtime_start_failed", {}, "warn");
        },
        ...(smoke ? { smokeError: smoke.error } : {}),
    });
    const ensureRunning = () => {
        if (launchError) throw launchError;
        ensureRuntimeStarting(tracker);
    };
    return { child, tracker, bundleRoot, tokenPath, portPath, ensureRunning };
}

interface BundledStartupOptions {
    tokenPath: string;
    portPath: string;
    timeout: number;
    criticalOnly: boolean;
    endpoints: Parameters<typeof discoverBundledEndpoints>[1];
    launch: Pick<PackagedLaunchRecorder, "emit">;
    smoke?: ReturnType<typeof createSmokeTestProtocol> | undefined;
    ensureRunning(): void;
    connect(port: number): Promise<IRuntimeControlClient>;
    prepare(): Promise<void>;
    progress(phase: StartupPhase, message: string, percent: number): void;
}

export async function completeBundledRuntimeStartup({
    tokenPath, portPath, timeout, criticalOnly, endpoints, launch, smoke,
    ensureRunning, connect, prepare, progress,
}: BundledStartupOptions) {
    const reportPublicationTimeout = smoke ? (message: string) => smoke.error("runtime", message) : undefined;
    smoke?.stage.waitingForToken();
    progress("waiting-for-token", "Waiting for authentication token...", 40);
    console.log("[Desktop App] Waiting for runtime auth token");
    await waitForFile(tokenPath, timeout, reportPublicationTimeout, ensureRunning);
    await launch.emit("runtime_token_available", "bundled-runtime", "bundled_runtime", { available: "true" });

    // Token publication can precede the control API binding.
    const controlPort = await waitForRuntimeIpcPort(portPath, timeout, reportPublicationTimeout, ensureRunning);
    await launch.emit("runtime_ipc_port_published", "bundled-runtime", "bundled_runtime", { port: String(controlPort) });
    const client = await connect(controlPort);

    smoke?.stage.runtimeHealthz();
    progress("checking-health", "Checking service health...", 50);
    await client.waitForHealth(timeout, ensureRunning);
    await launch.emit("runtime_health_ready", "bundled-runtime", "bundled_runtime");
    await prepare();

    smoke?.stage.runtimeReadyz();
    progress("checking-ready", "Verifying services are ready...", 60);
    try {
        if (!await waitForRuntimeStartup(client, timeout, criticalOnly, undefined, ensureRunning)) {
            throw new StartupFailure("timeout");
        }
    } catch (error) {
        // Support reports and packaged launch traces carry only bounded codes.
        await launch.emit("runtime_ready", "bundled-runtime", "bundled_runtime", {
            available: "false", reason: error instanceof StartupFailure ? error.reason : "unknown",
        }, "error");
        throw error;
    }
    await launch.emit("runtime_ready", "bundled-runtime", "bundled_runtime");

    smoke?.stage.runtimePorts();
    progress("discovering-ports", "Discovering service endpoints...", 70);
    return discoverBundledEndpoints(client, endpoints);
}


type BundledRuntimeProcess = Awaited<ReturnType<typeof launchBundledRuntime>>;

interface DesktopBundledStartupOptions extends BundledLaunchOptions {
    timeout: number;
    endpoints: Omit<BundledStartupOptions["endpoints"], "appData">;
    adopt(process: BundledRuntimeProcess): void;
    connect(port: number): Promise<IRuntimeControlClient>;
    prepare(): Promise<void>;
}

export async function startDesktopBundledRuntime(options: DesktopBundledStartupOptions): Promise<string> {
    const runtime = await launchBundledRuntime(options);
    // Give the launcher cleanup ownership before waiting on readiness.
    options.adopt(runtime);
    const { tokenPath, portPath } = runtime;
    const { launch, smoke, progress, record } = options;
    await launch.emit("runtime_spawned", "bundled-runtime", "bundled_runtime");

    const { serviceId, portName, port, url, apiURL } = await completeBundledRuntimeStartup({
        tokenPath,
        portPath,
        timeout: options.timeout,
        criticalOnly: options.parallelStart,
        endpoints: { ...options.endpoints, appData: options.appData },
        launch,
        smoke,
        ensureRunning: runtime.ensureRunning,
        connect: options.connect,
        prepare: options.prepare,
        progress,
    });
    // The static renderer receives the discovered private endpoint through preload.
    if (apiURL) process.env.VROOLI_VALIDATION_API_URL = apiURL;
    await launch.emit("port_discovered", "bundled-runtime", "bundled_runtime", { service: serviceId, port_name: portName });
    progress("loading-ui", "Starting user interface...", 80);
    await record("bundled_runtime_ready", { serviceId, portName, port });
    return url;
}
