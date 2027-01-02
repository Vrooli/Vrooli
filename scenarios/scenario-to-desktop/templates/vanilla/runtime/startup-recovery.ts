// Startup exits are terminal and mutually exclusive. A failed launch can
// receive an Escape cancellation, a second recovery report, or repeated dialog
// actions from the same startup attempt; only the first may own teardown.
export interface StartupTerminalGate {
    claim(): boolean;
    claimed(): boolean;
}

export function createStartupTerminalGate(): StartupTerminalGate {
    let claimed = false;
    return {
        claim: () => {
            if (claimed) return false;
            claimed = true;
            return true;
        },
        claimed: () => claimed,
    };
}

// Preserve launch arguments for a recovery relaunch and add the basic
// graphics switch exactly once so repeated retries remain idempotent.
export function relaunchArguments(argv: readonly string[], basicGraphics: boolean): string[] {
    const args = [...argv];
    if (basicGraphics && !args.includes("--disable-gpu")) args.unshift("--disable-gpu");
    return args;
}

export interface SingleInstanceOwner {
    requestSingleInstanceLock(): boolean;
    on(event: "second-instance", listener: (event: unknown, commandLine: string[]) => void): void;
}

// The refused instance must not register runtime listeners or start windows.
// The caller records refusal before quitting so lifecycle handlers stay inert.
export function acquireSingleInstance(
    app: SingleInstanceOwner,
    routeCommandLine: (commandLine: string[]) => void,
): boolean {
    if (!app.requestSingleInstanceLock()) return false;
    app.on("second-instance", (_event, commandLine) => {
        routeCommandLine(Array.isArray(commandLine) ? commandLine : []);
    });
    return true;
}

export type StartupCheckpointStage =
    | "navigation" | "deadline" | "handling" | "release" | "cleanup" | "prompt" | "relaunch" | "cancellation";

export type StartupCheckpointDetail =
    | "begin" | "load-begin" | "load-returned" | "complete"
    | "armed" | "fired" | "cleared" | "invoked" | "returned" | "settled"
    | "recovery" | "other"
    | "native-graphics" | "native-window" | "splash-error"
    | "shown" | "resolved-retry" | "resolved-close" | "rejected" | "quit"
    | "destroyed" | "skipped"
    | "splash-begin" | "splash-complete"
    | "runtime-begin" | "runtime-complete"
    | "terminal-begin" | "terminal-complete"
    | "basic-graphics" | "normal" | "cancellation";

// Bounded, privacy-safe startup checkpoints. Only static stage/detail values
// and a clamped elapsed duration leave the launcher.
export function formatStartupCheckpoint(
    stage: StartupCheckpointStage,
    detail: StartupCheckpointDetail | undefined,
    elapsedMs: number,
    maxElapsedMs = 86_400_000,
): string {
    const elapsed = Number.isFinite(elapsedMs) ? Math.max(0, Math.min(Math.trunc(elapsedMs), maxElapsedMs)) : 0;
    return `[Desktop App] Startup checkpoint stage=${stage}${detail ? ` detail=${detail}` : ""} elapsed_ms=${elapsed}`;
}

export interface StartupWindow {
    isDestroyed(): boolean;
    isVisible(): boolean;
    destroy(): void;
}

// A hidden startup window carries no user state. Release it before recovery
// or shutdown so a stalled renderer cannot keep the session alive. A visible
// ready window is left to the normal quit path.
export function releaseStartupWindow(window: StartupWindow | null): boolean {
    if (!window || window.isDestroyed() || window.isVisible()) return false;
    window.destroy();
    return true;
}


export interface FailedStartupExitState {
    ready: boolean;
    runtimeRunning: boolean;
    runtimeQuitPending: boolean;
    serverRunning: boolean;
}

// Immediate Electron exit is only for a startup that never became ready and
// has no live child process left. A running app or any pending cleanup keeps
// the normal graceful quit path.
export function shouldUseImmediateFailedStartupExit(state: FailedStartupExitState): boolean {
    return !state.ready && !state.runtimeRunning && !state.runtimeQuitPending && !state.serverRunning;
}
