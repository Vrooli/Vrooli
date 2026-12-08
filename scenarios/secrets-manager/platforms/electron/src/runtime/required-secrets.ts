import type { IRuntimeControlClient, RuntimeSecret, RuntimeSecretsResponse } from "./types";

function missingRequiredPrompts(status: RuntimeSecretsResponse | string | null): RuntimeSecret[] {
    const secrets = typeof status === "string" ? [] : status?.secrets ?? [];
    return secrets.filter(secret =>
        secret.class === "user_prompt" && secret.required && !secret.has_value);
}

export async function populateRequiredRuntimeSecrets(
    client: IRuntimeControlClient,
    prompt: (secret: RuntimeSecret) => Promise<string | null>,
): Promise<void> {
    const missing = missingRequiredPrompts(await client.request<RuntimeSecretsResponse>("/secrets"));
    if (missing.length === 0) return;

    const collected: Record<string, string> = {};
    for (const secret of missing) {
        const value = (await prompt(secret))?.trim();
        if (value) collected[secret.id] = value;
    }
    if (Object.keys(collected).length === 0) throw new Error("Required secrets were not provided.");

    await client.request("/secrets", { method: "POST", body: { secrets: collected } });
    const stillMissing = missingRequiredPrompts(await client.request<RuntimeSecretsResponse>("/secrets"));
    if (stillMissing.length > 0) {
        throw new Error(`Secrets still missing: ${stillMissing.map(secret => secret.id).join(", ")}`);
    }
}
