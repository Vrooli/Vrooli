import type { AuthManagerDependencies, StoredTokens, StoredUser } from "./types";

type StorageDependencies = Pick<AuthManagerDependencies,
    "storage" | "safeStorage" | "pathUtils" | "config" |
    "onStoreEntitlementLease" | "onGetEntitlementLease" | "onClearEntitlementLease">;

export function createAuthSessionStorage(
    deps: StorageDependencies,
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
        // Only the signed entitlement lease may outlive this desktop process.
        const persisted = lease ? JSON.stringify({ entitlementLease: lease }) : null;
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
            if (typeof parsed.entitlementLease === "string") {
                // Sanitize older files that may contain compatibility tokens.
                const lease = leaseOnlyTokens(parsed.entitlementLease);
                if (lease && ("refreshToken" in parsed || "accessToken" in parsed)) await storeAuthTokens(lease);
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

    // A read can sanitize an old file. Order it with writes so a clear
    // cannot finish before an earlier write puts the lease back.
    let pending = Promise.resolve();
    function ordered<T>(operation: () => Promise<T>): Promise<T> {
        const result = pending.then(operation);
        pending = result.then(() => undefined, () => undefined);
        return result;
    }

    return {
        storeAuthTokens: (tokens: StoredTokens) => ordered(() => storeAuthTokens(tokens)),
        getStoredTokens: () => ordered(getStoredTokens),
        getStoredUser,
        clearSession: () => ordered(clearSession),
    };
}
