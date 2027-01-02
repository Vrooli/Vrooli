import { app, dialog, Menu, nativeImage, Tray, type BrowserWindow, type MenuItemConstructorOptions as Item } from "electron";
import type { PresentationController } from "./presentation";

type Mode = Parameters<PresentationController["reveal"]>[0];

interface DesktopMenuOptions {
    appConfig: {
        ENABLE_MENU: boolean;
        ENABLE_SYSTEM_TRAY: boolean;
        ENABLE_DEV_TOOLS: boolean;
        APP_DISPLAY_NAME: string;
        APP_VERSION: string;
    };
    updateTrial?: { enabled: boolean; setEnabled(enabled: boolean): void } | undefined;
    updatesEnabled: boolean;
    updateChannel: string;
    fileCommands: boolean;
    companion: boolean;
    diagnosticsEnabled: boolean;
    getWindow: () => BrowserWindow | null;
    getPresentation: () => PresentationController | undefined;
    revealWindow: (mode: Mode) => void;
    getAppIcon: () => string | undefined;
    openRuntimeDiagnostics: () => Promise<void>;
    checkForUpdatesManually: () => Promise<void>;
}

// Keep the tray alive for the lifetime of the desktop process.
let tray: Tray | null = null;

export function developerToolsEnabled(config: { ENABLE_DEV_TOOLS: boolean }): boolean {
    return !app.isPackaged && config.ENABLE_DEV_TOOLS;
}

function documentMenu({ getWindow }: DesktopMenuOptions): Item {
    function currentWindow() {
        const window = getWindow();
        return window && !window.isDestroyed() ? window : null;
    }

    async function openFile() {
        const window = currentWindow();
        if (!window) return;
        const { canceled, filePaths } = await dialog.showOpenDialog(window, {
            properties: ["openFile"], filters: [{ name: "All Files", extensions: ["*"] }],
        });
        if (canceled || !filePaths[0] || currentWindow() !== window) return;
        window.webContents.send("menu-action", { action: "open", filePath: filePaths[0] });
    }

    return {
        label: "File",
        submenu: [
            { label: "New", accelerator: "CmdOrCtrl+N", click: () => currentWindow()?.webContents.send("menu-action", { action: "new" }) },
            { label: "Open…", accelerator: "CmdOrCtrl+O", click: () => {
                void openFile().catch(() => dialog.showErrorBox("Open file", "Could not open the file picker. Try again."));
            } },
            { type: "separator" },
            process.platform === "darwin" ? { role: "close" } : { role: "quit" },
        ],
    };
}

