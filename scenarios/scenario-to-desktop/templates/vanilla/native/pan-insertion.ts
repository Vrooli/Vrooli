import { dialog, ipcMain, type BrowserWindow, type IpcMainInvokeEvent } from "electron";
import { fstatSync } from "node:fs";
import { Socket } from "node:net";
import { setTimeout as delay } from "node:timers/promises";

const availabilityChannel = "native:pan-insertion:available";
const insertionChannel = "native:pan-insertion:request";
const limitsChannel = "native:pan-insertion:limits";
const undoChannel = "native:pan-insertion:undo";
const switchTime = 2500;
const legacyLimit = 1024;
const maxTranscriptBytes = 16 * 1024;

type Result = "inserted" | "undone" | "cancelled" | "refused" | "unconfirmed";

interface Destination {
    id: string;
    application: string;
    field: string;
    expiresAt: number;
}

interface InsertionOwner {
    available(): boolean;
    limit(): Promise<number>;
    select(): Promise<Destination>;
    edit(destination: Destination, text: string | null): Promise<Result>;
    release(): Promise<void>;
}

const record = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null;
const label = (value: unknown): value is string => typeof value === "string" &&
    Array.from(value).length <= 120 && !/[\p{Cc}\p{Cf}]/u.test(value);
const unavailable = () => new Error("Focused insertion owner unavailable");

/** A managed launcher may pass an already-connected private owner socket on
 * descriptor 3. The renderer cannot choose a file, host, token or operation. */
export function inheritedPanInsertionOwner(args: readonly string[]): InsertionOwner | undefined {
    if (process.platform !== "linux" || !args.includes("--vrooli-pan-insertion-fd=3")) return;
    let socket: Socket;
    try {
        if (!fstatSync(3).isSocket()) return;
        socket = new Socket({ fd: 3, readable: true, writable: true });
    } catch { return; }
    if (socket.localAddress || socket.remoteAddress) { socket.destroy(); return; }
    socket.unref();
    let sequence = 0;
    let pending: { id: number; finish: (error?: Error, value?: unknown) => void } | undefined;
    let buffer = Buffer.alloc(0);
    const close = () => { pending?.finish(unavailable()); socket.destroy(); };
    socket.on("close", close);
    socket.on("error", close);
    socket.on("data", chunk => {
        if (!pending || buffer.length + chunk.length > 16 * 1024) { close(); return; }
        buffer = Buffer.concat([buffer, chunk]);
        const end = buffer.indexOf(10);
        if (end < 0) return;
        if (end !== buffer.length - 1) { close(); return; }
        let reply: unknown;
        try { reply = JSON.parse(buffer.subarray(0, end).toString("utf8")); }
        catch { close(); return; }
        buffer = Buffer.alloc(0);
        if (!record(reply) || reply.id !== pending.id || typeof reply.ok !== "boolean") { close(); return; }
        pending.finish(reply.ok ? undefined : unavailable(), reply.value);
    });
    const call = (op: string, payload?: object) => new Promise<unknown>((resolve, reject) => {
        if (socket.destroyed || pending) { reject(unavailable()); return; }
        const id = ++sequence;
        const timer = setTimeout(close, 4000);
        pending = { id, finish: (error, value) => {
            clearTimeout(timer);
            pending = undefined;
            if (error) reject(error); else resolve(value);
        } };
        socket.write(JSON.stringify({ id, op, ...payload }) + "\n", error => { if (error) close(); });
    });
    return {
        available: () => !socket.destroyed,
        limit: async () => {
            const bytes = await call("capabilities").catch(() => legacyLimit);
            return bytes === maxTranscriptBytes ? bytes : legacyLimit;
        },
        select: async () => {
            const value = await call("select");
            const now = Date.now();
            if (!record(value) || typeof value.id !== "string" || !/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(value.id) ||
                !label(value.application) || !value.application || !label(value.field) || typeof value.expiresAt !== "number" ||
                !Number.isSafeInteger(value.expiresAt) || value.expiresAt <= now || value.expiresAt > now + 15000) throw unavailable();
            return { id: value.id, application: value.application, field: value.field, expiresAt: value.expiresAt };
        },
        edit: async (target, text) => {
            const value = text === null ? await call("undo", { selectionId: target.id })
                : await call("insert", { selectionId: target.id, text });
            if (value === "refused" || value === "unconfirmed") return value;
            const expected = text === null ? "undone" : "inserted";
            return value === expected ? expected : "unconfirmed";
        },
        release: async () => { await call("release"); },
    };
}

