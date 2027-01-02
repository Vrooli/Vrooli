import { randomUUID } from "node:crypto";
import { fork, spawn, type ChildProcess } from "node:child_process";
import { promises as fs } from "node:fs";
import * as nodeNet from "node:net";
import { dirname, join, resolve } from "node:path";
import { getBundlePlatformKey, pathExists as bundlePathExists } from "../bundle";
import type { IPlatformInfo } from "../bundle";
import type { PackagedLaunchRecorder } from "../telemetry/packaged-launch";

export async function pathExists(filePath: string): Promise<boolean> {
    return bundlePathExists(filePath, fs);
}

export function delay(ms: number): Promise<void> {
    return new Promise(resolve => setTimeout(resolve, ms));
}

export function launchScenarioServer(
    mode: "node" | "executable",
    serverPath: string,
    port: number,
    apiEndpoint: string,
    reportError: (message: string) => void,
    reportSmokeError?: (message: string) => void,
): ChildProcess {
    console.log(`[Desktop App] Starting scenario server: ${serverPath}`);
    const env = { ...process.env, PORT: String(port), DESKTOP_MODE: "true", API_ENDPOINT: apiEndpoint };
    const child = mode === "node"
        ? fork(serverPath, [], { env, stdio: reportSmokeError ? ["inherit", "inherit", "pipe", "ipc"] : "inherit" })
        : spawn(serverPath, [], { env, stdio: reportSmokeError ? ["inherit", "inherit", "pipe"] : "inherit" });

    let stderrPrefix = "";
    child.stderr?.on("data", (data: Buffer) => {
        const chunk = data.toString();
        if (stderrPrefix.length < 200) stderrPrefix = (stderrPrefix + chunk).slice(0, 200);
        process.stderr.write(chunk);
    });
    child.on("error", error => {
        console.error(`[Desktop App] Server process error: ${error}`);
        if (reportSmokeError) reportSmokeError(`Server error: ${error.message}`);
        else reportError(`Failed to start scenario server: ${error.message}`);
    });
    child.on("exit", (code, signal) => {
        console.log(`[Desktop App] Server process exited with code ${code} and signal ${signal}`);
    });
    child.on("close", code => {
        if (reportSmokeError && code !== 0 && code !== null) {
            reportSmokeError(stderrPrefix.trim()
                ? `Server crashed (exit ${code}): ${stderrPrefix}`
                : `Server crashed with exit code ${code}`);
        }
    });
    return child;
}


interface DesktopScenarioServerOptions {
    type: "external" | "static" | "node" | "executable";
    appPath(): string;
    serverPath: string;
    port: number;
    apiEndpoint: string;
    launch: Pick<PackagedLaunchRecorder, "emit">;
    record(event: string, details: Record<string, unknown>): Promise<void>;
    reportError(message: string): void;
    reportSmokeError?: (message: string) => void;
}

export function createDesktopScenarioServer(options: DesktopScenarioServerOptions) {
    let child: ChildProcess | null = null;
    return {
        async start(): Promise<void> {
            if (options.type === "external") {
                console.log(`[Desktop App] Using external server: ${options.serverPath}`);
                void options.record("external_server_mode", { serverPath: options.serverPath });
                return;
            }
            if (options.type === "static") {
                console.log("[Desktop App] Using static files, no server to start");
                return;
            }
            const serverPath = resolve(options.appPath(), options.serverPath);
            try {
                child = launchScenarioServer(
                    options.type, serverPath, options.port, options.apiEndpoint,
                    options.reportError, options.reportSmokeError,
                );
                await options.launch.emit("runtime_spawned", "scenario-service", "scenario_service", { mode: options.type });
                void options.record("local_server_started", { mode: options.type, serverPath });
            } catch (error) {
                console.error(`[Desktop App] Failed to start server: ${error}`);
                options.reportSmokeError?.(`Failed to start scenario server: ${error}`);
                throw error;
            }
        },
        stop(): void {
            if (!child) return;
            console.log("[Desktop App] Terminating server process...");
            child.kill();
            child = null;
        },
    };
}

