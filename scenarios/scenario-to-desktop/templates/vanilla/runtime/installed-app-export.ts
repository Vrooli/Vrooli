import { lstatSync, realpathSync } from "node:fs";
import { basename, dirname, isAbsolute, resolve } from "node:path";
import {
    app,
    dialog,
    type BrowserWindow,
    type MessageBoxOptions,
    type SaveDialogOptions,
    type WebContents,
} from "electron";
import { isOwnedRendererURL } from "../ipc/renderer-authority";
import { SECURE_DESKTOP_URL } from "./secure-custom-scheme";
import { createExportSpool, MAX_EXPORT_SPOOL_BYTES, writeNewExport, type ExportSpool } from "./installed-export-files";

// Downloads from an installed application are limited to the ordinary,
// non-executable data formats those applications generate as Blob exports.
// The policy is format-only: no application names, URLs or paths.
export const MAX_INSTALLED_EXPORT_BYTES = MAX_EXPORT_SPOOL_BYTES;

export interface InstalledExportFormat {
    readonly extension: string;
    readonly mimeType: string;
    readonly label: string;
}

const FORMATS: ReadonlyMap<string, InstalledExportFormat> = new Map([
    ["json", { extension: "json", mimeType: "application/json", label: "JSON data" }],
    ["csv", { extension: "csv", mimeType: "text/csv", label: "CSV data" }],
    ["pdf", { extension: "pdf", mimeType: "application/pdf", label: "PDF document" }],
    ["ics", { extension: "ics", mimeType: "text/calendar", label: "Calendar data" }],
]);

const FILENAME = /^[A-Za-z0-9](?:[A-Za-z0-9 _()-]{0,158}[A-Za-z0-9)])?\.([A-Za-z0-9]{2,8})$/;
const WINDOWS_DEVICE = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])$/i;
const BLOB_URL = /^blob:vrooli-desktop:\/\/desktop\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export interface ExportDownloadItem {
    getURL(): string;
    getURLChain(): string[];
    getFilename(): string;
    getMimeType(): string;
    getTotalBytes(): number;
    getReceivedBytes(): number;
    getState(): string;
    hasUserGesture(): boolean;
    setSavePath(path: string): void;
    once(event: "done", listener: (...args: unknown[]) => void): unknown;
}

export interface ExportEvent {
    preventDefault(): void;
}

export interface ExportFilesystem {
    lstatSync(path: string): { isDirectory(): boolean; isSymbolicLink(): boolean };
    realpathSync(path: string): string;
}

export interface ExportSaveDialog {
    showSaveDialog(
        window: BrowserWindow,
        options: SaveDialogOptions,
    ): Promise<{ canceled?: boolean; filePath?: string }>;
    showMessageBox?(window: BrowserWindow, options: MessageBoxOptions): Promise<unknown>;
}

export interface InstalledAppExportOwner {
    window: BrowserWindow;
    isCurrent: () => boolean;
    dialog?: ExportSaveDialog;
    fs?: ExportFilesystem;
}

export interface ValidatedExport {
    filename: string;
    format: InstalledExportFormat;
    mimeType: string;
    totalBytes: number;
    url: string;
}

export function normalizeExportMimeType(value: string): string {
    return typeof value === "string" ? (value.split(";", 1)[0] ?? "").trim().toLowerCase() : "";
}

export function parseExportFilename(value: string): { filename: string; format: InstalledExportFormat } {
    if (typeof value !== "string" || value.length === 0 || value.length > 200) {
        throw new Error("Invalid export filename.");
    }
    const match = FILENAME.exec(value);
    if (!match || value.split(".").length !== 2) throw new Error("Invalid export filename.");
    const stem = value.slice(0, value.lastIndexOf("."));
    if (WINDOWS_DEVICE.test(stem.trimEnd())) throw new Error("Invalid export filename.");
    const extension = (match[1] ?? "").toLowerCase();
    const format = FORMATS.get(extension);
    if (!format) throw new Error("Unsupported export format.");
    return { filename: value, format };
}

export function isSameOriginExportBlob(rawURL: string): boolean {
    return typeof rawURL === "string" && BLOB_URL.test(rawURL);
}

