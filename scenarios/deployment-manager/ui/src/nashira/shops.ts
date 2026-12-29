import { RepairDecision } from "./repairDecision";
import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";
import { buildings, type Pose } from "./illustration";

export interface Part {
  field?: string;
  question_id?: string;
  shop_action?: string;
  office_id?: string;
  what: string;
  who: string;
  minutes: number;
  waits_for: string;
  proof: string;
}
export interface PlayTest {
  today: string;
  earliest?: string;
  since: string;
  people: number;
  checked: string;
  access: boolean;
  minimum: number;
  duration: number;
  day: number;
  ends?: string;
  reason: string;
  required: boolean;
  pending: boolean;
}
export interface Opening {
  date: string;
  days: number;
  steps: { name: string; kind: string; days: number }[];
  play?: PlayTest;
}
export interface QuestionChange {
  shop: string;
  from: string;
  due: string;
  source: string;
  questions: Record<string, string>;
}
export interface PageField {
  label: string;
  value?: string;
}
export interface StorePage {
  revision: number;
  fields: PageField[];
  answers: PageField[];
}
export interface Shop {
  private_installer?: boolean;
  desktop_candidate?: {
    format?: string;
    platform?: string;
    target_id?: string;
    blocker?: string;
  };
  store_review?: import("./storeReview").StoreReview;
  store_setup?: { account: string; business: string[] };
  mac_app_store?: import("./storeReview").StoreReview;
  profile?: string;
  walk_history?: "untried" | "attempted" | "unknown";
  store_page?: StorePage;
  completed_fields?: string[];
  trial_profile?: string;
  chrome_item?: string;
  opening?: Opening;
  changes?: QuestionChange[];
  platform?: string;
  questions?: Record<string, string>;
  id: string;
  name: string;
  building: string;
  reviewer: string;
  accepts: string[];
  papers: string[];
  limits?: Record<string, number> | null;
  human_jobs?: string[] | null;
  checked_on: string;
  fee: string;
  stop: string;
  back: string;
  review_time: string;
  small_start: string;
  state: string;
  version?: string;
  parts: Part[];
  actions: string[];
  digest?: string;
  approval_id?: string;
  release_id?: string;
}
export interface AvailableApp {
  cloud?: boolean;
  plugin?: boolean;
  id: string;
  name: string;
  description: string;
  brand?: string;
}
export interface Catalog {
  apps?: AvailableApp[];
  apps_error?: string;
  shops: Shop[];
  listing?: { name?: string };
}
export interface Receipt {
  state: string;
  message: string;
  key: string;
  at: string;
}

export class WorkspaceAccessError extends Error {
  constructor(
    readonly signedOut: boolean,
    readonly recovery: string,
  ) {
    super(
      signedOut
        ? "Sign in to see your street"
        : "This account can’t read this workspace",
    );
  }
}

export async function request<T>(
  path: string,
  body?: unknown,
  method = "POST",
): Promise<T> {
  const response = await fetch(
    buildApiUrl("/api/v1/" + path, { baseUrl: scenarioApiBase }),
    {
      cache: "no-store",
      ...(body === undefined
        ? { signal: AbortSignal.timeout(20000) }
        : {
            method,
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
          }),
    },
  ).catch((err: unknown) => {
    if (
      body === undefined &&
      err instanceof Error &&
      err.name === "TimeoutError"
    )
      throw new Error(
        "The workspace didn’t respond in 20 seconds. Check your connection and try again.",
      );
    if (body === undefined && err instanceof TypeError)
      throw new Error(
        "Couldn’t reach the workspace. Check your connection and try again.",
      );
    throw err;
  });
  if (!response.ok) {
    const detail: unknown = await response.json().catch(() => null);
    if (response.status === 401 || response.status === 403) {
      const recovery =
        detail &&
        typeof detail === "object" &&
        "recovery_url" in detail &&
        typeof detail.recovery_url === "string"
          ? detail.recovery_url
          : "";
      if (path === "shops")
        throw new WorkspaceAccessError(response.status === 401, recovery);
    }
    if (detail && typeof detail === "object") {
      if (
        path === "shopper/repair" &&
        "code" in detail &&
        (detail.code === "repair_approval_pending" ||
          detail.code === "repair_refused")
      )
        throw new RepairDecision(detail.code);
      if ("message" in detail && typeof detail.message === "string")
        throw new Error(detail.message);
      if ("error" in detail && typeof detail.error === "string")
        throw new Error(detail.error);
    }
    throw new Error(`Request failed (${response.status})`);
  }
  return response.json() as Promise<T>;
}

function order(id: string) {
  const index = buildings.findIndex((item) => item.id === id);
  return index < 0 ? buildings.length : index;
}

export async function readShops(
  app: string,
  profile?: string,
): Promise<Catalog> {
  const query = app
    ? "?" +
      new URLSearchParams({
        app,
        ...(profile ? { profile } : {}),
      }).toString()
    : "";
  const data = await request<Catalog>("shops" + query);
  if (!Array.isArray(data.shops))
    throw new Error("The shop list could not be read.");
  return {
    ...data,
    shops: data.shops
      .map((s) => ({ ...s, parts: s.parts ?? [], actions: s.actions ?? [] }))
      .sort((a, b) => order(a.id) - order(b.id)),
  };
}

interface Status {
  pose: Pose;
  label: string;
  tone: string;
}
const states: Record<string, Status> = {
  none: { pose: "none", label: "Not here", tone: "off" },
  working: { pose: "work", label: "Building", tone: "calm" },
  ready: { pose: "ready", label: "Ready", tone: "go" },
  ready_to_send: { pose: "ready", label: "Ready to send", tone: "go" },
  small_test: { pose: "test", label: "Testing", tone: "calm" },
  waiting: { pose: "wait", label: "Waiting", tone: "calm" },
  in_review: { pose: "wait", label: "In review", tone: "calm" },
  refused: { pose: "no", label: "Sent back", tone: "bad" },
  listed: { pose: "listed", label: "Listed", tone: "calm" },
  partly_open: { pose: "test", label: "Partly open", tone: "ok" },
  open: { pose: "open", label: "Open", tone: "ok" },
  halted: { pose: "held", label: "Paused", tone: "go" },
  withdrawn: { pose: "shut", label: "Closed", tone: "off" },
  closed: { pose: "shut", label: "Closed", tone: "off" },
  stuck: { pose: "stuck", label: "Stuck", tone: "bad" },
  needs_you: { pose: "stuck", label: "Needs you", tone: "bad" },
};
export function status(state?: string): Status {
  return (
    states[state?.toLowerCase().replace(/ /g, "_") ?? ""] ?? {
      pose: "none",
      label: "Not sure",
      tone: "bad",
    }
  );
}

export function shortDate(value: string) {
  return new Date(value + "T12:00:00Z").toLocaleDateString("en-US", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
}

export function reviewStage(shop: Pick<Shop, "id" | "actions" | "state">) {
  if (shop.id !== "chrome") return;
  if (shop.state === "ready_to_send" && shop.actions.includes("submit"))
    return "submit";
  if (shop.state === "ready" && shop.actions.includes("open")) return "open";
  if (shop.state === "in_review") return "review";
  if (shop.state === "waiting") return "waiting";
}
