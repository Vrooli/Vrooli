import type { AuthManagerDependencies, StoredTokens } from "./types";

interface RefreshHooks {
    version: () => number;
    onRefreshRejected?: (status: number) => Promise<void>;
    onRefreshRotated?: (refreshToken: string) => Promise<void>;
}

export function createWebsiteSession(
    deps: AuthManagerDependencies,
    storage: {
        getStoredTokens(): Promise<StoredTokens | null>;
        storeAuthTokens(tokens: StoredTokens): Promise<void>;
    },
    hooks: RefreshHooks,
) {
    const { http, timer, config, onAuthChange, onProtocolUrl, onLoopbackAuthorization, createCodeChallenge } = deps;
    const { getStoredTokens, storeAuthTokens } = storage;
    let tokenRefreshTimer: NodeJS.Timeout | null = null;

    function dispose(): void {
        if (tokenRefreshTimer) {
            timer.clearTimeout(tokenRefreshTimer);
            tokenRefreshTimer = null;
        }
    }

    async function signOutSession(clearAuthData: () => Promise<boolean>): Promise<boolean> {
        const tokens = await getStoredTokens();
        const localCleared = await clearAuthData();
        if (tokens?.accessToken) {
            try {
                await http.fetch(`${config.lpbsUrl}/api/v1/auth/logout`, {
                    method: "POST",
                    headers: { "Authorization": `Bearer ${tokens.accessToken}` },
                });
            } catch (error) {
                console.warn("[Auth] Logout API call failed:", error);
            }
        }
        onAuthChange("signed-out");
        return localCleared;
    }

    /**
     * Schedule token refresh before expiry.
     */
    function scheduleTokenRefresh(expiresAt: string): void {
        if (tokenRefreshTimer) {
            timer.clearTimeout(tokenRefreshTimer);
        }

        const expiryTime = new Date(expiresAt).getTime();
        const refreshTime = expiryTime - config.tokenRefreshBufferMs;
        const delay = Math.max(0, refreshTime - timer.now());

        tokenRefreshTimer = timer.setTimeout(async () => {
            await refreshTokens();
        }, delay);

        console.log(`[Auth] Token refresh scheduled in ${Math.round(delay / 1000 / 60)} minutes`);
    }

    // The refresh token is single-use. Timer and foreground callers
    // waiting on the same session share its one exchange.
    let refreshing: { version: number; result: Promise<boolean> } | undefined;
    function refreshTokens(): Promise<boolean> {
        const version = hooks.version();
        if (refreshing?.version === version) return refreshing.result;
        const result = rotateTokens(version).finally(() => {
            if (refreshing?.result === result) refreshing = undefined;
        });
        refreshing = { version, result };
        return result;
    }

    async function rotateTokens(version: number): Promise<boolean> {
        const tokens = await getStoredTokens();
        if (version !== hooks.version()) return false;
        if (!tokens?.refreshToken) {
            console.log("[Auth] No refresh token available");
            onAuthChange("session-expired");
            return false;
        }

        try {
            const response = await http.fetch(`${config.lpbsUrl}/api/v1/auth/refresh`, {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ refresh_token: tokens.refreshToken }),
            });

            if (version !== hooks.version()) return false;
            if (!response.ok) {
                await hooks.onRefreshRejected?.(response.status);
                console.error("[Auth] Token refresh failed:", response.status);
                onAuthChange("session-expired");
                return false;
            }

            const newTokens = await response.json() as {
                access_token: string;
                refresh_token: string;
                expires_at: string;
            };

            if (version !== hooks.version()) return false;
            await storeAuthTokens({
                accessToken: newTokens.access_token,
                refreshToken: newTokens.refresh_token,
                expiresAt: newTokens.expires_at,
            });
            if (version !== hooks.version()) return false;
            await hooks.onRefreshRotated?.(newTokens.refresh_token);
            if (version !== hooks.version()) return false;
            scheduleTokenRefresh(newTokens.expires_at);
            onAuthChange("tokens-refreshed");
            console.log("[Auth] Tokens refreshed successfully");
            return true;
        } catch (error) {
            if (version !== hooks.version()) return false;
            console.error("[Auth] Token refresh error:", error);
            onAuthChange("session-expired");
            return false;
        }
    }

    async function completeLoopbackAuthorization(verifier: string, state: string, checkSession: () => void): Promise<void> {
        if (!onLoopbackAuthorization || !createCodeChallenge) {
            throw new Error("loopback authorization is not configured");
        }
        const challenge = createCodeChallenge(verifier);
        const callback = await onLoopbackAuthorization((redirectURI) => {
            const authUrl = new URL(`${config.lpbsUrl}/auth/login`);
            authUrl.searchParams.set("redirect_uri", redirectURI);
            authUrl.searchParams.set("code_challenge", challenge);
            authUrl.searchParams.set("code_challenge_method", "S256");
            authUrl.searchParams.set("app", config.appDisplayName);
            authUrl.searchParams.set("state", state);
            return authUrl.toString();
        });
        checkSession();
        if (callback.state !== state || !callback.code) {
            throw new Error("loopback authorization state/code rejected");
        }
        const response = await http.fetch(`${config.lpbsUrl}/api/v1/auth/token`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
                code: callback.code,
                code_verifier: verifier,
                redirect_uri: callback.redirectURI,
            }),
        });
        if (!response.ok) {
            throw new Error(`authorization code exchange failed (${response.status})`);
        }
        const tokens = await response.json() as {
            access_token: string;
            refresh_token: string;
            expires_at: string;
        };
        checkSession();
        await storeAuthTokens({
            accessToken: tokens.access_token,
            refreshToken: tokens.refresh_token,
            expiresAt: tokens.expires_at,
        });
        checkSession();
        scheduleTokenRefresh(tokens.expires_at);
        onAuthChange("tokens-received");
    }

    return {
        completeLoopbackAuthorization,
        refresh: refreshTokens,
        signOutSession,
        async handleCallback(url: string): Promise<void> {
            try {
                const parsed = new URL(url);

                // Check if this is an auth callback
                // For custom protocols like "vrooli://auth/callback":
                // - hostname = "auth", pathname = "/callback"
                // For http-like URLs "http://localhost/auth/callback":
                // - pathname = "/auth/callback"
                const isAuthCallback =
                    (parsed.hostname === "auth" && parsed.pathname === "/callback") ||
                    parsed.pathname === "/auth/callback";

                if (!isAuthCallback) {
                    // Not an auth callback, forward for generic handling
                    onProtocolUrl?.(url);
                    return;
                }

                // A custom scheme is never an authentication credential channel.
                // The supported flow consumes the code on the process-owned
                // loopback listener before this generic protocol handler runs.
                if (parsed.hash.includes("access_token") || parsed.hash.includes("refresh_token") || parsed.searchParams.has("access_token") || parsed.searchParams.has("refresh_token")) {
                    console.error("[Auth] rejected token-bearing custom-scheme callback");
                    onAuthChange("session-expired");
                    return;
                }
                onProtocolUrl?.(url);
            } catch (error) {
                console.error("[Auth] Failed to handle auth callback:", error);
                onAuthChange("session-expired");
            }
        },

        async initialize(): Promise<void> {
            // Check for existing tokens and schedule refresh if valid
            const tokens = await getStoredTokens();
            if (tokens?.refreshToken && tokens.expiresAt) {
                const expiresAt = new Date(tokens.expiresAt).getTime();
                if (timer.now() < expiresAt) {
                    scheduleTokenRefresh(tokens.expiresAt);
                }
            }
        },

        dispose,
    };
}