export async function locateBinaryInPath(binary: string): Promise<string | null> {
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


export async function runVrooliCommand(binary: string, args: string[], options: { timeoutMs?: number; ignoreErrors?: boolean } = {}): Promise<{ success: boolean; stdout: string; stderr: string; code: number }> {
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


export async function isPortFree(host: string, port: number): Promise<boolean> {
    return new Promise(resolve => {
        const server = nodeNet.createServer();
        server.once("error", () => resolve(false));
        server.once("listening", () => { server.close(() => resolve(true)); });
        server.listen(port, host);
    });
}


export function bundledRuntimeBinary(root: string, platform: IPlatformInfo): string {
    const key = getBundlePlatformKey(platform).replace(/^darwin-/, "mac-");
    return join(root, "runtime", key, platform.platform === "win32" ? "runtime.exe" : "runtime");
}

export async function resolveBundleRoot(resources: string, appPath: string, root: string): Promise<string> {
    const candidates = [join(resources, root), join(appPath, root)];
    for (const candidate of candidates) {
        if (await pathExists(candidate)) {
            console.log(`[Desktop App] Bundle found at: ${candidate}`);
            return candidate;
        }
    }
    console.error(`[Desktop App] Bundle not found. Checked: ${candidates.join(", ")}`);
    throw new Error(`Bundled payload missing. Checked: [${candidates.join(", ")}].`);
}

export async function stageRuntimeManifest(
    manifestPath: string,
    appData: string,
    progress: { reading(): void; allocating(): void; missing?(message: string): void; replacing?(): Promise<void> },
): Promise<{ stagedManifestPath: string; portPath: string }> {
    if (!await pathExists(manifestPath)) {
        const message = `Bundled manifest missing at ${manifestPath}`;
        progress.missing?.(message);
        throw new Error(message);
    }
    progress.reading();
    let manifest: { ipc?: { port?: unknown } };
    try {
        manifest = JSON.parse(await fs.readFile(manifestPath, "utf-8"));
    } catch (error) {
        throw new Error(`Failed to read bundle manifest: ${error}`);
    }

    progress.allocating();
    const declaredPort = Number(manifest?.ipc?.port);
    const port = Number.isInteger(declaredPort) && declaredPort > 0 ? declaredPort : 0;
    manifest.ipc = { ...manifest.ipc, port };
    console.log(port === 0
        ? "[Desktop App] IPC port will be allocated by the runtime"
        : `[Desktop App] IPC port pinned to ${port} by the bundle manifest`);

    const stagedManifestPath = join(appData, "bundle.json");
    const portPath = join(appData, "runtime", "ipc_port");
    await fs.mkdir(dirname(portPath), { recursive: true });
    const next = JSON.stringify(manifest, null, 2);
    const previous = await fs.readFile(stagedManifestPath, "utf8").catch((error: NodeJS.ErrnoException) => {
        if (error.code === "ENOENT") return undefined;
        throw error;
    });
    // Skip identical writes in a constrained profile. On replacement, preserve
    // the last complete manifest until the new one has been fully written.
    if (next !== previous) {
        const staged = stagedManifestPath + "." + randomUUID();
        try {
            await fs.writeFile(staged, next, { flag: "wx", mode: 0o600, flush: true });
            if (previous !== undefined) await progress.replacing?.();
            await fs.rename(staged, stagedManifestPath);
        } finally {
            await fs.rm(staged, { force: true });
        }
    }
    // This launch must wait for a new publication even when the manifest pins a port.
    await fs.rm(portPath, { force: true });
    return { stagedManifestPath, portPath };
}

// The runtime owns IPC port selection: it binds the control API and publishes the
// bound port to runtime/ipc_port. Reading that file is the only way to learn the
// port that is actually listening — a port this process picked and released would
// be free again by the time the runtime tried to bind it, and the runtime's own
// fallback (bind :0 on conflict) would leave this process pointing at nothing.
export async function waitForRuntimeIpcPort(portPath: string, timeoutMs: number, onTimeout?: (message: string) => void, ensureRunning?: () => void): Promise<number> {
    const deadline = Date.now() + timeoutMs;
    let lastRaw = "";
    while (Date.now() < deadline) {
        ensureRunning?.();
        try {
            lastRaw = (await fs.readFile(portPath, "utf-8")).trim();
        } catch {
            // Not published yet; the runtime writes this after it binds.
        }
        ensureRunning?.();
        const port = Number(lastRaw);
        if (Number.isInteger(port) && port > 0 && port <= 65535) return port;
        await delay(100);
    }
    ensureRunning?.();
    const detail = lastRaw ? ` (last value: ${JSON.stringify(lastRaw)})` : "";
    onTimeout?.(`Timed out waiting for runtime IPC port at ${portPath}`);
    throw new Error(`runtime did not publish its IPC port at ${portPath} within ${timeoutMs}ms${detail}`);
}


export async function waitForFile(filePath: string, timeoutMs = 15000, onTimeout?: (message: string) => void, ensureRunning?: () => void): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        ensureRunning?.();
        const exists = await pathExists(filePath);
        ensureRunning?.();
        if (exists) return;
        await delay(150);
    }
    ensureRunning?.();
    onTimeout?.(`Timed out waiting for file: ${filePath}`);
    throw new Error(`file not found within timeout: ${filePath}`);
}

