import { createHmac, randomBytes } from "node:crypto";
import { BrowserWindow, session } from "electron";
import { isOwnedRendererURL, protectRendererNavigation } from "../ipc/renderer-authority";
import { createInstalledAppExportHandler } from "./installed-app-export";
import { rendererProof, rendererProofHeader } from "./desktop-renderer-proof";
import { createSecureDesktopSchemeHandler, SECURE_DESKTOP_SCHEME, SECURE_DESKTOP_URL } from "./secure-custom-scheme";
import { waitForRenderer } from "./startup-failure";
import type { IRuntimeControlClient } from "./types";

interface AppInstance { running: boolean; port: number; instance: string }
type Control = Pick<IRuntimeControlClient, "request">;

function instanceOrigin(state: AppInstance | string): string {
    if (typeof state !== "object" || !state || state.running !== true || !Number.isInteger(state.port)
        || state.port < 1 || state.port > 65535 || typeof state.instance !== "string"
        || !/^[A-Z2-7]{26,64}$/.test(state.instance)) {
        throw new Error("The desktop application is not ready.");
    }
    return `http://127.0.0.1:${state.port}`;
}

const PRIVATE_REQUEST_HEADERS = [
    "Cookie", "Authorization", "Proxy-Authorization", "X-Vrooli-Local-Session",
    "X-Vrooli-Desktop-App-Token", "X-Agent-Identity-Token", "X-Agent-Operation-Token",
    "X-Vrooli-Browser-Grant-Receipt", "X-Vrooli-Workspace-Target-Credential",
    "Host", "Connection", "Keep-Alive", "Proxy-Connection", "Transfer-Encoding", "Upgrade", "TE", "Trailer",
];
const PRIVATE_RESPONSE_HEADERS = [
    "Set-Cookie", rendererProofHeader, "X-Vrooli-Desktop-App-Token",
];

// The installed page has neither a preload bridge nor a shared browser
// session. Only its main-process handler can address its own UI listener.
export function installedAppHandler(
    key: Buffer,
    id: string,
    state: AppInstance,
    send: typeof fetch = fetch,
    options: { signal?: AbortSignal } = {},
) {
    const origin = instanceOrigin(state);
    const privateKey = createHmac("sha256", key).update(["installed-app", id, state.instance].join("\n")).digest();
    return createSecureDesktopSchemeHandler(origin, async (request) => {
        const target = new URL(request.url);
        if (target.origin !== origin || target.username || target.password) {
            return new Response("Forbidden", {
                status: 403,
                headers: { "Cache-Control": "no-store" },
            });
        }
        const headers = new Headers(request.headers);
        for (const name of PRIVATE_REQUEST_HEADERS) headers.delete(name);
        headers.set("Origin", origin);
        headers.set("Sec-Fetch-Site", "same-origin");
        headers.set(rendererProofHeader, rendererProof(privateKey, request.method, target));
        const response = await send(request, {
            headers,
            redirect: "manual",
            credentials: "omit",
            cache: "no-store",
        });
        const responseHeaders = new Headers(response.headers);
        for (const name of PRIVATE_RESPONSE_HEADERS) responseHeaders.delete(name);
        responseHeaders.set("Cache-Control", "no-store");
        return new Response(response.body, {
            status: response.status,
            statusText: response.statusText,
            headers: responseHeaders,
        });
    }, options);
}

type AppWindow = { window: BrowserWindow; instance: string; loaded: Promise<void> };

export class InstalledAppWindows {
    private readonly key = randomBytes(32);
    private readonly windows = new Map<string, AppWindow>();

    bindSupervisor(environment: Record<string, string | undefined>): void {
        environment.VROOLI_DESKTOP_RENDERER_KEY = this.key.toString("hex");
    }

    async open(control: Control, id: string): Promise<void> {
        const state = await control.request<AppInstance>("/apps/window", { method: "POST", body: { app: id } });
        if (typeof state === "string") throw new Error("Invalid desktop response.");
        const last = this.windows.get(id);
        if (last && !last.window.isDestroyed()) {
            if (last.instance === state.instance) {
                await last.loaded;
                if (last.window.isMinimized()) last.window.restore();
                last.window.focus();
                return;
            }
            last.window.destroy();
        }
        const lifetime = new AbortController();
        const handle = installedAppHandler(this.key, id, state, fetch, { signal: lifetime.signal });
        const partition = session.fromPartition("app-" + randomBytes(16).toString("hex"), { cache: false });
        partition.setPermissionRequestHandler((_contents, _permission, callback) => callback(false));
        partition.setPermissionCheckHandler(() => false);
        partition.webRequest.onBeforeRequest((details, callback) => {
            callback({ cancel: !isOwnedRendererURL(SECURE_DESKTOP_URL, details.url) });
        });
        partition.protocol.handle(SECURE_DESKTOP_SCHEME, handle);
        const win = new BrowserWindow({
            show: false, width: 1152, height: 800, autoHideMenuBar: true,
            webPreferences: {
                session: partition, sandbox: true, nodeIntegration: false,
                contextIsolation: true, devTools: false, webviewTag: false,
            },
        });
        win.setMenu(null);
        win.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
        const exportHandler = createInstalledAppExportHandler({
            window: win,
            isCurrent: () => {
                const current = this.windows.get(id);
                return current?.window === win && current.instance === state.instance;
            },
        });
        partition.on("will-download", (event, item, webContents) => {
            exportHandler(event, item, webContents);
        });
        protectRendererNavigation(win.webContents, SECURE_DESKTOP_URL);
        win.once("closed", () => {
            // Cancel active long polls before the private listener disappears.
            lifetime.abort();
            partition.webRequest.onBeforeRequest(null);
            partition.protocol.unhandle(SECURE_DESKTOP_SCHEME);
            if (this.windows.get(id)?.window === win) this.windows.delete(id);
            // A newly selected release has a different instance and ignores
            // this stop. Runtime shutdown also reaps every remaining child.
            void control.request("/apps/stop", {
                method: "POST", body: { app: id, instance: state.instance },
            }).catch(() => undefined);
        });
        const loaded = waitForRenderer(() => win.loadURL(SECURE_DESKTOP_URL), 30000);
        this.windows.set(id, { window: win, instance: state.instance, loaded });
        try {
            await loaded;
            win.show();
        } catch {
            if (!win.isDestroyed()) win.destroy();
            throw new Error("The application window could not be opened.");
        }
    }
}
