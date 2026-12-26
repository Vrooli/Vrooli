import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/base";

export type ConversationAvailability =
  | { status: "unavailable" | "sign-in" | "unsupported-browser" }
  | { status: "available"; provider: string; model: string; minBudgetMicros: number; maxBudgetMicros: number; socketUrl: string };

const duplexPath = "/api/v1/duplex";

export async function getConversationAvailability(signal: AbortSignal): Promise<ConversationAvailability> {
  if (!window.isSecureContext || typeof navigator.mediaDevices === "undefined" ||
      typeof navigator.mediaDevices.getUserMedia !== "function" ||
      typeof window.AudioContext !== "function" || typeof window.WebSocket !== "function") {
    return { status: "unsupported-browser" };
  }
  const url = new URL(buildApiUrl(duplexPath, { baseUrl: API_BASE }), window.location.href);
  if (url.origin !== window.location.origin) throw new Error("Conversation requires the same-origin Audio Tools proxy");
  const response = await fetch(`${url.href}/readiness`, {
    signal,
    cache: "no-store",
    redirect: "error",
    headers: { Accept: "application/json" },
  });
  if (response.status === 401) return { status: "sign-in" };
  if (response.status === 404 || response.status === 503) return { status: "unavailable" };
  if (!response.ok) throw new Error("Conversation readiness check failed");
  const data = (await response.json()) as Record<string, unknown> | null;
  const minBudgetMicros = data?.min_budget_micros;
  const maxBudgetMicros = data?.max_budget_micros;
  if (typeof data?.provider_id !== "string" || !data.provider_id ||
      typeof data.model !== "string" || !data.model ||
      typeof minBudgetMicros !== "number" || !Number.isSafeInteger(minBudgetMicros) || minBudgetMicros <= 0 ||
      typeof maxBudgetMicros !== "number" || !Number.isSafeInteger(maxBudgetMicros) || maxBudgetMicros < minBudgetMicros) {
    throw new Error("Invalid Conversation readiness response");
  }
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return {
    status: "available",
    provider: data.provider_id,
    model: data.model,
    minBudgetMicros,
    maxBudgetMicros,
    socketUrl: `${url.href}/sessions`,
  };
}

// Convert the entered decimal exactly, including whole-micro caps below one cent.
export function parseBudgetMicros(value: string): number {
  if (value.length > 20 || !/^\d*(?:\.\d{1,6})?$/.test(value)) return 0;
  const [whole, fraction = ""] = value.split(".");
  const micros = Number(whole) * 1_000_000 + Number(fraction.padEnd(6, "0"));
  return Number.isSafeInteger(micros) ? micros : 0;
}