export function validateInstalledAppExportItem(item: ExportDownloadItem): ValidatedExport {
    const url = item.getURL();
    const chain = item.getURLChain();
    if (!isSameOriginExportBlob(url) || !Array.isArray(chain) || chain.length !== 1 || chain[0] !== url) {
        throw new Error("Only same-origin Blob exports are allowed.");
    }
    const { filename, format } = parseExportFilename(item.getFilename());
    const mimeType = normalizeExportMimeType(item.getMimeType());
    if (mimeType !== format.mimeType) throw new Error("Export MIME type does not match its extension.");
    const totalBytes = item.getTotalBytes();
    const receivedBytes = item.getReceivedBytes();
    if (!Number.isSafeInteger(totalBytes) || totalBytes <= 0 || totalBytes > MAX_INSTALLED_EXPORT_BYTES) {
        throw new Error("Export size is missing or exceeds the allowed limit.");
    }
    if (!Number.isSafeInteger(receivedBytes) || receivedBytes < 0 || receivedBytes > totalBytes) {
        throw new Error("Export progress is out of bounds.");
    }
    if (item.getState() !== "progressing") throw new Error("Export is not active.");
    if (item.hasUserGesture() !== true) throw new Error("Export was not user initiated.");
    return { filename, format, mimeType, totalBytes, url };
}

function samePath(left: string, right: string): boolean {
    const a = resolve(left);
    const b = resolve(right);
    return process.platform === "win32" ? a.toLowerCase() === b.toLowerCase() : a === b;
}

export function validateExportDestination(
    candidate: string,
    format: InstalledExportFormat,
    fs: ExportFilesystem = { lstatSync, realpathSync },
): string {
    if (typeof candidate !== "string" || candidate.length === 0 || candidate.length > 4096) {
        throw new Error("Invalid export destination.");
    }
    if (/[\u0000-\u001f\u007f]/.test(candidate)) throw new Error("Invalid export destination.");
    if (!isAbsolute(candidate)) throw new Error("Export destination must be absolute.");
    if (/^[\\/]{2}/.test(candidate)) throw new Error("Network and device destinations are not allowed.");
    if (candidate.includes(":")) {
        if (!/^[A-Za-z]:[\\/]/.test(candidate) || candidate.indexOf(":", 2) !== -1) {
            throw new Error("Unsafe export destination.");
        }
    }
    if (candidate.split(/[\\/]+/).some(segment => segment === "." || segment === "..")) {
        throw new Error("Unsafe export destination.");
    }
    const destination = resolve(candidate);
    const parent = dirname(destination);
    if (destination === parent) throw new Error("Unsafe export destination.");
    const selected = parseExportFilename(basename(destination));
    if (selected.format.mimeType !== format.mimeType) {
        throw new Error("Export destination extension does not match its format.");
    }

    let destinationExists = false;
    try {
        fs.lstatSync(destination);
        destinationExists = true;
    } catch (error) {
        if (!(error && typeof error === "object" && (error as { code?: string }).code === "ENOENT")) {
            throw new Error("Export destination could not be verified.");
        }
    }
    if (destinationExists) throw new Error("Export destination already exists.");

    let parentStat: { isDirectory(): boolean; isSymbolicLink(): boolean };
    try {
        parentStat = fs.lstatSync(parent);
    } catch {
        throw new Error("Export directory could not be verified.");
    }
    if (!parentStat.isDirectory() || parentStat.isSymbolicLink()) {
        throw new Error("Unsafe export directory.");
    }
    let realParent: string;
    try {
        realParent = fs.realpathSync(parent);
    } catch {
        throw new Error("Export directory could not be verified.");
    }
    if (!samePath(realParent, parent)) throw new Error("Unsafe export directory.");
    return destination;
}

function assertActiveWindow(owner: InstalledAppExportOwner, sender: WebContents | undefined): void {
    const { window } = owner;
    if (!owner.isCurrent() || !window || window.isDestroyed()) throw new Error("Installed application window is not active.");
    if (!window.isVisible() || !window.isFocused() || window.isMinimized()) {
        throw new Error("Installed application window is not focused and visible.");
    }
    const contents = window.webContents;
    if (!contents || contents.isDestroyed() || sender !== contents) {
        throw new Error("Installed application web contents do not match the active window.");
    }
    if (!isOwnedRendererURL(SECURE_DESKTOP_URL, contents.getURL())) {
        throw new Error("Installed application origin is not current.");
    }
    const top = contents.mainFrame;
    if (!top || !isOwnedRendererURL(SECURE_DESKTOP_URL, top.url)) {
        throw new Error("Installed application top origin is not current.");
    }
}

