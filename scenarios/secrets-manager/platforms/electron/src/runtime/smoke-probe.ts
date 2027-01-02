import { delay, pathExists } from "./launch-helpers";
import type { createExitTracker } from "./exit-tracker";

export function createSmokeTestProtocol(sessionId: string) {
    return {
        init: () => console.info(`SMOKE_TEST_INIT=started session_id=${sessionId}`),
        ready: () => console.info("SMOKE_TEST_READY=true"),
        result: (passed: boolean, message?: string) => {
            console.info(passed ? "SMOKE_TEST_RESULT=passed" : `SMOKE_TEST_RESULT=failed ${message || ""}`);
        },
        upload: (ok: boolean, error?: string) => {
            console.info(ok ? "SMOKE_TEST_UPLOAD=ok" : `SMOKE_TEST_UPLOAD=error ${error || ""}`);
        },
        exit: () => console.info("SMOKE_TEST_EXIT=clean"),
        error: (kind: "config" | "network" | "runtime" | "validation", message: string) => {
            console.info(`SMOKE_TEST_ERROR kind=${kind} msg="${message.replace(/"/g, '\\"')}"`);
        },
        stage: {
            bundleResolving: () => console.info("SMOKE_TEST_STAGE=bundle_resolving"),
            runtimeStarting: () => console.info("SMOKE_TEST_STAGE=runtime_starting"),
            waitingForToken: () => console.info("SMOKE_TEST_STAGE=waiting_for_token"),
            runtimeHealthz: () => console.info("SMOKE_TEST_STAGE=runtime_healthz"),
            runtimeReadyz: () => console.info("SMOKE_TEST_STAGE=runtime_readyz"),
            runtimePorts: () => console.info("SMOKE_TEST_STAGE=runtime_ports"),
            uiServerCheck: () => console.info("SMOKE_TEST_STAGE=ui_server_check"),
        },
    };
}

interface SmokeProbeOptions {
    protocol: ReturnType<typeof createSmokeTestProtocol>;
    bundled: boolean;
    bundleSupported: boolean;
    staticPath?: string;
    targetURL: string;
    timeout: number;
    getExitTracker(): ReturnType<typeof createExitTracker> | null | undefined;
    startBundledRuntime(): Promise<string>;
    shutdownRuntime(): Promise<void>;
    checkServerReady(url: string, timeout: number): Promise<void>;
}

export async function probeSmokeStartup({
    protocol, bundled, bundleSupported, staticPath, targetURL, timeout, getExitTracker,
    startBundledRuntime, shutdownRuntime, checkServerReady,
}: SmokeProbeOptions): Promise<{ success: boolean; failureMessage: string; runtimeUrl: string }> {
    let runtimeUrl = "";

    function requireRuntimeAlive(stage: string): void {
        const tracker = getExitTracker();
        if (!tracker?.hasExitedUnexpectedly()) return;
        const { code, stderr } = tracker.info;
        const message = stderr.trim()
            ? `Runtime crashed ${stage} (exit ${code}): ${stderr.slice(0, 200)}`
            : `Runtime crashed ${stage} with exit code ${code}`;
        protocol.error("runtime", message);
        throw new Error(message);
    }

    try {
        if (bundled) {
            if (!bundleSupported) {
                protocol.error("config", "Bundled runtime not supported");
                throw new Error("Bundled runtime not supported");
            }
            runtimeUrl = await startBundledRuntime();
            protocol.stage.uiServerCheck();
            await checkServerReady(runtimeUrl, timeout);
            const stabilityMs = 2000;
            console.log(`[Smoke Test] Server ready, performing ${stabilityMs}ms stability check...`);
            const start = Date.now();
            while (Date.now() - start < stabilityMs) {
                requireRuntimeAlive("during stability check");
                await delay(200);
            }
            console.log("[Smoke Test] Stability check passed");
        } else if (staticPath !== undefined) {
            if (!(await pathExists(staticPath))) {
                protocol.error("config", `Static UI missing at ${staticPath}`);
                throw new Error(`Static UI missing at ${staticPath}`);
            }
        } else {
            runtimeUrl = targetURL;
            protocol.stage.uiServerCheck();
            await checkServerReady(runtimeUrl, timeout);
        }
        if (bundled) requireRuntimeAlive("before completion");
        protocol.ready();
        return { success: true, failureMessage: "", runtimeUrl };
    } catch (error) {
        const failureMessage = String(error);
        if (failureMessage.includes("not ready") || failureMessage.includes("timeout") || failureMessage.includes("ECONNREFUSED")) {
            protocol.error("network", failureMessage);
        } else if (!failureMessage.includes("SMOKE_TEST_ERROR")) {
            protocol.error("runtime", failureMessage);
        }
        return { success: false, failureMessage, runtimeUrl };
    } finally {
        if (bundled) await shutdownRuntime();
    }
}


export async function applySmokeStartupDelay(
    enabled: boolean,
    phase: string,
    record: (event: string, details: Record<string, unknown>) => Promise<void>,
): Promise<void> {
    if (!enabled) return;
    const configured = Number(process.env[`S2D_TEST_DELAY_${phase.toUpperCase()}`] || 0);
    if (!Number.isFinite(configured) || configured < 1) return;
    const durationMs = Math.min(Math.floor(configured), 30_000);
    await record("launch_fixture_delay", { phase, duration_ms: durationMs });
    await delay(durationMs);
}

interface SmokeDemoOptions {
    enabled: boolean;
    holdMs: number;
    releaseFile: string;
    recordEnd(): Promise<void>;
    collectWaterfall(): Promise<void>;
    completeTrace(): Promise<unknown>;
    stopProfiler(): Promise<unknown>;
    shutdownRuntime(): Promise<void>;
    exit(): void;
}

export function createSmokeDemo(options: SmokeDemoOptions) {
    let ending = false;
    return {
        get ending() { return ending; },

        async waitForRelease(): Promise<void> {
            if (!options.releaseFile) {
                await delay(options.holdMs);
                return;
            }
            const deadline = Date.now() + options.holdMs;
            while (!ending && Date.now() < deadline) {
                if (await pathExists(options.releaseFile)) return;
                const remaining = deadline - Date.now();
                if (remaining > 0) await delay(Math.min(200, remaining));
            }
        },

        async finalize(): Promise<void> {
            if (!options.enabled || ending) return;
            ending = true;
            await options.recordEnd();
            await options.collectWaterfall();
            await options.completeTrace();
            await options.stopProfiler();
            await options.shutdownRuntime();
            options.exit();
        },
    };
}
