/** HTTP workspace origins can expose getRandomValues without randomUUID.
 * Preserve UUID v4 wire format for request correlation and idempotency. */
export function newRequestId(): string {
  const crypto = globalThis.crypto;
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6]! & 0x0f) | 0x40;
  bytes[8] = (bytes[8]! & 0x3f) | 0x80;
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join("-");
}

/** For diagnostics and display only. Never use this fallback for a launch,
 * a paid operation, a credential, or any other idempotency boundary. */
export function newCorrelationId(): string {
  try {
    return newRequestId();
  } catch {
    // Embedded clients without crypto still need to report failures.
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 14)}`;
  }
}
