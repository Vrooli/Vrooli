import type { AuthSessionDependencies, StoredTokens, StoredUser } from "./session-types";

type StorageDependencies = Pick<AuthSessionDependencies,
    "storage" | "safeStorage" | "pathUtils" | "config" |
    "onStoreEntitlementLease" | "onGetEntitlementLease" | "onClearEntitlementLease">;

export function createAuthSessionStorage(
    deps: StorageDependencies,
    policy: "lease-only" | "encrypted-session",
) {
    const { storage, safeStorage, pathUtils, config, onStoreEntitlementLease, onGetEntitlementLease, onClearEntitlementLease } = deps;
    let memoryTokens: StoredTokens | null = null;

    // The credential authority is the recovery source for the signed lease.
    // It intentionally does not recover website access or refresh tokens.
    async function getAuthorityLease(): Promise<string | null> {
        const lease = await onGetEntitlementLease?.();
        return lease || null;
    }

    function leaseOnlyTokens(lease: string | null): StoredTokens | null {
        if (!lease) return null;
        return {
            accessToken: "",
            refreshToken: "",
            expiresAt: new Date(0).toISOString(),
            entitlementLease: lease,
        };
    }

    /**
     * Store tokens securely using Electron's safeStorage.
     */
    async function storeAuthTokens(tokens: StoredTokens): Promise<void> {
        const tokensPath = await storage.resolvePath(config.tokensFile);
        if (!tokensPath) {
            throw new Error("Invalid storage path for tokens");
        }

        // Ensure parent directory exists
        const parentDir = pathUtils.dirname(config.tokensFile);
        if (parentDir && parentDir !== ".") {
            await storage.ensureDir(parentDir);
        }

        const lease = tokens.entitlementLease;
        const persisted = policy === "encrypted-session"
            ? JSON.stringify({
                accessToken: tokens.accessToken,
                refreshToken: tokens.refreshToken,
                expiresAt: tokens.expiresAt,
                ...(lease ? { entitlementLease: lease } : {}),
            })
            : lease ? JSON.stringify({ entitlementLease: lease }) : null;
        if (persisted && safeStorage.isEncryptionAvailable()) {
            const encrypted = safeStorage.encryptString(persisted);
            await storage.writeFile(config.tokensFile, encrypted);
        } else {
            // The platform credential authority is the secure lease fallback.
            // Never put website session tokens in a durable file.
            if (tokens.entitlementLease && onStoreEntitlementLease) {
                await onStoreEntitlementLease(tokens.entitlementLease);
            }
            try {
                await storage.deleteFile(config.tokensFile);
            } catch (error: unknown) {
                const code = error instanceof Error && "code" in error ? error.code : undefined;
                if (code !== "ENOENT") throw error;
            }
        }

        if (tokens.entitlementLease && onStoreEntitlementLease && safeStorage.isEncryptionAvailable()) {
            await onStoreEntitlementLease(tokens.entitlementLease);
        }
        memoryTokens = tokens;
    }

    /**
     * Retrieve stored tokens.
     */
    async function getStoredTokens(): Promise<StoredTokens | null> {
        if (memoryTokens) return memoryTokens;
        try {
            const fileContent = await storage.readFile(config.tokensFile);
            if (!safeStorage.isEncryptionAvailable()) {
                // Plaintext auth files are not accepted. Recover only the
                // signed lease from the platform authority when available.
                if (fileContent) {
                    try {
                        await storage.deleteFile(config.tokensFile);
                    } catch {
                        // The authority remains the source of truth even if
                        // stale local cleanup cannot be completed.
                    }
                }
                return leaseOnlyTokens(await getAuthorityLease());
            }

            if (!fileContent) return leaseOnlyTokens(await getAuthorityLease());

            const decrypted = safeStorage.decryptString(fileContent);
            const parsed = JSON.parse(decrypted) as Partial<StoredTokens>;
            if (policy === "encrypted-session") {
                if (typeof parsed.accessToken === "string" && typeof parsed.refreshToken === "string" && typeof parsed.expiresAt === "string") {
                    return {
                        accessToken: parsed.accessToken,
                        refreshToken: parsed.refreshToken,
                        expiresAt: parsed.expiresAt,
                        ...(typeof parsed.entitlementLease === "string" ? { entitlementLease: parsed.entitlementLease } : {}),
                    };
                }
                return leaseOnlyTokens(typeof parsed.entitlementLease === "string" ? parsed.entitlementLease : await getAuthorityLease());
            }
            if (typeof parsed.entitlementLease === "string") {
                // Sanitize older files that may contain compatibility tokens.
                const lease = await leaseOnlyTokens(parsed.entitlementLease);
                if (lease) await storeAuthTokens(lease);
                return lease;
            }
            try { await storage.deleteFile(config.tokensFile); } catch { /* stale file is not an auth source */ }
            return leaseOnlyTokens(await getAuthorityLease());
        } catch (error: unknown) {
            if (error instanceof Error && "code" in error && error.code === "ENOENT") {
                return leaseOnlyTokens(await getAuthorityLease());
            }
            // Do not log the parse/decryption error: runtimes may include a
            // prefix of the unreadable file contents in the exception text.
            // The shared credential authority is the only recovery source.
            console.error("[Auth] Failed to read encrypted tokens; recovering from the shared authority");
            // A keychain/profile reset can make an otherwise valid encrypted
            // file unreadable. Recover only the lease from the platform
            // authority; never fall back to plaintext parsing.
            return leaseOnlyTokens(await getAuthorityLease());
        }
    }

    /**
     * Get stored user info.
     */
    async function getStoredUser(): Promise<StoredUser | null> {
        try {
            const content = await storage.readTextFile(config.userFile);
            if (!content) {
                return null;
            }
            return JSON.parse(content) as StoredUser;
        } catch (error: unknown) {
            if (error instanceof Error && "code" in error && error.code === "ENOENT") {
                return null;
            }
            console.error("[Auth] Failed to read user info:", error);
            return null;
        }
    }

    async function clearSession(): Promise<boolean> {
        memoryTokens = null;
        let cleared = true;
        try {
            await storage.deleteFile(config.tokensFile);
        } catch (error: unknown) {
            const code = error instanceof Error && "code" in error ? error.code : undefined;
            if (code !== "ENOENT") {
                console.error("[Auth] Failed to delete tokens:", error);
                cleared = false;
            }
        }

        try {
            await storage.deleteFile(config.userFile);
        } catch (error: unknown) {
            const code = error instanceof Error && "code" in error ? error.code : undefined;
            if (code !== "ENOENT") {
                console.error("[Auth] Failed to delete user info:", error);
                cleared = false;
            }
        }

        if (onClearEntitlementLease) {
            try {
                await onClearEntitlementLease();
            } catch (error) {
                console.warn("[Auth] Failed to clear entitlement lease:", error);
                cleared = false;
            }
        }
        return cleared;
    }

    return { storeAuthTokens, getStoredTokens, getStoredUser, clearSession };
}
