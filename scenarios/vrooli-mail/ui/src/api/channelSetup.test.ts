/**
 * The HTTP half of the setup-status seam: the request it makes and how it reads
 * a payload it did not write. Both matter — the endpoint is owned by another
 * workstream, so this side must stay tolerant of extra fields and of a payload
 * that says nothing useful.
 */
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  CHANNEL_SETUP_STATUS_PATH,
  httpChannelSetupStatusProvider,
  normalizeChannelSetupStatus,
  resolveWebhookUrl,
  type ChannelSetupStatus,
} from "./channelSetup";

afterEach(() => {
  vi.unstubAllGlobals();
});

function status(overrides: Partial<ChannelSetupStatus>): ChannelSetupStatus {
  return {
    kind: "phone",
    platform: "ios",
    steps: [],
    messages_signed_in: false,
    forwarding_enabled: false,
    fda_granted: false,
    last_message_at: null,
    ready: false,
    ...overrides,
  };
}

describe("normalizeChannelSetupStatus", () => {
  it("reads the published payload", () => {
    const normalized = normalizeChannelSetupStatus(
      {
        kind: "phone",
        platform: "ios",
        steps: [
          { id: "forwarding", status: "done", detail: "paired" },
          { id: "full_disk_access", status: "blocked" },
        ],
        messages_signed_in: true,
        forwarding_enabled: true,
        fda_granted: false,
        last_message_at: "2026-12-31T10:00:00Z",
        ready: false,
      },
      "ios",
    );
    expect(normalized.steps).toEqual([
      { id: "forwarding", status: "done", detail: "paired" },
      { id: "full_disk_access", status: "blocked" },
    ]);
    expect(normalized.messages_signed_in).toBe(true);
    expect(normalized.last_message_at).toBe("2026-12-31T10:00:00Z");
    expect(normalized.ready).toBe(false);
  });

  it("ignores fields it does not know and steps it cannot read", () => {
    const normalized = normalizeChannelSetupStatus(
      { steps: [{ status: "done" }, { id: "forwarding", status: "nonsense" }], future_field: 7 },
      "android",
    );
    expect(normalized.steps).toEqual([{ id: "forwarding", status: "todo" }]);
    expect(normalized.platform).toBe("android");
  });

  it("reads anything unreadable as nothing known yet", () => {
    const normalized = normalizeChannelSetupStatus(null, "ios");
    expect(normalized.steps).toEqual([]);
    expect(normalized.messages_signed_in).toBe(false);
    expect(normalized.last_message_at).toBeNull();
    expect(normalized.ready).toBe(false);
  });

  it("keeps a published webhook address and drops an empty one", () => {
    expect(normalizeChannelSetupStatus({ webhook_url: "https://x/y" }, "ios").webhook_url).toBe(
      "https://x/y",
    );
    expect(normalizeChannelSetupStatus({ webhook_url: "" }, "ios").webhook_url).toBeUndefined();
  });
});

describe("httpChannelSetupStatusProvider", () => {
  it("asks the published contract for the requested platform", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(
        new Response(JSON.stringify({ platform: "android", steps: [] }), { status: 200 }),
      );
    vi.stubGlobal("fetch", fetchMock);

    const result = await httpChannelSetupStatusProvider.fetchStatus("android");

    const url = String(fetchMock.mock.calls[0]?.[0]);
    expect(url).toContain(CHANNEL_SETUP_STATUS_PATH);
    expect(url).toContain("kind=phone");
    expect(url).toContain("platform=android");
    expect(result.platform).toBe("android");
  });

  it("fails loudly on a non-2xx so the page can say so", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("nope", { status: 503 })));
    await expect(httpChannelSetupStatusProvider.fetchStatus("ios")).rejects.toThrow("503");
  });
});

describe("resolveWebhookUrl", () => {
  it("prefers the address the service published", () => {
    expect(resolveWebhookUrl(status({ webhook_url: "https://svc/in" }))).toBe("https://svc/in");
  });

  it("falls back to the documented inbound route", () => {
    expect(resolveWebhookUrl(undefined)).toContain("/channels/phone/inbound");
  });
});
