/**
 * Keep a closed inherited stdout/stderr pipe from terminating the app.
 *
 * Explorer and detached launches can inherit handles that do not have a
 * console reader. Console logging then fails with EPIPE, either thrown
 * synchronously from a write or emitted later as a stream error. Only EPIPE
 * on the guarded stdio streams is absorbed; other error codes, unrelated
 * stream failures, and uncaught exceptions keep their normal behavior.
 *
 * This module writes no fallback logs and installs no exception handler.
 * main.ts imports it first so the guard is active before any other module
 * can log or register its own handlers.
 */

import process from "node:process";

const guardedStreams = new WeakSet();

export function isBrokenPipeError(error: unknown): boolean {
    return typeof error === "object"
        && error !== null
        && (error as { code?: unknown }).code === "EPIPE";
}

type WriteArguments = [
    chunk: string | Uint8Array,
    encodingOrCallback?: BufferEncoding | ((error?: Error | null) => void),
    callback?: (error?: Error | null) => void,
];

export function installStdioPipeGuard(
    streams: readonly (NodeJS.WriteStream | null | undefined)[] = [process.stdout, process.stderr],
): void {
    for (const stream of streams) {
        if (!stream || typeof stream.write !== "function" || guardedStreams.has(stream)) continue;
        guardedStreams.add(stream);

        const originalWrite = stream.write.bind(stream) as unknown as (...args: WriteArguments) => boolean;
        const guardedWrite = (...args: WriteArguments): boolean => {
            try {
                return originalWrite(...args);
            } catch (error) {
                if (isBrokenPipeError(error)) return true;
                throw error;
            }
        };
        stream.write = guardedWrite as unknown as NodeJS.WriteStream["write"];

        stream.on("error", (error: Error) => {
            if (isBrokenPipeError(error)) return;
            // Without a listener, EventEmitter throws an 'error' event. Keep
            // that behavior when this is the only listener; otherwise let the
            // app's existing listener receive the error normally.
            if (stream.listenerCount("error") <= 1) throw error;
        });
    }
}

installStdioPipeGuard();
