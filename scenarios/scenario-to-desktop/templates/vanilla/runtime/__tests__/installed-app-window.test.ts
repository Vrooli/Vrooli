import { createHmac } from "node:crypto";
import { EventEmitter } from "node:events";
import { describe, expect, it, vi } from "vitest";
import { InstalledAppWindows, installedAppHandler } from "../installed-app-window";
import { SECURE_DESKTOP_URL } from "../secure-custom-scheme";

const desktop = vi.hoisted(() => ({
    contents: { on: vi.fn(), setWindowOpenHandler: vi.fn() },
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
        isDestroyed = () => false;
        destroy = () => this.emit("closed");
    },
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
});
