// Real Electron fixture for the desktop startup recovery regression suite.
// The test writes the compiled production functions into main-functions.json
// before launching this app. Everything below runs in a temporary profile and
// private X display; it never touches an installed application or user data.
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { spawn } = require("node:child_process");
const { app: electronApp, BrowserWindow } = require("electron");

const definitions = JSON.parse(fs.readFileSync(path.join(__dirname, "main-functions.json"), "utf8"));
const startupRecovery = require("./startup-recovery.cjs");
const processLifetime = require("./process-lifetime.cjs");

const root = process.env.LIFECYCLE_ROOT;
const mode = process.env.LIFECYCLE_MODE;
const profile = process.env.LIFECYCLE_PROFILE;
const nodeBinary = process.env.LIFECYCLE_NODE || process.execPath;
if (!root || !mode || !profile) throw new Error("lifecycle fixture requires LIFECYCLE_ROOT, LIFECYCLE_MODE and LIFECYCLE_PROFILE");
electronApp.setPath("userData", profile);

let attempt = 0;
const children = [];
const eventPath = path.join(root, "events.jsonl");
function log(event, details = {}) {
    const record = { pid: process.pid, event, ...(attempt ? { attempt } : {}), ...details };
    fs.appendFileSync(eventPath, JSON.stringify(record) + "\n");
}
function nextAttempt() {
    const statePath = path.join(root, "attempt-state");
    const current = fs.existsSync(statePath) ? Number.parseInt(fs.readFileSync(statePath, "utf8"), 10) || 0 : 0;
    attempt = current + 1;
    fs.writeFileSync(statePath, String(attempt));
    return attempt;
}
function spawnTracked(command, args, options) {
    const child = spawn(command, args, options);
    children.push(child);
    return child;
}
function waitForExit(child, timeoutMs = 5000) {
    return new Promise((resolve, reject) => {
        if (child.exitCode !== null || child.signalCode !== null) { resolve(true); return; }
        const timer = setTimeout(() => { child.removeListener("exit", onExit); resolve(false); }, timeoutMs);
        const onExit = () => { clearTimeout(timer); resolve(true); };
        child.once("exit", onExit);
        child.once("error", reject);
    });
}

function loadProgram(context, functionNames, callbackNames = []) {
    const available = functionNames.filter(name => definitions.functions[name] !== undefined);
    const callbacks = callbackNames.filter(key => definitions.callbacks[key] !== undefined);
    const lines = available.map(name => `const ${name} = ${definitions.functions[name]};`);
    callbacks.forEach((key, index) => lines.push(`const __callback${index} = ${definitions.callbacks[key]};`));
    lines.push(`({ functions: { ${available.join(", ")} }, callbacks: [${callbacks.map((_, index) => `__callback${index}`).join(", ")}] });`);
    const loaded = vm.runInNewContext(lines.join("\n"), context, { filename: "main-functions.vm.js" });
    return {
        ...loaded.functions,
        callbacks: Object.fromEntries(callbacks.map((key, index) => [key, loaded.callbacks[index]])),
    };
}

