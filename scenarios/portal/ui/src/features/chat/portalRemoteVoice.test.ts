import { describe, expect, it } from "vitest";
import {
  PORTAL_REMOTE_VOICE_CHANNEL,
  readPortalRemoteVoiceRequest,
  type PortalRemoteVoiceRequest,
} from "./portalRemoteVoice";

const origin = "https://portal.example:23456";
const requestId = "550e8400-e29b-41d4-a716-446655440000";

function releaseEvent(data: unknown, overrides: Partial<Pick<MessageEvent, "origin" | "source">> = {}) {
  const source = { postMessage: () => undefined } as unknown as MessageEventSource;
  return {
    data,
    origin: overrides.origin ?? origin,
    source: overrides.source ?? source,
  };
}

function accepted(data: unknown, overrides: Partial<Pick<MessageEvent, "origin" | "source">> = {}): PortalRemoteVoiceRequest | null {
  const event = releaseEvent(data, overrides);
  const trustedSource = overrides.source ?? event.source;
  const otherSource = { postMessage: () => undefined } as unknown as MessageEventSource;
  return readPortalRemoteVoiceRequest(event, origin, overrides.source ? otherSource : trustedSource);
}

describe("readPortalRemoteVoiceRequest", () => {
  it("accepts canonical down and up gestures for one request id", () => {
    expect(accepted({ channel: PORTAL_REMOTE_VOICE_CHANNEL, action: "down", key: "Microphone", requestId })).toEqual({
      channel: PORTAL_REMOTE_VOICE_CHANNEL,
      action: "down",
      key: "Microphone",
      requestId,
    });
    expect(accepted({ channel: PORTAL_REMOTE_VOICE_CHANNEL, action: "up", key: "Microphone", requestId })).toMatchObject({ action: "up", requestId });
  });

  it("keeps the legacy one-edge press gesture", () => {
    expect(accepted({ channel: PORTAL_REMOTE_VOICE_CHANNEL, action: "press", key: "Microphone", requestId })).toMatchObject({ action: "press" });
  });

  it("rejects wrong origin, source, action, key, extra fields and malformed ids", () => {
    const valid = { channel: PORTAL_REMOTE_VOICE_CHANNEL, action: "down", key: "Microphone", requestId };
    expect(accepted(valid, { origin: "https://other.example" })).toBeNull();
    expect(accepted(valid, { source: {} as MessageEventSource })).toBeNull();
    expect(accepted({ ...valid, action: "hold" })).toBeNull();
    expect(accepted({ ...valid, key: "Power" })).toBeNull();
    expect(accepted({ ...valid, extra: true })).toBeNull();
    expect(accepted({ ...valid, requestId: requestId.toUpperCase() })).toBeNull();
    expect(accepted({ ...valid, requestId: "not-a-uuid" })).toBeNull();
  });
});
