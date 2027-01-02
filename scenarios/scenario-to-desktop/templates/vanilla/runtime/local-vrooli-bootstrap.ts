import path from "node:path";
import { readFile, writeFile } from "node:fs/promises";
import type { Dialog } from "electron";
import { delay, locateBinaryInPath, pathExists, runVrooliCommand } from "./launch-helpers";

export interface BootstrapState {
    vrooliPath?: string;
    setupCompleted?: boolean;
    desktopInstallationId?: string;
}

export function createBootstrapStateStore(app: Pick<Electron.App, "isReady" | "whenReady" | "getPath">) {
    let filename: string | undefined;
    let cached: BootstrapState | undefined;

    async function statePath(): Promise<string> {
        if (!filename) {
            if (!app.isReady()) await app.whenReady();
            filename = path.join(app.getPath("userData"), "local-vrooli-bootstrap.json");
        }
        return filename;
    }

    async function read(): Promise<BootstrapState> {
        const parsed: unknown = JSON.parse(await readFile(await statePath(), "utf-8"));
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
            throw new Error("saved desktop configuration is invalid");
        }
        cached = parsed as BootstrapState;
        return cached;
    }

    async function load(): Promise<BootstrapState> {
        if (cached) return cached;
        try {
            return await read();
        } catch {
            return cached ??= {};
        }
    }

    async function save(state: BootstrapState): Promise<void> {
        await writeFile(await statePath(), JSON.stringify(state, null, 2));
        cached = state;
    }

    return { read, load, save };
}

interface LocalVrooliOptions<State extends BootstrapState> {
    enabled: boolean;
    scenario: string;
    preferredBinary: string;
    dialog: Pick<Dialog, "showMessageBox" | "showOpenDialog" | "showErrorBox">;
    loadBootstrapState(): Promise<State>;
    saveBootstrapState(state: State): Promise<void>;
    recordTelemetry(event: string, details?: Record<string, unknown>): Promise<void>;
}

export function createLocalVrooliBootstrap<State extends BootstrapState>({
    enabled, scenario, preferredBinary, dialog, loadBootstrapState, saveBootstrapState, recordTelemetry,
}: LocalVrooliOptions<State>) {
    let binary = "";
    let startedByApp = false;

    async function resolveVrooliCommand(): Promise<string | null> {
        if (!enabled) return null;
        if (binary) return binary;
        const preferred = preferredBinary?.trim();
        if (preferred && preferred !== "vrooli" && (preferred.includes(path.sep) || preferred.includes("/"))) {
            if (await pathExists(preferred)) { binary = preferred; return preferred; }
        } else if (preferred && preferred !== "" && preferred !== "vrooli") {
            binary = preferred; return preferred;
        }
        const state = await loadBootstrapState();
        if (state.vrooliPath && await pathExists(state.vrooliPath)) { binary = state.vrooliPath; return state.vrooliPath; }
        const located = await locateBinaryInPath("vrooli");
        if (located) { binary = located; return located; }
        if (process.platform === "win32") {
            const locatedCmd = await locateBinaryInPath("vrooli.cmd");
            if (locatedCmd) { binary = locatedCmd; return locatedCmd; }
        }
        // Prompt user to locate binary
        const response = await dialog.showMessageBox({ type: "question", title: "Locate Vrooli", message: "The Vrooli CLI is required. Locate the vrooli binary or cancel.", buttons: ["Locate Vrooli", "Cancel"], defaultId: 0, cancelId: 1 });
        if (response.response !== 0) return null;
        const openResult = await dialog.showOpenDialog({ title: "Select vrooli executable", properties: ["openFile"], filters: [{ name: "Executable", extensions: process.platform === "win32" ? ["exe", "cmd", "bat"] : ["sh", ""] }] });
        if (openResult.canceled || openResult.filePaths.length === 0) return null;
        const userSelection = openResult.filePaths[0]!;
        const updatedState = await loadBootstrapState();
        updatedState.vrooliPath = userSelection;
        await saveBootstrapState(updatedState);
        binary = userSelection;
        return userSelection;
    }

    async function ensureReady(): Promise<void> {
        if (!enabled) return;
        const resolvedBinary = await resolveVrooliCommand();
        if (!resolvedBinary) { void recordTelemetry("local_vrooli_bootstrap_skipped", { reason: "vrooli_not_found" }); dialog.showErrorBox("Vrooli CLI Missing", "Install the Vrooli CLI or run the scenario manually."); return; }
        const state = await loadBootstrapState();
        if (!state.setupCompleted) {
            void recordTelemetry("local_vrooli_setup_attempt");
            const setupResult = await runVrooliCommand(resolvedBinary, ["setup", "--yes", "yes", "--skip-sudo", "yes"], { timeoutMs: 5 * 60 * 1000 });
            if (!setupResult.success) { void recordTelemetry("local_vrooli_setup_failed", { stderr: setupResult.stderr }); dialog.showErrorBox("Vrooli Setup Failed", "Unable to run 'vrooli setup'. Please run it manually."); return; }
            state.setupCompleted = true;
            await saveBootstrapState(state);
        }
        const statusResult = await runVrooliCommand(resolvedBinary, ["scenario", "status", scenario], { ignoreErrors: true, timeoutMs: 60 * 1000 });
        if (statusResult.success) { void recordTelemetry("local_vrooli_already_running"); return; }
        void recordTelemetry("local_vrooli_start_attempt");
        const startResult = await runVrooliCommand(resolvedBinary, ["scenario", "start", scenario], { timeoutMs: 3 * 60 * 1000 });
        if (!startResult.success) { void recordTelemetry("local_vrooli_start_failed", { stderr: startResult.stderr }); dialog.showErrorBox("Unable to Start Scenario", `vrooli failed to start ${scenario}.`); return; }
        startedByApp = true;
        for (let i = 0; i < 10; i++) {
            const checkResult = await runVrooliCommand(resolvedBinary, ["scenario", "status", scenario], { ignoreErrors: true, timeoutMs: 60 * 1000 });
            if (checkResult.success) { void recordTelemetry("local_vrooli_started"); return; }
            await delay(3000);
        }
        void recordTelemetry("local_vrooli_start_timeout");
        dialog.showErrorBox("Scenario Not Ready", `${scenario} did not become healthy in time.`);
    }

    async function shutdown(): Promise<void> {
        if (!enabled || !startedByApp || !binary) return;
        void recordTelemetry("local_vrooli_stop_attempt");
        await runVrooliCommand(binary, ["scenario", "stop", scenario], { timeoutMs: 60 * 1000, ignoreErrors: true });
        startedByApp = false;
    }

    return { ensureReady, shutdown };
}
