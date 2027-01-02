import { resolveApiBase, buildApiUrl } from "@vrooli/api-base";
const baseUrl = resolveApiBase({ appendSuffix: true });
export async function request(path, options = {}) {
  const response = await fetch(buildApiUrl(path, { baseUrl }), {
    cache: "no-store",
    signal: AbortSignal.timeout(30000),
    ...options,
  });
  const body = await response.json().catch(() => null);
  if (!response.ok || body === null)
    throw Object.assign(
      new Error(
        typeof body?.error === "string"
          ? body.error
          : "Channel Manager unavailable (" + response.status + ")",
      ),
      { status: response.status },
    );
  return body;
}
