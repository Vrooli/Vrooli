/// <reference lib="es2020.bigint" />
export type HostedAction = "begin" | "resume" | "disconnect";
export type HostedView =
  | { status: "unsupported" | "disconnected" | "expired" | "revoked" | "denied" }
  | { status: "pending"; url: string; expires: number }
  | { status: "connected"; reference?: string; plan: string; subscription: string; balance: string; expires: number; supporter: boolean };

// Only present states published by the commerce contract. Unknown enum
// values cannot establish access or a free tier.
const subscriptionStates = new Map([
  ["SUBSCRIPTION_STATE_ACTIVE", "active"],
  ["SUBSCRIPTION_STATE_TRIALING", "trialing"],
  ["SUBSCRIPTION_STATE_PAST_DUE", "past due"],
  ["SUBSCRIPTION_STATE_CANCELED", "canceled"],
  ["SUBSCRIPTION_STATE_INACTIVE", "inactive"],
]);

function balanceLabel(summary: Record<string, unknown>): string {
  const { balance_credits: raw, display_credits_multiplier: multiplier, display_credits_label: label } = summary;
  if (typeof raw !== "string" || !/^-?\d{1,19}$/.test(raw) ||
      typeof multiplier !== "number" || !Number.isFinite(multiplier) || multiplier <= 0 ||
      typeof label !== "string" || !label.trim()) return "Unavailable";

  // Keep the signed int64 ledger value exact. Interpret the published
  // multiplier as decimal, including scientific notation for small units.
  const units = BigInt(raw);
  if (BigInt.asIntN(64, units) !== units) return "Unavailable";
  const [coefficient = "", exponent = "0"] = multiplier.toString().split("e");
  const [integer = "", fraction = ""] = coefficient.split(".");
  const scale = fraction.length - Number(exponent);
  const product = units * BigInt(integer + fraction);
  const denominator = BigInt(10) ** BigInt(Math.max(0, scale));
  const whole = product / denominator * BigInt(10) ** BigInt(Math.max(0, -scale));
  const remainder = (product < BigInt(0) ? -product : product) % denominator;
  const formatted = (whole === BigInt(0) && product < BigInt(0) ? -0 : whole).toLocaleString();
  if (!remainder) return `${formatted} ${label}`;

  const decimal = new Intl.NumberFormat().formatToParts(1.1).find(part => part.type === "decimal")?.value;
  const digits = remainder.toString().padStart(scale, "0").replace(/0+$/, "");
  const localized = Array.from(digits, digit => Number(digit).toLocaleString()).join("");
  return `${formatted}${decimal ?? "."}${localized} ${label}`;
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

export async function hostedAccount(endpoint: string, workspace: string, action: HostedAction, signal: AbortSignal): Promise<HostedView> {
  // The tunnel authenticates this request. Do not acquire or attach a
  // machine-wide subscription bearer while resolving the local owner.
  const response = await globalThis.fetch(endpoint, {
    cache: "no-store", credentials: "same-origin",
    method: "POST", mode: "same-origin", redirect: "error", signal,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ workspace, action }),
  });
  if (response.status === 404 || response.status === 405) return { status: "unsupported" };
  if (!response.ok) throw new Error("Account verification unavailable");
  const view: unknown = await response.json();
  if (record(view)) {
    const { status, summary, approval_url: url, expires_at } = view;
    if (status === "expired" || status === "denied" || status === "revoked" || status === "disconnected") return { status };
    const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
    if (expires > Date.now()) {
      if (status === "pending" && typeof url === "string") {
        const target = new URL(url);
        if (target.protocol === "https:" && /^#[\w-]{43}$/.test(target.hash) && url === `${target.origin}/auth/hosted${target.hash}`) return { status, url, expires };
      }
      if (status === "connected" && record(summary) && typeof summary.plan_tier === "string" &&
          typeof summary.subscription_state === "string") {
        const reference = typeof view.reference === "string" && /^[A-Za-z0-9_-]{8}$/.test(view.reference)
          ? view.reference : undefined;
        return { status, reference, plan: summary.plan_tier.trim(), subscription: subscriptionStates.get(summary.subscription_state) ?? "", balance: balanceLabel(summary), expires, supporter: summary.supporter === true };
      }
    }
  }
  throw new Error("Invalid account response");
}

