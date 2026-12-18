import { request } from "node:http";
import { describe, expect, it } from "vitest";
import { createLoopbackAuthorization } from "./loopback-authorization";

function login(redirect: string) {
    const target = new URL("https://accounts.example.test/auth/login");
    target.searchParams.set("redirect_uri", redirect);
    target.searchParams.set("state", "fixture-state");
    return target.href;
}

function callback(target: string) {
    return new URL(target).searchParams.get("redirect_uri")!;
}

const valid = "?code=fixture-code&state=fixture-state";

describe("desktop loopback authorization", () => {
    it("keeps the listener for the initiating browser until a matching one-use return", async () => {
        let listener = "";
        const authorize = createLoopbackAuthorization(async target => {
            listener = callback(target);
            expect(new URL(listener).hostname).toBe("127.0.0.1");
            expect((await fetch(new URL("/favicon.ico", listener))).status).toBe(404);
            expect((await fetch(listener + valid, { method: "POST" })).status).toBe(404);
            const wrongHost = await new Promise<number | undefined>((resolve, reject) => {
                request(listener + valid, { headers: { Host: "other.example.test" } }, res => {
                    res.resume();
                    resolve(res.statusCode);
                }).on("error", reject).end();
            });
            expect(wrongHost).toBe(404);
            for (const query of ["?code=one", "?state=fixture-state", "?code=one&state=wrong",
                valid + "&state=extra", valid + "&code=extra", valid + "&access_token=invalid"]) {
                expect((await fetch(listener + query)).status).toBe(400);
            }
            await fetch(listener + valid);
        });
        expect(await authorize(login)).toEqual({ code: "fixture-code", state: "fixture-state", redirectURI: listener });
        await expect(fetch(listener + valid)).rejects.toThrow();
    });

    it("closes the listener when the browser cannot open", async () => {
        let listener = "";
        const authorize = createLoopbackAuthorization(async target => {
            listener = callback(target);
            throw new Error("fixture opener failure");
        });
        await expect(authorize(login)).rejects.toThrow("fixture opener failure");
        await expect(fetch(listener)).rejects.toThrow();
    });

    it("allows a retry after cancellation and keeps the first attempt when a second starts", async () => {
        let opened!: (url: string) => void;
        const ready = new Promise<string>(resolve => { opened = resolve; });
        const authorize = createLoopbackAuthorization(async target => { opened(callback(target)); });
        const pending = authorize(login);
        const listener = await ready;
        await expect(authorize(login)).rejects.toThrow("already in progress");
        authorize.cancel();
        await expect(pending).rejects.toThrow("cancelled");
        await expect(fetch(listener)).rejects.toThrow();
        await expect(authorize(() => { throw new Error("retry started"); })).rejects.toThrow("retry started");
    });

    it("expires an abandoned browser and closes its port", async () => {
        let listener = "";
        const authorize = createLoopbackAuthorization(async target => { listener = callback(target); }, 100);
        await expect(authorize(login)).rejects.toThrow("timed out");
        expect(listener).toContain("127.0.0.1:");
        await expect(fetch(listener)).rejects.toThrow();
    });

    it("isolates simultaneous app instances on OS-assigned ports", async () => {
        const open = async (target: string) => { await fetch(callback(target) + valid); };
        const [first, second] = await Promise.all([createLoopbackAuthorization(open)(login), createLoopbackAuthorization(open)(login)]);
        expect(first.redirectURI).not.toBe(second.redirectURI);
    });
});
