/**
 * Plan-limit continuation contract. The server composes the offer from its
 * owners (harness catalog, local runtime, LPBS, session owner); the browser
 * only renders it and names the route the user picked. Prices, credit
 * conversion and bounds arrive here from the live catalog — never computed
 * from local constants.
 */
import { authenticatedRestRequest } from "./client";

export type ContinuationRouteKind = "local" | "credits" | "handoff" | "own_key" | "hosted" | "wait" | "subscription";
export type CreditFunding = "ready" | "low" | "signed_out" | "no_account" | "unavailable";

export interface ContinuationRoute {
  id: string;
  kind: ContinuationRouteKind;
  harness: string;
  harness_name: string;
  source?: string;
  source_label?: string;
  model?: string;
  model_label?: string;
  verified: boolean;
  funding?: CreditFunding;
  charges: "none" | "provider" | "credits";
}

export interface AmountRange { min_cents: number; max_cents: number; step_cents: number; default_cents: number }

export interface TopUpOption {
  price_id: string;
  name: string;
  currency: string;
  cents: number;
  variable?: AmountRange;
  display_credits_per_cent: number;
  credit_label: string;
  test_mode?: boolean;
}

export interface CreditPlan { price_id: string; name: string; cents: number; currency: string; period: string; monthly_credits: number }
export interface CreditCap { credits: number; display: number; cents: number }

export interface CreditTerms {
  state: CreditFunding;
  account?: { id: string; display_name: string };
  balance: { known: boolean; unlimited?: boolean; credits: number; display: number; on_hold?: number };
  credit_label: string;
  caps: CreditCap[];
  default_cap: number;
  consent_hours: number;
  automatic_default: boolean;
  top_ups: TopUpOption[];
  plans: CreditPlan[];
  currency?: string;
}

export interface ContinuationConsent {
  harness: string;
  business_account_id: string;
  model: string;
  max_credits: number;
  expires_at: string;
  automatic: boolean;
}

export interface ContinuationOffer {
  state: "clear" | "limited" | "on_credits" | "revocation_pending";
  harness: string;
  harness_name: string;
  limit: { harness: string; kind: string; observed_at?: string; resets_at?: string };
  primary?: string;
  routes: ContinuationRoute[];
  credits?: CreditTerms;
  consent?: ContinuationConsent | null;
  funding?: { route_id: string; state: "awaiting" | "credited" | "held"; cents: number; currency: string };
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  if (init?.body) headers.set("Content-Type", "application/json");
  const response = await authenticatedRestRequest(path, { ...init, headers, redirect: "error", cache: "no-store" }, "Continuation request failed");
  if (response.status === 204) return {} as T;
  return await response.json() as T;
}

export const getContinuationOffer = (sessionId: string, signal?: AbortSignal) =>
  request<ContinuationOffer>(`/api/v1/coding-backup/offer?${new URLSearchParams({ session_id: sessionId })}`, { signal });

export const continueSession = (body: { session_id: string; route_id: string; cap_credits?: number; automatic?: boolean }) =>
  request<{ id: string; name: string; route_id: string }>("/api/v1/coding-backup/continue", { method: "POST", body: JSON.stringify(body) });

export const startFunding = (body: { session_id: string; route_id: string; price_id: string; amount_cents?: number }) =>
  request<{ url: string; route_id: string }>("/api/v1/coding-backup/funding", { method: "POST", body: JSON.stringify(body) });

/** Validates a resets_at value; Go's zero time means "not reported". */
export function resetTime(value: string | undefined): Date | null {
  if (!value || value.startsWith("0001-")) return null;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? null : date;
}

export function formatMoney(cents: number, currency: string, locale?: string): string {
  const fractional = cents % 100 !== 0;
  return new Intl.NumberFormat(locale, { style: "currency", currency: currency.toUpperCase(), minimumFractionDigits: fractional ? 2 : 0, maximumFractionDigits: 2 }).format(cents / 100);
}

export function formatCredits(value: number, locale?: string): string {
  return new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(Math.max(0, Math.floor(value)));
}
