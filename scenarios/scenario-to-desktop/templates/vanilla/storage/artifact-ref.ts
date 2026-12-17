import { createHash } from "node:crypto";

// Executables can exceed a gigabyte. Consume a fresh stream for every
// download, staging and post-launch check without retaining the image.
export async function artifactRefForStream(
    chunks: AsyncIterable<Uint8Array>,
    algorithm: "sha256" | "sha512",
): Promise<string> {
    const digest = createHash(algorithm);
    for await (const chunk of chunks) digest.update(chunk);
    return algorithm === "sha256"
        ? "sha256:" + digest.digest("hex")
        : "sha512:" + digest.digest("base64");
}
