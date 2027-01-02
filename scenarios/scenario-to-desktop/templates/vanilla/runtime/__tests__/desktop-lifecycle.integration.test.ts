import { spawn, type ChildProcess } from "node:child_process";
import fs from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { afterEach, describe, expect, it } from "vitest";

const templateRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..");
const fixtureSource = resolve(dirname(fileURLToPath(import.meta.url)), "fixtures", "desktop-lifecycle", "main.cjs");

function findExecutable(name: string): string | undefined {
    for (const directory of (process.env.PATH ?? "").split(":")) {
        const candidate = join(directory, name);
        if (fs.existsSync(candidate)) return candidate;
    }
    return undefined;
}

const electronBinary = process.platform === "win32"
    ? join(templateRoot, "node_modules", "electron", "dist", "electron.exe")
    : process.platform === "darwin"
        ? join(templateRoot, "node_modules", "electron", "dist", "Electron.app", "Contents", "MacOS", "Electron")
        : join(templateRoot, "node_modules", "electron", "dist", "electron");
const xvfbRun = process.platform === "linux" ? findExecutable("xvfb-run") : undefined;
const electronAvailable = fs.existsSync(electronBinary) && (process.platform !== "linux" || Boolean(xvfbRun));

type EventRecord = Record<string, unknown> & { pid: number; event: string; attempt?: number };

interface PrivateDisplay {
    display: string;
    authority: string;
    close(): Promise<void>;
}

interface Fixture {
    root: string;
    appDir: string;
    profile: string;
    home: string;
    tmp: string;
    runtimeDir: string;
    env: NodeJS.ProcessEnv;
}

const cleanups: Array<() => Promise<void> | void> = [];
afterEach(async () => {
    while (cleanups.length > 0) await cleanups.pop()!();
});

function transpileExpression(source: ts.SourceFile, node: ts.Node): string {
    const output = ts.transpileModule(`(${node.getText(source)})`, {
        compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.None },
    }).outputText.trim();
    return output.replace(/;\s*$/, "");
}

function extractMainDefinitions(): { functions: Record<string, string>; callbacks: Record<string, string> } {
    const mainPath = resolve(templateRoot, "main.ts");
    const text = fs.readFileSync(mainPath, "utf8");
    const source = ts.createSourceFile(mainPath, text, ts.ScriptTarget.Latest, true);
    const functions: Record<string, string> = {};
    for (const name of [
        "canImmediateFailedStartupExit", "completeFailedStartupCleanup", "exitFailedStartupImmediately",
        "settleStartup", "showStartupProblem", "handleStartupCancellation", "shutdownRuntime",
    ]) {
        const declaration = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === name);
        if (declaration) functions[name] = transpileExpression(source, declaration);
    }
    const callbacks: Record<string, string> = {};
    const findCallback = (node: ts.Node): void => {
        if (ts.isCallExpression(node) && node.expression.getText(source) === "process.on") {
            const [event, listener] = node.arguments;
            if (event && ts.isStringLiteral(event) && event.text === "SIGTERM" && listener) {
                callbacks["process.on:SIGTERM"] = transpileExpression(source, listener);
            }
        }
        ts.forEachChild(node, findCallback);
    };
    findCallback(source);
    return { functions, callbacks };
}

function transpileModule(sourcePath: string, outputPath: string): void {
    const source = fs.readFileSync(sourcePath, "utf8");
    const output = ts.transpileModule(source, {
        compilerOptions: {
            target: ts.ScriptTarget.ES2022,
            module: ts.ModuleKind.CommonJS,
            esModuleInterop: true,
        },
    }).outputText;
    fs.writeFileSync(outputPath, output);
}

