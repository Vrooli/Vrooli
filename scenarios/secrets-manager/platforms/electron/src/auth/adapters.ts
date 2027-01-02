/**
 * Create a real Electron safeStorage adapter.
 */
export function createElectronSafeStorage(
    electronSafeStorage: typeof import("electron").safeStorage
): import("./types").ISafeStorage {
    return {
        isEncryptionAvailable: () => electronSafeStorage.isEncryptionAvailable(),
        encryptString: (data) => electronSafeStorage.encryptString(data),
        decryptString: (encrypted) => electronSafeStorage.decryptString(encrypted),
    };
}

/**
 * Create a real Electron net-based HTTP client.
 */
export function createElectronAuthHttpClient(
    electronNet: typeof import("electron").net,
    defaultHeaders?: Record<string, string>,
    allowedOrigins?: Set<string>
): import("./types").IAuthHttpClient {
    return {
        fetch: (url, options) => {
            const init: RequestInit = {};
            if (options?.method) init.method = options.method;
            let validationHeaders: Record<string, string> | undefined;
            if (defaultHeaders) {
                try {
                    if (!allowedOrigins || allowedOrigins.has(new URL(url).origin)) validationHeaders = defaultHeaders;
                } catch {
                    validationHeaders = undefined;
                }
            }
            init.headers = { ...validationHeaders, ...options?.headers };
            if (options?.body) init.body = options.body;
            return electronNet.fetch(url, init) as Promise<{
                ok: boolean;
                status: number;
                json(): Promise<unknown>;
            }>;
        },
    };
}

/**
 * Create a real shell adapter.
 */
export function createElectronShell(
    electronShell: typeof import("electron").shell
): import("./types").IShell {
    return {
        openExternal: (url) => electronShell.openExternal(url),
    };
}

/**
 * Create a real timer adapter.
 */
export function createRealAuthTimer(): import("./types").IAuthTimer {
    return {
        now: () => Date.now(),
        setTimeout: (callback, delay) => setTimeout(callback, delay),
        clearTimeout: (timer) => clearTimeout(timer),
    };
}

/**
 * Create a real UUID generator.
 */
export function createRealUuidGenerator(
    randomUUID: () => string
): import("./types").IUuidGenerator {
    return {
        generate: randomUUID,
    };
}

/**
 * Create default auth config.
 */
export function createDefaultAuthConfig(overrides?: Partial<import("./types").AuthConfig>): import("./types").AuthConfig {
    return {
        protocol: "vrooli",
        lpbsUrl: "https://vrooli.com",
        tokensFile: "auth/tokens.enc",
        userFile: "auth/user.json",
        tokenRefreshBufferMs: 5 * 60 * 1000, // 5 minutes
        appDisplayName: "Vrooli App",
        ...overrides,
    };
}
