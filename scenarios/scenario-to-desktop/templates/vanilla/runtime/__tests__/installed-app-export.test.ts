import { describe, expect, it, vi } from "vitest";
import type { BrowserWindow, WebContents } from "electron";
import {
    MAX_INSTALLED_EXPORT_BYTES,
    createInstalledAppExportHandler,
    parseExportFilename,
    validateExportDestination,
    validateInstalledAppExportItem,
    type ExportDownloadItem,
    type ExportFilesystem,
} from "../installed-app-export";
import { SECURE_DESKTOP_URL } from "../secure-custom-scheme";

vi.mock("electron", () => ({ dialog: { showSaveDialogSync: vi.fn() } }));

const blobURL = "blob:vrooli-desktop://desktop/123e4567-e89b-12d3-a456-426614174000";

function makeWindow(options: {
    focused?: boolean; visible?: boolean; minimized?: boolean; destroyed?: boolean;
    contentsDestroyed?: boolean; url?: string; topURL?: string; current?: boolean;
} = {}) {
    const state = {
        focused: options.focused ?? true,
        visible: options.visible ?? true,
        minimized: options.minimized ?? false,
        destroyed: options.destroyed ?? false,
        contentsDestroyed: options.contentsDestroyed ?? false,
        url: options.url ?? SECURE_DESKTOP_URL,
        topURL: options.topURL ?? SECURE_DESKTOP_URL,
        current: options.current ?? true,
    };
    const contents = {
        getURL: vi.fn(() => state.url),
        isDestroyed: vi.fn(() => state.contentsDestroyed),
        mainFrame: { get url() { return state.topURL; } },
    };
    const window = {
        webContents: contents,
        isDestroyed: () => state.destroyed,
        isVisible: () => state.visible,
        isFocused: () => state.focused,
        isMinimized: () => state.minimized,
    } as unknown as BrowserWindow;
    return { window, contents: contents as unknown as WebContents, state };
}

function makeItem(overrides: Partial<ExportDownloadItem> & {
    url?: string | undefined; chain?: string[] | undefined; filename?: string | undefined;
    mime?: string | undefined; total?: number | undefined; received?: number | undefined;
    state?: string | undefined; gesture?: boolean | undefined;
} = {}) {
    const setSavePath = vi.fn();
    const item: ExportDownloadItem = {
        getURL: () => overrides.url ?? blobURL,
        getURLChain: () => overrides.chain ?? [overrides.url ?? blobURL],
        getFilename: () => overrides.filename ?? "workspace.json",
        getMimeType: () => overrides.mime ?? "application/json",
        getTotalBytes: () => overrides.total ?? 128,
        getReceivedBytes: () => overrides.received ?? 0,
        getState: () => overrides.state ?? "progressing",
        hasUserGesture: () => overrides.gesture ?? true,
        setSavePath: overrides.setSavePath ?? setSavePath,
    };
    return { item, setSavePath };
}

function fakeFs(
    entries: Record<string, { directory?: boolean; symlink?: boolean }> = { "/safe/out": { directory: true } },
    realpaths: Record<string, string> = {},
): ExportFilesystem {
    return {
        lstatSync(path: string) {
            const entry = entries[path];
            if (!entry) throw Object.assign(new Error("missing"), { code: "ENOENT" });
            return { isDirectory: () => Boolean(entry.directory), isSymbolicLink: () => Boolean(entry.symlink) };
        },
        realpathSync: (path: string) => realpaths[path] ?? path,
    };
}

function setup(options: {
    window?: Parameters<typeof makeWindow>[0]; filename?: string; mime?: string;
    destination?: string | undefined | (() => string | undefined);
    fs?: ExportFilesystem; entries?: Parameters<typeof fakeFs>[0]; realpaths?: Parameters<typeof fakeFs>[1];
} = {}) {
    const { window, contents, state } = makeWindow(options.window);
    const dialog = vi.fn(() => {
        if (!("destination" in options)) return "/safe/out/workspace.json";
        return typeof options.destination === "function" ? options.destination() : options.destination;
    });
    const handler = createInstalledAppExportHandler({
        window,
        isCurrent: () => state.current,
        dialog: { showSaveDialogSync: dialog },
        fs: options.fs ?? fakeFs(options.entries, options.realpaths),
    });
    const { item, setSavePath } = makeItem({ filename: options.filename, mime: options.mime });
    const event = { preventDefault: vi.fn() };
    return { window, contents, state, dialog, handler, item, setSavePath, event };
}