// Long text gets a bounded native review before selecting a destination.
// Only the review is paginated. The authorized mutation is always atomic.
function reviewPages(text: string) {
    const pages: string[] = [];
    let page = "", bytes = 0, lines = 1;
    for (const character of text) {
        const size = Buffer.byteLength(character);
        if (bytes + size > legacyLimit || lines > 12) {
            pages.push(page);
            page = "";
            bytes = 0;
            lines = 1;
        }
        page += character;
        bytes += size;
        if (character === "\n") lines++;
    }
    pages.push(page);
    return pages;
}

/** Only the packaged application's trusted main frame may request the native
 * interaction. The owner receives transcript bytes only after native approval. */
export function installPanInsertion(window: BrowserWindow, authorized: (event: IpcMainInvokeEvent) => boolean, owner: InsertionOwner | undefined): void {
    let pending = false;
    let undoUntil = 0;
    let limit: Promise<number> | undefined;
    const maximum = () => limit ??= owner?.limit() ?? Promise.resolve(legacyLimit);
    ipcMain.handle(availabilityChannel, event => authorized(event) && owner?.available() === true);
    ipcMain.handle(limitsChannel, event => authorized(event) && owner?.available() ? maximum() : 0);
    ipcMain.handle(insertionChannel, (event, value: unknown) => typeof value === "string" ? edit(event, value) : "refused");
    ipcMain.handle(undoChannel, event => edit(event, null));
    async function edit(event: IpcMainInvokeEvent, value: string | null): Promise<Result> {
        const undo = value === null;
        if (!authorized(event) || !owner?.available() || pending) return "refused";
        if (undo ? Date.now() >= undoUntil : !value.trim() || Buffer.byteLength(value) > maxTranscriptBytes ||
            Buffer.from(value).toString("utf8") !== value || /[\p{Cc}\p{Cf}]/u.test(value.replace(/[\n\t]/g, ""))) return "refused";
        pending = true;
        let selected = false;
        let attempted = false;
        const current = () => !window.isDestroyed() && authorized(event);
        const cancelFirst = { type: "question" as const, defaultId: 0, cancelId: 0, noLink: true };
        try {
            if (!undo && Buffer.byteLength(value) > await maximum() || !current()) return "refused";
            const pages = undo ? [] : reviewPages(value);
            if (pages.length > 1) {
                for (const [index, detail] of pages.entries()) {
                    const review = await dialog.showMessageBox(window, {
                        ...cancelFirst, title: "Review transcript",
                        message: `Review part ${index + 1} of ${pages.length}`, detail, buttons: ["Cancel", "Continue"],
                    });
                    if (review.response !== 1 || !current()) return "cancelled";
                }
            }
            const start = await dialog.showMessageBox(window, {
                ...cancelFirst, title: "Choose a text field",
                message: undo ? "Return to the field where Pan inserted the transcript" : "Choose where Pan should insert this transcript",
                detail: "After you choose Continue, you have a moment to focus a text field in another application.",
                buttons: ["Cancel", "Continue"],
            });
            if (start.response !== 1 || !current()) return "cancelled";
            window.minimize();
            await delay(switchTime);
            if (!current()) return "cancelled";
            selected = true;
            const target = await owner.select();
            if (!current()) return "cancelled";
            const destination = `${target.field || "the selected field"} in ${target.application}`;
            const confirmation = await dialog.showMessageBox({
                ...cancelFirst, title: undo ? "Undo transcript insertion" : "Confirm transcript insertion",
                message: undo ? `Remove Pan’s last insertion from ${destination}?` : `Insert into ${destination}?`,
                detail: undo ? "Return to the original field after approval. Changes to its contents will prevent undo."
                    : pages.length > 1 ? `Insert the ${pages.length} parts you reviewed as one edit. Return to the same field after approval.`
                    : `Review the exact transcript below. After approving, return to the same field.\n\n${value}`,
                buttons: ["Cancel", undo ? "Undo insertion" : "Insert transcript"],
                signal: AbortSignal.timeout(Math.max(1, target.expiresAt - Date.now() - switchTime)),
            });
            if (confirmation.response !== 1 || !current()) return "cancelled";
            await delay(switchTime);
            if (!current() || Date.now() >= target.expiresAt) return "refused";
            attempted = true;
            undoUntil = 0;
            const result = await owner.edit(target, value);
            if (result === "inserted") undoUntil = Date.now() + 5 * 60_000;
            return result;
        } catch {
            return attempted ? "unconfirmed" : "refused";
        } finally {
            if (selected) {
                try { await owner.release(); } catch { /* Owner bounds lease lifetime. */ }
            }
            pending = false;
        }
    }
    window.once("closed", () => {
        for (const channel of [availabilityChannel, limitsChannel, insertionChannel, undoChannel]) ipcMain.removeHandler(channel);
    });
}
