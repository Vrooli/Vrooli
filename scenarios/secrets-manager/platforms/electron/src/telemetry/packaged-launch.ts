import { randomUUID } from "node:crypto";
import * as fs from "node:fs/promises";
import * as path from "node:path";
import { performance as nodePerformance } from "node:perf_hooks";

export const PACKAGED_LAUNCH_SCHEMA_VERSION = "packaged-launch.v1";
export type LaunchRunKind = "protocol" | "demo";
export type LaunchEventName =
    | "recorder_started" | "protocol_started" | "protocol_completed" | "demo_spawn"
    | "electron_ready" | "splash_created" | "splash_load_completed" | "splash_ready_to_show"
    | "splash_shown" | "splash_first_paint" | "runtime_spawned" | "runtime_ipc_port_published"
    | "runtime_token_available" | "runtime_health_ready" | "runtime_ready" | "port_discovered"
    | "server_ready" | "main_window_created" | "main_window_load_completed" | "main_window_shown"
    | "runtime_exec_completed" | "runtime_service_event" | "app_ready" | "first_contentful_paint"
    | "app_interactive" | "journey_started" | "recording_ended";
export type LaunchTraceLevel = "info" | "warn" | "error";

interface Availability { state: "available" | "unavailable"; reason: string }
export interface LaunchMark { name: string; elapsed_ns: number; availability: Availability }
export interface PackagedLaunchSample {
    schema_version: string;
    sample_id: string;
    scenario: string;
    ramp: string;
    strategy: string;
    toggle_attribution: { shared_runtime_readiness: boolean; secure_custom_scheme_ui: boolean; v8_snapshot_code_cache: boolean; electron_fuses: boolean };
    platform: string;
    captured_at: string;
    experiment_id: string;
    host_fingerprint: string;
    artifact_digest: string;
    condition: string;
    display: string;
    profiler_mode: string;
    power_state: string;
    marks: LaunchMark[];
    metrics: Array<{ name: string; value: number; unit: string; availability: Availability }>;
    process_roles: Array<Record<string, unknown>>;
    app_interactive_source: string;
    platform_detail?: { linux_desktop: { artifact_page_cache_residency_pct: number } };
}

export interface PackagedLaunchRecorder {
    emit(name: LaunchEventName, component: string, role: string, details?: Record<string, string>, level?: LaunchTraceLevel): Promise<void>;
    complete(): Promise<PackagedLaunchSample>;
    snapshot(): PackagedLaunchSample;
}
export interface PackagedLaunchConfig {
    runId?: string;
    runKind: LaunchRunKind;
    tracePath?: string;
    scenario?: string;
    strategy?: string;
    electronCreatedAt?: number | null;
    optimizationToggles?: { sharedRuntimeReadiness: boolean; secureCustomSchemeUI: boolean; v8SnapshotCodeCache: boolean; electronFuses: boolean };
    condition?: string;
    platform?: string;
    record?: (event: string, details?: Record<string, unknown>, level?: LaunchTraceLevel) => Promise<void>;
}

const forbiddenDetailKey = /(token|secret|password|credential|authorization|api[_-]?key|private[_-]?key)/i;
const forbiddenDetailValue = /(bearer\s+|-----begin [^-]+ key-----)/i;
const markMap: Partial<Record<LaunchEventName, string[]>> = {
    demo_spawn: ["process_spawn"], protocol_started: ["process_spawn"], electron_ready: ["shell_ready"],
    // A splash is a real first window, but it cannot certify a usable app.
    splash_first_paint: ["splash_first_paint"], splash_shown: ["first_window"], main_window_shown: ["first_window", "main_window_shown"],
    app_ready: ["app_ready"], protocol_completed: ["protocol_completed"], server_ready: ["ui_server_ready"],
    runtime_spawned: ["runtime_spawn"], runtime_exec_completed: ["runtime_exec_complete"], runtime_token_available: ["runtime_token_available"],
    runtime_ipc_port_published: ["runtime_ipc_port_published"], runtime_health_ready: ["runtime_health_ready"],
    runtime_ready: ["backend_ready", "runtime_ready"], port_discovered: ["port_discovered"],
    first_contentful_paint: ["first_contentful_paint"], app_interactive: ["app_interactive"],
};

function validateDetails(details: Record<string, string> | undefined): void {
    for (const [key, value] of Object.entries(details ?? {})) {
        if (forbiddenDetailKey.test(key) || forbiddenDetailValue.test(value)) throw new Error(`credential-shaped launch detail is not allowed: ${key}`);
    }
}

