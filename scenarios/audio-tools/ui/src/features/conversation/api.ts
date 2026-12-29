import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/base";

export type ConversationRoute = {
  id?: string;
  kind?: "local" | "hosted";
  provider: string;
  model: string;
  minBudgetMicros: number;
  maxBudgetMicros: number;
};

export type ConversationAvailability =
  | { status: "unavailable" | "sign-in" | "unsupported-browser" }
  | ({ status: "available"; socketUrl: string; routes?: ConversationRoute[] } & ConversationRoute);

function invalidRoute(): never {
  throw new Error("Invalid Conversation readiness response");
}

function readRoute(value: unknown, legacy = false): ConversationRoute {
  if (!value || typeof value !== "object" || !("provider_id" in value) ||
      typeof value.provider_id !== "string" || !value.provider_id.trim()) return invalidRoute();
  const model = legacy && "model" in value ? value.model : "model_id" in value ? value.model_id : undefined;
  // Go omits zero-valued budget fields on free local routes.
  const local = !legacy && "kind" in value && value.kind === "local";
  const min = "min_budget_micros" in value ? value.min_budget_micros : local ? 0 : undefined;
  const max = "max_budget_micros" in value ? value.max_budget_micros : local ? 0 : undefined;
  if (typeof model !== "string" || !model.trim() || typeof min !== "number" || typeof max !== "number" ||
      !Number.isSafeInteger(min) || !Number.isSafeInteger(max) || max < min) return invalidRoute();
  const info = { provider: value.provider_id, model, minBudgetMicros: min, maxBudgetMicros: max };
  if (legacy) return min > 0 ? info : invalidRoute();
  if (!("id" in value) || typeof value.id !== "string" || !value.id.trim() || !("kind" in value)) return invalidRoute();
  const kind = value.kind;
  if (kind !== "local" && kind !== "hosted") return invalidRoute();
  if (kind === "local" ? min !== 0 || max !== 0 : min <= 0) return invalidRoute();
  return { ...info, id: value.id, kind };
}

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
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  const socketUrl = `${url.href}/sessions`;
  // Older hosted-only deployments expose one positive-budget descriptor.
  if (!data || typeof data !== "object" || !("routes" in data)) return { status: "available", socketUrl, ...readRoute(data, true) };
  if (!Array.isArray(data.routes)) return invalidRoute();
  const routes = data.routes
    .filter((route: unknown) => route && typeof route === "object" && "configured" in route && route.configured === true)
    .map((route) => readRoute(route));
  if (new Set(routes.map((route) => route.id)).size !== routes.length) return invalidRoute();
  const primary = routes.find((route) => route.id === data.default_route);
  // Never switch a local default to a paid provider when it drops out.
  if (!primary) return { status: "unavailable" };
  if (primary.kind !== "local") return invalidRoute();
  return { status: "available", socketUrl, routes, ...primary };
}

// Convert the entered decimal exactly, including whole-micro caps below one cent.
export function parseBudgetMicros(value: string): number {
  if (value.length > 20 || !/^\d*(?:\.\d{1,6})?$/.test(value)) return 0;
  const [whole, fraction = ""] = value.split(".");
  const micros = Number(whole) * 1_000_000 + Number(fraction.padEnd(6, "0"));
  return Number.isSafeInteger(micros) ? micros : 0;
}