function createHarness(overrides = {}) {
    let retryCallback;
    let resolveErrorShown;
    const errorShown = new Promise(resolve => { resolveErrorShown = resolve; });
    const splashManager = {
        releasePresentation: () => log("splash-release"),
        getDialogOwner: () => null,
        clearLogs: () => {},
        onCopyLogs: () => {},
        updateStatus(status) {
            log("splash-status", { phase: status.phase });
            if (status.phase === "error") resolveErrorShown();
        },
        onRetry(callback) {
            retryCallback = callback;
            log("retry-registered");
        },
        async close() {
            log("splash-close");
            return { success: true };
        },
    };
    const app = {
        relaunch(options) {
            log("relaunch", options ? { args: options.args } : {});
            if (options) electronApp.relaunch(options);
            else electronApp.relaunch();
        },
        exit(code) {
            log("app-exit", { code });
            electronApp.exit(code);
        },
        quit() {
            log("app-quit");
            electronApp.quit();
        },
        focus() {
            log("app-focus");
        },
    };
    const context = {
        console: {
            log: (...args) => log("fixture-console", { text: args.map(String).join(" ") }),
            warn: (...args) => log("fixture-console", { text: args.map(String).join(" ") }),
            error: (...args) => log("fixture-console", { text: args.map(String).join(" ") }),
        },
        recordTelemetry: async name => { log("telemetry", { name }); },
        startupCheckpoint: (stage, detail) => log("checkpoint", { stage, detail }),
        runtimeProcess: overrides.runtimeProcess ?? null,
        runtimeShutdownPromise: null,
        runtimeQuitPending: false,
        serverProcess: null,
        telemetryRecorder: {
            session: { readyAt: null },
            recordSessionOutcome: async () => { log("session-outcome"); },
        },
        shouldUseImmediateFailedStartupExit: startupRecovery.shouldUseImmediateFailedStartupExit,
        presentationController: { prepareQuit: () => log("prepare-quit") },
        mainWindow: overrides.mainWindow ?? null,
        releaseStartupWindow: startupRecovery.releaseStartupWindow,
        closeSplashWindow: async () => { log("close-splash-window"); },
        splashManager: overrides.splashManager ?? splashManager,
        dialog: overrides.dialog ?? {
            showMessageBox: async () => {
                log("native-dialog");
                return { response: 1 };
            },
        },
        app: overrides.app ?? app,
        process: overrides.process ?? process,
        APP_CONFIG: { APP_DISPLAY_NAME: "Lifecycle Fixture", APP_VERSION: "1.0.0" },
        sessionId: "fixture-session",
        startupProblemGate: startupRecovery.createStartupTerminalGate(),
        startupActionGate: startupRecovery.createStartupTerminalGate(),
        startupTerminalGate: startupRecovery.createStartupTerminalGate(),
        relaunchArguments: startupRecovery.relaunchArguments,
        runLoopbackAuthorization: { cancel: () => log("cancel-loopback") },
        packagedLaunch: { complete: async () => log("packaged-complete") },
        ipcRegistration: null,
        authManager: null,
        signalBundledRuntimeGroup: overrides.signalBundledRuntimeGroup ?? processLifetime.signalBundledRuntimeGroup,
        RUNTIME_CONTROL: overrides.RUNTIME_CONTROL ?? { ENABLED: false },
        runtimeControlClient: overrides.runtimeControlClient ?? null,
        smokeTestUploadURL: "",
        telemetryUploader: null,
        setTimeout,
        clearTimeout,
        setImmediate,
        AbortSignal,
    };
    return { context, errorShown, retry: () => retryCallback };
}

const report = {
    title: "A local service stopped",
    message: "The app couldn’t finish starting on this computer.",
    suggestion: "Try again.",
    code: "START_SERVICE",
};

function createHiddenWindow() {
    return new BrowserWindow({
        show: false,
        width: 320,
        height: 240,
        webPreferences: { sandbox: true, nodeIntegration: false, contextIsolation: true },
    });
}

async function runFailureAttempt(requestedTrigger) {
    nextAttempt();
    const trigger = requestedTrigger === "retry-close" ? (attempt === 1 ? "retry" : "close") : requestedTrigger;
    log("started");
    const window = createHiddenWindow();
    const harness = createHarness({ mainWindow: window });
    const program = loadProgram(harness.context, [
        "canImmediateFailedStartupExit",
        "completeFailedStartupCleanup",
        "exitFailedStartupImmediately",
        "settleStartup",
        "showStartupProblem",
        "handleStartupCancellation",
        "shutdownRuntime",
    ]);
    log("loaded-functions", { names: Object.keys(program).filter(name => name !== "callbacks") });
    program.showStartupProblem(report);
    await harness.errorShown;
    log("prompt-shown");
    if (trigger === "retry") {
        const retry = harness.retry();
        if (!retry) throw new Error("startup prompt did not register a retry callback");
        log("trigger-retry");
        retry();
    } else {
        log("trigger-close");
        await program.handleStartupCancellation();
        log("after-close");
    }
}

