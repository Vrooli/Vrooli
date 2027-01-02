import { useQuery } from "@tanstack/react-query";
import { decodeApiError, makeApiError, restApiUrl } from "./client";

export const licenseKey = ["desktop-license"];
export type DesktopLicense = {
  enabled: true;
  batch: boolean;
  status: "free" | "active" | "refunded" | "newer_release" | "unavailable" | "not_included";
  updates_through?: string;
  shop_origin?: string;
};
type LicenseStatus = { enabled: false; batch: true } | DesktopLicense;
export type HouseholdOffer = {
  price_id: string;
  amount_cents: number;
  currency: string;
  test: boolean;
};

function record(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function parseStatus(value: unknown): LicenseStatus | undefined {
  if (!record(value)) return;
  const { enabled, batch, status, updates_through, shop_origin } = value;
  if (enabled === false && batch === true && shop_origin === undefined) return { enabled, batch };
  if (enabled !== true || typeof batch !== "boolean" ||
      (status !== "active" && status !== "free" && status !== "refunded" && status !== "newer_release" &&
        status !== "unavailable" && status !== "not_included") || (status === "active") !== batch) return;
  if (updates_through !== undefined && (typeof updates_through !== "string" || !Number.isFinite(Date.parse(updates_through)))) return;
  const result: DesktopLicense = { enabled, batch, status, updates_through };
  if (shop_origin !== undefined) {
    if (typeof shop_origin !== "string") return;
    try {
      const url = new URL(shop_origin);
      if (url.protocol !== "https:" || url.username || url.password || url.pathname !== "/" || url.search || url.hash ||
          shop_origin.includes("#") || shop_origin.includes("?")) return;
      result.shop_origin = url.origin;
    } catch { return; }
  }
  return result;
}

async function request(path: string, body?: string, signal?: AbortSignal): Promise<unknown> {
  const deadline = AbortSignal.timeout(12000);
  const response = await fetch(restApiUrl(path), {
    method: body === undefined ? "GET" : "POST",
    cache: "no-store",
    signal: signal && typeof AbortSignal.any === "function" ? AbortSignal.any([signal, deadline]) : deadline,
    headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body,
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json();
}

// An offline owner can import the signed file without an account. Keep the
// file out of query keys, persistent browser storage and mutation history.
export async function readLicense(file?: File, signal?: AbortSignal): Promise<LicenseStatus> {
  if (file && (!file.size || file.size > 65536)) throw makeApiError("invalid_request", "Choose an Image Tools license file.", 400);
  const body = file ? JSON.stringify({ token: await file.text() }) : undefined;
  const current = parseStatus(await request("/license", body, signal));
  if (!current || (file && !current.enabled)) throw makeApiError("invalid_response", "Could not check this computer’s license.");
  return current;
}

// Never prefetch, cache or auto-retry a shop visit. The sole destination
// comes from the desktop package, even if pricing returns extra fields.
export async function readOffer(signal?: AbortSignal): Promise<HouseholdOffer> {
  const data = await request("/license/offer", "{}", signal);
  if (record(data)) {
    const { price_id, amount_cents, currency, test } = data;
    if (typeof price_id === "string" && /^price_[\w-]+$/.test(price_id) &&
      typeof amount_cents === "number" && Number.isSafeInteger(amount_cents) && amount_cents > 0 &&
      typeof currency === "string" && /^[A-Z]{3}$/.test(currency) && typeof test === "boolean") {
      return { price_id, amount_cents, currency, test };
    }
  }
  throw makeApiError("invalid_response", "Could not confirm the price. Try again later.");
}

export function useLicense() {
  return useQuery({
    queryKey: licenseKey, queryFn: ({ signal }) => readLicense(undefined, signal),
    retry: false, networkMode: "always", staleTime: 0,
  });
}
