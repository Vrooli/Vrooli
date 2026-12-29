/**
 * Runtime Exit Tracker
 *
 * DOC: docs/internal/SEAMS.md#runtime-exit-tracker
 *
 * Tracks runtime process exit status for crash detection.
 * Allows smoke tests to detect runtime crashes after server ready check.
 */

import type { RuntimeExitInfo } from "./types";
import { createInitialExitInfo } from "./types";
import type { ChildProcess } from "node:child_process";

/**
 * Create an exit tracker instance.
 */
export function createExitTracker(): {
    info: RuntimeExitInfo;
    reset(): void;
    recordExit(code: number | null, signal: NodeJS.Signals | null): void;
    appendStderr(chunk: string): void;
    hasExitedUnexpectedly(): boolean;
} {
    let info = createInitialExitInfo();

    return {
        get info() {
            return info;
        },

        reset() {
            info = createInitialExitInfo();
        },

        recordExit(code: number | null, signal: NodeJS.Signals | null) {
            info.exited = true;
            info.code = code;
            info.signal = signal;
            info.exitedAt = new Date();
        },

        appendStderr(chunk: string) {
            // The tracker lives as long as the app. Retain a bounded tail for
            // the existing private smoke probe only.
            info.stderr = (info.stderr + chunk).slice(-8192);
        },

        /**
         * Check if runtime has exited unexpectedly (non-zero exit or signal).
         */
        hasExitedUnexpectedly(): boolean {
            if (!info.exited) return false;
            // Exit code 0 is normal shutdown, null with signal means killed
            return info.code !== 0;
        },
    };
}

/**
 * Error patterns for structured error reporting.
 */
export interface ErrorPattern {
    pattern: RegExp;
    kind: "config" | "network" | "runtime" | "validation";
    message: string;
}

/**
 * Default error patterns for runtime stderr analysis.
 */
export const DEFAULT_ERROR_PATTERNS: ErrorPattern[] = [
    {
        pattern: /no go\.mod|staleness check/i,
        kind: "config",
        message: "Go binary staleness check failed - VROOLI_API_SKIP_STALE_CHECK should be set",
    },
    {
        pattern: /ECONNREFUSED|connection refused/i,
        kind: "network",
        message: "Connection refused - target service may not be running",
    },
    {
        pattern: /ENOENT|no such file/i,
        kind: "config",
        message: "Required file or binary not found in bundle",
    },
    {
        pattern: /permission denied|EACCES/i,
        kind: "runtime",
        message: "Permission denied accessing file or port",
    },
    {
        pattern: /address already in use|EADDRINUSE/i,
        kind: "network",
        message: "Port already in use - another instance may be running",
    },
];

/**
 * Check stderr for matching error patterns.
 * @returns The first matching error pattern, or null if none match.
 */
export function matchErrorPattern(
    stderr: string,
    patterns: ErrorPattern[] = DEFAULT_ERROR_PATTERNS
): ErrorPattern | null {
    for (const pattern of patterns) {
        if (pattern.pattern.test(stderr)) {
            return pattern;
        }
    }
    return null;
}

/** Throw a stable startup error as soon as the runtime process exits. */
export function ensureRuntimeStarting(tracker: { info: RuntimeExitInfo }): void {
    if (!tracker.info.exited) return;
    const outcome = tracker.info.code !== null ? `exit ${tracker.info.code}` : `signal ${tracker.info.signal ?? "unknown"}`;
    throw new Error(`Bundled runtime stopped during startup (${outcome}).`);
}

export function observeRuntimeProcess(
    child: ChildProcess,
    tracker: ReturnType<typeof createExitTracker>,
    callbacks: {
        onSpawn(): void;
        onExit(code: number | null, signal: NodeJS.Signals | null): void;
        onError(error: Error): void;
        smokeError?: (kind: "config" | "network" | "runtime" | "validation", message: string) => void;
    },
): void {
    child.once("spawn", callbacks.onSpawn);
    child.on("exit", (code, signal) => {
        tracker.recordExit(code, signal);
        callbacks.onExit(code, signal);
    });
    child.on("error", error => {
        callbacks.onError(error);
        callbacks.smokeError?.("runtime", `Bundled runtime failed to start: ${error.message}`);
    });
    child.stderr?.on("data", (chunk: Buffer | string) => tracker.appendStderr(chunk.toString()));
}
