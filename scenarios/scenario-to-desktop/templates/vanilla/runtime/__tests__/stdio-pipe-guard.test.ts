import { spawn } from "node:child_process";
import { EventEmitter } from "node:events";
import fs from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { describe, expect, it, vi } from "vitest";
import { installStdioPipeGuard, isBrokenPipeError } from "../stdio-pipe-guard";

class FakeStdioStream extends EventEmitter {
    writes: unknown[] = [];
    write = (...args: unknown[]): boolean => {
        this.writes.push(args[0]);
        return true;
    };
}

function asWriteStream(stream: FakeStdioStream): NodeJS.WriteStream {
    return stream as unknown as NodeJS.WriteStream;
}

function brokenPipeError(): Error {
    return Object.assign(new Error("write EPIPE"), { code: "EPIPE" });
}

function otherStreamError(): Error {
    return Object.assign(new Error("no space left on device"), { code: "ENOSPC" });
}

describe("stdio pipe guard", () => {
    it("recognizes only EPIPE", () => {
        expect(isBrokenPipeError(brokenPipeError())).toBe(true);
        expect(isBrokenPipeError(otherStreamError())).toBe(false);
        expect(isBrokenPipeError(new Error("write EPIPE"))).toBe(false);
        expect(isBrokenPipeError(null)).toBe(false);
    });

    it("preserves normal writes and their return value", () => {
        const stream = new FakeStdioStream();
        const originalWrite = vi.fn((): boolean => false);
        stream.write = originalWrite;
        installStdioPipeGuard([asWriteStream(stream)]);

        expect(stream.write("hello", "utf8")).toBe(false);
        expect(originalWrite).toHaveBeenCalledWith("hello", "utf8");
    });

    it("absorbs a synchronous EPIPE write without adding output", () => {
        const stream = new FakeStdioStream();
        stream.write = () => { throw brokenPipeError(); };
        installStdioPipeGuard([asWriteStream(stream)]);

        expect(() => stream.write("log line")).not.toThrow();
        expect(stream.write("log line")).toBe(true);
        expect(stream.writes).toEqual([]);
        expect(stream.listenerCount("error")).toBe(1);
    });

    it("surfaces synchronous non-EPIPE write failures unchanged", () => {
        const stream = new FakeStdioStream();
        const failure = otherStreamError();
        stream.write = () => { throw failure; };
        installStdioPipeGuard([asWriteStream(stream)]);

        let caught: unknown;
        try {
            stream.write("log line");
        } catch (error) {
            caught = error;
        }
        expect(caught).toBe(failure);
    });

    it("ignores asynchronous EPIPE stream errors without logging", () => {
        const stream = new FakeStdioStream();
        installStdioPipeGuard([asWriteStream(stream)]);

        expect(() => stream.emit("error", brokenPipeError())).not.toThrow();
        expect(stream.writes).toEqual([]);
    });

    it("rethrows an asynchronous non-EPIPE error when no other listener owns it", () => {
        const stream = new FakeStdioStream();
        const failure = otherStreamError();
        installStdioPipeGuard([asWriteStream(stream)]);

        let caught: unknown;
        try {
            stream.emit("error", failure);
        } catch (error) {
            caught = error;
        }
        expect(caught).toBe(failure);
    });

    it("lets an existing error listener handle non-EPIPE stream errors", () => {
        const stream = new FakeStdioStream();
        const failure = otherStreamError();
        const existingListener = vi.fn();
        stream.on("error", existingListener);
        installStdioPipeGuard([asWriteStream(stream)]);

        expect(() => stream.emit("error", failure)).not.toThrow();
        expect(existingListener).toHaveBeenCalledWith(failure);
    });

    it("installs once per stream", () => {
        const stream = new FakeStdioStream();
        installStdioPipeGuard([asWriteStream(stream)]);
        installStdioPipeGuard([asWriteStream(stream)]);

        expect(stream.listenerCount("error")).toBe(1);
        expect(() => stream.emit("error", brokenPipeError())).not.toThrow();
    });
});

