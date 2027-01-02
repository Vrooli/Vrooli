import { win32 } from "node:path";
import { spawnSync, type ChildProcess } from "node:child_process";

export function bundledRuntimeSpawnOptions(platform: NodeJS.Platform = process.platform): { detached: boolean; windowsHide?: boolean } {
    // The supervisor is a console executable. Keep it attached for cleanup
    // without opening a second window over the desktop application's UI.
    if (platform === "win32") return { detached: false, windowsHide: true };
    // A dedicated session/process group gives the desktop runtime supervisor a
    // precise kill boundary, independent of the shell or host agent that opened
    // the desktop app.
    return { detached: true };
}

export function killWindowsProcessTree(pid: number): boolean {
    try {
        const systemRoot = process.env.SystemRoot;
        if (!systemRoot || !win32.isAbsolute(systemRoot) || !Number.isSafeInteger(pid) || pid <= 0) return false;
        const result = spawnSync(win32.join(systemRoot, "System32", "taskkill.exe"), ["/PID", String(pid), "/T", "/F"], {
            windowsHide: true,
            stdio: "ignore",
            timeout: 5000,
        });
        return !result.error && result.status === 0;
    } catch {
        return false;
    }
}

export function signalBundledRuntimeGroup(
    child: Pick<ChildProcess, "pid" | "kill">,
    signal: NodeJS.Signals,
    platform: NodeJS.Platform = process.platform,
    signalProcess: typeof process.kill = process.kill.bind(process),
    killWindowsTree: (pid: number) => boolean = killWindowsProcessTree,
): void {
    if (!child.pid) return;
    if (platform === "win32") {
        // Node's kill() terminates only the supervisor on Windows. Use the
        // built-in tree terminator so bundled services cannot outlive it.
        if (killWindowsTree(child.pid)) return;
        try { child.kill(signal); } catch { /* process already exited */ }
        return;
    }
    try {
        signalProcess(-child.pid, signal);
    } catch {
        // The leader may already be gone while a group member remains. Falling
        // back to the direct child is safe and keeps shutdown best-effort.
        try { child.kill(signal); } catch { /* process already exited */ }
    }
}
