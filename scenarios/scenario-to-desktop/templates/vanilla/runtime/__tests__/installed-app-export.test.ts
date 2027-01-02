import { beforeEach, describe, expect, it, vi } from "vitest";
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
import { createExportSpool, writeNewExport } from "../installed-export-files";

vi.mock("electron", () => ({
    app: { getPath: vi.fn(() => "/user/data") },
    dialog: { showSaveDialog: vi.fn(), showMessageBox: vi.fn() },
}));

vi.mock("../installed-export-files", () => ({
    MAX_EXPORT_SPOOL_BYTES: 64 * 1024 * 1024,
    createExportSpool: vi.fn(),
    writeNewExport: vi.fn(),
}));

const blobURL = "blob:vrooli-desktop://desktop/123e4567-e89b-12d3-a456-426614174000";
const otherBlobURL = "blob:vrooli-desktop://desktop/123e4567-e89b-12d3-a456-426614174001";

const settle = async () => {
    for (let i = 0; i < 6; i++) await Promise.resolve();
    await new Promise(resolve => setImmediate(resolve));
};

type FakeSpool = {
    path: string;
    take: ReturnType<typeof vi.fn>;
    discard: ReturnType<typeof vi.fn>;
};

function makeSpool(bytes: Buffer = Buffer.alloc(128, 7)): FakeSpool {
    return {
        path: "/user/data/export-spool-9f2c1a.tmp",
        take: vi.fn(async (_size: number) => bytes),
        discard: vi.fn(async () => undefined),
    };
}

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(createExportSpool).mockReset();
    vi.mocked(writeNewExport).mockReset();
    vi.mocked(writeNewExport).mockResolvedValue(undefined);
});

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

type ItemControl = {
    url: string; chain: string[] | undefined; filename: string; mime: string;
    total: number; received: number; state: string; gesture: boolean;
};