describe("installed application export policy", () => {
    it("accepts only the bounded ordinary data formats with matching MIME types", () => {
        for (const [filename, mime] of [
            ["workspace.json", "application/json"],
            ["daily-groceries.csv", "text/csv;charset=utf-8"],
            ["personal-planner-actuals.csv", "text/csv; charset=utf-8"],
            ["weekly-nutrition-plan.pdf", "application/pdf"],
            ["personal-planner-calendar.ics", "text/calendar; charset=utf-8"],
        ] as const) {
            const { item } = makeItem({ filename, mime });
            const result = validateInstalledAppExportItem(item);
            expect(result.filename).toBe(filename);
            expect(result.format.mimeType).toBe(mime.split(";", 1)[0]);
            expect(result.totalBytes).toBeLessThanOrEqual(MAX_INSTALLED_EXPORT_BYTES);
        }
    });

    it.each([
        ["https://example.invalid/workspace.json", "not a Blob URL"],
        ["file:///safe/workspace.json", "file URL"],
        ["data:application/json,%7B%7D", "data URL"],
        ["blob:https://example.invalid/123e4567-e89b-12d3-a456-426614174000", "foreign Blob origin"],
        ["blob:vrooli-desktop://other/123e4567-e89b-12d3-a456-426614174000", "foreign desktop host"],
        ["blob:vrooli-desktop://user@desktop/123e4567-e89b-12d3-a456-426614174000", "credentials in Blob URL"],
        ["blob:vrooli-desktop://desktop/../workspace.json", "traversal in Blob URL"],
        ["blob:vrooli-desktop://desktop/not-a-uuid", "non-generated Blob URL"],
    ])("rejects %s (%s)", (url) => {
        expect(() => validateInstalledAppExportItem(makeItem({ url, chain: [url] }).item)).toThrow();
    });

    it("rejects redirects and changed URL chains", () => {
        expect(() => validateInstalledAppExportItem(makeItem({ chain: [blobURL, blobURL] }).item)).toThrow();
        expect(() => validateInstalledAppExportItem(makeItem({ chain: ["https://example.invalid/workspace.json"] }).item)).toThrow();
        expect(() => validateInstalledAppExportItem(makeItem({ chain: [] }).item)).toThrow();
    });

    it.each([
        "../workspace.json", "dir/workspace.json", "dir\\workspace.json", "C:\\workspace.json",
        "backup.pdf.json", "run.html", "icon.svg", "script.js", ".json", "CON.json", "trail .json",
        "a.b.json", "workspace.json.exe", "workspace", "",
    ])("rejects dangerous or masquerading filename %j", (filename) => {
        expect(() => parseExportFilename(filename)).toThrow();
    });

    it.each([
        ["workspace.json", "text/html"],
        ["workspace.json", "application/octet-stream"],
        ["daily-groceries.csv", "application/json"],
        ["weekly-nutrition-plan.pdf", "text/html"],
        ["personal-planner-calendar.ics", "text/plain"],
        ["workspace.json", ""],
    ])("rejects mismatched MIME %s / %s", (filename, mime) => {
        expect(() => validateInstalledAppExportItem(makeItem({ filename, mime }).item)).toThrow();
    });

    it("enforces a positive bounded size and active user gesture", () => {
        for (const total of [0, -1, MAX_INSTALLED_EXPORT_BYTES + 1, Number.NaN, 1.5]) {
            expect(() => validateInstalledAppExportItem(makeItem({ total }).item)).toThrow();
        }
        expect(() => validateInstalledAppExportItem(makeItem({ received: 129 }).item)).toThrow();
        expect(() => validateInstalledAppExportItem(makeItem({ state: "completed" }).item)).toThrow();
        expect(() => validateInstalledAppExportItem(makeItem({ gesture: false }).item)).toThrow();
    });
});