describe("desktop stdio bootstrap contract", () => {
    it("loads the guard before every other import, log, and exception handler in main.ts", () => {
        const mainSource = fs.readFileSync(new URL("../../main.ts", import.meta.url), "utf8");
        const firstImport = mainSource.match(/^import\s.*$/m)?.[0];
        const guardImport = 'import "./runtime/stdio-pipe-guard";';

        expect(firstImport).toBe(guardImport);
        const guardIndex = mainSource.indexOf(guardImport);
        expect(guardIndex).toBeLessThan(mainSource.indexOf("console."));
        expect(guardIndex).toBeLessThan(mainSource.indexOf('process.on("uncaughtException"'));
        expect(guardIndex).toBeLessThan(mainSource.indexOf('process.on("unhandledRejection"'));
    });

    it("does not install a general exception handler or a second log sink", () => {
        const guardSource = fs.readFileSync(new URL("../stdio-pipe-guard.ts", import.meta.url), "utf8");

        expect(guardSource).not.toContain("uncaughtException");
        expect(guardSource).not.toContain("unhandledRejection");
        expect(guardSource).not.toContain("console.");
        expect(guardSource).not.toContain("writeSync");
    });
});

function runClosedPipeFixture(mode: "guarded" | "unguarded"): Promise<{
    code: number | null;
    signal: NodeJS.Signals | null;
    result: string;
}> {
    const templateRoot = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
    const fixtureDir = fs.mkdtempSync(join(tmpdir(), "vrooli-stdio-guard-"));
    const fixturePath = join(fixtureDir, "child.ts");
    const resultPath = join(fixtureDir, "result.txt");
    const moduleURL = pathToFileURL(join(templateRoot, "runtime", "stdio-pipe-guard.ts")).href;
    const fixture = `
import { appendFileSync } from "node:fs";

const resultPath = process.env.STDIO_GUARD_RESULT ?? "";
const note = (line: string) => appendFileSync(resultPath, line + "\\n");

async function main(): Promise<void> {
    if (process.env.STDIO_GUARD_MODE === "guarded") {
        await import(${JSON.stringify(moduleURL)});
    }
    note("started");
    setTimeout(() => {
        try {
            process.stdout.write("stdout write\\n");
            process.stderr.write("stderr write\\n");
            console.log("console log");
            console.error("console error");
            note("writes-returned");
        } catch (error) {
            note("sync-error:" + String((error as { code?: unknown }).code));
        }
        setTimeout(() => {
            note("alive");
            process.exit(0);
        }, 400);
    }, 100);
}

void main();
`;
    fs.writeFileSync(fixturePath, fixture);

    return new Promise((resolve, reject) => {
        const child = spawn(process.execPath, ["--import", "tsx", fixturePath], {
            cwd: templateRoot,
            env: {
                ...process.env,
                STDIO_GUARD_MODE: mode,
                STDIO_GUARD_RESULT: resultPath,
            },
            stdio: ["ignore", "pipe", "pipe"],
        });
        // Destroy both read ends before the child writes: its inherited stdio
        // is now a real closed pipe, matching a detached Windows launch.
        child.stdout.destroy();
        child.stderr.destroy();
        const timer = setTimeout(() => {
            child.kill("SIGKILL");
            reject(new Error(`closed-pipe fixture timed out in ${mode} mode`));
        }, 8000);
        child.once("exit", (code, signal) => {
            clearTimeout(timer);
            const result = fs.existsSync(resultPath) ? fs.readFileSync(resultPath, "utf8") : "";
            fs.rmSync(fixtureDir, { recursive: true, force: true });
            resolve({ code, signal, result });
        });
        child.once("error", error => {
            clearTimeout(timer);
            fs.rmSync(fixtureDir, { recursive: true, force: true });
            reject(error);
        });
    });
}

describe("closed inherited stdio pipes", () => {
    it("keeps a guarded process running and absorbs EPIPE from both streams", async () => {
        const outcome = await runClosedPipeFixture("guarded");

        expect(outcome.code).toBe(0);
        expect(outcome.result).toContain("writes-returned");
        expect(outcome.result).toContain("alive");
        expect(outcome.result).not.toContain("sync-error");
    }, 10000);

    it("shows the same closed pipes terminate the process without the guard", async () => {
        const outcome = await runClosedPipeFixture("unguarded");

        expect(outcome.code).not.toBe(0);
        expect(outcome.result).not.toContain("alive");
    }, 10000);
});