export interface AccountSnapshot {
  view?: HostedView;
  failed?: HostedAction;
  busy?: HostedAction;
  disconnectFailed?: boolean;
}

/** One controller per local workspace. No browser persistence or shared cache.
 * The last subscriber leaving aborts the request and discards the projection. */
export function createHostedAccount(endpoint: string, workspace: string) {
  let snapshot: AccountSnapshot = {};
  const listeners = new Set<() => void>();
  let current: AbortController | undefined;
  let timer: number | undefined;
  let polls = 0;
  let foreground = 0;
  let channel: BroadcastChannel | undefined;

  function publish(next: AccountSnapshot) {
    snapshot = next;
    listeners.forEach(notify => notify());
  }

  function schedule(view: HostedView) {
    if (view.status !== "pending" && view.status !== "connected") return;
    const poll = view.status === "pending" && polls < 12;
    timer = window.setTimeout(() => {
      if (Date.now() >= view.expires) publish({ view: { status: "expired" } });
      else if (poll && !document.hidden) {
        polls++;
        void run("resume", true);
      } else schedule(view);
    }, Math.min(view.expires - Date.now(), poll ? 5000 : 2147483647));
  }

  async function run(action: HostedAction, automatic = false) {
    if (!listeners.size || (current && action !== "disconnect")) return;
    window.clearTimeout(timer);
    current?.abort();
    if (!automatic) polls = 0;
    const startedIn = foreground;
    const request = new AbortController();
    current = request;
    const deadline = window.setTimeout(() => request.abort(), 15000);
    request.signal.addEventListener("abort", () => window.clearTimeout(deadline), { once: true });
    // Do not show a previous subject's plan while revalidating local identity.
    publish({ busy: action, view: automatic && snapshot.view?.status === "pending" ? snapshot.view : undefined });
    try {
      const view = await hostedAccount(endpoint, workspace, action, request.signal);
      request.signal.throwIfAborted();
      if (request !== current) return;
      // A begin may already have committed. Only resume can tell us
      // whether its pending approval still belongs to the foreground owner.
      if (action === "begin" && startedIn !== foreground) {
        current = undefined;
        publish({});
        if (!document.hidden) await run("resume");
        return;
      }
      publish({ view });
      schedule(view);
      if (action === "disconnect" && view.status === "disconnected") {
        // Only invalidate. Peers must resolve their own workspace on the server.
        try { channel?.postMessage("disconnect"); } catch { /* foreground refresh remains available */ }
      }
    } catch {
      if (request === current) publish({ failed: action, disconnectFailed: action === "disconnect" });
    } finally {
      window.clearTimeout(deadline);
      if (request === current) current = undefined;
    }
  }

  function invalidate() {
    foreground++;
    // Let begin and disconnect finish. Their effects may already be committed.
    if (snapshot.busy === "resume" || snapshot.view?.status === "connected" || snapshot.view?.status === "pending") {
      window.clearTimeout(timer);
      current?.abort();
      current = undefined;
      publish({});
    }
  }

  function resume() {
    if (snapshot.view?.status === "unsupported" || snapshot.disconnectFailed) return;
    if (document.hidden) invalidate();
    else void run("resume");
  }

  function subscribe(notify: () => void) {
    listeners.add(notify);
    if (listeners.size === 1) {
      if (typeof BroadcastChannel !== "undefined") {
        try {
          channel = new BroadcastChannel("vrooli.hosted-account");
          channel.onmessage = event => {
            if (event.data !== "disconnect" || snapshot.view?.status === "disconnected") return;
            invalidate();
            if (!document.hidden) resume();
          };
        } catch { /* Browser policy may disable cross-tab messaging. */ }
      }
      document.addEventListener("visibilitychange", resume);
      window.addEventListener("pageshow", resume);
      window.addEventListener("focus", resume);
      resume();
    }
    return () => {
      listeners.delete(notify);
      if (listeners.size) return;
      channel?.close();
      channel = undefined;
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("pageshow", resume);
      window.removeEventListener("focus", resume);
      window.clearTimeout(timer);
      current?.abort();
      current = undefined;
      snapshot = {};
      polls = 0;
    };
  }
  return { subscribe, getSnapshot: () => snapshot, run };
}
