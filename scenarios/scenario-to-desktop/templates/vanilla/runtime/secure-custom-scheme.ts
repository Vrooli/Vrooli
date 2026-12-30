export const SECURE_DESKTOP_SCHEME = "vrooli-desktop";
export const SECURE_DESKTOP_HOST = "desktop";
export const SECURE_DESKTOP_URL = `${SECURE_DESKTOP_SCHEME}://${SECURE_DESKTOP_HOST}/`;

type SchemePrivilege = {
    scheme: string;
    privileges: { standard: boolean; secure: boolean; supportFetchAPI: boolean };
};

export interface SchemeRegistrar {
    registerSchemesAsPrivileged(schemes: SchemePrivilege[]): void;
}

export function registerSecureDesktopScheme(registrar: SchemeRegistrar, enabled: boolean): void {
    if (!enabled) return;
    registrar.registerSchemesAsPrivileged([{
        scheme: SECURE_DESKTOP_SCHEME,
        privileges: { standard: true, secure: true, supportFetchAPI: true },
    }]);
}

export type RequestFetcher = (request: Request) => Promise<Response>;

export interface SecureDesktopSchemeOptions {
    /** Aborts in-flight proxy requests when the owning window is torn down. */
    signal?: AbortSignal;
}

function combinedSignal(request: AbortSignal, teardown?: AbortSignal): AbortSignal {
    if (!teardown) return request;
    const combine = (AbortSignal as unknown as {
        any?: (signals: AbortSignal[]) => AbortSignal;
    }).any;
    if (typeof combine === "function") {
        return combine.call(AbortSignal, [request, teardown]);
    }
    const controller = new AbortController();
    const abort = (source: AbortSignal) => () => controller.abort(source.reason);
    for (const source of [request, teardown]) {
        if (source.aborted) {
            controller.abort(source.reason);
            break;
        }
        source.addEventListener("abort", abort(source), { once: true });
    }
    return controller.signal;
}

function aborted(signal: AbortSignal, fallback: unknown): unknown {
    return signal.reason !== undefined ? signal.reason : fallback;
}

function localRuntimeOrigin(rawURL: string): URL {
    const target = new URL(rawURL);
    const loopbackHost = target.hostname === "localhost"
        || target.hostname === "127.0.0.1"
        || target.hostname === "[::1]";
    if (target.protocol !== "http:" || !loopbackHost || target.username || target.password) {
        throw new Error("secure custom-scheme UI requires an unauthenticated HTTP loopback runtime URL");
    }
    return target;
}

export function createSecureDesktopSchemeHandler(
    rawRuntimeURL: string,
    fetcher: RequestFetcher,
    options: SecureDesktopSchemeOptions = {},
): (request: Request) => Promise<Response> {
    const runtime = localRuntimeOrigin(rawRuntimeURL);

    return async (request) => {
        let source: URL;
        try {
            source = new URL(request.url);
        } catch {
            return new Response("Invalid desktop URL", { status: 400 });
        }
        if (source.protocol !== `${SECURE_DESKTOP_SCHEME}:` || source.hostname !== SECURE_DESKTOP_HOST
            || source.username || source.password || source.port) {
            return new Response("Unknown desktop resource", { status: 404 });
        }

        // A path beginning with two slashes must remain a path. Resolving
        // it as a relative URL could replace the trusted sidecar authority.
        const destination = new URL(runtime.origin);
        destination.pathname = source.pathname;
        destination.search = source.search;
        const initial = new Request(destination, request);
        const headers = new Headers(initial.headers);
        // The renderer cannot assert its own authority to the runtime.
        headers.delete("Host");
        // The main-process fetch is outside Chromium's renderer origin checks.
        // Present the runtime's own origin so its same-origin and CSRF checks
        // see the transport they already serve for the sidecar profile.
        headers.set("Origin", runtime.origin);
        const signal = combinedSignal(request.signal, options.signal);
        if (signal.aborted) throw aborted(signal, new DOMException("Request aborted", "AbortError"));
        try {
            const forwarded = new Request(initial, {
                headers,
                redirect: "manual",
                // Long-poll responses must never be served from a cache.
                cache: "no-store",
                signal,
            });
            const response = await fetcher(forwarded);
            if (signal.aborted) {
                try {
                    await response.body?.cancel();
                } catch {
                    // The body may already be locked or closed.
                }
                throw aborted(signal, new DOMException("Request aborted", "AbortError"));
            }
            return response;
        } catch (error) {
            if (signal.aborted) throw aborted(signal, error);
            return new Response("Bundled runtime request failed", {
                status: 502,
                headers: { "Cache-Control": "no-store" },
            });
        }
    };
}
