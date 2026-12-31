import { buildApiUrl } from "@vrooli/api-base";

/**
 * Channel setup status — the seam between this UI and whichever service owns
 * inbound phone channels.
 *
 * The contract is published by the backend workstream:
 *
 *     GET /api/v1/channels/setup/status?kind=phone&platform=<ios|android>
 *
 * and answers with the per-step state plus the four raw signals the steps are
 * derived from. Everything below is deliberately tolerant: unknown fields are
 * ignored, an unknown step id is ignored by the step model, and a missing step
 * falls back to the signal that proves it. That way the UI stays correct when
 * the endpoint grows and stays *usable* when the endpoint is not there yet.
 */

export const CHANNEL_SETUP_STATUS_PATH = "/channels/setup/status";

/**
 * Where inbound phone messages are posted by the transports (the iOS Shortcuts
 * automation, an Android forwarder). The backend owns this route; the UI only
 * shows it. `status.webhook_url` wins when the service publishes one.
 */
export const CHANNEL_INBOUND_WEBHOOK_PATH = "/channels/phone/inbound";

/** Platforms the setup flow knows how to guide. */
export type ChannelSetupPlatform = "ios" | "android";

/** Per-step state, exactly as the service reports it. */
export type ChannelSetupStepState = "done" | "todo" | "blocked";

export interface ChannelSetupStepStatus {
  id: string;
  status: ChannelSetupStepState;
  detail?: string;
}

export interface ChannelSetupStatus {
  kind: string;
  platform: ChannelSetupPlatform;
  steps: ChannelSetupStepStatus[];
  messages_signed_in: boolean;
  forwarding_enabled: boolean;
  fda_granted: boolean;
  /** RFC3339 timestamp of the newest inbound message, or null. */
  last_message_at: string | null;
  ready: boolean;
  /** Optional: the address transports should post to. */
  webhook_url?: string;
}

/**
 * The mockable seam. A provider answers one question — "what does the service
 * see right now for this platform?" — and nothing else. Tests and offline
 * demos substitute their own; the shipped default talks to the API.
 */
export interface ChannelSetupStatusProvider {
  /** Stable name for diagnostics and test assertions. */
  readonly name: string;
  fetchStatus(
    platform: ChannelSetupPlatform,
    signal?: AbortSignal,
  ): Promise<ChannelSetupStatus>;
}

const SETUP_STEP_STATES: readonly ChannelSetupStepState[] = ["done", "todo", "blocked"];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asBool(value: unknown): boolean {
  return value === true;
}

function asString(value: unknown): string | undefined {
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

function asStepState(value: unknown): ChannelSetupStepState {
  return SETUP_STEP_STATES.find((state) => state === value) ?? "todo";
}

function parseSteps(value: unknown): ChannelSetupStepStatus[] {
  if (!Array.isArray(value)) return [];
  const steps: ChannelSetupStepStatus[] = [];
  for (const entry of value) {
    if (!isRecord(entry)) continue;
    const id = asString(entry.id);
    if (!id) continue;
    const detail = asString(entry.detail);
    steps.push({ id, status: asStepState(entry.status), ...(detail ? { detail } : {}) });
  }
  return steps;
}

/**
 * Normalize an untrusted payload into the shape the UI renders. Never throws:
 * a payload with nothing recognizable produces an all-`todo` status, which is
 * the honest reading of "the service did not tell us anything".
 */
export function normalizeChannelSetupStatus(
  raw: unknown,
  platform: ChannelSetupPlatform,
): ChannelSetupStatus {
  const record = isRecord(raw) ? raw : {};
  const webhook = asString(record.webhook_url);
  return {
    kind: asString(record.kind) ?? "phone",
    platform: record.platform === "android" ? "android" : platform,
    steps: parseSteps(record.steps),
    messages_signed_in: asBool(record.messages_signed_in),
    forwarding_enabled: asBool(record.forwarding_enabled),
    fda_granted: asBool(record.fda_granted),
    last_message_at: asString(record.last_message_at) ?? null,
    ready: asBool(record.ready),
    ...(webhook ? { webhook_url: webhook } : {}),
  };
}

/** The shipped provider: one GET against the published contract. */
export const httpChannelSetupStatusProvider: ChannelSetupStatusProvider = {
  name: "http",
  async fetchStatus(platform, signal) {
    const url = buildApiUrl(CHANNEL_SETUP_STATUS_PATH, {
      appendSuffix: true,
      defaultPort: "8080",
    });
    const res = await fetch(`${url}?kind=phone&platform=${platform}`, {
      method: "GET",
      cache: "no-store",
      headers: { accept: "application/json" },
      ...(signal ? { signal } : {}),
    });
    if (!res.ok) {
      throw new Error(`setup status request failed with ${res.status}`);
    }
    return normalizeChannelSetupStatus(await res.json(), platform);
  },
};

/**
 * The webhook address the transports should post to, preferring whatever the
 * service published and falling back to the documented route.
 */
export function resolveWebhookUrl(status: ChannelSetupStatus | undefined): string {
  if (status?.webhook_url) return status.webhook_url;
  return buildApiUrl(CHANNEL_INBOUND_WEBHOOK_PATH, {
    appendSuffix: true,
    defaultPort: "8080",
  });
}