function isCompletedExport(item: ExportDownloadItem, pinned: ValidatedExport): boolean {
    try {
        if (item.getState() !== "completed") return false;
        if (item.getTotalBytes() !== pinned.totalBytes) return false;
        if (item.getReceivedBytes() !== pinned.totalBytes) return false;
        if (item.getURL() !== pinned.url) return false;
        if (normalizeExportMimeType(item.getMimeType()) !== pinned.mimeType) return false;
        if (item.getFilename() !== pinned.filename) return false;
        const chain = item.getURLChain();
        if (!Array.isArray(chain) || chain.length !== 1 || chain[0] !== pinned.url) return false;
        return true;
    } catch {
        return false;
    }
}

// GTK may resolve the native dialog one event before the parent receives
// focus. Wait only for that window, never steal focus. A timeout or close
// leaves the ordinary active-window check in charge of refusing the write.
async function awaitPickerReturn(window: BrowserWindow): Promise<void> {
    if (window.isDestroyed() || window.isFocused()) return;
    await new Promise<void>(resolve => {
        const finish = () => {
            clearTimeout(timeout);
            window.removeListener("focus", finish);
            window.removeListener("closed", finish);
            resolve();
        };
        const timeout = setTimeout(finish, 750);
        window.once("focus", finish);
        window.once("closed", finish);
    });
}

const defaultDialog: ExportSaveDialog = {
    showSaveDialog: async (window, options) => {
        const result = await dialog.showSaveDialog(window, options);
        if (!result.canceled && result.filePath) await awaitPickerReturn(window);
        return { canceled: result.canceled, filePath: result.filePath };
    },
    showMessageBox: (window, options) => dialog.showMessageBox(window, options),
};

const GENERIC_EXPORT_ERROR: MessageBoxOptions = {
    type: "error",
    title: "Export failed",
    message: "The export could not be saved.",
    buttons: ["OK"],
    noLink: true,
};

export function createInstalledAppExportHandler(
    owner: InstalledAppExportOwner,
): (event: ExportEvent, item: ExportDownloadItem, sender?: WebContents) => void {
    const fs = owner.fs ?? { lstatSync, realpathSync };
    const saveDialog = owner.dialog ?? defaultDialog;
    let busy = false;

    async function completeExport(
        spool: ExportSpool,
        pinned: ValidatedExport,
        item: ExportDownloadItem,
        sender: WebContents | undefined,
    ): Promise<void> {
        const active = () => {
            try { assertActiveWindow(owner, sender); return true; } catch { return false; }
        };
        if (!isCompletedExport(item, pinned) || !active()) {
            await spool.discard();
            return;
        }

        try {
            // take verifies the completed file and removes it before the chooser.
            const bytes = await spool.take(pinned.totalBytes);
            if (!active()) return;
            if (!Buffer.isBuffer(bytes) || bytes.length !== pinned.totalBytes || !isCompletedExport(item, pinned)) {
                throw new Error("Incomplete export.");
            }
            const choice = await saveDialog.showSaveDialog(owner.window, {
                title: "Save export",
                defaultPath: pinned.filename,
                filters: [{ name: pinned.format.label, extensions: [pinned.format.extension] }],
            });
            if (choice?.canceled !== false || !choice.filePath || !active()) return;
            const destination = validateExportDestination(choice.filePath, pinned.format, fs);
            if (!isCompletedExport(item, pinned)) throw new Error("Changed export.");
            assertActiveWindow(owner, sender);
            await writeNewExport(destination, bytes);
        } catch {
            if (active()) {
                await (saveDialog.showMessageBox ?? defaultDialog.showMessageBox!)(owner.window, { ...GENERIC_EXPORT_ERROR });
            }
        }
    }

    return (event, item, sender) => {
        if (busy) {
            event.preventDefault();
            return;
        }
        busy = true;
        let pending: ExportSpool | undefined;
        try {
            assertActiveWindow(owner, sender);
            const pinned = validateInstalledAppExportItem(item);
            const spool = createExportSpool(app.getPath("userData"));
            pending = spool;
            // A synchronous picker here pumps a nested event loop. Chromium
            // can open its own dialog before setSavePath runs. Give it only
            // our private destination, then choose a file after completion.
            item.setSavePath(spool.path);
            item.once("done", () => {
                void completeExport(spool, pinned, item, sender)
                    .catch(() => console.warn("[Desktop App] Could not finish export."))
                    .finally(() => { busy = false; });
            });
        } catch {
            event.preventDefault();
            if (pending) void pending.discard().catch(() => console.warn("[Desktop App] Could not clear export."));
            busy = false;
        }
    };
}