function createFixture(): Fixture {
    const root = fs.mkdtempSync(join(tmpdir(), "vrooli-desktop-lifecycle-"));
    const appDir = join(root, "app");
    const home = join(root, "home");
    const tmp = join(root, "tmp");
    const runtimeDir = join(root, "runtime");
    for (const directory of [
        appDir, home, tmp, runtimeDir, join(root, "profile"),
        join(home, ".cache"), join(home, ".config"), join(home, ".local", "share"), join(home, ".local", "state"),
    ]) {
        fs.mkdirSync(directory, { recursive: true, mode: 0o700 });
    }
    fs.chmodSync(runtimeDir, 0o700);
    fs.copyFileSync(fixtureSource, join(appDir, "main.cjs"));
    fs.writeFileSync(join(appDir, "package.json"), JSON.stringify({
        name: "vrooli-desktop-lifecycle-fixture",
        version: "0.0.0",
        main: "main.cjs",
    }));
    fs.writeFileSync(join(appDir, "main-functions.json"), JSON.stringify(extractMainDefinitions(), null, 2));
    transpileModule(resolve(templateRoot, "runtime", "startup-recovery.ts"), join(appDir, "startup-recovery.cjs"));
    transpileModule(resolve(templateRoot, "runtime", "process-lifetime.ts"), join(appDir, "process-lifetime.cjs"));
    return {
        root,
        appDir,
        profile: join(root, "profile"),
        home,
        tmp,
        runtimeDir,
        env: {
            PATH: "/usr/bin:/bin",
            HOME: home,
            USERPROFILE: home,
            TMPDIR: tmp,
            TMP: tmp,
            TEMP: tmp,
            LANG: "C.UTF-8",
            LC_ALL: "C.UTF-8",
            XDG_RUNTIME_DIR: runtimeDir,
            XDG_CACHE_HOME: join(home, ".cache"),
            XDG_CONFIG_HOME: join(home, ".config"),
            XDG_DATA_HOME: join(home, ".local", "share"),
            XDG_STATE_HOME: join(home, ".local", "state"),
            LIFECYCLE_ROOT: root,
            LIFECYCLE_PROFILE: join(root, "profile"),
            LIFECYCLE_NODE: process.execPath,
            ELECTRON_DISABLE_SECURITY_WARNINGS: "true",
        },
    };
}

function startPrivateDisplay(fixture: Fixture): Promise<PrivateDisplay> {
    if (!xvfbRun) return Promise.reject(new Error("xvfb-run is required for an isolated Electron display"));
    return new Promise((resolvePromise, reject) => {
        const child = spawn(xvfbRun, [
            "-a", "-s", "-screen 0 1024x768x24 -nolisten tcp",
            "sh", "-c", 'echo "$DISPLAY $XAUTHORITY"; cat >/dev/null',
        ], {
            env: { PATH: "/usr/bin:/bin", HOME: fixture.home, TMPDIR: fixture.tmp, LANG: "C.UTF-8" },
            stdio: ["pipe", "pipe", "pipe"],
        });
        let stdout = "";
        let stderr = "";
        const timer = setTimeout(() => {
            child.kill("SIGKILL");
            reject(new Error(`private X display did not start: ${stderr}`));
        }, 10_000);
        child.stderr.on("data", chunk => { stderr += chunk.toString(); });
        child.stdout.on("data", chunk => {
            stdout += chunk.toString();
            const newline = stdout.indexOf("\n");
            if (newline < 0) return;
            clearTimeout(timer);
            const [display, authority] = stdout.slice(0, newline).trim().split(/\s+/);
            if (!display || !authority) {
                reject(new Error(`private X display did not publish DISPLAY/XAUTHORITY: ${stdout}`));
                return;
            }
            resolvePromise({
                display,
                authority,
                close: async () => {
                    child.stdin.end();
                    await new Promise<void>(resolveClose => {
                        if (child.exitCode !== null) { resolveClose(); return; }
                        child.once("exit", () => resolveClose());
                        const stop = setTimeout(() => { child.kill("SIGKILL"); resolveClose(); }, 3000);
                        child.once("exit", () => clearTimeout(stop));
                    });
                },
            });
        });
        child.once("error", error => {
            clearTimeout(timer);
            reject(error);
        });
    });
}

function readEvents(fixture: Fixture): EventRecord[] {
    const eventPath = join(fixture.root, "events.jsonl");
    if (!fs.existsSync(eventPath)) return [];
    return fs.readFileSync(eventPath, "utf8").split("\n").filter(Boolean).map(line => JSON.parse(line) as EventRecord);
}

function describeEvents(events: EventRecord[]): string {
    return events.map(event => JSON.stringify(event)).join("\n");
}

