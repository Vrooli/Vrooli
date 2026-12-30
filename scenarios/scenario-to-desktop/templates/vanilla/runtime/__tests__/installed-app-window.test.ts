import { createHmac } from "node:crypto";
import { EventEmitter } from "node:events";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { InstalledAppWindows, installedAppHandler } from "../installed-app-window";
import { SECURE_DESKTOP_SCHEME, SECURE_DESKTOP_URL } from "../secure-custom-scheme";

const desktop = vi.hoisted(() => ({
    contents: { on: vi.fn(), setWindowOpenHandler: vi.fn(), getURL: () => "vrooli-desktop://desktop/",
        isDestroyed: () => false, mainFrame: { url: "vrooli-desktop://desktop/" } },
    showSaveDialog: vi.fn(), getPath: vi.fn(),
    partition: {
        setPermissionRequestHandler: vi.fn(), setPermissionCheckHandler: vi.fn(), on: vi.fn(),
        protocol: { handle: vi.fn(), unhandle: vi.fn() }, webRequest: { onBeforeRequest: vi.fn() },
    },
    focus: vi.fn(), show: vi.fn(), loadURL: vi.fn(), configure: vi.fn(),
    instances: [] as EventEmitter[],
}));
vi.mock("electron", async () => {
    const { EventEmitter } = await import("node:events");
    return {
    BrowserWindow: class extends EventEmitter {
        constructor(options: object) {
            super();
            desktop.configure(options);
            desktop.instances.push(this);
        }
        setMenu() {}
        webContents = desktop.contents;
        loadURL = desktop.loadURL.mockResolvedValue(undefined);
        show = desktop.show;
        focus = desktop.focus;
        isMinimized = () => false;
        isVisible = () => true;
        isFocused = () => true;
        isDestroyed = () => false;
        destroy = () => this.emit("closed");
    },
    app: { getPath: desktop.getPath },
    dialog: { showSaveDialog: desktop.showSaveDialog },
    session: { fromPartition: () => desktop.partition },
    };
});

const key = Buffer.alloc(32, 7);
const active = { port: 18765, running: true, instance: "ABCDE234567ABCDE234567ABCD" };
const app = "example-app";

