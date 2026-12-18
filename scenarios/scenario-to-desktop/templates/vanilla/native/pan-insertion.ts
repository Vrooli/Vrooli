import { dialog, ipcMain, type BrowserWindow, type IpcMainInvokeEvent } from "electron";
import { fstatSync } from "node:fs";
import { Socket } from "node:net";
import { setTimeout as delay } from "node:timers/promises";

const availabilityChannel = "native:pan-insertion:available";
const insertionChannel = "native:pan-insertion:request";
const switchTime = 2500;
const maxTranscriptBytes = 1024;

type Result = "inserted" | "cancelled" | "refused" | "unconfirmed";

interface Destination {
    id: string;
    application: string;
    field: string;
    expiresAt: number;
}

interface InsertionOwner {
    available(): boolean;
    select(): Promise<Destination>;
    insert(destination: Destination, text: string): Promise<Result>;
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
        select: async () => {
            const value = await call("select");
            const now = Date.now();
            if (!record(value) || typeof value.id !== "string" || !/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(value.id) ||
                !label(value.application) || !value.application || !label(value.field) || typeof value.expiresAt !== "number" ||
                !Number.isSafeInteger(value.expiresAt) || value.expiresAt <= now || value.expiresAt > now + 15000) throw unavailable();
            return { id: value.id, application: value.application, field: value.field, expiresAt: value.expiresAt };
        },
        insert: async (target, text) => {
            const value = await call("insert", { selectionId: target.id, text });
            if (value !== "inserted" && value !== "refused" && value !== "unconfirmed") return "unconfirmed";
            return value;
        },
        release: async () => { await call("release"); },
    };
}

/** Only the packaged application's trusted main frame may request the native
 * interaction. The owner receives transcript bytes only after native approval. */
export function installPanInsertion(window: BrowserWindow, authorized: (event: IpcMainInvokeEvent) => boolean, owner: InsertionOwner | undefined): void {
    let pending = false;
    ipcMain.handle(availabilityChannel, event => authorized(event) && owner?.available() === true);
    ipcMain.handle(insertionChannel, async (event, value: unknown): Promise<Result> => {
        if (!authorized(event) || !owner?.available() || pending || typeof value !== "string" || !value.trim() ||
            Buffer.byteLength(value) > maxTranscriptBytes || Buffer.from(value).toString("utf8") !== value ||
            /[\0\p{Cf}]/u.test(value)) return "refused";

        pending = true;
        let selected = false;
        let attempted = false;
        const current = () => !window.isDestroyed() && authorized(event);
        try {
            const start = await dialog.showMessageBox(window, {
                type: "question", title: "Choose a text field", message: "Choose where Pan should insert this transcript",
                detail: "After you choose Continue, you have a moment to focus a text field in another application.",
                buttons: ["Cancel", "Continue"], defaultId: 0, cancelId: 0, noLink: true,
            });
            if (start.response !== 1 || !current()) return "cancelled";
            window.minimize();
            await delay(switchTime);
            if (!current()) return "cancelled";
            selected = true; // Release even if the owner lost the selection reply.
            const target = await owner.select();
            if (!current()) return "cancelled";
            const confirmation = await dialog.showMessageBox({
                type: "question", title: "Confirm transcript insertion",
                message: target.field ? `Insert into ${target.field} in ${target.application}?` : `Insert into the selected field in ${target.application}?`,
                detail: `Review the exact transcript below. After approving, return to the same field.\n\n${value}`,
                buttons: ["Cancel", "Insert transcript"], defaultId: 0, cancelId: 0, noLink: true,
                signal: AbortSignal.timeout(Math.max(1, target.expiresAt - Date.now() - switchTime)),
            });
            if (confirmation.response !== 1 || !current()) return "cancelled";
            await delay(switchTime);
            if (!current() || Date.now() >= target.expiresAt) return "refused";
            attempted = true;
            return await owner.insert(target, value);
        } catch {
            return attempted ? "unconfirmed" : "refused";
        } finally {
            if (selected) {
                try { await owner.release(); } catch { /* Owner bounds lease lifetime. */ }
            }
            pending = false;
        }
    });
    window.once("closed", () => {
        ipcMain.removeHandler(availabilityChannel);
        ipcMain.removeHandler(insertionChannel);
    });
}
