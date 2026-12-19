import { afterEach, describe, expect, it, vi } from "vitest";

import { fetchReminderPreferences, saveReminderPreferences } from "./review";

afterEach(() => vi.unstubAllGlobals());

describe("reminder preferences transport", () => {
  it("maps durable reminder preferences", async () => {
    vi.stubGlobal("fetch", vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ enabled: true, quiet_start_minutes: 1320, quiet_end_minutes: 420, lead_minutes: 45, updated_at: "now" }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ enabled: false, quiet_start_minutes: 1200, quiet_end_minutes: 480, lead_minutes: 30, updated_at: "later" }), { status: 200 })));
    await expect(fetchReminderPreferences()).resolves.toEqual({ enabled: true, quietStartMinutes: 1320, quietEndMinutes: 420, leadMinutes: 45, updatedAt: "now" });
    await expect(saveReminderPreferences({ enabled: false, quietStartMinutes: 1200, quietEndMinutes: 480, leadMinutes: 30 })).resolves.toEqual({ enabled: false, quietStartMinutes: 1200, quietEndMinutes: 480, leadMinutes: 30, updatedAt: "later" });
    expect(fetch).toHaveBeenLastCalledWith(expect.stringContaining("reminder-preferences"), expect.objectContaining({ method: "PUT" }));
  });

  it("rejects a malformed reply", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(Response.json({ enabled: "yes" })));
    await expect(fetchReminderPreferences()).rejects.toMatchObject({ code: "invalid_response" });
  });
});
