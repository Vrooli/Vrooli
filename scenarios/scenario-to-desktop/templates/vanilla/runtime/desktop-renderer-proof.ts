import { createHmac, randomBytes } from "node:crypto";

export const rendererProofHeader = "X-Vrooli-Desktop-Renderer";
export function rendererProof(key: Buffer, method: string, target: URL): string {
    const timestamp = Date.now().toString();
    const nonce = randomBytes(16).toString("hex");
    const message = [timestamp, nonce, method, target.host, target.pathname + target.search].join("\n");
    const signature = createHmac("sha256", key).update(message).digest("hex");
    return [timestamp, nonce, signature].join(".");
}
