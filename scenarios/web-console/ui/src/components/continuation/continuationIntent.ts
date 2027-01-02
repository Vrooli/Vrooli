/**
 * What the user was doing when they left to sign in.
 *
 * Signing in may navigate the whole page away (the loopback PKCE redirect) or
 * finish in another tab (hosted approval). Either way the user should come back
 * to the same plan-limit sheet with the amount they picked, not to a blank
 * workspace they have to find their way back through. The intent is
 * per-tab, short-lived and holds no credential.
 */
export type ConnectPurpose = "buy" | "sign_in";

export interface ContinuationIntent {
  session_id: string;
  purpose: ConnectPurpose;
  amount_cents?: number;
  currency?: string;
  at: number;
}

const KEY = "web-console.continuation.intent";
const TTL_MS = 30 * 60 * 1000;

export function saveIntent(intent: Omit<ContinuationIntent, "at">): void {
  try { sessionStorage.setItem(KEY, JSON.stringify({ ...intent, at: Date.now() })); } catch { /* storage is optional */ }
}

export function readIntent(sessionId: string): ContinuationIntent | null {
  try {
    const raw = sessionStorage.getItem(KEY);
    if (!raw) return null;
    const intent = JSON.parse(raw) as Partial<ContinuationIntent>;
    if (intent.session_id !== sessionId || typeof intent.at !== "number" || Date.now() - intent.at > TTL_MS) return null;
    if (intent.purpose !== "buy" && intent.purpose !== "sign_in") return null;
    return intent as ContinuationIntent;
  } catch {
    return null;
  }
}

export function clearIntent(): void {
  try { sessionStorage.removeItem(KEY); } catch { /* storage is optional */ }
}
