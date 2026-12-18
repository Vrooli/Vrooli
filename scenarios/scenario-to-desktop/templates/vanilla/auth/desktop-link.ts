import type { AuthManagerDependencies, DesktopLinkOptions } from "./types";

export async function redeemDesktopLink(
    deps: AuthManagerDependencies,
    options: Required<DesktopLinkOptions> & { state: string },
    checkSession: () => void,
) {
    const { onLoopbackAuthorization, createCodeChallenge, onResolveLocalIdentityProof, uuid, config, http } = deps;
    if (!onLoopbackAuthorization || !createCodeChallenge) {
        throw new Error("desktop linking is not configured");
    }
    if (!onResolveLocalIdentityProof) {
        throw new Error("declared local identity proof is unavailable");
    }
    if (!options.installationId || !options.resource || options.audience !== `scenario:${options.resource}` || options.scopes.length === 0 || options.scopes.some((scope) => !scope.startsWith(`${options.resource}:`))) {
        throw new Error("desktop link binding is invalid");
    }

    const verifier = `${uuid.generate()}${uuid.generate()}`;
    const challenge = createCodeChallenge(verifier);
    const callback = await onLoopbackAuthorization((redirectURI) => {
        const authUrl = new URL(`${config.lpbsUrl}/auth/login`);
        authUrl.searchParams.set("redirect_uri", redirectURI);
        authUrl.searchParams.set("code_challenge", challenge);
        authUrl.searchParams.set("code_challenge_method", "S256");
        authUrl.searchParams.set("app", config.appDisplayName);
        authUrl.searchParams.set("state", options.state);
        authUrl.searchParams.set("desktop_link", "true");
        authUrl.searchParams.set("installation_id", options.installationId);
        authUrl.searchParams.set("resource", options.resource);
        authUrl.searchParams.set("audience", options.audience);
        authUrl.searchParams.set("scopes", options.scopes.join(","));
        return authUrl.toString();
    });
    checkSession();
    if (callback.state !== options.state || !callback.code) {
        throw new Error("desktop link state/code rejected");
    }

    const localProof = await onResolveLocalIdentityProof();
    checkSession();
    if (!localProof) {
        throw new Error("verified local identity proof is unavailable");
    }
    const response = await http.fetch(`${config.lpbsUrl}/api/v1/desktop/links/redeem`, {
        method: "POST",
        headers: { "Authorization": `Bearer ${localProof}`, "Content-Type": "application/json" },
        body: JSON.stringify({
            code: callback.code,
            code_verifier: verifier,
            installation_id: options.installationId,
            resource: options.resource,
        }),
    });
    if (!response.ok) {
        throw new Error(`desktop link redemption failed (${response.status})`);
    }
    const result = await response.json() as {
        entitlement_lease?: { token?: string; expires_at?: string };
        link?: Record<string, unknown>;
    };
    const lease = result.entitlement_lease;
    if (!lease || typeof lease.token !== "string" || !lease.token || typeof lease.expires_at !== "string") {
        throw new Error("desktop link response did not contain a signed entitlement lease");
    }
    return { result, lease: { token: lease.token, expiresAt: lease.expires_at } };
}
