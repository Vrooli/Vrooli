/** The Manual and Connect services share a mount, deadlines and one failure
 * vocabulary. Domain callers decide whether a request can be repeated. */
export class BrandRequestError extends Error {
  constructor(
    readonly code: string,
    message: string,
    readonly status = 0,
  ) {
    super(message);
    this.name = "BrandRequestError";
  }
}

type Options = Omit<RequestInit, "body"> & {
  body?: string | object;
  timeoutMs?: number;
};

function decode(raw: string): unknown {
  try {
    return JSON.parse(raw);
  } catch {
    return undefined;
  }
}

function httpFailure(status: number, data: unknown, raw: string) {
  const fields = data && typeof data === "object" ? data : {};
  const code =
    "code" in fields && typeof fields.code === "string"
      ? fields.code
      : "http_" + String(status);
  const detail =
    "message" in fields
      ? fields.message
      : "error" in fields
        ? fields.error
        : undefined;
  // Some existing handlers return plain text. Never display proxy HTML.
  const plain =
    data === undefined && !raw.trimStart().startsWith("<")
      ? raw.trim().slice(0, 180)
      : "";
  const fallback =
    status === 429
      ? "Too many requests. Try again shortly."
      : status === 413
        ? "The upload exceeds the size limit."
        : status >= 500
          ? "The service is unavailable (HTTP " + String(status) + ")."
          : "Brand Manager refused this request (HTTP " + String(status) + ").";
  return new BrandRequestError(
    code,
    typeof detail === "string" && detail.trim() ? detail : plain || fallback,
    status,
  );
}

export function createBrandRequest(base: string, send: typeof fetch) {
  return async function request(
    path: string,
    options: Options = {},
    acknowledge?: (response: Response, data: unknown) => void,
  ): Promise<unknown> {
    const { body, signal, timeoutMs, ...init } = options;
    const headers = new Headers(options.headers);
    const connect = path.startsWith("/vrooli.");
    const binary = body instanceof Blob || body instanceof FormData;
    if (connect) headers.set("Connect-Protocol-Version", "1");
    if (body !== undefined && !binary && !headers.has("Content-Type"))
      headers.set("Content-Type", "application/json");
    const payload =
      binary || typeof body === "string" ? body : JSON.stringify(body);
    const controller = new AbortController();
    const cancel = () => controller.abort();
    if (signal?.aborted) cancel();
    else signal?.addEventListener("abort", cancel, { once: true });
    const write = !!init.method && init.method !== "GET";
    const deadline = setTimeout(
      cancel,
      timeoutMs ?? (write ? 120_000 : 45_000),
    );
    let response: Response;
    let raw: string;
    try {
      response = await send(
        base.replace(/\/$/, "") + (connect ? "" : "/api/v1") + path,
        {
          cache: "no-store",
          ...init,
          headers,
          body: payload,
          signal: controller.signal,
        },
      );
      raw = await response.text();
    } catch {
      if (signal?.aborted)
        throw new BrandRequestError("cancelled", "Request cancelled.");
      const advice = write
        ? " Check the result before repeating this action."
        : " Try again.";
      if (controller.signal.aborted)
        throw new BrandRequestError(
          "timeout",
          "Brand Manager took too long to respond." + advice,
        );
      throw new BrandRequestError(
        "network",
        "Connection to Brand Manager lost." + advice,
      );
    } finally {
      clearTimeout(deadline);
      signal?.removeEventListener("abort", cancel);
    }
    const data = decode(raw);
    if (!response.ok) throw httpFailure(response.status, data, raw);
    if (!data || typeof data !== "object")
      throw new BrandRequestError(
        "invalid_response",
        "Brand Manager returned an unreadable response.",
        response.status,
      );
    acknowledge?.(response, data);
    return data;
  };
}
