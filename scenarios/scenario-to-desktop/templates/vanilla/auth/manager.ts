/**
 * Auth Manager Implementation
 *
 * DOC: docs/internal/SEAMS.md#auth-manager
 *
 * Handles authentication flow, token storage, and refresh scheduling.
 * Uses Electron's safeStorage for secure token encryption.
 */

import { createWebsiteSession } from "./website-session";
import { createAuthSessionStorage } from "./session-storage";
import { redeemDesktopLink } from "./desktop-link";
import type {
    IAuthManager,
    AuthManagerDependencies,
    StoredUser,
    DesktopLinkOptions,
    DesktopLinkQuery,
    DesktopLinkStatus,
    DesktopDisconnectResult,
    CreditSessionShareStatus,
    CreditBalanceStatus,
} from "./types";

export function parseConfiguredCredentialStatus(result: unknown): boolean {
    if (typeof result !== "object" || result === null || !("configured" in result) || typeof result.configured !== "boolean") {
        throw new Error("credential status response is invalid");
    }
    return result.configured;
}

/**
 * Create an auth manager with injected dependencies.
 */
export function createAuthManager(deps: AuthManagerDependencies): IAuthManager {
    const {
        safeStorage,
        http,
        timer,
        uuid,
        config,
        onAuthChange,
        onLoopbackAuthorization,
        onStoreLPBSCreditRefreshToken,
        onHasLPBSCreditRefreshToken,
        onClearLPBSCreditRefreshToken,
        onResolveLocalIdentityProof,
        onGetDesktopInstallationId,
    } = deps;

    let creditSessionSharingEnabled = false;
    let sessionVersion = 0;

    function cancelPendingAuthorization() {
        sessionVersion++;
        onLoopbackAuthorization?.cancel?.();
    }

    function checkSession(version: number) {
        if (version !== sessionVersion) throw new Error("Sign-in was cancelled");
    }

    const storage = createAuthSessionStorage(deps);
    const { getStoredTokens, getStoredUser, storeAuthTokens } = storage;
    const website = createWebsiteSession(deps, storage, {
        version: () => sessionVersion,
        async onRefreshRejected(status) {
            if (status !== 401 && status !== 403) return;
            creditSessionSharingEnabled = false;
            try { await onClearLPBSCreditRefreshToken?.(); } catch { /* status remains unavailable to the owner */ }
        },
        async onRefreshRotated(token) {
            if (!creditSessionSharingEnabled || !onStoreLPBSCreditRefreshToken) return;
            try {
                await onStoreLPBSCreditRefreshToken(token);
            } catch {
                creditSessionSharingEnabled = false;
                try { await onClearLPBSCreditRefreshToken?.(); } catch { /* Gateway owner status remains authoritative */ }
            }
        },
    });

    async function readAccessToken(): Promise<string | null> {
        const tokens = await getStoredTokens();
        if (!tokens?.accessToken) return null;
        if (timer.now() < new Date(tokens.expiresAt).getTime()) return tokens.accessToken;
        if (!await website.refresh()) return null;
        return (await getStoredTokens())?.accessToken ?? null;
    }

    async function clearAuthData(): Promise<boolean> {
        creditSessionSharingEnabled = false;
        website.dispose();
        let cleared = await storage.clearSession();
        if (onClearLPBSCreditRefreshToken) {
            try {
                await onClearLPBSCreditRefreshToken();
            } catch (error) {
                console.warn("[Auth] Failed to clear LPBS credit credential:", error);
                cleared = false;
            }
        }
        return cleared;
    }

    async function signOutSession(): Promise<boolean> {
        cancelPendingAuthorization();
        return website.signOutSession(clearAuthData);
    }

    function parseDesktopLinkStatus(value: unknown, resource: string, installationId: string, expectedScopes?: string[]): DesktopLinkStatus {
        const envelope = value && typeof value === "object" ? value as { link?: Record<string, unknown> } : {};
        const link = envelope.link;
        const scopes = link?.scopes;
        if (!link || link.installation_id !== installationId || link.resource !== resource ||
            link.audience !== `scenario:${resource}` || typeof link.local_principal !== "string" ||
            !link.local_principal.trim() || typeof link.business_account_id !== "string" ||
            !link.business_account_id.trim() || !Array.isArray(scopes) || scopes.length === 0 ||
            scopes.some((scope) => typeof scope !== "string" || !scope.startsWith(`${resource}:`)) ||
            new Set(scopes).size !== scopes.length ||
            (expectedScopes && (expectedScopes.length !== scopes.length || [...expectedScopes].sort().join("\n") !== [...(scopes as string[])].sort().join("\n")))) {
            throw new Error("desktop link owner returned an invalid binding");
        }
        return {
            state: "linked",
            localPrincipal: link.local_principal,
            businessAccountId: link.business_account_id,
            scopes: scopes as string[],
        };
    }

    async function installationIdFor(options: DesktopLinkOptions): Promise<string> {
        const installationId = options.installationId?.trim() || await onGetDesktopInstallationId?.();
        if (!installationId?.trim()) throw new Error("desktop installation identity is unavailable");
        return installationId.trim();
    }

    async function completeDesktopLink(options: DesktopLinkOptions & { installationId: string; state: string }, version: number): Promise<DesktopLinkStatus> {
        const { result, lease } = await redeemDesktopLink(deps, options, () => checkSession(version));
        checkSession(version);
        const status = parseDesktopLinkStatus(result, options.resource, options.installationId, options.scopes);
        await storeAuthTokens({
            accessToken: "",
            refreshToken: "",
            expiresAt: lease.expiresAt,
            entitlementLease: lease.token,
        });
        checkSession(version);
        onAuthChange("tokens-received");
        return status;
    }

    const manager: IAuthManager = {
        async signIn(options?: { state?: string }): Promise<{ state: string }> {
            const state = options?.state ?? uuid.generate();

            const verifier = `${uuid.generate()}${uuid.generate()}`;
            const version = sessionVersion;
            void website.completeLoopbackAuthorization(verifier, state, () => checkSession(version)).catch((error: unknown) => {
                if (version !== sessionVersion) return;
                console.error("[Auth] loopback sign-in failed:", error);
                onAuthChange("session-expired");
            });

            return { state };
        },

        async connectDesktop(options: DesktopLinkOptions & { state?: string }): Promise<DesktopLinkStatus> {
            const state = options.state ?? uuid.generate();
            const version = sessionVersion;
            const installationId = await installationIdFor(options);
            checkSession(version);
            return completeDesktopLink({ ...options, installationId, state }, version);
        },

        async getDesktopLinkStatus(options: DesktopLinkQuery): Promise<DesktopLinkStatus> {
            const resource = options.resource.trim();
            if (!resource || !onGetDesktopInstallationId || !onResolveLocalIdentityProof) {
                return { state: "unavailable", scopes: [], message: "Desktop identity verification is unavailable." };
            }
            try {
                const installationId = await onGetDesktopInstallationId();
                const proof = await onResolveLocalIdentityProof();
                if (!proof) return { state: "unavailable", scopes: [], message: "Local identity proof is unavailable." };
                const query = new URLSearchParams({ installation_id: installationId, resource });
                const response = await http.fetch(`${config.lpbsUrl}/api/v1/desktop/links/local?${query}`, {
                    headers: { Authorization: `Bearer ${proof}` },
                });
                if (response.status === 404) return { state: "unlinked", scopes: [] };
                if (response.status === 401) return { state: "expired", scopes: [], message: "Local identity verification expired." };
                if (response.status === 403) return { state: "revoked", scopes: [], message: "The account link was revoked." };
                if (!response.ok) return { state: "unavailable", scopes: [], message: `Account status is unavailable (${response.status}).` };
                return parseDesktopLinkStatus(await response.json(), resource, installationId);
            } catch {
                return { state: "unavailable", scopes: [], message: "Unable to reach the account-link owner." };
            }
        },

        async disconnectDesktop(options: DesktopLinkQuery): Promise<DesktopDisconnectResult> {
            cancelPendingAuthorization();
            let remoteRevocation: DesktopDisconnectResult["remoteRevocation"] = "uncertain";
            const resource = options.resource.trim();
            try {
                const installationId = await onGetDesktopInstallationId?.();
                const proof = await onResolveLocalIdentityProof?.();
                if (resource && installationId && proof) {
                    const response = await http.fetch(`${config.lpbsUrl}/api/v1/desktop/links/local`, {
                        method: "DELETE",
                        headers: { Authorization: `Bearer ${proof}`, "Content-Type": "application/json" },
                        body: JSON.stringify({ installation_id: installationId, resource }),
                    });
                    // The local-link owner confirms revocation with 204 No Content.
                    // A generic 2xx response is not enough to claim that outcome.
                    if (response.status === 204) remoteRevocation = "confirmed";
                }
            } catch {
                // Local credential cleanup remains safe even when LPBS is offline.
            }
            const localCleared = await signOutSession();
            return { localCleared, remoteRevocation };
        },

        async getCreditSessionShareStatus(): Promise<CreditSessionShareStatus> {
            if (!onHasLPBSCreditRefreshToken) return { state: "unavailable" };
            try {
                const configured = await onHasLPBSCreditRefreshToken();
                if (configured) return { state: "shared" };
                const tokens = await getStoredTokens();
                if (!tokens?.refreshToken) return { state: "signed_out" };
                return { state: "not_shared" };
            } catch {
                return { state: "unavailable" };
            }
        },

        async getCreditBalance(): Promise<CreditBalanceStatus> {
            try {
                const accessToken = await readAccessToken();
                if (!accessToken) return { state: "signed_out" };
                const response = await http.fetch(`${config.lpbsUrl}/landing_page_business_suite.v1.AccountService/GetMyCredits`, {
                    method: "POST",
                    headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
                    body: "{}",
                });
                if (!response.ok) return { state: response.status === 401 ? "signed_out" : "unavailable" };
                const result = await response.json() as {
                    balance?: { balanceCredits?: unknown; updatedAt?: unknown };
                    displayCreditsLabel?: unknown;
                    displayCreditsMultiplier?: unknown;
                };
                const raw = result.balance?.balanceCredits;
                const balanceCredits = typeof raw === "string" && /^-?\d+$/.test(raw)
                    ? raw
                    : typeof raw === "number" && Number.isSafeInteger(raw) ? String(raw) : null;
                const label = result.displayCreditsLabel;
                const multiplier = result.displayCreditsMultiplier;
                if (balanceCredits === null || typeof label !== "string" || !label.trim() ||
                    typeof multiplier !== "number" || !Number.isFinite(multiplier) || multiplier < 0) {
                    return { state: "unavailable" };
                }
                const updated = result.balance?.updatedAt;
                const walletUpdatedAt = typeof updated === "string" && Number.isFinite(Date.parse(updated))
                    ? updated : undefined;
                return {
                    state: "available", balanceCredits, displayCreditsLabel: label.trim(),
                    displayCreditsMultiplier: multiplier, ...(walletUpdatedAt ? { walletUpdatedAt } : {}),
                    fetchedAt: new Date(timer.now()).toISOString(), source: "LPBS",
                };
            } catch {
                return { state: "unavailable" };
            }
        },

        async setCreditSessionSharing(enabled: boolean): Promise<CreditSessionShareStatus> {
            if (!enabled) {
                if (!onClearLPBSCreditRefreshToken) return { state: "unavailable" };
                try {
                    creditSessionSharingEnabled = false;
                    await onClearLPBSCreditRefreshToken();
                    return { state: "not_shared", localCleared: true, remoteRevocation: "uncertain" };
                } catch {
                    return { state: "unavailable", localCleared: false, remoteRevocation: "uncertain" };
                }
            }
            if (!safeStorage.isEncryptionAvailable() || !onStoreLPBSCreditRefreshToken || !onClearLPBSCreditRefreshToken) {
                return { state: "unavailable" };
            }
            const tokens = await getStoredTokens();
            if (!tokens?.refreshToken) return { state: "signed_out" };
            try {
                await onStoreLPBSCreditRefreshToken(tokens.refreshToken);
                creditSessionSharingEnabled = true;
                return { state: "shared" };
            } catch {
                creditSessionSharingEnabled = false;
                try { await onClearLPBSCreditRefreshToken(); } catch { /* state remains unavailable */ }
                return { state: "unavailable" };
            }
        },

        async signOut(): Promise<void> {
            await signOutSession();
            console.log("[Auth] Signed out");
        },

        async getAccessToken(): Promise<string | null> {
            return readAccessToken();
        },

        async getEntitlementLease(): Promise<string | null> {
            const tokens = await getStoredTokens();
            return tokens?.entitlementLease ?? null;
        },

        async getUser(): Promise<StoredUser | null> {
            return getStoredUser();
        },

        async isAuthenticated(): Promise<boolean> {
            const tokens = await getStoredTokens();
            if (!tokens || !tokens.accessToken) return false;

            const expiresAt = new Date(tokens.expiresAt).getTime();
            // Allow some grace period for refresh
            return timer.now() < expiresAt + config.tokenRefreshBufferMs;
        },

        refresh: website.refresh,
        handleCallback: website.handleCallback,
        initialize: website.initialize,
        dispose(): void {
            cancelPendingAuthorization();
            website.dispose();
        },
    };

    return manager;
}

export * from "./adapters";
