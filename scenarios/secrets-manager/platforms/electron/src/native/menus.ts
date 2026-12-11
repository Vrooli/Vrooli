import { app, dialog, Menu, nativeImage, Tray, type BrowserWindow } from "electron";
import type { PresentationController } from "./presentation";

interface DesktopMenuOptions {
    appConfig: {
        ENABLE_MENU: boolean;
        ENABLE_SYSTEM_TRAY: boolean;
        APP_DISPLAY_NAME: string;
        APP_VERSION: string;
        APP_URL?: string;
    };
    updateConfig: { PROVIDER: string; CHANNEL: string };
    companion: boolean;
    diagnosticsEnabled: boolean;
    getWindow(): BrowserWindow | null;
    getPresentation(): PresentationController | undefined;
    getAppIcon(): string | undefined;
    openRuntimeDiagnostics(): Promise<void>;
    checkForUpdatesManually(): Promise<void>;
}

// Keep the tray alive for the lifetime of the desktop process.
let tray: Tray | null = null;

export function installDesktopMenus({
    appConfig, updateConfig, companion, diagnosticsEnabled, getWindow, getPresentation,
    getAppIcon, openRuntimeDiagnostics, checkForUpdatesManually,
}: DesktopMenuOptions): void {
    let trayMenu: Menu | null = null;
    let backgroundMode = false;

    function reveal(mode: "expanded" | "palette"): void {
        const controller = getPresentation();
        if (controller) {
            controller.reveal(mode);
        } else {
            const window = getWindow();
            window?.show();
            window?.focus();
        }
    }

    function backgroundMenuOption(): Electron.MenuItemConstructorOptions {
        return { id: "companion-background", label: "Keep running when window closes (this session)",
            type: "checkbox", checked: backgroundMode, accelerator: "CmdOrCtrl+Shift+B",
            click: (item: Electron.MenuItem) => {
                const accepted = getPresentation()?.setBackground(item.checked) ?? false;
                if (accepted) backgroundMode = item.checked;
                for (const menu of [Menu.getApplicationMenu(), trayMenu]) {
                    const option = menu?.getMenuItemById("companion-background");
                    if (option) option.checked = backgroundMode;
                }
                if (!accepted) void dialog.showMessageBox({ type: "info", message: "Background mode requires a registered activation shortcut." });
            } };
    }

    function createSystemTray(): void {
        if (!appConfig.ENABLE_SYSTEM_TRAY && !companion) return;
        const iconPath = getAppIcon();
        if (!iconPath) return;
        try {
            const icon = nativeImage.createFromPath(iconPath);
            tray = new Tray(icon.resize({ width: 16, height: 16 }));
            const contextMenu = Menu.buildFromTemplate([
                { label: `Show ${appConfig.APP_DISPLAY_NAME}`, click: () => { reveal("expanded") } },
                ...(companion ? [
                    { label: "Palette", click: () => { getPresentation()?.reveal("palette"); } },
                    { label: "Pill", click: () => { getPresentation()?.reveal("pill"); } },
                    { label: "Expanded", click: () => { getPresentation()?.reveal("expanded"); } },
                    backgroundMenuOption(),
                ] : []),
                { label: `About ${appConfig.APP_DISPLAY_NAME}`, click: () => { dialog.showMessageBox(getWindow()!, { type: "info", title: `About ${appConfig.APP_DISPLAY_NAME}`, message: appConfig.APP_DISPLAY_NAME, detail: `Version ${appConfig.APP_VERSION}\n\nBuilt with scenario-to-desktop` }); } },
                { type: "separator" },
                { label: "Quit", click: () => { app.quit(); } },
            ]);
            trayMenu = contextMenu;
            tray.setToolTip(appConfig.APP_DISPLAY_NAME);
            tray.setContextMenu(contextMenu);
            tray.on("double-click", () => { reveal("palette") });
        } catch (error) { console.error("[Desktop App] Failed to create system tray:", error); }
    }

    function createApplicationMenu(): void {
        if (!appConfig.ENABLE_MENU) return;
        const template: Electron.MenuItemConstructorOptions[] = [
            { label: "File", submenu: [
                { label: "New", accelerator: "CmdOrCtrl+N", click: () => { getWindow()?.webContents.send("menu-action", { action: "new" }); } },
                { label: "Open", accelerator: "CmdOrCtrl+O", click: async () => { const window = getWindow(); if (!window) return; const result = await dialog.showOpenDialog(window, { properties: ["openFile"], filters: [{ name: "All Files", extensions: ["*"] }] }); if (!result.canceled && result.filePaths.length > 0) getWindow()?.webContents.send("menu-action", { action: "open", filePath: result.filePaths[0] }); } },
                { type: "separator" },
                process.platform === "darwin" ? { role: "close" } : { role: "quit" },
            ] },
            { label: "Edit", submenu: [{ role: "undo" }, { role: "redo" }, { type: "separator" }, { role: "cut" }, { role: "copy" }, { role: "paste" }, { role: "selectAll" }] },
            { label: "View", submenu: [
                { role: "reload" }, { role: "forceReload" }, { role: "toggleDevTools" }, { type: "separator" },
                { role: "resetZoom" }, { role: "zoomIn" }, { role: "zoomOut" }, { type: "separator" }, { role: "togglefullscreen" },
                ...(diagnosticsEnabled ? [{ type: "separator" as const }, { label: "Runtime Diagnostics", click: () => { void openRuntimeDiagnostics(); } }] : []),
            ] },
            { label: "Window", submenu: [{ role: "minimize" }, { role: "close" }, ...(companion ? [backgroundMenuOption()] : [])] },
            { label: "Help", submenu: [
                { label: "Check for Updates...", enabled: updateConfig.PROVIDER !== "none", click: () => { void checkForUpdatesManually(); } },
                { type: "separator" },
                { label: `About ${appConfig.APP_DISPLAY_NAME}`, click: () => { const channelInfo = updateConfig.PROVIDER !== "none" ? `\nUpdate Channel: ${updateConfig.CHANNEL}` : ""; dialog.showMessageBox(getWindow()!, { type: "info", title: `About ${appConfig.APP_DISPLAY_NAME}`, message: appConfig.APP_DISPLAY_NAME, detail: `Version ${appConfig.APP_VERSION}${channelInfo}\n\nBuilt with scenario-to-desktop\n\n${appConfig.APP_URL || ""}` }); } },
            ] },
        ];
        Menu.setApplicationMenu(Menu.buildFromTemplate(template));
    }

    createApplicationMenu();
    createSystemTray();
}
