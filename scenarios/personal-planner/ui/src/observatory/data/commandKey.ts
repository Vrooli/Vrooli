/**
 * A fresh idempotency key for one owner command. Retrying the same request
 * with the same key is safe; the server returns the first result.
 * getRandomValues works on local HTTP deployments as well as secure origins.
 */
export function commandKey(prefix: string): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return `${prefix}:${Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")}`;
}
