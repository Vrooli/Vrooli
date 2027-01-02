/** Result delivered by a process-owned loopback authorization listener. */
export interface LoopbackAuthorizationResult {
    code: string;
    state: string;
    redirectURI: string;
}

/** Binds a browser authorization request to an ephemeral loopback listener. */
export type LoopbackAuthorizationCallback = ((
    buildAuthorizationURL: (redirectURI: string) => string,
) => Promise<LoopbackAuthorizationResult>) & { cancel?: () => void };