async function waitForEvents(
    fixture: Fixture,
    predicate: (events: EventRecord[]) => boolean,
    timeoutMs: number,
    label: string,
): Promise<EventRecord[]> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        const events = readEvents(fixture);
        if (predicate(events)) return events;
        await new Promise(resolveWait => setTimeout(resolveWait, 50));
    }
    throw new Error(`timed out waiting for ${label}:\n${describeEvents(readEvents(fixture))}`);
}

function pidAlive(pid: number): boolean {
    try {
        process.kill(pid, 0);
        return true;
    } catch (error) {
        return (error as NodeJS.ErrnoException).code === "EPERM";
    }
}

async function waitForPidDead(pid: number, timeoutMs = 5000): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        if (!pidAlive(pid)) return;
        await new Promise(resolveWait => setTimeout(resolveWait, 50));
    }
    throw new Error(`process ${pid} is still alive`);
}

function registerCleanup(fixture: Fixture, display: PrivateDisplay, child?: ChildProcess): void {
    cleanups.push(async () => {
        for (const event of readEvents(fixture)) {
            if (typeof event.pid === "number" && pidAlive(event.pid)) {
                try { process.kill(event.pid, "SIGKILL"); } catch { /* already exited */ }
            }
            for (const key of ["helperPid", "supervisorPid", "targetPid"]) {
                const pid = event[key];
                if (typeof pid === "number" && pidAlive(pid)) {
                    try { process.kill(pid, "SIGKILL"); } catch { /* already exited */ }
                }
            }
        }
        if (process.platform !== "win32" && child?.pid) {
            // Electron leaves helper processes (GPU/zygote) behind an abrupt
            // app.exit. Our launch is its own process group; reap only that group.
            try { process.kill(-child.pid, "SIGKILL"); } catch { /* group already gone */ }
        }
        if (child && child.exitCode === null) {
            try { child.kill("SIGKILL"); } catch { /* already exited */ }
        }
        await new Promise(resolveWait => setTimeout(resolveWait, 400));
        await display.close();
        fs.rmSync(fixture.root, { recursive: true, force: true });
    });
}

async function launchFixture(fixture: Fixture, mode: string, options: { display?: PrivateDisplay } = {}): Promise<{
    child: ChildProcess;
    display: PrivateDisplay | undefined;
    output(): string;
}> {
    let display = options.display;
    if (process.platform === "linux" && !display) {
        display = await startPrivateDisplay(fixture);
    }
    let output = "";
    const env = { ...fixture.env };
    if (display) {
        env.DISPLAY = display.display;
        env.XAUTHORITY = display.authority;
    }
    const args = [
        "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
        ...(process.platform === "linux" ? ["--ozone-platform=x11"] : []),
        `--user-data-dir=${fixture.profile}`, fixture.appDir,
    ];
    const child = spawn(electronBinary, args, {
        cwd: fixture.appDir,
        env: { ...env, LIFECYCLE_MODE: mode },
        stdio: ["ignore", "pipe", "pipe"],
        detached: process.platform !== "win32",
    });
    child.stdout?.on("data", chunk => { if (output.length < 20_000) output += chunk.toString(); });
    child.stderr?.on("data", chunk => { if (output.length < 20_000) output += chunk.toString(); });
    if (display) registerCleanup(fixture, display, child);
    return { child, display, output: () => output };
}

function waitForChildExit(child: ChildProcess, timeoutMs: number, label: string): Promise<{ code: number | null; signal: NodeJS.Signals | null }> {
    return new Promise((resolveExit, reject) => {
        if (child.exitCode !== null || child.signalCode !== null) {
            resolveExit({ code: child.exitCode, signal: child.signalCode });
            return;
        }
        const timer = setTimeout(() => {
            reject(new Error(`timed out waiting for ${label} to exit`));
        }, timeoutMs);
        child.once("exit", (code, signal) => {
            clearTimeout(timer);
            resolveExit({ code, signal });
        });
        child.once("error", error => {
            clearTimeout(timer);
            reject(error);
        });
    });
}

const describeElectron = electronAvailable ? describe : describe.skip;