describe("installed application export handler", () => {
    it("uses the native Save As picker bound to the window before setting only the chosen path", () => {
        const { handler, item, setSavePath, event, dialog, window } = setup();
        handler(event, item, window.webContents);
        expect(event.preventDefault).not.toHaveBeenCalled();
        expect(setSavePath).toHaveBeenCalledOnce();
        expect(setSavePath).toHaveBeenCalledWith("/safe/out/workspace.json");
        expect(dialog).toHaveBeenCalledWith(window, {
            title: "Save export",
            defaultPath: "workspace.json",
            filters: [{ name: "JSON data", extensions: ["json"] }],
            properties: ["showOverwriteConfirmation", "createDirectory"],
        });
    });

    it("cancels without writing when the picker is canceled", () => {
        for (const destination of [undefined, ""]) {
            const { handler, item, setSavePath, event, window } = setup({ destination });
            handler(event, item, window.webContents);
            expect(event.preventDefault).toHaveBeenCalledOnce();
            expect(setSavePath).not.toHaveBeenCalled();
        }
    });

    it.each([
        ["unfocused", { focused: false }],
        ["hidden", { visible: false }],
        ["minimized", { minimized: true }],
        ["destroyed", { destroyed: true }],
        ["destroyed contents", { contentsDestroyed: true }],
        ["stale window", { current: false }],
        ["wrong page origin", { url: "https://example.invalid/" }],
        ["wrong top origin", { topURL: "vrooli-desktop://other/" }],
    ])("rejects an %s window before opening the picker", (_label, windowOptions) => {
        const { handler, item, setSavePath, event, dialog, window } = setup({ window: windowOptions });
        handler(event, item, window.webContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(setSavePath).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
    });

    it("rejects downloads from another webContents", () => {
        const { handler, item, setSavePath, event, dialog, window } = setup();
        handler(event, item, { ...window.webContents } as WebContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(setSavePath).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
    });

    it("revalidates focus, identity and item fields after the picker", () => {
        const focused = setup();
        focused.handler(focused.event, focused.item, focused.window.webContents);
        expect(focused.setSavePath).toHaveBeenCalledOnce();

        const afterFocus = setup({ destination: () => { afterFocus.state.focused = false; return "/safe/out/workspace.json"; } });
        afterFocus.handler(afterFocus.event, afterFocus.item, afterFocus.window.webContents);
        expect(afterFocus.event.preventDefault).toHaveBeenCalled();
        expect(afterFocus.setSavePath).not.toHaveBeenCalled();

        const afterIdentity = setup({ destination: () => { afterIdentity.state.current = false; return "/safe/out/workspace.json"; } });
        afterIdentity.handler(afterIdentity.event, afterIdentity.item, afterIdentity.window.webContents);
        expect(afterIdentity.event.preventDefault).toHaveBeenCalled();
        expect(afterIdentity.setSavePath).not.toHaveBeenCalled();

        let calls = 0;
        const changing = setup({ destination: () => "/safe/out/workspace.json" });
        const original = changing.item.getFilename;
        changing.item.getFilename = () => (++calls > 1 ? "changed.json" : original());
        changing.handler(changing.event, changing.item, changing.window.webContents);
        expect(changing.event.preventDefault).toHaveBeenCalled();
        expect(changing.setSavePath).not.toHaveBeenCalled();
    });

    it("guards against recursive download handling while the picker is open", () => {
        const base = setup();
        let activeHandler: ReturnType<typeof createInstalledAppExportHandler> | undefined;
        const secondEvent = { preventDefault: vi.fn() };
        const second = makeItem();
        const dialog = vi.fn(() => {
            if (activeHandler) activeHandler(secondEvent, second.item, window.webContents);
            return "/safe/out/workspace.json";
        });
        const state = { current: true };
        const { window } = makeWindow();
        activeHandler = createInstalledAppExportHandler({
            window,
            isCurrent: () => state.current,
            dialog: { showSaveDialogSync: dialog },
            fs: fakeFs(),
        });
        activeHandler(base.event, base.item, window.webContents);
        expect(dialog).toHaveBeenCalledOnce();
        expect(secondEvent.preventDefault).toHaveBeenCalledOnce();
        expect(second.setSavePath).not.toHaveBeenCalled();
        expect(base.setSavePath).toHaveBeenCalledOnce();
        expect(base.event.preventDefault).not.toHaveBeenCalled();
    });

    type DestinationCase = {
        destination?: string; entries?: Parameters<typeof fakeFs>[0]; realpaths?: Parameters<typeof fakeFs>[1];
    };
    it.each<[string, DestinationCase]>([
        ["relative path", { destination: "relative/workspace.json" }],
        ["existing file", { entries: { "/safe/out": { directory: true }, "/safe/out/workspace.json": {} } }],
        ["existing symlink", { entries: { "/safe/out": { directory: true }, "/safe/out/workspace.json": { symlink: true } } }],
        ["symlink parent", { entries: { "/safe/out": { directory: true, symlink: true } } }],
        ["aliased parent", { realpaths: { "/safe/out": "/real/out" } }],
        ["missing parent", { entries: {} }],
        ["network path", { destination: "//server/share/workspace.json" }],
        ["device path", { destination: "\\\\?\\C:\\workspace.json" }],
        ["alternate data stream", { destination: "C:\\safe\\workspace.json:stream" }],
        ["traversal destination", { destination: "/safe/out/../workspace.json" }],
        ["extension masquerade", { destination: "/safe/out/workspace.csv" }],
        ["double extension", { destination: "/safe/out/workspace.pdf.json" }],
        ["dangerous name", { destination: "/safe/out/CON.json" }],
    ])("rejects a %s destination after the picker", (_label, options) => {
        const { handler, item, setSavePath, event, window } = setup({
            destination: options.destination ?? "/safe/out/workspace.json",
            entries: options.entries,
            realpaths: options.realpaths,
        });
        handler(event, item, window.webContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(setSavePath).not.toHaveBeenCalled();
    });

    it("rejects non-progressing source items before opening the picker", () => {
        const { handler, event, dialog, window, item, setSavePath } = setup();
        item.getMimeType = () => "text/html";
        handler(event, item, window.webContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(dialog).not.toHaveBeenCalled();
        expect(setSavePath).not.toHaveBeenCalled();
    });

    it("validates destinations directly and rejects unsupported or escaping choices", () => {
        const format = parseExportFilename("workspace.json").format;
        expect(validateExportDestination("/safe/out/renamed.json", format, fakeFs())).toBe("/safe/out/renamed.json");
        expect(() => validateExportDestination("/safe/out/renamed.json", format, fakeFs({ "/safe/out": { directory: true } }, { "/safe/out": "/elsewhere" }))).toThrow();
    });
});
