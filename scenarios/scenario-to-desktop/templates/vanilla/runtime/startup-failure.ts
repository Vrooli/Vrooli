// Only these categories cross from the desktop main process to the splash.
// Keep process output, paths, addresses and exception text outside this view.
const guidance = {
    space: {
        title: "Make room to continue",
        message: "There isn’t enough space to prepare the app’s local files.",
        suggestion: "Free space on the drive that holds your files, then try again.",
    },
    access: {
        title: "Check access to local files",
        message: "The app couldn’t open a file it needs to start.",
        suggestion: "Check that your account can use the app and its data folder, then try again.",
    },
    files: {
        title: "Check the installed app",
        message: "A required file is missing or couldn’t be verified.",
        suggestion: "Repair the installation from a trusted copy, then try again.",
    },
    graphics: {
        title: "The window couldn’t open",
        message: "The graphics process stopped during startup.",
        suggestion: "Try opening the app with basic graphics for this session. Your usual settings will return next time.",
    },
    window: {
        title: "The window didn’t open",
        message: "The app started, but its window stopped responding.",
        suggestion: "Close the app or try opening it again.",
    },
    timeout: {
        title: "Startup is taking too long",
        message: "The app didn’t finish opening its local services.",
        suggestion: "Try again. If it keeps happening, copy the details for support.",
    },
    service: {
        title: "A local service stopped",
        message: "The app couldn’t finish starting on this computer.",
        suggestion: "Try again. If it keeps happening, copy the details for support.",
    },
    unknown: {
        title: "The app couldn’t open",
        message: "Startup stopped before the app was ready.",
        suggestion: "Try again. If it keeps happening, copy the details for support.",
    },
} as const;

export type StartupReason = keyof typeof guidance;

export class StartupFailure extends Error {
    constructor(readonly reason: StartupReason) {
        super(guidance[reason].message);
    }

    // packages/api-core/preflight/startup.go defines the process contract.
    static fromExit(code?: number | null): StartupFailure {
        return new StartupFailure(code === 85 ? "space" : code === 86 ? "access" : "service");
    }
}

function classify(error: unknown, exit?: number | null): StartupReason {
    if (error instanceof StartupFailure) return error.reason;
    const code = (error as NodeJS.ErrnoException | undefined)?.code;
    if (code === "ENOSPC" || code === "EDQUOT") return "space";
    if (code === "EACCES" || code === "EPERM") return "access";
    if (exit != null) return StartupFailure.fromExit(exit).reason;
    return "unknown";
}

export function startupReport(error: unknown, exit?: number | null) {
    const reason = classify(error, exit);
    return { ...guidance[reason], code: "START_" + reason.toUpperCase() };
}

export type RendererDeadlineStage =
    | "deadline-armed" | "deadline-fired" | "deadline-cleared"
    | "loader-invoked" | "loader-returned" | "loader-settled";

// A healthy service does not guarantee a working renderer. Time only the
// navigation. A GPU exit alone is routine when Chromium recovers by itself.
// Arm the deadline before starting the loader: loading can block or re-enter
// Chromium's native navigation path, and the failure must not depend on that
// call returning before the timer exists.
export async function waitForRenderer(
    load: () => Promise<void>,
    timeoutMs: number,
    failedGraphics?: () => boolean,
    checkpoint?: (stage: RendererDeadlineStage) => void,
): Promise<void> {
    const emit = (stage: RendererDeadlineStage): void => {
        try { checkpoint?.(stage); } catch { /* diagnostics cannot break startup */ }
    };
    let timer: ReturnType<typeof setTimeout> | undefined;
    const deadline = new Promise<never>((_, reject) => {
        timer = setTimeout(() => {
            emit("deadline-fired");
            reject(new StartupFailure(failedGraphics?.() ? "graphics" : "window"));
        }, timeoutMs);
    });
    emit("deadline-armed");
    try {
        emit("loader-invoked");
        const loading = load();
        emit("loader-returned");
        await Promise.race([loading, deadline]);
    } finally {
        if (timer !== undefined) clearTimeout(timer);
        emit("loader-settled");
        emit("deadline-cleared");
    }
}