describeElectron("desktop startup recovery with real Electron", () => {
    it("retries into a fresh shell after START_SERVICE, then Close exits both shells", async () => {
        const fixture = createFixture();
        const launched = await launchFixture(fixture, "retry-close");
        const events = await waitForEvents(
            fixture,
            current => current.some(event => event.event === "app-exit" && event.attempt === 2),
            25_000,
            "the replacement shell to close after retry -> failure -> Close",
        );
        expect(events.filter(event => event.event === "fixture-error")).toEqual([]);
        const started = events.filter(event => event.event === "started");
        expect(started.map(event => event.attempt)).toEqual([1, 2]);
        expect(started[0]!.pid).not.toBe(started[1]!.pid);
        expect(events.some(event => event.event === "relaunch" && event.attempt === 1)).toBe(true);
        const exits = events.filter(event => event.event === "app-exit");
        expect(exits.map(event => ({ attempt: event.attempt, code: event.code }))).toEqual([
            { attempt: 1, code: 0 },
            { attempt: 2, code: 0 },
        ]);
        for (const event of started) await waitForPidDead(event.pid);
        await waitForChildExit(launched.child, 5000, "first shell");
    }, 40_000);

    it("closes a first-launch START_SERVICE failure from the Close action", async () => {
        const fixture = createFixture();
        const launched = await launchFixture(fixture, "close");
        const events = await waitForEvents(
            fixture,
            current => current.some(event => event.event === "app-exit" && event.attempt === 1),
            15_000,
            "the first shell to close after START_SERVICE -> Close",
        );
        expect(events.filter(event => event.event === "fixture-error")).toEqual([]);
        const exit = events.find(event => event.event === "app-exit" && event.attempt === 1);
        expect(exit?.code).toBe(0);
        await waitForPidDead(launched.child.pid!);
        await waitForChildExit(launched.child, 5000, "first shell");
    }, 25_000);

    it("never re-requests or tree-terminates a stale supervisor pid on Windows", async () => {
        const fixture = createFixture();
        const launched = await launchFixture(fixture, "stale-supervisor");
        const events = await waitForEvents(
            fixture,
            current => current.filter(event => event.event === "shutdown-complete").length === 2,
            15_000,
            "both stale supervisor shutdown checks",
        );
        expect(events.filter(event => event.event === "fixture-error")).toEqual([]);
        const signalExited = events.find(event => event.event === "shutdown-complete" && event.case === "signal-exited");
        const graceful = events.find(event => event.event === "shutdown-complete" && event.case === "graceful");
        expect(signalExited).toMatchObject({ runtimeCleared: true, shutdownPromiseCleared: true, signalCalls: 0 });
        expect(graceful).toMatchObject({ runtimeCleared: true, shutdownPromiseCleared: true, signalCalls: 0 });
        expect(signalExited?.elapsedMs as number).toBeLessThan(4000);
        expect(events.some(event => event.event === "control-request" && event.case === "signal-exited")).toBe(false);
        expect(events.some(event => event.event === "signal")).toBe(false);
        expect(events.some(event => event.event === "fake-taskkill")).toBe(false);
        expect(events.some(event => event.event === "control-request" && event.case === "graceful" && event.path === "/shutdown")).toBe(true);
        await waitForChildExit(launched.child, 5000, "stale supervisor harness");
    }, 25_000);

    it.skipIf(process.platform === "win32")("disposes the supervised process group on SIGTERM before exiting", async () => {
        const fixture = createFixture();
        const launched = await launchFixture(fixture, "sigterm");
        const ready = await waitForEvents(
            fixture,
            current => current.some(event => event.event === "ready"),
            15_000,
            "the Electron shell to register SIGTERM handling",
        );
        const readyEvent = ready.find(event => event.event === "ready")!;
        const supervisorPid = readyEvent.supervisorPid as number;
        const helperPid = readyEvent.helperPid as number;
        expect(typeof supervisorPid).toBe("number");
        expect(typeof helperPid).toBe("number");
        process.kill(launched.child.pid!, "SIGTERM");
        const result = await waitForChildExit(launched.child, 15_000, "the Electron shell after SIGTERM");
        expect(result.code).toBe(1);
        await waitForPidDead(supervisorPid);
        await waitForPidDead(helperPid);
        const events = readEvents(fixture);
        expect(events.some(event => event.event === "control-request" && event.path === "/shutdown")).toBe(true);
        expect(events.filter(event => event.event === "fixture-error")).toEqual([]);
    }, 30_000);
});