describe("installed desktop applications", () => {
    it("refuses a missing, stopped or malformed runtime selection", () => {
        for (const state of [{ ...active, port: 65536 }, { ...active, port: 0 },
            { ...active, running: false }, { ...active, instance: "" }]) {
            expect(() => installedAppHandler(key, app, state)).toThrow(/not ready/);
        }
    });

    it("keeps POST bodies intact and sends a fresh app-bound proof without renderer credentials", async () => {
        const requests: Request[] = [];
        const send = vi.fn(async (req: RequestInfo | URL, init?: RequestInit) => {
            requests.push(new Request(req, init));
            return new Response("saved");
        });
        const handle = installedAppHandler(key, app, active, send);
        const endpoint = "/example.v1.Task/Save?draft=1";
        for (let i = 0; i < 2; ++i) {
            const request = new Request(SECURE_DESKTOP_URL + endpoint.slice(1), {
                method: "POST", body: "example data",
                headers: { Authorization: "untrusted", Cookie: "untrusted", "X-Vrooli-Desktop-Renderer": "forged",
                    "X-Vrooli-Desktop-App-Token": "untrusted" },
            });
            const res = await handle(request);
            expect(res.status).toBe(200);
        }
        const [first, second] = requests;
        expect(first).toBeDefined();
        expect(second).toBeDefined();
        if (!first || !second) throw new Error("forwarded requests missing");
        expect(await first.text()).toBe("example data");
        expect(first.url).toBe("http://127.0.0.1:18765" + endpoint);
        expect(first.redirect).toBe("manual");
        expect(first.headers.get("Origin")).toBe("http://127.0.0.1:18765");
        expect(first.headers.get("Sec-Fetch-Site")).toBe("same-origin");
        for (const name of ["Cookie", "Authorization", "X-Vrooli-Desktop-App-Token"]) {
            expect(first.headers.get(name)).toBeNull();
        }
        const marker = "X-Vrooli-Desktop-Renderer";
        const proof = first.headers.get(marker);
        expect(proof).not.toBeNull();
        if (proof === null) throw new Error("renderer proof header missing");
        const [stamp, nonce, signature] = proof.split(".");
        expect(stamp).toBeDefined();
        expect(nonce).toBeDefined();
        expect(signature).toBeDefined();
        if (!stamp || !nonce || !signature) throw new Error("renderer proof header malformed");
        expect(second.headers.get(marker)).not.toBe(first.headers.get(marker));
        const scoped = createHmac("sha256", key).update(["installed-app", app, active.instance].join("\n")).digest();
        expect(signature).toBe(createHmac("sha256", scoped).update(
            [stamp, nonce, "POST", "127.0.0.1:18765", endpoint].join("\n")).digest("hex"));
    });

    it("opens one isolated window, denies other origins, and stops only its own process instance", async () => {
        const apps = new InstalledAppWindows();
        const request = vi.fn().mockResolvedValue(active);
        await apps.open({ request }, app);
        await apps.open({ request }, app);
        expect(request).toHaveBeenNthCalledWith(1, "/apps/window", { method: "POST", body: { app } });
        expect(desktop.configure).toHaveBeenCalledOnce();
        const configureCall = desktop.configure.mock.calls[0];
        expect(configureCall).toBeDefined();
        if (!configureCall) throw new Error("window configuration missing");
        const [options] = configureCall;
        expect(options.webPreferences).toMatchObject({
            sandbox: true, nodeIntegration: false, contextIsolation: true, webviewTag: false, devTools: false,
        });
        expect(options.webPreferences.preload).toBeUndefined();
        expect(desktop.loadURL).toHaveBeenCalledWith(SECURE_DESKTOP_URL);
        expect(desktop.focus).toHaveBeenCalledOnce();
        const requestCall = desktop.partition.webRequest.onBeforeRequest.mock.calls[0];
        expect(requestCall).toBeDefined();
        if (!requestCall) throw new Error("request guard missing");
        const [check] = requestCall;
        for (const url of ["https://outside.invalid/", "file:///private", "http://127.0.0.1:18765/", "vrooli-desktop://other/"]) {
            const cb = vi.fn();
            check({ url }, cb);
            expect(cb).toHaveBeenCalledWith({ cancel: true });
        }
        const [instance] = desktop.instances;
        expect(instance).toBeDefined();
        if (!instance) throw new Error("application window missing");
        instance.emit("closed");
        expect(request).toHaveBeenLastCalledWith("/apps/stop", {
            method: "POST", body: { app, instance: active.instance },
        });
    });

    it("proxies the live-change watch POST with same authority, private identity, and no cache", async () => {
        const requests: Request[] = [];
        let controller: ReadableStreamDefaultController<Uint8Array> | undefined;
        const send = vi.fn(async (req: RequestInfo | URL, init?: RequestInit) => {
            requests.push(new Request(req, init));
            return new Response(new ReadableStream<Uint8Array>({
                start(value) { controller = value; },
            }), {
                headers: {
                    "Content-Type": "application/json",
                    "Set-Cookie": "private=1",
                    "X-Vrooli-Desktop-App-Token": "secret",
                    "X-Vrooli-Desktop-Renderer": "leaked-proof",
                },
            });
        });
        const handle = installedAppHandler(key, app, active, send);
        const endpoint = "/vrooli.live_change.v1.ChangeFeedService/WatchChanges?after=cursor%2F1";
        const response = await handle(new Request(SECURE_DESKTOP_URL + endpoint.slice(1), {
            method: "POST",
            body: '{"after":"cursor/1"}',
            headers: {
                "Content-Type": "application/connect+json",
                Origin: "https://unrelated.invalid",
                Host: "unrelated.invalid",
                Cookie: "untrusted",
                Authorization: "Bearer untrusted",
                "X-Vrooli-Desktop-Renderer": "forged",
                "X-Vrooli-Desktop-App-Token": "untrusted",
            },
        }));
        expect(response.status).toBe(200);
        expect(response.headers.get("Cache-Control")).toBe("no-store");
        for (const name of ["Set-Cookie", "X-Vrooli-Desktop-App-Token", "X-Vrooli-Desktop-Renderer"]) {
            expect(response.headers.get(name)).toBeNull();
        }
        const forwarded = requests[0];
        if (!forwarded) throw new Error("forwarded request missing");
        expect(forwarded.url).toBe("http://127.0.0.1:18765" + endpoint);
        expect(forwarded.method).toBe("POST");
        expect(forwarded.cache).toBe("no-store");
        expect(forwarded.headers.get("Origin")).toBe("http://127.0.0.1:18765");
        expect(forwarded.headers.get("Host")).toBeNull();
        expect(forwarded.headers.get("Sec-Fetch-Site")).toBe("same-origin");
        for (const name of ["Cookie", "Authorization", "X-Vrooli-Desktop-App-Token"]) {
            expect(forwarded.headers.get(name)).toBeNull();
        }
        const proof = forwarded.headers.get("X-Vrooli-Desktop-Renderer");
        expect(proof).not.toBeNull();
        if (proof === null) throw new Error("renderer proof header missing");
        const [stamp, nonce, signature] = proof.split(".");
        if (!stamp || !nonce || !signature) throw new Error("renderer proof header malformed");
        expect(signature).toBe(createHmac("sha256", createHmac("sha256", key)
            .update(["installed-app", app, active.instance].join("\n")).digest())
            .update([stamp, nonce, "POST", "127.0.0.1:18765", endpoint].join("\n")).digest("hex"));
        expect(await forwarded.text()).toBe('{"after":"cursor/1"}');
        if (!controller) throw new Error("response stream missing");
        controller.enqueue(new TextEncoder().encode('{"cursor":"next"}'));
        controller.close();
        expect(await response.json()).toEqual({ cursor: "next" });
    });

    it("propagates cancellation and reports app errors without caching", async () => {
        let started: (() => void) | undefined;
        const ready = new Promise<void>(resolve => { started = resolve; });
        let forwardedSignal: AbortSignal | undefined;
        const pendingSend = vi.fn((req: RequestInfo | URL, init?: RequestInit) => {
            const request = new Request(req, init);
            forwardedSignal = request.signal;
            started?.();
            return new Promise<Response>((_resolve, reject) => {
                request.signal.addEventListener("abort", () => reject(
                    request.signal.reason ?? new DOMException("Aborted", "AbortError"),
                ), { once: true });
            });
        });
        const handle = installedAppHandler(key, app, active, pendingSend);
        const renderer = new AbortController();
        const pending = handle(new Request(SECURE_DESKTOP_URL + "api/slow", {
            method: "POST", body: "{}", signal: renderer.signal,
        }));
        await ready;
        renderer.abort();
        await expect(pending).rejects.toMatchObject({ name: "AbortError" });
        expect(forwardedSignal?.aborted).toBe(true);

        const denied = installedAppHandler(key, app, active, vi.fn(async () => new Response("denied", { status: 403 })));
        const deniedResponse = await denied(new Request(SECURE_DESKTOP_URL + "api"));
        expect(deniedResponse.status).toBe(403);
        expect(await deniedResponse.text()).toBe("denied");
        expect(deniedResponse.headers.get("Cache-Control")).toBe("no-store");

        const failed = installedAppHandler(key, app, active, vi.fn(async () => {
            throw new Error("ECONNREFUSED");
        }));
        const failure = await failed(new Request(SECURE_DESKTOP_URL + "api"));
        expect(failure.status).toBe(502);
        expect(failure.headers.get("Cache-Control")).toBe("no-store");
    });

    it("aborts active long polls and removes the protocol guard when its window closes", async () => {
        let started: (() => void) | undefined;
        const ready = new Promise<void>(resolve => { started = resolve; });
        let forwardedSignal: AbortSignal | undefined;
        const fetchSpy = vi.spyOn(globalThis, "fetch").mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
            const request = new Request(input, init);
            forwardedSignal = request.signal;
            started?.();
            return new Promise<Response>((_resolve, reject) => {
                request.signal.addEventListener("abort", () => reject(
                    request.signal.reason ?? new DOMException("Aborted", "AbortError"),
                ), { once: true });
            });
        });
        try {
            const apps = new InstalledAppWindows();
            const request = vi.fn().mockResolvedValue(active);
            await apps.open({ request }, app);
            const handleCall = desktop.partition.protocol.handle.mock.calls.at(-1);
            if (!handleCall) throw new Error("protocol handler missing");
            const handle = handleCall[1] as (request: Request) => Promise<Response>;
            const pending = handle(new Request(
                SECURE_DESKTOP_URL + "vrooli.live_change.v1.ChangeFeedService/WatchChanges",
                { method: "POST", body: "{}" },
            ));
            await ready;
            const instance = desktop.instances.at(-1);
            if (!instance) throw new Error("application window missing");
            instance.emit("closed");
            await expect(pending).rejects.toMatchObject({ name: "AbortError" });
            expect(forwardedSignal?.aborted).toBe(true);
            expect(desktop.partition.protocol.unhandle).toHaveBeenCalledWith(SECURE_DESKTOP_SCHEME);
            expect(desktop.partition.webRequest.onBeforeRequest).toHaveBeenLastCalledWith(null);
        } finally {
            fetchSpy.mockRestore();
        }
    });

    it.each(["focused", "refocused", "closed"])("saves only when the original window has focus after Save As (%s)", async state => {
        const apps = new InstalledAppWindows();
        const request = vi.fn().mockResolvedValue(active);
        await apps.open({ request }, app);
        const instance = desktop.instances.at(-1);
        if (!instance) throw new Error("application window missing");
        const downloadCalls = desktop.partition.on.mock.calls.filter(call => call[0] === "will-download");
        const downloadCall = downloadCalls.at(-1);
        if (!downloadCall) throw new Error("download handler missing");
        const listener = downloadCall[1] as (event: { preventDefault(): void }, item: unknown, contents: unknown) => void;
        const dir = mkdtempSync(join(tmpdir(), "installed-export-"));
        try {
            const destination = join(dir, "workspace.json");
            desktop.getPath.mockReturnValue(dir);
            let staging = "";
            const setSavePath = vi.fn((path: string) => { staging = path; });
            const bytes = Buffer.alloc(128, "a");
            const download = new EventEmitter();
            let finished = false;
            desktop.showSaveDialog.mockImplementationOnce(async () => {
                // A picker inside will-download races Chromium's own chooser.
                expect(existsSync(staging)).toBe(false);
                expect(existsSync(destination)).toBe(false);
                if (state !== "focused") {
                    let focused = false;
                    Object.assign(instance, { isFocused: () => focused });
                    setImmediate(() => {
                        expect(existsSync(destination)).toBe(false);
                        focused = state === "refocused";
                        instance.emit(focused ? "focus" : "closed");
                    });
                }
                return { canceled: false, filePath: destination };
            });
            const event = { preventDefault: vi.fn() };
            const item = {
                getURL: () => "blob:vrooli-desktop://desktop/123e4567-e89b-12d3-a456-426614174000",
                getURLChain: () => ["blob:vrooli-desktop://desktop/123e4567-e89b-12d3-a456-426614174000"],
                getFilename: () => "workspace.json", getMimeType: () => "application/json",
                getTotalBytes: () => 128, getReceivedBytes: () => finished ? 128 : 0,
                getState: () => finished ? "completed" : "progressing",
                hasUserGesture: () => true, setSavePath, once: download.once.bind(download),
            };
            listener(event, item, (instance as unknown as { webContents: unknown }).webContents);
            expect(event.preventDefault).not.toHaveBeenCalled();
            expect(setSavePath).toHaveBeenCalledOnce();
            expect(staging).not.toBe(destination);
            expect(desktop.showSaveDialog).not.toHaveBeenCalled();
            writeFileSync(staging, bytes, { flag: "wx", mode: 0o600 });
            finished = true;
            download.emit("done", {}, "completed");
            if (state === "closed") {
                await vi.waitFor(() => expect(request).toHaveBeenCalledWith("/apps/stop", expect.anything()));
                expect(existsSync(destination)).toBe(false);
            } else {
                await vi.waitFor(() => expect(readFileSync(destination)).toEqual(bytes));
            }
            expect(instance.listenerCount("focus")).toBe(0);
            expect(desktop.showSaveDialog).toHaveBeenCalledOnce();
            expect(desktop.showSaveDialog).toHaveBeenCalledWith(instance, expect.objectContaining({
                defaultPath: "workspace.json",
            }));
            expect(readdirSync(dir)).toEqual(state === "closed" ? [] : ["workspace.json"]);
        } finally {
            desktop.showSaveDialog.mockClear();
            rmSync(dir, { recursive: true, force: true });
        }
    });
});