function makeItem(overrides: Partial<ItemControl> = {}) {
    const control: ItemControl = {
        url: overrides.url === undefined ? blobURL : overrides.url,
        chain: overrides.chain,
        filename: overrides.filename ?? "workspace.json",
        mime: overrides.mime ?? "application/json",
        total: overrides.total ?? 128,
        received: overrides.received ?? 0,
        state: overrides.state ?? "progressing",
        gesture: overrides.gesture ?? true,
    };
    const setSavePath = vi.fn();
    let doneListener: ((...args: unknown[]) => void) | undefined;
    const item: ExportDownloadItem = {
        getURL: () => control.url,
        getURLChain: () => control.chain ?? [control.url],
        getFilename: () => control.filename,
        getMimeType: () => control.mime,
        getTotalBytes: () => control.total,
        getReceivedBytes: () => control.received,
        getState: () => control.state,
        hasUserGesture: () => control.gesture,
        setSavePath,
        once: (event, listener) => {
            if (event === "done") doneListener = listener;
            return item;
        },
    };
    const triggerDone = (changes: Partial<ItemControl> = {}) => {
        Object.assign(control, changes);
        if (changes.state === undefined) control.state = "completed";
        if (changes.received === undefined && changes.state === undefined) control.received = control.total;
        if (!doneListener) throw new Error("done listener was not registered");
        doneListener();
    };
    return { item, setSavePath, triggerDone, control };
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
    afterDialog?: () => void; dialogHook?: (context: {
        state: ReturnType<typeof makeWindow>["state"]; control: ItemControl;
    }) => void;
    spool?: FakeSpool; bytes?: Buffer;
    fs?: ExportFilesystem; entries?: Parameters<typeof fakeFs>[0]; realpaths?: Parameters<typeof fakeFs>[1];
} = {}) {
    const { window, contents, state } = makeWindow(options.window);
    const spool = options.spool ?? makeSpool(options.bytes);
    vi.mocked(createExportSpool).mockReturnValue(spool as never);
    const { item, setSavePath, triggerDone, control } = makeItem({
        filename: options.filename,
        mime: options.mime,
    });
    const showSaveDialog = vi.fn(async () => {
        const chosen = typeof options.destination === "function"
            ? options.destination()
            : ("destination" in options ? options.destination : "/safe/out/workspace.json");
        options.dialogHook?.({ state, control });
        options.afterDialog?.();
        return typeof chosen === "string"
            ? { canceled: false, filePath: chosen }
            : { canceled: true, filePath: undefined };
    });
    const showMessageBox = vi.fn(async () => ({ response: 0 }));
    const handler = createInstalledAppExportHandler({
        window,
        isCurrent: () => state.current,
        dialog: { showSaveDialog, showMessageBox },
        fs: options.fs ?? fakeFs(options.entries, options.realpaths),
    });
    const event = { preventDefault: vi.fn() };
    return {
        window, contents, state, dialog: showSaveDialog, showMessageBox,
        handler, item, setSavePath, triggerDone, control, spool, event,
    };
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

describe("installed application export spool handler", () => {
    it("sets only the private spool path synchronously and does no IO before will-download", async () => {
        const { handler, item, setSavePath, event, dialog, window, spool } = setup();
        expect(createExportSpool).not.toHaveBeenCalled();
        expect(writeNewExport).not.toHaveBeenCalled();

        handler(event, item, window.webContents);

        expect(event.preventDefault).not.toHaveBeenCalled();
        expect(createExportSpool).toHaveBeenCalledOnce();
        expect(createExportSpool).toHaveBeenCalledWith("/user/data");
        expect(setSavePath).toHaveBeenCalledOnce();
        expect(setSavePath).toHaveBeenCalledWith(spool.path);
        expect(setSavePath).not.toHaveBeenCalledWith("/safe/out/workspace.json");
        expect(dialog).not.toHaveBeenCalled();
        expect(writeNewExport).not.toHaveBeenCalled();
    });

    it("reads and removes the spool before one async picker, then writes exclusively", async () => {
        const bytes = Buffer.alloc(128, 3);
        const { handler, item, event, dialog, window, spool, triggerDone, showMessageBox } = setup({ bytes });

        handler(event, item, window.webContents);
        triggerDone();
        await settle();

        expect(spool.take).toHaveBeenCalledOnce();
        expect(spool.take).toHaveBeenCalledWith(128);
        expect(dialog).toHaveBeenCalledOnce();
        expect(dialog).toHaveBeenCalledWith(window, {
            title: "Save export",
            defaultPath: "workspace.json",
            filters: [{ name: "JSON data", extensions: ["json"] }],
        });
        expect(writeNewExport).toHaveBeenCalledOnce();
        expect(writeNewExport).toHaveBeenCalledWith("/safe/out/workspace.json", bytes);
        expect(spool.take.mock.invocationCallOrder[0]).toBeLessThan(dialog.mock.invocationCallOrder[0]);
        expect(dialog.mock.invocationCallOrder[0]).toBeLessThan(
            vi.mocked(writeNewExport).mock.invocationCallOrder[0],
        );
        expect(showMessageBox).not.toHaveBeenCalled();
        expect(spool.discard).not.toHaveBeenCalled();
    });

    it.each([
        ["interrupted", { state: "interrupted", received: 10 }],
        ["canceled", { state: "cancelled", received: 0 }],
        ["short completed", { state: "completed", received: 127 }],
        ["completed with changed total", { state: "completed", total: 256, received: 128 }],
        ["completed with changed URL", { state: "completed", url: otherBlobURL }],
        ["completed with changed filename", { state: "completed", filename: "changed.json" }],
    ])("discards the spool without reading or prompting on %s", async (_label, changes) => {
        const { handler, item, event, dialog, window, spool, triggerDone, showMessageBox } = setup();
        handler(event, item, window.webContents);
        triggerDone(changes);
        await settle();

        expect(spool.discard).toHaveBeenCalledOnce();
        expect(spool.take).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(showMessageBox).not.toHaveBeenCalled();
    });

    it("discards and does not prompt when the window is no longer active at done", async () => {
        const { handler, item, event, dialog, window, spool, triggerDone, state, showMessageBox } = setup();
        handler(event, item, window.webContents);
        state.focused = false;
        triggerDone();
        await settle();

        expect(spool.discard).toHaveBeenCalledOnce();
        expect(spool.take).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(showMessageBox).not.toHaveBeenCalled();
    });

    it("shows a generic local error without reading or writing when take fails or returns wrong bytes", async () => {
        for (const kind of ["reject", "short"] as const) {
            const spool = makeSpool(Buffer.alloc(kind === "short" ? 64 : 128, 1));
            if (kind === "reject") spool.take.mockRejectedValueOnce(new Error("EACCES /user/data/secret.tmp"));
            const { handler, item, event, dialog, window, triggerDone, showMessageBox } = setup({ spool });
            handler(event, item, window.webContents);
            triggerDone();
            await settle();

            expect(dialog).not.toHaveBeenCalled();
            expect(writeNewExport).not.toHaveBeenCalled();
            expect(showMessageBox).toHaveBeenCalledOnce();
            const [target, options] = showMessageBox.mock.calls[0] as [unknown, { message: string }];
            expect(target).toBe(window);
            expect(options.message).toBe("The export could not be saved.");
            expect(JSON.stringify(options)).not.toMatch(/secret|workspace|user\/data/i);
        }
    });

    it("cancels silently when the picker is canceled including default path refusal", async () => {
        for (const destination of [undefined, ""]) {
            const { handler, item, event, dialog, window, spool, triggerDone, showMessageBox } = setup({ destination });
            handler(event, item, window.webContents);
            triggerDone();
            await settle();

            expect(dialog).toHaveBeenCalledOnce();
            expect(spool.take).toHaveBeenCalledOnce();
            expect(writeNewExport).not.toHaveBeenCalled();
            expect(showMessageBox).not.toHaveBeenCalled();
        }

        const explicit = setup();
        explicit.dialog.mockResolvedValueOnce({ canceled: true, filePath: "/safe/out/workspace.json" } as never);
        explicit.handler(explicit.event, explicit.item, explicit.window.webContents);
        explicit.triggerDone();
        await settle();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(explicit.showMessageBox).not.toHaveBeenCalled();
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
    ])("rejects an %s window before opening the picker or spool", (_label, windowOptions) => {
        const { handler, item, setSavePath, event, dialog, window } = setup({ window: windowOptions });
        handler(event, item, window.webContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
    });

    it("rejects downloads from another webContents", () => {
        const { handler, item, setSavePath, event, dialog, window } = setup();
        handler(event, item, { ...window.webContents } as WebContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).not.toHaveBeenCalled();
        expect(dialog).not.toHaveBeenCalled();
    });

    it.each([
        ["unfocused", { focused: false }],
        ["hidden", { visible: false }],
        ["minimized", { minimized: true }],
        ["stale window", { current: false }],
        ["navigated origin", { url: "https://example.invalid/" }],
        ["navigated top origin", { topURL: "vrooli-desktop://other/" }],
    ] as const)("does not write after post-dialog %s", async (_label, changes) => {
        const { handler, item, event, dialog, window, triggerDone, showMessageBox } = setup({
            dialogHook: ({ state }) => Object.assign(state, changes),
        });
        handler(event, item, window.webContents);
        triggerDone();
        await settle();

        expect(dialog).toHaveBeenCalledOnce();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(showMessageBox).not.toHaveBeenCalled();
    });

    it("rejects changed item identity after the picker without writing", async () => {
        const { handler, item, event, dialog, window, triggerDone, showMessageBox } = setup({
            dialogHook: ({ control }) => { control.filename = "changed.json"; },
        });
        handler(event, item, window.webContents);
        triggerDone();
        await settle();

        expect(dialog).toHaveBeenCalledOnce();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(showMessageBox).toHaveBeenCalledOnce();
        expect(showMessageBox.mock.calls[0]?.[1]).toMatchObject({ message: "The export could not be saved." });
    });

    it("guards against recursive download handling while the synchronous event is still running", () => {
        const base = setup();
        const secondEvent = { preventDefault: vi.fn() };
        const second = makeItem();
        const originalSetSavePath = base.setSavePath;
        base.item.setSavePath = vi.fn((path: string) => {
            originalSetSavePath(path);
            base.handler(secondEvent, second.item, base.window.webContents);
        });

        base.handler(base.event, base.item, base.window.webContents);

        expect(base.event.preventDefault).not.toHaveBeenCalled();
        expect(base.setSavePath).toHaveBeenCalledWith(base.spool.path);
        expect(secondEvent.preventDefault).toHaveBeenCalledOnce();
        expect(second.setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).toHaveBeenCalledOnce();
    });

    it("blocks a second export while the async picker and write are in flight", async () => {
        let resolveDialog: ((value: { canceled: boolean; filePath: string }) => void) | undefined;
        const first = setup();
        first.dialog.mockImplementationOnce(() => new Promise(resolve => {
            resolveDialog = resolve as typeof resolveDialog;
        }));
        first.handler(first.event, first.item, first.window.webContents);
        first.triggerDone();
        await settle();
        expect(first.dialog).toHaveBeenCalledOnce();

        const secondEvent = { preventDefault: vi.fn() };
        const second = makeItem();
        first.handler(secondEvent, second.item, first.window.webContents);
        expect(secondEvent.preventDefault).toHaveBeenCalledOnce();
        expect(second.setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).toHaveBeenCalledOnce();

        let resolveWrite: (() => void) | undefined;
        vi.mocked(writeNewExport).mockImplementationOnce(() => new Promise<void>(resolve => {
            resolveWrite = resolve;
        }));
        resolveDialog?.({ canceled: false, filePath: "/safe/out/workspace.json" });
        await settle();
        expect(writeNewExport).toHaveBeenCalledOnce();

        const duringWriteEvent = { preventDefault: vi.fn() };
        const duringWrite = makeItem();
        first.handler(duringWriteEvent, duringWrite.item, first.window.webContents);
        expect(duringWriteEvent.preventDefault).toHaveBeenCalledOnce();
        expect(duringWrite.setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).toHaveBeenCalledOnce();

        resolveWrite?.();
        await settle();

        const nextEvent = { preventDefault: vi.fn() };
        const next = makeItem();
        first.handler(nextEvent, next.item, first.window.webContents);
        expect(nextEvent.preventDefault).not.toHaveBeenCalled();
        expect(next.setSavePath).toHaveBeenCalledOnce();
        expect(createExportSpool).toHaveBeenCalledTimes(2);
    });

    type DestinationCase = {
        destination?: string; entries?: Parameters<typeof fakeFs>[0]; realpaths?: Parameters<typeof fakeFs>[1];
    };
    it.each<[string, DestinationCase]>([
        ["relative path", { destination: "relative/workspace.json" }],
        ["default path refusal", { destination: "workspace.json" }],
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
    ])("rejects a %s destination after the picker without writing", async (_label, options) => {
        const { handler, item, event, dialog, window, triggerDone, showMessageBox } = setup({
            destination: options.destination ?? "/safe/out/workspace.json",
            entries: options.entries,
            realpaths: options.realpaths,
        });
        handler(event, item, window.webContents);
        triggerDone();
        await settle();

        expect(dialog).toHaveBeenCalledOnce();
        expect(writeNewExport).not.toHaveBeenCalled();
        expect(showMessageBox).toHaveBeenCalledOnce();
        const [target, messageOptions] = showMessageBox.mock.calls[0] as [unknown, { message: string }];
        expect(target).toBe(window);
        expect(messageOptions.message).toBe("The export could not be saved.");
        expect(JSON.stringify(messageOptions)).not.toMatch(/workspace|safe\/out|CON/i);
    });

    it("shows a generic local error and does not leak the original failure when the final write fails", async () => {
        vi.mocked(writeNewExport).mockRejectedValueOnce(
            new Error("EACCES /safe/out/workspace.json workspace.json"),
        );
        const { handler, item, event, window, triggerDone, showMessageBox, dialog } = setup();
        handler(event, item, window.webContents);
        triggerDone();
        await settle();

        expect(dialog).toHaveBeenCalledOnce();
        expect(writeNewExport).toHaveBeenCalledOnce();
        expect(showMessageBox).toHaveBeenCalledOnce();
        const [target, messageOptions] = showMessageBox.mock.calls[0] as [unknown, Record<string, unknown>];
        expect(target).toBe(window);
        expect(messageOptions.message).toBe("The export could not be saved.");
        expect(JSON.stringify(messageOptions)).not.toMatch(/EACCES|workspace|safe\/out/i);
    });

    it("swallows a failed local error dialog and releases the export slot", async () => {
        vi.mocked(writeNewExport).mockRejectedValueOnce(new Error("write failed"));
        const first = setup();
        first.showMessageBox.mockRejectedValueOnce(new Error("dialog failed"));
        first.handler(first.event, first.item, first.window.webContents);
        first.triggerDone();
        await settle();

        const nextEvent = { preventDefault: vi.fn() };
        const next = makeItem();
        first.handler(nextEvent, next.item, first.window.webContents);
        expect(nextEvent.preventDefault).not.toHaveBeenCalled();
        expect(next.setSavePath).toHaveBeenCalledOnce();
    });

    it("rejects non-progressing source items before opening the picker", () => {
        const { handler, event, dialog, window, item, setSavePath } = setup();
        item.getMimeType = () => "text/html";
        handler(event, item, window.webContents);
        expect(event.preventDefault).toHaveBeenCalledOnce();
        expect(dialog).not.toHaveBeenCalled();
        expect(setSavePath).not.toHaveBeenCalled();
        expect(createExportSpool).not.toHaveBeenCalled();
    });

    it("validates destinations directly and rejects unsupported or escaping choices", () => {
        const format = parseExportFilename("workspace.json").format;
        expect(validateExportDestination("/safe/out/renamed.json", format, fakeFs())).toBe("/safe/out/renamed.json");
        expect(() => validateExportDestination(
            "/safe/out/renamed.json",
            format,
            fakeFs({ "/safe/out": { directory: true } }, { "/safe/out": "/elsewhere" }),
        )).toThrow();
    });
});