async function runStaleSupervisor() {
    log("started");
    createHiddenWindow();
    const signalCalls = [];
    const signalBundledRuntimeGroup = (child, signal) => {
        signalCalls.push({ pid: child.pid, signal });
        log("signal", { signal, targetPid: child.pid });
        return processLifetime.signalBundledRuntimeGroup(
            child,
            signal,
            "win32",
            process.kill.bind(process),
            pid => { log("fake-taskkill", { pid }); return true; },
        );
    };

    const signalExited = spawnTracked(nodeBinary, ["-e", "setInterval(() => {}, 1000)"], { stdio: "ignore" });
    await new Promise((resolve, reject) => {
        signalExited.once("exit", resolve);
        signalExited.once("error", reject);
        signalExited.kill("SIGTERM");
    });
    if (signalExited.exitCode !== null || signalExited.signalCode === null) {
        throw new Error("fixture child did not exit through a signal");
    }
    const signalExitedContext = createHarness({
        runtimeProcess: signalExited,
        process: { platform: "win32", argv: ["fixture"] },
        RUNTIME_CONTROL: { ENABLED: true },
        runtimeControlClient: { request: async requestPath => { log("control-request", { case: "signal-exited", path: requestPath }); return {}; } },
        signalBundledRuntimeGroup,
    });
    const signalExitedProgram = loadProgram(signalExitedContext.context, ["shutdownRuntime"]);
    const signalExitedStart = Date.now();
    await signalExitedProgram.shutdownRuntime();
    log("shutdown-complete", {
        case: "signal-exited",
        elapsedMs: Date.now() - signalExitedStart,
        runtimeCleared: signalExitedContext.context.runtimeProcess === null,
        shutdownPromiseCleared: signalExitedContext.context.runtimeShutdownPromise === null,
        signalCalls: signalCalls.length,
    });

    const graceful = spawnTracked(nodeBinary, [
        "-e",
        "process.stdin.on('data', () => process.exit(0)); setInterval(() => {}, 1000);",
    ], { stdio: ["pipe", "ignore", "ignore"] });
    const gracefulContext = createHarness({
        runtimeProcess: graceful,
        process: { platform: "win32", argv: ["fixture"] },
        RUNTIME_CONTROL: { ENABLED: true },
        runtimeControlClient: {
            request: async requestPath => {
                log("control-request", { case: "graceful", path: requestPath });
                graceful.stdin.write("shutdown\n");
                return {};
            },
        },
        signalBundledRuntimeGroup,
    });
    const gracefulProgram = loadProgram(gracefulContext.context, ["shutdownRuntime"]);
    await gracefulProgram.shutdownRuntime();
    log("shutdown-complete", {
        case: "graceful",
        runtimeCleared: gracefulContext.context.runtimeProcess === null,
        shutdownPromiseCleared: gracefulContext.context.runtimeShutdownPromise === null,
        signalCalls: signalCalls.length,
    });
}

async function runSigtermDisposal() {
    log("started");
    createHiddenWindow();
    const supervisorScript = `
        const { spawn } = require("node:child_process");
        const helper = spawn(process.execPath, ["-e", "process.on('SIGTERM', () => {}); setInterval(() => {}, 1000)"], { stdio: "ignore" });
        process.stdout.write(JSON.stringify({ helperPid: helper.pid }) + "\\n");
        process.on("SIGTERM", () => process.exit(0));
        setInterval(() => {}, 1000);
    `;
    const supervisor = spawnTracked(nodeBinary, ["-e", supervisorScript], {
        detached: true,
        stdio: ["ignore", "pipe", "ignore"],
    });
    const helperPid = await new Promise((resolve, reject) => {
        let output = "";
        const timer = setTimeout(() => reject(new Error("supervisor did not publish helper pid")), 5000);
        supervisor.stdout.on("data", chunk => {
            output += chunk.toString();
            const newline = output.indexOf("\n");
            if (newline < 0) return;
            clearTimeout(timer);
            try { resolve(JSON.parse(output.slice(0, newline)).helperPid); }
            catch (error) { reject(error); }
        });
        supervisor.once("error", reject);
    });
    const harness = createHarness({
        runtimeProcess: supervisor,
        RUNTIME_CONTROL: { ENABLED: true },
        runtimeControlClient: {
            request: async requestPath => {
                log("control-request", { path: requestPath });
                supervisor.kill("SIGTERM");
                return {};
            },
        },
    });
    const program = loadProgram(harness.context, ["shutdownRuntime"], ["process.on:SIGTERM"]);
    const onSigterm = program.callbacks["process.on:SIGTERM"];
    if (!onSigterm) throw new Error("main.ts has no SIGTERM callback");
    process.on("SIGTERM", onSigterm);
    log("ready", { supervisorPid: supervisor.pid, helperPid });
    setInterval(() => {}, 1000);
}

electronApp.whenReady().then(async () => {
    if (mode === "close") await runFailureAttempt("close");
    else if (mode === "retry-close") await runFailureAttempt("retry-close");
    else if (mode === "stale-supervisor") {
        await runStaleSupervisor();
        log("completed");
        electronApp.exit(0);
    }
    else if (mode === "sigterm") await runSigtermDisposal();
    else throw new Error(`unknown lifecycle fixture mode: ${mode}`);
}).catch(error => {
    log("fixture-error", { error: String(error && error.stack ? error.stack : error) });
    for (const child of children) {
        try { child.kill("SIGKILL"); } catch { /* already gone */ }
    }
    electronApp.exit(2);
});
