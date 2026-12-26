import { authenticatedLocalFetch } from "./client";

/** Connect this machine to a Vrooli account by approval on the account site.
 * Works from any device, including a phone on the tunnel: the server begins a
 * hosted approval, the person approves at `approvalUrl`, and polling with
 * "resume" installs the machine's session on the server. No credential ever
 * reaches the browser. See api/hosted_account.go for the server contract. */
export const MACHINE_CONNECT_ENDPOINT = "/api/v1/auth/hosted/account";
const SCOPE = "account:connect";

export type MachineConnectAction = "begin" | "resume" | "cancel" | "disconnect";

export type MachineConnectView =
  /** This installation has no hosted-account registration at the account site. */
  | { status: "unregistered" }
  | { status: "disconnected" | "expired" | "denied" }
  | { status: "connected"; reference?: string }
  | { status: "pending"; reference: string; approvalUrl: string; expiresAt: number; pollAfterMs: number };

/** "not_owner": the person does not own this live workspace.
 * "rejected": the account site refused the request; start again. */
export class MachineConnectError extends Error {
  constructor(readonly reason: "not_owner" | "rejected" | "unavailable") {
    super(reason === "not_owner" ? "Only the owner of this workspace can connect the machine"
      : reason === "rejected" ? "The account site refused this request" : "Connecting is temporarily unavailable");
  }
}

const REFERENCE = /^[A-Za-z0-9_-]{8}$/;

function approvalUrl(raw: unknown, reference: string): string | undefined {
  if (typeof raw !== "string") return undefined;
  try {
    const target = new URL(raw);
    const exact = `${target.origin}/auth/hosted${target.hash}`;
    return target.protocol === "https:" && /^#[\w-]{43}$/.test(target.hash) && raw === exact && target.hash.slice(1, 9) === reference ? raw : undefined;
  } catch {
    return undefined;
  }
}

export function parseMachineConnectView(value: unknown, now = Date.now()): MachineConnectView {
  if (typeof value !== "object" || value === null) throw new MachineConnectError("unavailable");
  const view = value as Record<string, unknown>;
  if (view.status === "unavailable" && view.reason === "installation_not_registered") return { status: "unregistered" };
  if (view.scope !== SCOPE) throw new MachineConnectError("unavailable");
  const reference = typeof view.reference === "string" && REFERENCE.test(view.reference) ? view.reference : undefined;
  switch (view.status) {
    case "disconnected":
    case "expired":
    case "denied":
      return { status: view.status };
    case "connected":
      return reference ? { status: "connected", reference } : { status: "connected" };
    case "pending": {
      const expiresAt = typeof view.expires_at === "string" ? Date.parse(view.expires_at) : NaN;
      const url = reference ? approvalUrl(view.approval_url, reference) : undefined;
      const poll = typeof view.poll_after_seconds === "number" && view.poll_after_seconds > 0 ? view.poll_after_seconds : 5;
      if (reference && url && expiresAt > now) return { status: "pending", reference, approvalUrl: url, expiresAt, pollAfterMs: poll * 1000 };
    }
  }
  throw new MachineConnectError("unavailable");
}

/** `workspace` must be a live workspace session the signed-in person owns. */
export async function machineConnect(workspace: string, action: MachineConnectAction, signal?: AbortSignal): Promise<MachineConnectView> {
  const response = await authenticatedLocalFetch(MACHINE_CONNECT_ENDPOINT, {
    method: "POST", mode: "same-origin", signal,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ workspace, action, scope: SCOPE }),
  });
  if (response.status === 404 || response.status === 405) return { status: "unregistered" };
  if (response.status === 403) throw new MachineConnectError("not_owner");
  if (response.status === 409) throw new MachineConnectError("rejected");
  if (response.status === 503) {
    const body: unknown = await response.json().catch(() => undefined);
    if (typeof body === "object" && body !== null && (body as Record<string, unknown>).reason === "installation_not_registered") return { status: "unregistered" };
    throw new MachineConnectError("unavailable");
  }
  if (!response.ok) throw new MachineConnectError("unavailable");
  return parseMachineConnectView(await response.json());
}
