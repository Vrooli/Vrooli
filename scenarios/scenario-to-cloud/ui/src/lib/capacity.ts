import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "./api";

const outcomes = {
  eligible_for_deployment_review: "Ready for deployment review",
  enrollment_required: "Check Bridge enrollment",
  unverified_spend: "Check the purchase receipt",
  unsupported_target: "Choose a supported host",
  unavailable: "Rental unavailable",
  unbounded: "Check the lease deadline",
  draining: "Admission closed",
};

type Review = {
  state: keyof typeof outcomes;
  next_action: string;
  workload: {
    scenario: string;
    offer_id: string;
    browser_slots: number;
    drain_seconds: number;
    lease_seconds: number;
  };
  lease_ends_at?: string;
  admit_before?: string;
  target_sha256?: string;
  binding_sha256?: string;
  reviewed_at?: string;
  worker_environment?: Record<string, string>;
};

export type CapacityResult = {
  title: string;
  next: string;
  cutoff?: number;
  reviewed?: number;
  end?: number;
};

// The packaged desktop authenticates only its trusted main frame. Keep
// that proof on this exact local read and out of shared request defaults.
type DesktopWindow = Window & {
  desktop?: {
    auth?: { getLocalSessionToken?: () => Promise<string | null> };
  };
};

const sessionRequired = {
  title: "Desktop session required",
  next: "Open Scenario to Cloud in the verified desktop session that owns this rental.",
};

export async function reviewVerificationHost(
  id: string,
  signal: AbortSignal,
): Promise<CapacityResult> {
  const query = new URLSearchParams({
    offer_id: "website-verification",
    instance_id: id,
  });
  const url = buildApiUrl(`/preflight/capacity?${query}`, {
    baseUrl: API_BASE,
  });
  const target = new URL(url, window.location.href);
  if (
    window.top !== window ||
    !["http:", "https:"].includes(target.protocol) ||
    !["127.0.0.1", "[::1]", "localhost"].includes(target.hostname) ||
    target.origin !== window.location.origin ||
    target.username ||
    target.password ||
    target.hash ||
    target.pathname !== "/api/v1/preflight/capacity"
  ) {
    return sessionRequired;
  }
  signal.throwIfAborted();
  const auth = (window as DesktopWindow).desktop?.auth;
  let token: string | null | undefined;
  if (auth?.getLocalSessionToken) {
    try {
      token = await auth.getLocalSessionToken();
    } catch {
      return sessionRequired;
    }
    signal.throwIfAborted();
  }
  const response = await fetch(target.href, {
    signal,
    credentials: "omit",
    headers: token ? { "X-Vrooli-Local-Session": token } : undefined,
    cache: "no-store",
    redirect: "error",
  });
  if (response.status === 401 || response.status === 403) {
    return sessionRequired;
  }
  if (response.status === 404) {
    return {
      title: "Rental unavailable",
      next: "Check the instance ID and purchase receipt in Compute Manager.",
    };
  }
  if (!response.ok) throw new Error("Capacity unavailable");
  const result = (await response.json()) as Review;
  const { state, workload, next_action: next } = result;
  if (
    workload?.scenario !== "device-control" ||
    workload.offer_id !== "website-verification" ||
    !Object.prototype.hasOwnProperty.call(outcomes, state) ||
    typeof next !== "string" ||
    !next.trim()
  ) {
    throw new Error("Unexpected workload");
  }
  const title = outcomes[state];
  if (state !== "eligible_for_deployment_review") return { title, next };
  const cutoff = Date.parse(result.admit_before ?? "");
  const end = Date.parse(result.lease_ends_at ?? "");
  const reviewed = Date.parse(result.reviewed_at ?? "");
  const now = Date.now();
  const env = result.worker_environment;
  if (
    !result.admit_before?.endsWith("Z") ||
    !result.lease_ends_at?.endsWith("Z") ||
    !result.reviewed_at?.endsWith("Z") ||
    !Number.isFinite(reviewed) ||
    reviewed > now ||
    now - reviewed >= 120_000 ||
    cutoff <= now ||
    !Number.isFinite(cutoff) ||
    !Number.isFinite(end) ||
    end <= cutoff ||
    !Number.isInteger(workload.lease_seconds) ||
    !Number.isInteger(workload.drain_seconds) ||
    workload.drain_seconds <= 0 ||
    workload.drain_seconds >= workload.lease_seconds ||
    end - cutoff !== 1000 * workload.drain_seconds ||
    !(end <= reviewed + 1000 * workload.lease_seconds) ||
    ![result.target_sha256, result.binding_sha256].every(
      (pin) => /^[a-f0-9]{64}$/.test(pin ?? "") && pin !== "0".repeat(64),
    ) ||
    !env ||
    Object.keys(env).length !== 2 ||
    env.DEVICE_CONTROL_VERIFICATION_DRAIN_AT !== result.admit_before ||
    workload.browser_slots !== 1 ||
    env.DEVICE_CONTROL_VERIFICATION_SLOTS !== "1"
  ) {
    throw new Error("Incomplete lease review");
  }
  return { title, next, cutoff, end, reviewed };
}
