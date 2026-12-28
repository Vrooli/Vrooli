import { app, BrowserWindow, dialog, Menu, shell } from "electron";
import { randomUUID } from "node:crypto";
import { readFileSync } from "node:fs";
import * as path from "node:path";

// This product uses the production website's session. It does not start a
// local service or expose the generated desktop IPC bridge to web content.
const site = "https://vrooli.com";
const smoke = process.argv.includes("--smoke-test");
const product = "Silent Founder OS";
const localPage = path.join(app.getAppPath(), "src", "connection.html");
const connectionBudget = 15_000;
type Failure = "network" | "service" | "security" | "timeout";
let main: BrowserWindow | null = null;

function trustedSite(raw: string): boolean {
    try {
        const url = new URL(raw);
        return url.protocol === "https:" && url.origin === site && !url.username && !url.password;
    } catch {
        return false;
    }
}

function result(failure?: Failure | "config"): void {
    if (!smoke) return;
    if (failure) {
        console.info(`SMOKE_TEST_ERROR kind=${failure === "config" ? "config" : "network"} msg="Website unavailable (${failure})"`);
        console.info(`SMOKE_TEST_RESULT=failed ${failure}`);
    } else {
        console.info("SMOKE_TEST_READY=true");
        console.info("SMOKE_TEST_RESULT=passed");
    }
    console.info("SMOKE_TEST_EXIT=clean");
    app.exit(failure ? 1 : 0);
}