// AppImage extraction can finish seconds before the first line of app JS.
// Anchor local elapsed time to the launcher, using the shared Linux monotonic
// clock to detect wall-clock jumps. A missing origin never becomes a zero-cost
// launch. Independent shell-to-shell segments still have a monotonic clock.
function launchClock() {
    const wall = Date.now();
    const tick = nodePerformance.now();
    const outer = Date.parse(process.env.S2D_PROCESS_STARTED_AT || "");
    const monotonic = process.env.S2D_PROCESS_MONOTONIC_NS;
    const fromLauncher = monotonic === undefined ? wall - outer
        : /^\d{1,19}$/.test(monotonic) ? Number(process.hrtime.bigint() - BigInt(monotonic)) / 1e6 : NaN;
    // UTC timestamps have millisecond precision. Reject skew beyond the
    // sampling allowance rather than pulling invalid events back to zero.
    const toleranceMs = 20;
    const stamped = Number.isFinite(outer) && fromLauncher >= 0 && outer <= wall
        && Math.abs(wall - outer - fromLauncher) <= toleranceMs;
    const origin = stamped ? outer : Math.floor(nodePerformance.timeOrigin);
    const offset = stamped ? fromLauncher - tick : 0;
    const now = () => nodePerformance.now() + offset;
    function observed(at: number): number | undefined {
        const elapsed = now();
        const relative = at - origin;
        if (!Number.isFinite(relative) || relative < 0 || relative > elapsed + toleranceMs
            || Math.abs(Date.now() - origin - elapsed) > toleranceMs) return undefined;
        return Math.round(relative * 1e6);
    }
    return { stamped, capturedAt: new Date(origin).toISOString(), observed, elapsedNs: () => Math.round(now() * 1e6) };
}

function unavailable(name: string, reason: string): LaunchMark {
    return { name, elapsed_ns: 0, availability: { state: "unavailable", reason } };
}

function observed(name: string, elapsed_ns: number): LaunchMark {
    return { name, elapsed_ns, availability: { state: "available", reason: "observed by the launch producer" } };
}

