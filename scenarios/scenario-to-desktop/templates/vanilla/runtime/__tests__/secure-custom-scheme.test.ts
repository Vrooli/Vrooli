import { describe, expect, it, vi } from "vitest";
import {
    createSecureDesktopSchemeHandler,
    registerSecureDesktopScheme,
    SECURE_DESKTOP_SCHEME,
} from "../secure-custom-scheme";

describe("secure desktop custom scheme", () => {
    it("registers a secure standard fetch-capable scheme only when selected", () => {
        const registerSchemesAsPrivileged = vi.fn();
        registerSecureDesktopScheme({ registerSchemesAsPrivileged }, false);
        expect(registerSchemesAsPrivileged).not.toHaveBeenCalled();

        registerSecureDesktopScheme({ registerSchemesAsPrivileged }, true);
        expect(registerSchemesAsPrivileged).toHaveBeenCalledWith([{
            scheme: SECURE_DESKTOP_SCHEME,
            privileges: { standard: true, secure: true, supportFetchAPI: true },
        }]);
    });

    it("keeps paths starting in two slashes on the selected local runtime", async () => {
        const fetcher = vi.fn(async (_request: Request) => new Response("ok"));
        const handle = createSecureDesktopSchemeHandler("http://127.0.0.1:19000", fetcher);
        await handle(new Request("vrooli-desktop://desktop//outside.invalid/asset?q=1"));
        const forwarded = fetcher.mock.calls[0]?.[0];
        expect(forwarded).toBeDefined();
        if (!forwarded) throw new Error("forwarded request missing");
        expect(forwarded.url).toBe("http://127.0.0.1:19000//outside.invalid/asset?q=1");
    });

    it("forwards renderer paths, methods, and authorization to the bundled origin", async () => {
        const fetcher = vi.fn(async (_request: Request) => new Response("ok"));
        const handler = createSecureDesktopSchemeHandler("http://127.0.0.1:4312/", fetcher);
        const request = new Request("vrooli-desktop://desktop/api/v1/items?q=one", {
            method: "POST",
            headers: { Authorization: "Bearer local-session", "Content-Type": "application/json" },
            body: JSON.stringify({ item: 1 }),
        });

        const response = await handler(request);
        const forwarded = fetcher.mock.calls[0]?.[0];
        expect(forwarded).toBeDefined();
        if (!forwarded) throw new Error("forwarded request missing");
        expect(response.status).toBe(200);
        expect(forwarded.url).toBe("http://127.0.0.1:4312/api/v1/items?q=one");
        expect(forwarded.method).toBe("POST");
        expect(forwarded.headers.get("Authorization")).toBe("Bearer local-session");
        expect(forwarded.headers.get("Origin")).toBe("http://127.0.0.1:4312");
        expect(await forwarded.text()).toBe(JSON.stringify({ item: 1 }));
    });

    it("streams a delayed long-poll JSON response without buffering or timing out", async () => {
        let controller: ReadableStreamDefaultController<Uint8Array> | undefined;
        const fetcher = vi.fn(async (_request: Request) => new Response(new ReadableStream<Uint8Array>({
            start(value) { controller = value; },
        }), { headers: { "Content-Type": "application/json" } }));
        const handler = createSecureDesktopSchemeHandler("http://127.0.0.1:4312", fetcher);
        const response = await handler(new Request(
            "vrooli-desktop://desktop/vrooli.live_change.v1.ChangeFeedService/WatchChanges?after=cursor%2F1",
            { method: "POST", headers: { "Content-Type": "application/connect+json", Host: "desktop" }, body: "{}" },
        ));
        expect(response.status).toBe(200);
        const forwarded = fetcher.mock.calls[0]?.[0];
        expect(forwarded).toBeDefined();
        if (!forwarded || !controller) throw new Error("streaming request missing");
        expect(forwarded.url).toBe(
            "http://127.0.0.1:4312/vrooli.live_change.v1.ChangeFeedService/WatchChanges?after=cursor%2F1",
        );
        expect(forwarded.headers.get("Host")).toBeNull();
        expect(forwarded.headers.get("Origin")).toBe("http://127.0.0.1:4312");
        expect(forwarded.cache).toBe("no-store");
        expect(forwarded.method).toBe("POST");
        controller.enqueue(new TextEncoder().encode('{"cursor":"next"}'));
        controller.close();
        expect(await response.json()).toEqual({ cursor: "next" });
        expect(await forwarded.text()).toBe("{}");
    });

    it("keeps a stream open past eight simulated seconds", async () => {
        vi.useFakeTimers();
        try {
            let controller: ReadableStreamDefaultController<Uint8Array> | undefined;
            const handler = createSecureDesktopSchemeHandler("http://127.0.0.1:4312", async () => new Response(
                new ReadableStream<Uint8Array>({ start(value) { controller = value; } }),
                { headers: { "Content-Type": "application/json" } },
            ));
            const response = await handler(new Request(
                "vrooli-desktop://desktop/vrooli.live_change.v1.ChangeFeedService/WatchChanges",
                { method: "POST", body: "{}" },
            ));
            if (!controller) throw new Error("stream controller missing");
            await vi.advanceTimersByTimeAsync(8_001);
            controller.enqueue(new TextEncoder().encode('{"cursor":"late"}'));
            controller.close();
            expect(await response.json()).toEqual({ cursor: "late" });
        } finally {
            vi.useRealTimers();
        }
    });

    it("propagates renderer and lifecycle cancellation to the upstream request", async () => {
        for (const source of ["renderer", "lifecycle"] as const) {
            const lifetime = new AbortController();
            let forwardedSignal: AbortSignal | undefined;
            let started: (() => void) | undefined;
            const ready = new Promise<void>(resolve => { started = resolve; });
            const fetcher = vi.fn((request: Request) => {
                forwardedSignal = request.signal;
                started?.();
                return new Promise<Response>((_resolve, reject) => {
                    request.signal.addEventListener("abort", () => reject(
                        request.signal.reason ?? new DOMException("Aborted", "AbortError"),
                    ), { once: true });
                });
            });
            const handler = createSecureDesktopSchemeHandler(
                "http://127.0.0.1:4312", fetcher, { signal: lifetime.signal },
            );
            const renderer = new AbortController();
            const pending = handler(new Request(
                "vrooli-desktop://desktop/vrooli.live_change.v1.ChangeFeedService/WatchChanges",
                { method: "POST", body: "{}", signal: renderer.signal },
            ));
            await ready;
            expect(forwardedSignal?.aborted).toBe(false);
            if (source === "renderer") renderer.abort();
            else lifetime.abort();
            await expect(pending).rejects.toMatchObject({ name: "AbortError" });
            expect(forwardedSignal?.aborted).toBe(true);
        }
    });

    it("returns a non-cacheable 502 for transport failures and preserves upstream errors", async () => {
        const failed = createSecureDesktopSchemeHandler("http://127.0.0.1:4312", async () => {
            throw new Error("connection refused");
        });
        const failure = await failed(new Request("vrooli-desktop://desktop/api"));
        expect(failure.status).toBe(502);
        expect(failure.headers.get("Cache-Control")).toBe("no-store");

        const denied = createSecureDesktopSchemeHandler("http://127.0.0.1:4312", async () => new Response(
            "denied", { status: 403 },
        ));
        const response = await denied(new Request("vrooli-desktop://desktop/api"));
        expect(response.status).toBe(403);
        expect(await response.text()).toBe("denied");
    });

    it("rejects arbitrary renderer hosts and non-loopback runtimes", async () => {
        const handler = createSecureDesktopSchemeHandler("http://localhost:4312/", async () => new Response("unexpected"));
        const response = await handler(new Request("vrooli-desktop://attacker/api"));
        expect(response.status).toBe(404);

        expect(() => createSecureDesktopSchemeHandler("https://example.com/", async () => new Response())).toThrow("loopback runtime");
        expect(() => createSecureDesktopSchemeHandler("http://example.com/", async () => new Response())).toThrow("loopback runtime");
    });
});
