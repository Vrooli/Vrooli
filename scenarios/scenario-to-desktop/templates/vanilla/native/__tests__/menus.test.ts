import type { BrowserWindow, MenuItemConstructorOptions as Item } from "electron";
import { afterEach, describe, expect, it, vi } from "vitest";
import { developerToolsEnabled, installDesktopMenus } from "../menus";

const shell = vi.hoisted(() => ({
    app: { isPackaged: true, quit: vi.fn() },
    setMenu: vi.fn<(items: Item[] | null) => void>(),
    setTray: vi.fn<(items: Item[]) => void>(),
    open: vi.fn<() => Promise<{ canceled: boolean; filePaths: string[] }>>(),
    info: vi.fn(), emptyIcon: false,
}));
vi.mock("electron", () => ({
    app: shell.app,
    dialog: { showOpenDialog: shell.open, showMessageBox: shell.info },
    Menu: { buildFromTemplate: (items: Item[]) => items, setApplicationMenu: shell.setMenu },
    nativeImage: { createFromPath: () => ({ isEmpty: () => shell.emptyIcon, resize: vi.fn() }) },
    Tray: class { setToolTip = vi.fn(); setContextMenu = shell.setTray; on = vi.fn(); },
}));

function fixture() {
    const send = vi.fn();
    const window = { webContents: { send }, isDestroyed: () => false } as unknown as BrowserWindow;
    const options = {
        appConfig: {
            ENABLE_MENU: true, ENABLE_SYSTEM_TRAY: false, ENABLE_DEV_TOOLS: true,
            APP_DISPLAY_NAME: "Device Control", APP_VERSION: "1.0.0",
        },
        updatesEnabled: false, updateChannel: "stable",
        fileCommands: false, companion: false, diagnosticsEnabled: true,
        getWindow: vi.fn<() => BrowserWindow | null>(() => window),
        getPresentation: () => undefined,
        getAppIcon: vi.fn<() => string | undefined>(() => "/fixture/icon.png"),
        revealWindow: vi.fn(),
        openRuntimeDiagnostics: vi.fn(async () => {}),
        checkForUpdatesManually: vi.fn(async () => {}),
    };
    return { send, options };
}

function applicationItems() {
    return (shell.setMenu.mock.lastCall?.[0] ?? []).flatMap(item =>
        Array.isArray(item.submenu) ? [item, ...item.submenu] : [item],
    );
}

function click(item: Item | undefined) {
    if (!item?.click) throw new Error("Expected an actionable menu item");
    return Reflect.apply(item.click, null, []);
}

afterEach(() => {
    vi.clearAllMocks();
    shell.app.isPackaged = true;
    shell.emptyIcon = false;
});

describe("application commands", () => {
    it("offers useful packaged Device Control actions without inert file or destructive reload shortcuts", () => {
        const { options } = fixture();
        expect(installDesktopMenus(options)).toBe(false);
        const items = applicationItems();
        expect(items.some(item => ["File", "New", "Open…"].includes(item.label ?? ""))).toBe(false);
        expect(items.some(item => ["toggleDevTools", "reload", "forceReload"].includes(item.role ?? ""))).toBe(false);
        expect(items.map(item => item.role)).toEqual(expect.arrayContaining([
            "quit", "undo", "redo", "cut", "copy", "paste", "selectAll", "zoomIn", "zoomOut", "close", "minimize",
        ]));
        expect((shell.setMenu.mock.lastCall?.[0] ?? []).some(item => item.label === "Help")).toBe(true);
        expect(items.find(item => item.label === "Check for Updates…")).toBeDefined();
        click(items.find(item => item.label === "Runtime Diagnostics"));
        expect(options.openRuntimeDiagnostics).toHaveBeenCalledOnce();
        click(items.find(item => item.label === "About Device Control"));
        expect(shell.info).toHaveBeenCalledWith(expect.anything(), expect.objectContaining({ detail: "Version 1.0.0" }));
    });

    it("keeps Help > Check for Updates discoverable when updates are disabled", () => {
        const { options } = fixture();
        options.updatesEnabled = false;
        installDesktopMenus(options);
        const items = applicationItems();
        expect(items.find(item => item.label === "Check for Updates…")).toBeDefined();
        click(items.find(item => item.label === "Check for Updates…"));
        expect(options.checkForUpdatesManually).toHaveBeenCalledOnce();
        expect(shell.info).not.toHaveBeenCalled();
    });

    it("uses the actual updater admission and opens About even when no main window is visible", () => {
        const { options } = fixture();
        options.updatesEnabled = true;
        options.getWindow.mockReturnValue(null);
        installDesktopMenus(options);
        const items = applicationItems();
        click(items.find(item => item.label === "Check for Updates…"));
        expect(options.checkForUpdatesManually).toHaveBeenCalledOnce();
        click(items.find(item => item.label === "About Device Control"));
        expect(shell.info).toHaveBeenCalledWith(expect.objectContaining({ detail: expect.stringContaining("stable") }));
    });

    it("removes Electron's default menu when the application menu is disabled", () => {
        const { options } = fixture();
        options.appConfig.ENABLE_MENU = false;
        installDesktopMenus(options);
        expect(shell.setMenu).toHaveBeenCalledWith(null);
    });

    it.each([[true, true, false], [false, false, false], [false, true, true]] as const)(
        "has one developer tools policy for packaged=%s and configuration=%s",
        (packaged, configured, enabled) => {
            const { options } = fixture();
            shell.app.isPackaged = packaged;
            options.appConfig.ENABLE_DEV_TOOLS = configured;
            installDesktopMenus(options);
            expect(developerToolsEnabled(options.appConfig)).toBe(enabled);
            expect(applicationItems().some(item => item.role === "toggleDevTools")).toBe(enabled);
        },
    );

    it("keeps document actions in other apps without forwarding cancelled or stale selections", async () => {
        const { options, send } = fixture();
        options.fileCommands = true;
        installDesktopMenus(options);
        const items = applicationItems();
        click(items.find(item => item.accelerator === "CmdOrCtrl+N"));
        const open = items.find(item => item.accelerator === "CmdOrCtrl+O");
        shell.open.mockResolvedValueOnce({ canceled: true, filePaths: ["/unused"] })
            .mockResolvedValueOnce({ canceled: false, filePaths: ["/chosen"] })
            .mockResolvedValueOnce({ canceled: false, filePaths: ["/stale"] });
        await click(open);
        await click(open);
        const closing = click(open);
        options.getWindow.mockReturnValue(fixture().options.getWindow());
        await closing;
        expect(send.mock.calls).toEqual([
            ["menu-action", { action: "new" }], ["menu-action", { action: "open", filePath: "/chosen" }],
        ]);
    });

    it("only retains an actual working system tray and routes Show through activation", () => {
        const { options } = fixture();
        options.appConfig.ENABLE_SYSTEM_TRAY = true;
        options.getAppIcon.mockReturnValueOnce(undefined);
        expect(installDesktopMenus(options)).toBe(false);
        shell.emptyIcon = true;
        expect(installDesktopMenus(options)).toBe(false);
        shell.emptyIcon = false;
        expect(installDesktopMenus(options)).toBe(true);
        click(shell.setTray.mock.lastCall?.[0].find(item => item.label === "Show Device Control"));
        expect(options.revealWindow).toHaveBeenCalledWith("expanded");
    });
});