async function start(): Promise<void> {
    const pkg = JSON.parse(readFileSync(path.join(app.getAppPath(), "package.json"), "utf8"));
    if (pkg.name !== "landing-page-business-suite-desktop" || pkg.homepage !== site ||
        pkg.desktop?.mode !== "external-server") {
        throw new Error("The packaged website profile is invalid.");
    }
    if (smoke) {
        console.info(`SMOKE_TEST_INIT=started session_id=${randomUUID()}`);
        console.info("SMOKE_TEST_STAGE=ui_server_check");
    }

    const win = new BrowserWindow({
        width: 1200, height: 800, minWidth: 400, minHeight: 360,
        title: product, backgroundColor: "#0A101A", show: false,
        icon: path.join(app.getAppPath(), "assets", "icon.png"),
        autoHideMenuBar: true,
        webPreferences: {
            nodeIntegration: false, contextIsolation: true, sandbox: true,
            webSecurity: true, webviewTag: false, devTools: !app.isPackaged,
        },
    });
    main = win;
    const web = win.webContents;
    web.session.setPermissionRequestHandler((_contents, _permission, callback) => callback(false));
    web.session.setPermissionCheckHandler(() => false);
    web.on("will-attach-webview", event => event.preventDefault());

    let generation = 0;
    let phase: "connecting" | "online" | "recovery" = "recovery";
    let timer: ReturnType<typeof setTimeout> | undefined;
    let promptOpen = false;
    let statusCode = 0;

    function showConnection(state: Failure | "opening"): Promise<void> {
        // Give each load its own document. Hash-only navigation doesn't
        // reliably settle Electron's loadFile promise on a retry.
        return win.loadFile(localPage, { hash: state, query: { attempt: String(generation) } });
    }

    function recover(reason: Failure): void {
        if (win.isDestroyed() || phase === "recovery") return;
        generation++;
        clearTimeout(timer);
        phase = "recovery";
        console.warn(`[LPBS] Website unavailable (${reason})`);
        if (smoke) return result(reason);
        // A prevented navigation must settle before a new load starts.
        // Otherwise Electron can abort the recovery page with ERR_ABORTED.
        setImmediate(() => {
            if (!win.isDestroyed() && phase === "recovery") {
                void showConnection(reason).catch(fatal);
            }
        });
    }

    async function connect(): Promise<void> {
        if (win.isDestroyed() || phase === "connecting") return;
        const attempt = ++generation;
        phase = "connecting";
        statusCode = 0;
        if (!smoke) {
            await showConnection("opening");
            if (win.isDestroyed() || attempt !== generation) return;
            win.show();
        }
        console.info("[LPBS] Connecting to vrooli.com");
        timer = setTimeout(() => recover("timeout"), connectionBudget);
        try {
            await win.loadURL(site);
            if (win.isDestroyed() || attempt !== generation) return;
            if (!trustedSite(web.getURL())) return recover("security");
            if (statusCode < 200 || statusCode >= 400) return recover("service");
            clearTimeout(timer);
            phase = "online";
            console.info("[LPBS] Website loaded");
            result();
        } catch {
            if (attempt === generation) recover("network");
        }
    }

    // Browser handoff is user-initiated and starts at the reviewed origin.
    // Never pass a renderer-provided URL to the native shell.
    async function offerBrowser(): Promise<void> {
        if (promptOpen || win.isDestroyed()) return;
        if (phase === "connecting") return recover("security");
        promptOpen = true;
        try {
            const answer = await dialog.showMessageBox(win, {
                type: "info", message: "Continue in your browser",
                detail: "This step leaves vrooli.com. Open the site in your browser and start this step there.",
                buttons: ["Stay here", "Open vrooli.com"], cancelId: 0, defaultId: 0,
            });
            if (answer.response === 1) await shell.openExternal(site);
        } finally {
            promptOpen = false;
        }
    }

    web.on("will-navigate", event => {
        if (phase === "recovery") {
            event.preventDefault();
            if (event.url === site + "/") setImmediate(() => void connect().catch(fatal));
        } else if (!trustedSite(event.url)) {
            event.preventDefault();
            void offerBrowser();
        }
    });
    web.on("will-redirect", event => {
        if (event.isMainFrame && !trustedSite(event.url)) {
            event.preventDefault();
            void offerBrowser();
        }
    });
    web.setWindowOpenHandler(({ url }) => {
        if (phase === "online" && trustedSite(url)) {
            void win.loadURL(url).catch(() => recover("network"));
        } else {
            void offerBrowser();
        }
        return { action: "deny" };
    });
    web.on("did-navigate", (_event, url, status) => {
        if (!trustedSite(url)) return;
        statusCode = status;
        if (phase === "online" && status >= 400) recover("service");
    });
    web.on("did-fail-load", (_event, code, message, url, mainFrame) => {
        if (!mainFrame || code === -3 || !trustedSite(url)) return;
        recover(message.startsWith("ERR_CERT_") ? "security" : "network");
    });
    web.on("render-process-gone", () => recover("service"));
    win.on("closed", () => {
        clearTimeout(timer);
        main = null;
    });

    Menu.setApplicationMenu(Menu.buildFromTemplate([
        { label: product, submenu: [
            { label: "Reconnect", accelerator: "CmdOrCtrl+R", click: () => void connect().catch(fatal) },
            { label: "Open vrooli.com in Browser", click: () => void shell.openExternal(site) },
            { type: "separator" }, { role: "quit" },
        ] },
        { role: "editMenu" },
        { label: "View", submenu: [{ role: "zoomIn" }, { role: "zoomOut" }, { role: "resetZoom" }, { role: "togglefullscreen" }] },
    ]));
    await connect();
}

function fatal(error: unknown): void {
    console.error("[LPBS] Cannot open the packaged desktop client.", (error as NodeJS.ErrnoException)?.code ?? "");
    if (smoke) return result("config");
    dialog.showErrorBox(product, "The application files are incomplete. Download a new copy from vrooli.com.");
    app.exit(1);
}

if (!app.requestSingleInstanceLock()) {
    app.quit();
} else {
    app.on("second-instance", () => {
        if (main?.isMinimized()) main.restore();
        main?.focus();
    });
    app.on("window-all-closed", () => app.quit());
    void app.whenReady().then(start).catch(fatal);
}