export function installDesktopMenus(options: DesktopMenuOptions): boolean {
    const { appConfig, companion, diagnosticsEnabled, getWindow, getPresentation, revealWindow } = options;
    const name = appConfig.APP_DISPLAY_NAME;
    let trayMenu: Menu | null = null;
    let backgroundMode = false;

    function showAbout() {
        const channel = options.updatesEnabled ? "\nUpdate channel: " + options.updateChannel : "";
        const message: Electron.MessageBoxOptions = {
            type: "info", title: "About " + name, message: name, detail: "Version " + appConfig.APP_VERSION + channel,
        };
        const window = getWindow();
        if (window && !window.isDestroyed()) void dialog.showMessageBox(window, message);
        else void dialog.showMessageBox(message);
    }

    function backgroundMenuOption(): Item {
        return {
            id: "companion-background", label: "Keep running when window closes (this session)",
            type: "checkbox", checked: backgroundMode, accelerator: "CmdOrCtrl+Shift+B",
            click: (item) => {
                const accepted = getPresentation()?.setBackground(item.checked) ?? false;
                if (accepted) backgroundMode = item.checked;
                for (const menu of [Menu.getApplicationMenu(), trayMenu]) {
                    const option = menu?.getMenuItemById("companion-background");
                    if (option) option.checked = backgroundMode;
                }
                if (!accepted) void dialog.showMessageBox({ type: "info", message: "Background mode requires a registered activation shortcut." });
            },
        };
    }

    function createSystemTray(): boolean {
        if (!appConfig.ENABLE_SYSTEM_TRAY && !companion) return false;
        const iconPath = options.getAppIcon();
        if (!iconPath) return false;
        try {
            const icon = nativeImage.createFromPath(iconPath);
            if (icon.isEmpty()) return false;
            tray = new Tray(icon.resize({ width: 16, height: 16 }));
            trayMenu = Menu.buildFromTemplate([
                { label: "Show " + name, click: () => revealWindow("expanded") },
                ...(companion ? [
                    { label: "Palette", click: () => revealWindow("palette") },
                    { label: "Pill", click: () => revealWindow("pill") },
                    { label: "Expanded", click: () => revealWindow("expanded") },
                    backgroundMenuOption(),
                ] : []),
                { label: "About " + name, click: showAbout },
                { type: "separator" },
                { label: "Quit", click: () => app.quit() },
            ]);
            tray.setToolTip(name);
            tray.setContextMenu(trayMenu);
            tray.on("double-click", () => revealWindow(companion ? "palette" : "expanded"));
            return true;
        } catch (error) {
            tray?.destroy();
            tray = null;
            trayMenu = null;
            console.error("[Desktop App] Failed to create system tray:", error);
            return false;
        }
    }

    function createApplicationMenu(): void {
        if (!appConfig.ENABLE_MENU) {
            Menu.setApplicationMenu(null);
            return;
        }
        const mac = process.platform === "darwin";
        const about: Item[] = [{ label: "About " + name, click: showAbout }];
        if (options.updatesEnabled && options.updateTrial) {
            const trial = options.updateTrial;
            about.push({
                label: "Try early updates and share anonymous startup results", type: "checkbox", checked: trial.enabled,
                click: item => {
                    try { trial.setEnabled(item.checked); }
                    catch { item.checked = trial.enabled; dialog.showErrorBox("Early updates", "Could not save your preference."); }
                },
            });
        }
        // The command stays discoverable even for private or held builds. The
        // updater owns the honest explanation, installed version and next step.
        about.push({ label: "Check for Updates…", click: () => { void options.checkForUpdatesManually(); } });
        const application: Item[] = [];
        if (mac) {
            application.push(...about, { type: "separator" },
                { role: "services" }, { type: "separator" }, { role: "hide" },
                { role: "hideOthers" }, { role: "unhide" }, { type: "separator" },
                { role: "quit" },
            );
        } else if (!options.fileCommands) {
            application.push({ role: "quit" });
        }

        // An unsolicited reload can discard a live session or an unsaved edit.
        const view: Item[] = [];
        if (options.fileCommands || !app.isPackaged) view.push({ role: "reload" }, { role: "forceReload" });
        if (developerToolsEnabled(appConfig)) view.push({ role: "toggleDevTools" });
        if (view.length > 0) view.push({ type: "separator" });
        view.push({ role: "resetZoom" }, { role: "zoomIn" }, { role: "zoomOut" }, { type: "separator" }, { role: "togglefullscreen" });
        if (diagnosticsEnabled) {
            view.push({ type: "separator" }, { label: "Runtime Diagnostics", click: () => { void options.openRuntimeDiagnostics(); } });
        }
        const template: Item[] = [];
        if (mac) template.push({ label: name, submenu: application });
        else if (!options.fileCommands) template.push({ label: name, submenu: application });
        if (options.fileCommands) template.push(documentMenu(options));
        template.push(
            { label: "Edit", submenu: [
                { role: "undo" }, { role: "redo" }, { type: "separator" },
                { role: "cut" }, { role: "copy" }, { role: "paste" }, { role: "selectAll" },
            ] },
            { label: "View", submenu: view },
            { label: "Window", submenu: [
                { role: "minimize" }, { role: "close" }, ...(companion ? [backgroundMenuOption()] : []),
            ] },
        );
        if (!mac) template.push({ label: "Help", submenu: about });
        Menu.setApplicationMenu(Menu.buildFromTemplate(template));
    }

    createApplicationMenu();
    return createSystemTray();
}
