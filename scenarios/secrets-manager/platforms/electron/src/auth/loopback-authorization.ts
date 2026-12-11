import { createServer } from "node:http";
import type { LoopbackAuthorizationCallback } from "./session-types";

export function createLoopbackAuthorization(openExternal: (url: string) => Promise<void>): LoopbackAuthorizationCallback {
    return (buildAuthorizationURL) => new Promise((resolve, reject) => {
        let redirectURI = "";
        const server = createServer((request, response) => {
            const callbackURL = new URL(request.url || "/", "http://127.0.0.1");
            if (callbackURL.pathname !== "/callback") {
                response.statusCode = 404;
                response.end();
                return;
            }
            response.end("Authentication complete. You may return to the app.");
            server.close();
            resolve({
                code: callbackURL.searchParams.get("code") || "",
                state: callbackURL.searchParams.get("state") || "",
                redirectURI,
            });
        });
        const fail = (error: unknown) => {
            server.close();
            reject(error);
        };
        server.once("error", fail);

        server.listen(0, "127.0.0.1", () => {
            const address = server.address();
            if (!address || typeof address === "string") {
                fail(new Error("loopback listener did not expose a port"));
                return;
            }
            redirectURI = `http://127.0.0.1:${address.port}/callback`;
            void Promise.resolve()
                .then(() => openExternal(buildAuthorizationURL(redirectURI)))
                .catch(fail);
        });
    });
}
