import { createServer } from "node:http";
import type { LoopbackAuthorizationCallback } from "./session-types";

export function createLoopbackAuthorization(
    openExternal: (url: string) => Promise<void>,
    timeoutMs = 5 * 60_000,
) {
    let cancelPending: (() => void) | undefined;
    const authorize: LoopbackAuthorizationCallback = (buildAuthorizationURL) => new Promise((resolve, reject) => {
        if (cancelPending) {
            reject(new Error("A sign-in is already in progress"));
            return;
        }
        const controller = new AbortController();
        let redirect: URL;
        let state: string;
        const server = createServer((request, response) => {
            response.setHeader("Cache-Control", "no-store");
            response.setHeader("Referrer-Policy", "no-referrer");
            response.setHeader("Connection", "close");
            response.setHeader("Content-Type", "text/plain; charset=utf-8");
            const target = request.url ?? "";
            const [path = ""] = target.split("?", 1);
            const query = target.slice(path.length + 1);
            if (controller.signal.aborted || request.method !== "GET" || request.headers.host !== redirect.host || path !== redirect.pathname) {
                response.writeHead(404).end();
                return;
            }
            const params = new URLSearchParams(query);
            if (params.getAll("state").length !== 1 || params.get("state") !== state) {
                response.writeHead(400).end("The sign-in request did not match. Return to the app.");
                return;
            }
            if (params.has("error")) {
                response.end("Sign-in was cancelled. Return to the app.");
                fail(new Error("Sign-in was cancelled"));
                return;
            }
            const code = params.get("code");
            if (!code?.trim() || params.getAll("code").length !== 1 || [...params.keys()].some(key => key !== "code" && key !== "state")) {
                response.writeHead(400).end("Invalid sign-in response.");
                return;
            }
            response.end("Return to the app to finish signing in.");
            close();
            resolve({ code, state, redirectURI: redirect.href });
        });
        const close = () => {
            clearTimeout(timer);
            controller.abort();
            if (cancelPending === cancel) cancelPending = undefined;
        };
        const fail = (error: unknown) => {
            close();
            reject(error instanceof Error ? error : new Error("Unable to complete sign-in"));
        };
        const cancel = () => fail(new Error("Sign-in was cancelled"));
        cancelPending = cancel;
        const timer = setTimeout(() => fail(new Error("Sign-in timed out")), timeoutMs);
        server.once("error", fail);
        server.listen({ port: 0, host: "127.0.0.1", signal: controller.signal }, () => {
            const address = server.address();
            if (!address || typeof address === "string" || controller.signal.aborted) {
                fail(new Error("Loopback listener did not expose a port"));
                return;
            }
            redirect = new URL(`http://127.0.0.1:${address.port}/callback`);
            try {
                const destination = new URL(buildAuthorizationURL(redirect.href));
                state = destination.searchParams.get("state") ?? "";
                if (!state || destination.searchParams.get("redirect_uri") !== redirect.href) {
                    throw new Error("Missing sign-in state or loopback return");
                }
                void openExternal(destination.href).catch(fail);
            } catch (error) {
                fail(error);
            }
        });
    });
    return Object.assign(authorize, { cancel: () => cancelPending?.() });
}