export function createPackagedLaunchRecorder(config: PackagedLaunchConfig): PackagedLaunchRecorder {
    const clock = launchClock();
    const marks = new Map<string, LaunchMark>();
    if (config.electronCreatedAt != null) {
        const elapsed = clock.observed(config.electronCreatedAt);
        marks.set("electron_process_start", elapsed === undefined
            ? unavailable("electron_process_start", "Electron creation time outside the launch clock")
            : observed("electron_process_start", elapsed));
    }
    const runId = config.runId?.trim() || process.env.SMOKE_TEST_RUN_ID?.trim() || randomUUID();
    const platform = config.platform || (process.platform === "darwin" ? "macos" : process.platform === "win32" ? "windows" : "linux");
    const sample: PackagedLaunchSample = {
        schema_version: PACKAGED_LAUNCH_SCHEMA_VERSION, sample_id: `${runId}:${config.runKind}`,
        scenario: config.scenario || process.env.S2D_SCENARIO || process.env.VROOLI_DESKTOP_SCENARIO || "", ramp: "desktop",
        strategy: config.strategy || process.env.S2D_STRATEGY || "electron-sidecar",
        toggle_attribution: {
            shared_runtime_readiness: config.optimizationToggles?.sharedRuntimeReadiness === true,
            secure_custom_scheme_ui: config.optimizationToggles?.secureCustomSchemeUI === true,
            v8_snapshot_code_cache: config.optimizationToggles?.v8SnapshotCodeCache === true,
            electron_fuses: config.optimizationToggles?.electronFuses === true,
        }, platform,
        captured_at: clock.capturedAt, experiment_id: process.env.S2D_EXPERIMENT_ID || "",
        host_fingerprint: "", artifact_digest: process.env.S2D_ARTIFACT_DIGEST || "",
        condition: config.condition || process.env.SMOKE_TEST_CONDITION || "warm",
        display: process.env.DISPLAY || "", profiler_mode: process.env.S2D_PROFILE_MODE || "disabled",
        power_state: "unknown", marks: [], metrics: [], process_roles: [], app_interactive_source: "",
    };

    // Renderer IPC can overlap main-process marks. Serialize publication so
    // an earlier snapshot can never replace a later one after completion.
    let published = Promise.resolve();
    const tracePath = config.tracePath?.trim();
    function persist(): Promise<void> {
        if (!tracePath) return Promise.resolve();
        sample.marks = [...marks.values()].sort((a, b) => a.elapsed_ns - b.elapsed_ns);
        const data = JSON.stringify(sample, null, 2) + "\n";
        const publication = published.then(async () => {
            const dir = path.dirname(tracePath);
            await fs.mkdir(dir, { recursive: true });
            const temporaryPath = path.join(dir, `.${path.basename(tracePath)}.${process.pid}.${randomUUID()}.tmp`);
            try {
                await fs.writeFile(temporaryPath, data, { mode: 0o600 });
                try {
                    await fs.rename(temporaryPath, tracePath);
                } catch (error) {
                    const code = (error as NodeJS.ErrnoException).code;
                    if (code !== "EEXIST" && code !== "EPERM") throw error;
                    await fs.rm(tracePath, { force: true });
                    await fs.rename(temporaryPath, tracePath);
                }
            } finally {
                await fs.rm(temporaryPath, { force: true });
            }
        });
        published = publication.catch(() => undefined);
        return publication;
    }

    return {
        async emit(name, component, role, details = {}, level = "info") {
            if (!component.trim() || !role.trim()) throw new Error("launch mark component and role are required");
            validateDetails(details);
            const mapped = markMap[name] ?? (details.mark_name?.trim() ? [details.mark_name.trim()] : undefined);
            if (mapped) {
                let elapsed: number | undefined;
                let failure: string | undefined;
                if (details.available === "false") {
                    failure = "readiness was not observed";
                } else if (details.availability === "unavailable") {
                    failure = "not enabled for this launch";
                } else if (mapped.includes("process_spawn")) {
                    if (clock.stamped) elapsed = 0;
                    else failure = "launcher clock unavailable or inconsistent";
                } else if (details.observed_at !== undefined) {
                    elapsed = clock.observed(Date.parse(details.observed_at));
                } else if (details.elapsed_ns !== undefined) {
                    elapsed = Number(details.elapsed_ns);
                } else {
                    elapsed = clock.elapsedNs();
                }
                for (const mappedName of mapped) {
                    const mark = elapsed !== undefined && Number.isSafeInteger(elapsed) && elapsed >= 0
                        ? observed(mappedName, elapsed)
                        : unavailable(mappedName, failure ?? "timestamp outside the launch clock");
                    const existing = marks.get(mappedName);
                    if (!existing || existing.availability.state === "unavailable" ||
                        (mappedName === "first_window" && mark.availability.state === "available" && mark.elapsed_ns < existing.elapsed_ns)) {
                        marks.set(mappedName, mark);
                    }
                }
                if (mapped.includes("app_interactive") && !sample.app_interactive_source && marks.get("app_interactive")?.availability.state === "available") sample.app_interactive_source = details.source || "declared_mark";
            }
            await persist();
            await config.record?.(`packaged_launch:${mapped?.join(",") || name}`, { sample_id: sample.sample_id, component, role, ...details }, level);
        },
        async complete() {
            sample.metrics = [];
            const expected = ["process_spawn", "shell_ready", "first_window", "backend_ready", "first_contentful_paint", "app_interactive"];
            if (config.runKind === "demo") expected.push("splash_first_paint", "ui_server_ready", "main_window_shown", "app_ready");
            else expected.push("protocol_completed");
            for (const name of expected) {
                if (!marks.has(name)) marks.set(name, unavailable(name, name + " was not observed during this launch"));
            }
            const unavailableMetrics: Array<[string, string]> = [["tree_pss_mb", "MB"], ["tree_uss_mb", "MB"], ["idle_cpu_pct", "%"], ["steady_pss_mb", "MB"], ["artifact_bytes", "bytes"], ["installed_bytes", "bytes"], ["update_bytes", "bytes"]];
            for (const [name, unit] of unavailableMetrics) {
                sample.metrics.push({ name, value: 0, unit, availability: { state: "unavailable", reason: "measured-launch host collector has not enriched this launch" } });
            }
            sample.marks = [...marks.values()].sort((a, b) => a.elapsed_ns - b.elapsed_ns);
            await persist();
            return JSON.parse(JSON.stringify(sample)) as PackagedLaunchSample;
        },
        snapshot() { sample.marks = [...marks.values()].sort((a, b) => a.elapsed_ns - b.elapsed_ns); return JSON.parse(JSON.stringify(sample)) as PackagedLaunchSample; },
    };
}
